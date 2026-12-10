package mediarequest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/toolrt"
)

// TestUUID7 — формат RFC 9562 (версия 7, вариант 10) и время в первых 48 битах.
func TestUUID7(t *testing.T) {
	pattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	before := time.Now().UnixMilli()
	value := uuid7()
	if !pattern.MatchString(value) {
		t.Fatalf("не UUID v7: %s", value)
	}
	milliseconds, err := strconv.ParseInt(value[0:8]+value[9:13], 16, 64)
	if err != nil {
		t.Fatal(err)
	}
	if milliseconds < before || milliseconds > time.Now().UnixMilli() {
		t.Fatalf("время UUID %d вне [%d, now]", milliseconds, before)
	}
	if uuid7() == value {
		t.Fatal("два UUID совпали")
	}
}

// cancellingAdapter — адаптер, у которого задание отменяют посреди отправки.
type cancellingAdapter struct{ cancel context.CancelFunc }

func (a cancellingAdapter) Submit(ctx context.Context, _ string, _, _ *toolrt.Dict, _ time.Duration) (mediaapi.SubmitResult, error) {
	a.cancel()
	return mediaapi.SubmitResult{}, ctx.Err()
}

// silentAdapter — адаптер без отправки (Submitter не реализован).
type silentAdapter struct{}

// prepared готовит попытку провайдера id в новом проекте и возвращает корень, папку и SHA.
func prepared(t *testing.T, id string) (string, string, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"request/spec.json":  `{"schema_version": 1, "provider": "` + id + `", "kind": "video", "command": "text_to_video", "model": "m", "prompt_file": "prompt.txt"}`,
		"request/prompt.txt": "Кадр.",
	}
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	work := filepath.Join(root, "plan", "batches", "a", "request")
	result, err := Prepare(root, filepath.Join(root, "request", "spec.json"), work)
	if err != nil {
		t.Fatal(err)
	}
	return root, work, result.Value("request_sha256").(string)
}

// TestSubmitCancelled — отмена задания посреди отправки равна обрыву процесса: попытка остаётся
// submitting, повторная отправка запрещена, исход выясняется через not-created или resume.
func TestSubmitCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer mediaadapters.Register("cancelling", cancellingAdapter{cancel: cancel})()
	root, work, sha := prepared(t, "cancelling")
	if _, err := Submit(ctx, root, work, sha, nil, 60); err == nil || ctx.Err() == nil {
		t.Fatalf("ожидалась отмена, получено %v", err)
	}
	_, state, err := LoadAttempt(work, false)
	if err != nil || state.Value("status") != "submitting" {
		t.Fatalf("статус %v, %v", state.Value("status"), err)
	}
	if _, err := Submit(context.Background(), root, work, sha, nil, 60); err == nil || err.Error() != textAlreadySent {
		t.Fatalf("повтор после отмены: %v", err)
	}
	if result, err := NotCreated(root, work); err != nil || result.Value("status") != "prepared" {
		t.Fatalf("not-created: %v", err)
	}
}

// quietAdapter — адаптер, который принимает запрос и не сообщает списание.
type quietAdapter struct{}

func (quietAdapter) Submit(context.Context, string, *toolrt.Dict, *toolrt.Dict, time.Duration) (mediaapi.SubmitResult, error) {
	return mediaapi.SubmitResult{GenerationID: "gen-1"}, nil
}

// TestSubmitQuotedCredits — одобренная цена записывается в quoted_credits, credits_consumed без
// ответа сервиса не появляется; недопустимая цена отклоняется до отправки.
func TestSubmitQuotedCredits(t *testing.T) {
	defer mediaadapters.Register("quiet", quietAdapter{})()
	root, work, sha := prepared(t, "quiet")
	if _, err := Submit(context.Background(), root, work, sha, ptr(-1), 60); err == nil || err.Error() != textQuotedCredits {
		t.Fatalf("отрицательная цена: %v", err)
	}
	if _, err := Submit(context.Background(), root, work, sha, ptr(48), 60); err != nil {
		t.Fatal(err)
	}
	_, state, err := LoadAttempt(work, false)
	if err != nil {
		t.Fatal(err)
	}
	if !toolrt.Equal(state.Value("quoted_credits"), toolrt.NewInt(48)) || state.Has("credits_consumed") || state.Value("status") != "submitted" {
		t.Fatalf("состояние %v", state)
	}
}

func ptr(value float64) *float64 { return &value }

// TestSubmitUnsupported — адаптер без отправки отклоняется до записи submitting.
func TestSubmitUnsupported(t *testing.T) {
	defer mediaadapters.Register("silent", silentAdapter{})()
	root, work, sha := prepared(t, "silent")
	if _, err := Submit(context.Background(), root, work, sha, nil, 60); err == nil || err.Error() != "Провайдер 'silent' не поддерживает это действие." {
		t.Fatalf("ожидался отказ, получено %v", err)
	}
	if _, state, err := LoadAttempt(work, false); err != nil || state.Value("status") != "prepared" {
		t.Fatalf("статус %v, %v", state.Value("status"), err)
	}
}

// TestWorkPathReferenceArchive — попытка референса живёт в архиве plan/reference-images/<ID>;
// сам корень архива попыткой не бывает.
func TestWorkPathReferenceArchive(t *testing.T) {
	for _, kind := range []string{"reference-images", "cover-images"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			attempt := filepath.Join(root, "plan", kind, "session", "image-jobs", "job")
			if err := os.MkdirAll(attempt, 0o755); err != nil {
				t.Fatal(err)
			}
			if path, err := WorkPath(root, attempt); err != nil || path != attempt {
				t.Fatalf("попытка в архиве референса: %q, %v", path, err)
			}
			archive := filepath.Join(root, "plan", kind)
			if _, err := WorkPath(root, archive); err == nil || err.Error() != textWorkDir {
				t.Fatalf("корень архива: ожидался отказ %q, получено %v", textWorkDir, err)
			}
		})
	}
}

// flakyAdapter — адаптер, у которого первые fails опросов состояния обрываются (сеть), а затем
// сервис сообщает failed. calls считает опросы.
type flakyAdapter struct {
	fails int
	calls *int
}

func (flakyAdapter) Submit(context.Context, string, *toolrt.Dict, *toolrt.Dict, time.Duration) (mediaapi.SubmitResult, error) {
	return mediaapi.SubmitResult{GenerationID: "gen-1"}, nil
}

func (a flakyAdapter) Poll(context.Context, string, *toolrt.Dict, *toolrt.Dict, time.Duration) (mediaapi.PollResult, error) {
	*a.calls++
	if *a.calls <= a.fails {
		return mediaapi.PollResult{}, errors.New("connection reset")
	}
	return mediaapi.PollResult{Status: "failed", ServiceStatus: "failed"}, nil
}

// TestWatchPollRetry — сбой опроса не обрывает watch: попытка опрашивается снова, о сбое одна
// строка, итог — статус сервиса. После pollAttempts сбоев подряд попытка получает ошибку опроса.
func TestWatchPollRetry(t *testing.T) {
	restore := sleep
	sleep = func(context.Context, float64) error { return nil }
	defer func() { sleep = restore }()
	for _, test := range []struct {
		fails  int
		status string
		calls  int
	}{{fails: 2, status: "failed", calls: 3}, {fails: pollAttempts, status: "error", calls: pollAttempts}} {
		calls := 0
		unregister := mediaadapters.Register("flaky", flakyAdapter{fails: test.fails, calls: &calls})
		root, work, sha := prepared(t, "flaky")
		if _, err := Submit(context.Background(), root, work, sha, nil, 60); err != nil {
			t.Fatal(err)
		}
		lines := []string{}
		entries, err := Watch(context.Background(), root, []string{work}, 30, 5, 60, func(line string) { lines = append(lines, line) })
		unregister()
		if err != nil || len(entries) != 1 {
			t.Fatalf("watch: %v, %v", entries, err)
		}
		if status := entries[0].State.Value("status"); status != test.status || calls != test.calls {
			t.Fatalf("сбоев %d: статус %v, опросов %d", test.fails, status, calls)
		}
		if lines[0] != "request: "+textPollRetry {
			t.Fatalf("строки watch: %q", lines)
		}
		if test.status == "error" && entries[0].State.Value("detail") != textPollFailed {
			t.Fatalf("причина: %v", entries[0].State.Value("detail"))
		}
	}
}
