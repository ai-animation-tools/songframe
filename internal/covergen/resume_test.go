package covergen_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"songframe/internal/agents"
	"songframe/internal/covergen"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediafile"
	"songframe/internal/mediaproviders"
	"songframe/internal/mediarequest"
	"songframe/internal/mediatest"
	"songframe/internal/promptlog"
	"songframe/internal/providers"
	"songframe/internal/referenceimage"
	"songframe/internal/spend"
	"songframe/internal/toolrt"
	"songframe/internal/tools"
)

// resumeFixture исполняет настоящую цепочку Go-инструментов с локальным mediatest и PNG.
// Первый watch останавливается контекстом; последующие не используют сеть и медиапрограммы.
func resumeFixture(t *testing.T) (string, func() *covergen.Generator, *atomic.Int32, *atomic.Int32, <-chan struct{}) {
	t.Helper()
	root, service, state := t.TempDir(), t.TempDir(), t.TempDir()
	mkdirs(t, filepath.Join(root, "plan"))
	originalJSON(t, filepath.Join(root, "plan", "project.json"), map[string]any{"generation": map[string]any{"image": map[string]any{"provider": "test", "provider_selected": true}}})
	originalJSON(t, filepath.Join(service, "service.json"), map[string]any{"balance": 100})
	price := filepath.Join(service, "pricing.json")
	originalJSON(t, price, map[string]any{"schema_version": 1, "currency": "credits", "models": map[string]any{"test-image": map[string]any{"per_image": 3}}, "observed": []any{}})
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Подставное изображение", Kinds: []string{"image"}, Paid: true}))
	t.Cleanup(mediaadapters.Register("test", rulesService{Service: &mediatest.Service{Dir: service}, gate: &gate{}}))
	oldLocal, oldState := tools.LocalDir, mediaadapters.StateDir
	tools.LocalDir = func() (string, error) { return state, nil }
	mediaadapters.StateDir = func() (string, error) { return state, nil }
	t.Cleanup(func() { tools.LocalDir = oldLocal; mediaadapters.StateDir = oldState })
	layer := providers.NewLayer(providers.Options{Paid: providers.PaidOptions{ValidateImage: mediafile.Decodes}})
	media, err := layer.RequirePaidMedia("test", "image")
	if err != nil {
		t.Fatal(err)
	}
	submits, watches := &atomic.Int32{}, &atomic.Int32{}
	waiting := make(chan struct{})
	run := func(ctx context.Context, project, name string, args []string) (tools.Result, error) {
		if name == "media_request" && args[0] == "submit" {
			submits.Add(1)
		}
		if name == "media_request" && args[0] == "watch" && watches.Add(1) == 1 {
			close(waiting)
			<-ctx.Done()
			return tools.Result{}, ctx.Err()
		}
		return tools.RunContext(ctx, project, name, args)
	}
	factory := func() *covergen.Generator {
		generator := covergen.New(covergen.Options{Reference: true, AssertSelection: func(string) error { return nil }, ReadImage: covergen.ReadImage,
			Prepare: func(ctx context.Context, input covergen.CandidateInput) (*covergen.Candidate, error) {
				return covergen.PreparePaid(ctx, input, covergen.PaidOptions{Media: media, Run: run, PricingArgs: func() []string { return []string{"--pricing", price} }})
			},
			Resume: func(ctx context.Context, reference providers.PreparedRequest) (string, error) {
				return covergen.ResumePaid(ctx, reference, covergen.PaidOptions{Media: media, Run: run})
			},
		})
		t.Cleanup(func() { _ = generator.Shutdown() })
		return generator
	}
	return root, factory, submits, watches, waiting
}

// awaitReference ждёт только горутину подставного исполнителя; никакого приложения нет.
func awaitReference(t *testing.T, generator *covergen.Generator, id string) covergen.Session {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		session, err := generator.View(id)
		if err != nil {
			t.Fatal(err)
		}
		if session.Status != covergen.StatusGenerating {
			return session
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("получение не завершилось")
	return covergen.Session{}
}

// submittedReference оставляет в архиве единственную действительно отправленную попытку.
func submittedReference(t *testing.T, root string, generator *covergen.Generator, waiting <-chan struct{}) string {
	t.Helper()
	anchor := filepath.Join(root, "source", "anchor.png")
	mkdirs(t, filepath.Dir(anchor))
	if err := originalPNG(anchor); err != nil {
		t.Fatal(err)
	}
	session, err := generator.Create(root, "Предмет спереди", &referenceimage.GenerationInput{Images: []referenceimage.InputImage{{Path: anchor, Label: "Опора"}}, View: "front"})
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := generator.Prepare(session.ID, &agents.Place{Page: "production", Shot: "M04"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := generator.Generate(session.ID, *prepared.RequestSha, &covergen.Approval{ApprovalToken: *prepared.ApprovalToken, PromptConfirmed: true}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-waiting:
	case <-time.After(5 * time.Second):
		t.Fatal("submit не дошёл до подставного watch")
	}
	if err := generator.Close(session.ID); err != nil {
		t.Fatal(err)
	}
	return session.ID
}

// TestReferenceResumeAfterCloseAndRestart проверяет Close, новый Generator и перенос проекта.
// Повторное открытие downloaded не вызывает даже watch, приёмка сохраняет исходный ракурс.
func TestReferenceResumeAfterCloseAndRestart(t *testing.T) {
	for _, mode := range []string{"закрытие", "перезапуск и перенос", "отказ расхода"} {
		t.Run(mode, func(t *testing.T) {
			root, factory, submits, watches, waiting := resumeFixture(t)
			generator := factory()
			id := submittedReference(t, root, generator, waiting)
			records, err := promptlog.List(root, "")
			if err != nil || len(records) != 1 || records[0].Place == nil || *records[0].Place != (promptlog.Place{Page: "production", Shot: "M04"}) {
				t.Fatalf("нет места отправки: %+v, %v", records, err)
			}
			if mode == "перезапуск и перенос" {
				destination := filepath.Join(t.TempDir(), "Перенесённый проект")
				if err := os.Rename(root, destination); err != nil {
					t.Fatal(err)
				}
				root = destination
				generator = factory()
			}
			// Выбор для следующей генерации не должен блокировать оплаченный запрос другого провайдера.
			originalJSON(t, filepath.Join(root, "plan", "project.json"), map[string]any{"generation": map[string]any{"image": nil}})
			receipt := filepath.Join(root, "plan", "reference-images", id, "session.json")
			data, err := os.ReadFile(receipt)
			if err != nil {
				t.Fatal(err)
			}
			var document map[string]any
			if err := json.Unmarshal(data, &document); err != nil {
				t.Fatal(err)
			}
			document["extension"] = map[string]any{"note": "сохранить"}
			originalJSON(t, receipt, document)
			before, _ := os.ReadFile(receipt)
			list, err := generator.List(root)
			if err != nil || len(list) != 1 || list[0].Problem != "" {
				t.Fatalf("архив: %+v / %v", list, err)
			}
			after, _ := os.ReadFile(receipt)
			if string(before) != string(after) {
				t.Fatal("чтение изменило квитанцию")
			}
			if mode == "отказ расхода" {
				if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(spend.File)), []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := generator.Resume(root, id, list[0].AttemptID); err != nil {
				t.Fatal(err)
			}
			if _, err := generator.Resume(root, id, list[0].AttemptID); err == nil {
				t.Fatal("двойное продолжение разрешено")
			}
			ready := awaitReference(t, generator, id)
			if ready.Status != covergen.StatusReady || ready.Image == nil {
				t.Fatalf("продолжение: %+v / %v", ready, *ready.Error)
			}
			bytes, err := os.ReadFile(ready.Image.Path)
			if err != nil || len(bytes) == 0 {
				t.Fatal(err)
			}
			if mode == "отказ расхода" {
				if _, err := generator.AcceptReference(id); err == nil {
					t.Fatal("повреждённый журнал скрыт")
				}
				if err := os.Remove(filepath.Join(root, filepath.FromSlash(spend.File))); err != nil {
					t.Fatal(err)
				}
			}
			accepted, err := generator.AcceptReference(id)
			if err != nil || accepted.View != "front" || accepted.Prompt != "Предмет спереди" {
				t.Fatalf("принятие %+v / %v", accepted, err)
			}
			if err := generator.Close(id); err != nil {
				t.Fatal(err)
			}
			data, _ = os.ReadFile(receipt)
			if err := json.Unmarshal(data, &document); err != nil {
				t.Fatal(err)
			}
			document["image"].(map[string]any)["extra"] = "сведения оригинала"
			document["quote"].(map[string]any)["extra"] = "сведения цены"
			refs := document["referenceImages"].([]any)
			refs[0].(map[string]any)["extra"] = "сведения опоры"
			originalJSON(t, receipt, document)
			beforeWatches := watches.Load()
			if _, err := generator.Resume(root, id, list[0].AttemptID); err != nil {
				t.Fatal(err)
			}
			reopened := awaitReference(t, generator, id)
			if reopened.Status != covergen.StatusReady {
				t.Fatalf("повтор: %+v", reopened)
			}
			got, err := os.ReadFile(reopened.Image.Path)
			if err != nil || string(got) != string(bytes) {
				t.Fatal("оригинал изменён")
			}
			if submits.Load() != 1 || watches.Load() != beforeWatches {
				t.Fatalf("лишние действия: submit %d, watch %d", submits.Load(), watches.Load())
			}
			saved := originalReceipt(t, filepath.Dir(receipt))
			if saved.View != "front" {
				t.Fatal(saved.View)
			}
			raw, _ := os.ReadFile(receipt)
			if !strings.Contains(string(raw), "extension") {
				t.Fatal("расширение квитанции потеряно")
			}
			var final map[string]any
			if err := json.Unmarshal(raw, &final); err != nil {
				t.Fatal(err)
			}
			if final["image"].(map[string]any)["extra"] != "сведения оригинала" || final["quote"].(map[string]any)["extra"] != "сведения цены" || final["referenceImages"].([]any)[0].(map[string]any)["extra"] != "сведения опоры" {
				t.Fatal("вложенные расширения квитанции потеряны")
			}
		})
	}
}

// TestReferenceResumeRejectsUnsentAndChanged не даёт оплатить prepared, угадывать номер
// неизвестной отправки или получать по подменённым входам; старый архив не получает чужой ракурс.
func TestReferenceResumeRejectsUnsentAndChanged(t *testing.T) {
	for _, mode := range []string{"prepared", "unknown", "prompt", "input", "receipt", "view", "reference path", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			root, factory, submits, _, waiting := resumeFixture(t)
			generator := factory()
			id := submittedReference(t, root, generator, waiting)
			list, err := generator.List(root)
			if err != nil {
				t.Fatal(err)
			}
			directory := filepath.Join(root, "plan", "reference-images", id, "image-jobs", list[0].AttemptID, "request")
			if mode == "legacy" {
				path := filepath.Join(root, "plan", "reference-images", id, "session.json")
				data, _ := os.ReadFile(path)
				var document map[string]any
				_ = json.Unmarshal(data, &document)
				delete(document, "view")
				originalJSON(t, path, document)
				if _, err := generator.Resume(root, id, list[0].AttemptID); err != nil {
					t.Fatal(err)
				}
				if session := awaitReference(t, generator, id); session.Status != covergen.StatusReady || session.View != "other" {
					t.Fatalf("угадан ракурс: %+v / %v", session, *session.Error)
				}
			} else {
				path := filepath.Join(directory, "attempt.json")
				data, _ := os.ReadFile(path)
				var state map[string]any
				_ = json.Unmarshal(data, &state)
				if mode == "receipt" || mode == "view" || mode == "reference path" {
					receipt := filepath.Join(root, "plan", "reference-images", id, "session.json")
					raw, _ := os.ReadFile(receipt)
					var doc map[string]any
					_ = json.Unmarshal(raw, &doc)
					switch mode {
					case "receipt":
						doc["referenceImages"] = nil
					case "view":
						doc["view"] = "невозможный ракурс"
					case "reference path":
						doc["referenceImages"].([]any)[0].(map[string]any)["path"] = "../../../../source/anchor.png"
					}
					originalJSON(t, receipt, doc)
				} else if mode == "prompt" || mode == "input" {
					request, _, err := mediarequest.LoadAttempt(directory, true)
					if err != nil {
						t.Fatal(err)
					}
					entry := request.Value("prompt")
					if mode == "input" {
						entry = request.Value("inputs").([]any)[0]
					}
					prompt, _ := toolrt.Item(entry, "path")
					if err := os.WriteFile(filepath.Join(directory, toolrt.Str(prompt)), []byte("подмена"), 0644); err != nil {
						t.Fatal(err)
					}
				} else {
					state["generation_id"] = nil
					if mode == "prepared" {
						state["status"] = "prepared"
					} else {
						state["status"] = "submission_unknown"
					}
					originalJSON(t, path, state)
				}
				if _, err := generator.Resume(root, id, list[0].AttemptID); err == nil {
					t.Fatal("небезопасное продолжение разрешено")
				}
				got, err := generator.List(root)
				if err != nil || len(got) != 1 || got[0].Problem == "" {
					t.Fatalf("не показана причина: %+v / %v", got, err)
				}
			}
			if submits.Load() != 1 {
				t.Fatal("отказ повторил оплату")
			}
		})
	}
}

// TestReferenceResumeChoosesEarlierAttempt различает два оригинала одной сессии:
// выбирается указанный запрос, его привязка получает собственный устойчивый ключ.
func TestReferenceResumeChoosesEarlierAttempt(t *testing.T) {
	root, factory, submits, _, waiting := resumeFixture(t)
	generator := factory()
	id := submittedReference(t, root, generator, waiting)
	list, err := generator.List(root)
	if err != nil {
		t.Fatal(err)
	}
	first := list[0].AttemptID
	if _, err := generator.Resume(root, id, first); err != nil {
		t.Fatal(err)
	}
	if ready := awaitReference(t, generator, id); ready.Status != covergen.StatusReady {
		t.Fatal(ready)
	}
	// Следующая попытка той же сессии тоже оплачивается отдельно только здесь, явным согласием теста.
	prepared, err := generator.Prepare(id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := generator.Generate(id, *prepared.RequestSha, &covergen.Approval{ApprovalToken: *prepared.ApprovalToken, PromptConfirmed: true}); err != nil {
		t.Fatal(err)
	}
	second := awaitReference(t, generator, id)
	if second.Status != covergen.StatusReady {
		t.Fatal(second)
	}
	secondResult, err := generator.ReferenceAttachment(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := generator.Close(id); err != nil {
		t.Fatal(err)
	}
	list, err = generator.List(root)
	if err != nil || len(list) != 2 {
		t.Fatalf("попытки: %+v / %v", list, err)
	}
	if _, err := generator.Resume(root, id, first); err != nil {
		t.Fatal(err)
	}
	selected := awaitReference(t, generator, id)
	if selected.Image == nil || !strings.Contains(selected.Image.Path, first) || selected.Image.Path == second.Image.Path {
		t.Fatalf("открыт другой оригинал: %+v", selected)
	}
	firstResult, err := generator.ReferenceAttachment(id)
	if err != nil {
		t.Fatal(err)
	}
	if firstResult.ID == secondResult.ID {
		t.Fatal("разные оригиналы имеют общий ключ привязки")
	}
	if submits.Load() != 2 {
		t.Fatalf("продолжение повторило отправку: %d", submits.Load())
	}
}
