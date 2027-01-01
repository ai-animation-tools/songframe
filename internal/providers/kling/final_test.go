package kling

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/providers/kling/mcp"
	"songframe/internal/requestsnapshot"
	"songframe/internal/toolrt"
)

// finalSession меняет ссылку между бесплатной оценкой и отправкой, как два опроса одной работы.
type finalSession struct {
	*lookSession
	workflow bool
}

func (s *finalSession) Tools(context.Context) ([]any, error) {
	tool := toolrt.NewDict()
	tool.Set("name", finalCommand)
	if s.workflow {
		schema, _ := toolrt.LoadsJSON(`{"properties":{"workflowSource":{"type":"string"}}}`)
		tool.Set("inputSchema", schema)
	}
	return []any{tool}, nil
}

const sampleWork = `{"contentType":"video","status":"COMPLETED","sampleInfo":{"isExpired":false,"expireTip":"До 5 мая"},"canUpscaleFinal":true,"workRef":"new","urlWithoutWatermark":"https://example.invalid/a"}`

func TestFinalOrder(t *testing.T) {
	for _, scenario := range []string{"ok", "sheet", "sheet-unsupported", "expired", "not_allowed", "incomplete", "ambiguous", "refused", "different_owner", "changed_membership", "balance", "unknown", "wrong_task", "no_ref", "no_command", "not_sample"} {
		t.Run(scenario, func(t *testing.T) {
			s := &finalSession{workflow: scenario != "sheet-unsupported", lookSession: &lookSession{log: &[]string{}, calls: map[string]*toolrt.Dict{}, errors: map[string]error{}, answers: map[string]string{
				"who_am_i":                     `{"user":{"userId":1},"availableModels":{"draft_to_final_video":{"models":[{"model":"kling-video-v4_5_preview","arguments":[{"name":"source_work","required":true}]}]}}}`,
				"query_membership_and_credits": `{"availableRemainCredits":100,"membershipType":"VIP"}`,
				finalCommand:                   `{"generationId":"final","creditsConsumed":45}`,
			}}}
			a := New(t.TempDir())
			a.newSession = func(time.Duration, any) session { return s }
			ctx := t.Context()
			binding, err := a.identify(ctx, s)
			if err != nil {
				t.Fatal(err)
			}
			source := toolrt.NewDict()
			source.Set("generation_id", "draft")
			source.Set("order_owner", binding.Owner)
			state := toolrt.NewDict()
			state.Set("order_route", binding.Route)
			state.Set("order_owner", binding.Owner)
			state.Set("membership", "VIP")
			state.Set("quoted_credits", toolrt.NewInt(40))
			req := toolrt.NewDict()
			req.Set("kind", "video")
			req.Set("model", previewModel)
			req.Set("command", finalCommand)
			req.Set("outputs", toolrt.NewInt(1))
			req.Set("final_source", source)
			if strings.HasPrefix(scenario, "sheet") {
				req.Set("sheet", toolrt.NewDict())
			}
			task := `{"generationId":"draft","status":"COMPLETED","works":[` + sampleWork + `]}`
			s.answers["query_tasks"] = strings.Replace(task, "new", "old", 1)
			if err := a.CheckFinal(ctx, req); err != nil || s.calls[finalCommand] != nil {
				t.Fatal("оценка", err)
			}
			switch scenario {
			case "expired":
				task = strings.Replace(task, "false", "true", 1)
			case "not_allowed":
				task = strings.Replace(task, "true", "false", 1)
			case "incomplete":
				task = strings.Replace(task, `"isExpired":false,`, "", 1)
			case "not_sample":
				task = strings.Replace(task, `"isExpired"`, `"isSample":false,"isExpired"`, 1)
			case "ambiguous":
				task = strings.Replace(task, sampleWork, sampleWork+","+strings.Replace(sampleWork, "new", "other", 1), 1)
			case "wrong_task":
				task = strings.Replace(task, "draft", "other", 1)
			case "no_ref":
				task = strings.Replace(task, "new", "", 1)
			case "refused":
				s.errors[finalCommand] = &mcp.ToolError{Message: "AUTH.MembershipNeed"}
			case "different_owner":
				source.Set("order_owner", "other")
			case "changed_membership":
				state.Set("membership", "NORMAL")
			case "balance":
				state.Set("quoted_credits", toolrt.NewInt(101))
			case "unknown":
				s.errors[finalCommand] = errors.New("обрыв после вызова")
			case "no_command":
				s.answers["who_am_i"] = strings.Replace(s.answers["who_am_i"], finalCommand, "other", 1)
			}
			s.answers["query_tasks"] = task
			result, err := a.Submit(ctx, "", req, state, 3*time.Second)
			paid := s.calls[finalCommand]
			switch scenario {
			case "ok", "sheet", "sheet-unsupported":
				if err != nil || result.Value("generation_id") != "final" || toolrt.Str(result.Value("credits_consumed")) != "45" {
					t.Fatal(result, err)
				}
			case "refused":
				var rejected *RejectedRequestError
				if !errors.As(err, &rejected) {
					t.Fatal(err)
				}
			case "unknown":
				var notSent *NotSubmittedError
				if err == nil || errors.As(err, &notSent) {
					t.Fatal("разрешён повтор при обрыве")
				}
			default:
				var notSent *NotSubmittedError
				if !errors.As(err, &notSent) || paid != nil {
					t.Fatal("должно остановиться до оплаты", err)
				}
				return
			}
			expected, _ := toolrt.LoadsJSON(`{"model":"kling-video-v4_5_preview","arguments":[{"name":"source_work","value":"new"}]}`)
			if scenario == "sheet" {
				expected.(*toolrt.Dict).Set("workflowSource", "kling-45-preview-multi-image-ref-video-m-kling")
			}
			if !toolrt.Equal(paid, expected) || s.calls["query_tasks"].Value("generationId") != "draft" || strings.Count(strings.Join(*s.log, ","), "call "+finalCommand) != 1 || strings.Contains(strings.Join(*s.log, ","), "upload") {
				t.Fatal("неверный вызов", paid, *s.log)
			}
		})
	}
}

// URL оригинала уходит только загрузчику. Неполные сведения о переводе не мешают просмотру.
func TestDraftPoll(t *testing.T) {
	request := toolrt.NewDict()
	request.Set("draft", true)
	request.Set("outputs", toolrt.NewInt(1))
	request.Set("kind", "video")
	for _, work := range []string{sampleWork, strings.Replace(sampleWork, "isExpired", "missing", 1), strings.Replace(sampleWork, "urlWithoutWatermark", "url", 1)} {
		body, _ := toolrt.LoadsJSON(`{"generationId":"g","status":"PARTIAL_COMPLETED","works":[` + work + `,{"status":"FAILED"}]}`)
		result, err := pollAnswer(body, request, "g")
		if err != nil {
			t.Fatal(err)
		}
		draft, _ := result.Value("draft").(*toolrt.Dict)
		if draft.Value("expire_tip") != "До 5 мая" || strings.Contains(toolrt.Str(draft), "https") || draft.Has("workRef") || draft.Has("problem") != strings.Contains(work, "missing") {
			t.Fatal(draft)
		}
		if result.Value("status") != "completed" || !toolrt.Equal(result.Value("outputs"), []any{"https://example.invalid/a"}) {
			t.Fatal(result)
		}
	}
}

// workFiles подменяет только скачивание двух результатов при изменении порядка опроса.
type workFiles map[string]string

func (files workFiles) Fetch(_ context.Context, url, path string) error {
	body, ok := files[url]
	if !ok {
		return errors.New("обрыв")
	}
	return os.WriteFile(path, []byte(body), 0600)
}

func TestSelectDraftWork(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chosen.mp4")
	if err := os.WriteFile(path, []byte("выбран"), 0600); err != nil {
		t.Fatal(err)
	}
	digest, err := requestsnapshot.FileSHA(path)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := toolrt.LoadsJSON(strings.Replace(sampleWork, "urlWithoutWatermark", "url_without_watermark", 1))
	second, _ := toolrt.LoadsJSON(strings.NewReplacer("/a", "/b", "new", "second", "urlWithoutWatermark", "url").Replace(sampleWork))
	files := workFiles{"https://example.invalid/a": "другой", "https://example.invalid/b": "выбран"}
	for _, works := range [][]any{{first, second}, {second, first}} {
		chosen, err := selectedWork(t.Context(), works, files, digest)
		if err != nil || chosen.Value("workRef") != "second" {
			t.Fatal(chosen, err)
		}
	}
	files["https://example.invalid/a"] = "выбран"
	if _, err := selectedWork(t.Context(), []any{first, second}, files, digest); err == nil {
		t.Fatal("неоднозначный выбор")
	}
	delete(files, "https://example.invalid/a")
	if _, err := selectedWork(t.Context(), []any{second, first}, files, digest); err == nil {
		t.Fatal("неполная сверка")
	}
}
