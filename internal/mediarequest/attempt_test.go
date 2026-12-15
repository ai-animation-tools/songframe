package mediarequest

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"songframe/internal/golden"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediatest"
	"songframe/internal/toolcli"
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

// submitProbe читает журнал при входе в провайдер. После возврата уже нельзя
// отличить запись до отправки от запоздалой записи после неё.
type submitProbe struct {
	t      *testing.T
	calls  int
	quoted any
	cancel context.CancelFunc
}

func (a *submitProbe) Submit(ctx context.Context, work string, request, state *toolrt.Dict, _ time.Duration) (mediaapi.SubmitResult, error) {
	a.calls++
	frozen, saved, err := LoadAttempt(work, true)
	if err != nil || saved.Value("status") != "submitting" || saved.Has("generation_id") ||
		!toolrt.Equal(saved, state) || !toolrt.Equal(frozen, request) {
		a.t.Fatalf("при входе в провайдер запрос и журнал не соответствуют отправке: %v", err)
	}
	a.quoted = saved.Value("quoted_credits")
	if a.cancel != nil {
		a.cancel()
		return mediaapi.SubmitResult{}, ctx.Err()
	}
	return mediaapi.SubmitResult{GenerationID: "gen-1"}, nil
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
	defer cancel()
	probe := &submitProbe{t: t, cancel: cancel}
	defer mediaadapters.Register("cancelling", probe)()
	root, work, sha := prepared(t, "cancelling")
	if _, err := Submit(ctx, root, work, sha, nil, 60); !errors.Is(err, context.Canceled) || ctx.Err() == nil {
		t.Fatalf("ожидалась отмена, получено %v", err)
	}
	_, state, err := LoadAttempt(work, false)
	if err != nil || state.Value("status") != "submitting" {
		t.Fatalf("статус %v, %v", state.Value("status"), err)
	}
	if err := rejectedSubmit(t, root, work, sha); err.Error() != textAlreadySent || probe.calls != 1 {
		t.Fatalf("повтор после отмены: %v, всего отправок %d", err, probe.calls)
	}
	if result, err := NotCreated(root, work); err != nil || result.Value("status") != "prepared" {
		t.Fatalf("not-created: %v", err)
	}
}

// TestSubmitJournalFailure воспроизводит отказ записи через ошибку кодирования
// журнала. После вызова провайдера потеря его ID уже не разрешает повтор.
func TestSubmitJournalFailure(t *testing.T) {
	for _, phase := range []string{"submitting", "submitted"} {
		t.Run(phase, func(t *testing.T) {
			probe := &submitProbe{t: t}
			defer mediaadapters.Register("quiet", probe)()
			root, work, sha := prepared(t, "quiet")
			saved := hooks.journal
			defer func() { hooks.journal = saved }()
			injected := false
			hooks.journal = func(state *toolrt.Dict) {
				if state.Value("status") == phase {
					injected = true
					state.Set("test_invalid_number", math.NaN())
				}
			}
			result, err := Submit(context.Background(), root, work, sha, nil, 60)
			if !injected || result != nil || !toolrt.Is(err, toolrt.ValueError) {
				t.Fatalf("ожидался отказ записи, получено %v, %v", result, err)
			}
			_, state, err := LoadAttempt(work, true)
			if err != nil || state.Has("generation_id") || state.Has("test_invalid_number") {
				t.Fatalf("повреждён журнал: %v, %v", state, err)
			}
			if phase == "submitting" {
				if probe.calls != 0 || state.Value("status") != "prepared" {
					t.Fatalf("отправка без записи намерения: %d, %v", probe.calls, state)
				}
				return
			}
			if state.Value("status") != "submitting" {
				t.Fatalf("после потери ID изменился статус: %v", state)
			}
			if err := rejectedSubmit(t, root, work, sha); err.Error() != textAlreadySent || probe.calls != 1 {
				t.Fatalf("повтор после потери ID: %v, всего отправок %d", err, probe.calls)
			}
		})
	}
}

// TestSubmitQuotedCredits — одобренная цена записывается в quoted_credits, credits_consumed без
// ответа сервиса не появляется; недопустимая цена отклоняется до отправки.
func TestSubmitQuotedCredits(t *testing.T) {
	probe := &submitProbe{t: t}
	defer mediaadapters.Register("quiet", probe)()
	root, work, sha := prepared(t, "quiet")
	if err := rejectedSubmit(t, root, work, "other"); err.Error() != textConfirm {
		t.Fatalf("чужое подтверждение: %v", err)
	}
	if err := rejectedQuote(t, root, work, sha, ptr(-1)); err.Error() != textQuotedCredits {
		t.Fatalf("отрицательная цена: %v", err)
	}
	if probe.calls != 0 {
		t.Fatal("вызов провайдера до согласованной отправки")
	}
	if _, err := Submit(context.Background(), root, work, sha, ptr(48), 60); err != nil {
		t.Fatal(err)
	}
	_, state, err := LoadAttempt(work, false)
	if err != nil {
		t.Fatal(err)
	}
	if probe.calls != 1 || !toolrt.Equal(probe.quoted, toolrt.NewInt(48)) ||
		!toolrt.Equal(state.Value("quoted_credits"), probe.quoted) || state.Has("credits_consumed") || state.Value("status") != "submitted" {
		t.Fatalf("отправок %d, состояние %v", probe.calls, state)
	}
}

func ptr(value float64) *float64 { return &value }

// rejectedSubmit проверяет отказ без переданной цены.
func rejectedSubmit(t *testing.T, root, work, sha string) error {
	t.Helper()
	return rejectedQuote(t, root, work, sha, nil)
}

// rejectedQuote проверяет отказ до записи, включая перезапись тех же байтов.
// Штатный файл замка создаём заранее, чтобы сравнить все файлы без исключений.
func rejectedQuote(t *testing.T, root, work, sha string, quoted *float64) error {
	t.Helper()
	if err := withLock(work, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	before, err := golden.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	saved := hooks.journal
	hooks.journal = func(*toolrt.Dict) { t.Fatal("запись попытки при отказе") }
	defer func() { hooks.journal = saved }()
	result, err := Submit(context.Background(), root, work, sha, quoted, 60)
	if result != nil || !toolrt.Is(err, toolrt.ValueError) || strings.TrimSpace(err.Error()) == "" {
		t.Fatalf("ожидался отказ без результата, получен результат: %t, ошибка: %v", result != nil, err)
	}
	if after, readErr := golden.TreeDigest(root); readErr != nil || after != before {
		t.Fatalf("отказ изменил файлы проекта: %v", readErr)
	}
	out := failure(&toolcli.Printer{}, err)
	if out.Code != 1 || out.Stdout != "" || out.Stderr != toolrt.TextMode(err.Error()+"\n") {
		t.Fatalf("инструмент не передал объяснение отказа: %+v", out)
	}
	return err
}

// checkSubmitAccess меняет только возможность отправки у того же провайдера.
// После отказа запрос должен дойти до подставного сервиса ровно один раз.
func checkSubmitAccess(t *testing.T, root, work, sha, provider string) {
	t.Helper()
	err := rejectedSubmit(t, root, work, sha)
	var reason *unsupportedError
	if !errors.As(err, &reason) || reason.provider != provider || !strings.Contains(err.Error(), toolrt.Repr(provider)) {
		t.Fatalf("ожидался отказ адаптера %q, получено %v", provider, err)
	}
	if _, state, err := LoadAttempt(work, false); err != nil || state.Value("status") != "prepared" {
		t.Fatalf("попытка не готова к отправке: %v", err)
	}
	service, err := mediatest.New(t.TempDir(), toolcli.Record("submit", toolcli.Record("generation_id", "accepted")))
	if err != nil {
		t.Fatal(err)
	}
	defer mediaadapters.Register(provider, service)()
	result, err := Submit(context.Background(), root, work, sha, nil, 60)
	if err != nil || result == nil || result.Value("generation_id") != "accepted" {
		t.Fatalf("запрос не отправлен: %v", err)
	}
	_, state, err := LoadAttempt(work, true)
	if err != nil || state.Value("status") != "submitted" || !toolrt.Equal(state, result) {
		t.Fatalf("ответ не сохранён: %v", err)
	}
	rejectedSubmit(t, root, work, sha)
	if calls := service.Calls(""); len(calls) != 1 || calls[0].Value("action") != "submit" ||
		calls[0].Value("provider") != provider || calls[0].Value("request_sha256") != sha || calls[0].Value("work_dir") != work {
		t.Fatalf("нужна одна отправка подтверждённого запроса, вызовов: %d", len(calls))
	}
}

// TestSubmitUnsupported — адаптер без отправки отклоняется до записи submitting.
func TestSubmitUnsupported(t *testing.T) {
	defer mediaadapters.Register("silent", silentAdapter{})()
	root, work, sha := prepared(t, "silent")
	checkSubmitAccess(t, root, work, sha, "silent")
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
