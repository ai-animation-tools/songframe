package providers

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediarequest"
	"songframe/internal/mediatest"
	"songframe/internal/toolrt"
)

// partialOrder — подставной провайдер общей цепочки: один submit, управляемый итог poll,
// оригиналы PNG. Отсутствие сети позволяет проверить получение и Collect одним сценарием.
type partialOrder struct {
	status                  string
	count                   int
	submits, polls, fetches int
}

// Submit считает оплаты подставного заказа.
func (s *partialOrder) Submit(context.Context, string, *toolrt.Dict, *toolrt.Dict, time.Duration) (mediaapi.SubmitResult, error) {
	s.submits++
	return mediaapi.SubmitResult{GenerationID: "job-1"}, nil
}

// Poll возвращает итог с управляемым числом адресов оригиналов.
func (s *partialOrder) Poll(context.Context, string, *toolrt.Dict, *toolrt.Dict, time.Duration) (mediaapi.PollResult, error) {
	s.polls++
	urls := make([]string, s.count)
	for i := range urls {
		urls[i] = fmt.Sprintf("https://example.invalid/original-%d.png", i+1)
	}
	return mediaapi.PollResult{Status: s.status, ServiceStatus: "partial_completed", Outputs: urls}, nil
}

// Fetch сохраняет синтетический PNG, не обращаясь к адресу результата.
func (s *partialOrder) Fetch(_ context.Context, _, target string) error {
	s.fetches++
	return os.WriteFile(target, mediatest.BuiltinPNG, 0o600)
}

// TestTerminalOrderPollThroughCollect проверяет весь общий путь от одного submit через poll
// и скачивание до кандидатов. После нового владельца Resume не скачивает и не оплачивает заново.
func TestTerminalOrderPollThroughCollect(t *testing.T) {
	for _, tc := range []struct {
		name, poll, want string
		count            int
	}{
		{"полный", "completed", "downloaded", 3},
		{"частичный", "completed", "downloaded", 2},
		{"пустой", "completed", "failed", 0},
		{"избыточный", "completed", "failed", 4},
		{"незавершённый", "running", "running", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &partialOrder{status: tc.poll, count: tc.count}
			t.Cleanup(mediaadapters.Register("test", service))
			root := t.TempDir()
			prompt, spec := filepath.Join(root, "prompt.txt"), filepath.Join(root, "spec.json")
			if err := os.WriteFile(prompt, []byte("Бумажный фонарь над столом."), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(spec, []byte(`{"schema_version":1,"provider":"test","kind":"image","command":"text_to_image","model":"m","outputs":3,"prompt_file":"prompt.txt"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			work := filepath.Join(root, "plan", "batches", "M01-attempt-01", "request-01")
			prepared, err := mediarequest.Prepare(root, spec, work)
			if err != nil {
				t.Fatal(err)
			}
			sha := prepared.Value("request_sha256").(string)
			if _, err := mediarequest.Submit(context.Background(), root, work, sha, nil, 60); err != nil {
				t.Fatal(err)
			}
			state, err := mediarequest.Resume(context.Background(), root, work, "", 0, 1, 60)
			if err != nil || state.Value("status") != tc.want {
				t.Fatalf("Resume: %v, %v", state, err)
			}
			media := NewPaidMedia(Paid{ID: "test", adapter: service}, "image", PaidOptions{})
			ref := PreparedRequest{Provider: "test", Kind: "image", Project: root, RequestDir: work, RequestSha: sha}
			artifacts, err := media.Collect(ref)
			if tc.want != "downloaded" {
				if err == nil || service.fetches != 0 {
					t.Fatalf("неготовый итог стал результатом: %v, %v", artifacts, err)
				}
				return
			}
			if err != nil || len(artifacts) != tc.count {
				t.Fatalf("Collect: %v, %v", artifacts, err)
			}
			if _, err := mediarequest.Resume(context.Background(), root, work, "", 0, 1, 60); err != nil {
				t.Fatal(err)
			}
			if service.submits != 1 || service.polls != 1 || service.fetches != tc.count {
				t.Fatalf("повтор: submit=%d poll=%d fetch=%d", service.submits, service.polls, service.fetches)
			}
			for i, artifact := range artifacts {
				if artifact.Index != i+1 || artifact.Width != 1 || artifact.Height != 1 {
					t.Fatalf("кандидат: %+v", artifact)
				}
			}
		})
	}
}
