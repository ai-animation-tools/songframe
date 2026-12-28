package covergen_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"songframe/internal/covergen"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediafile"
	"songframe/internal/mediaproviders"
	"songframe/internal/mediatest"
	"songframe/internal/projectfs"
	"songframe/internal/providers"
	"songframe/internal/spend"
	"songframe/internal/tools"
)

// TestReferenceSpendBeforeWatch проходит реальную общую попытку с подставным сервисом.
// Журнал проверяется прямо на входе watch; отказ учёта сохраняет оригинал и повторяется
// при приёмке, не оплачивая второй запрос. Вариант обрыва оставляет расход в архиве.
func TestReferenceSpendBeforeWatch(t *testing.T) {
	for _, mode := range []string{"успех", "без оценки", "оценка появилась", "списание сервиса", "повреждённый журнал", "каталог вместо журнала", "обрыв ожидания"} {
		t.Run(mode, func(t *testing.T) {
			root, service, state := t.TempDir(), t.TempDir(), t.TempDir()
			mkdirs(t, filepath.Join(root, "plan"))
			originalJSON(t, filepath.Join(root, "plan", "project.json"), map[string]any{"name": "Проверка расхода", "generation": map[string]any{"image": map[string]any{"provider": "test", "provider_selected": true}}})
			const generation = "test-reference"
			const prompt = "Предмет на нейтральном фоне"
			submit := map[string]any{"generation_id": generation}
			if mode == "списание сервиса" {
				submit["credits_consumed"] = 5
			}
			originalJSON(t, filepath.Join(service, "service.json"), map[string]any{"balance": 100, "submit": submit})
			models := map[string]any{}
			if mode != "без оценки" && mode != "оценка появилась" {
				models["test-image"] = map[string]any{"per_image": 3}
			}
			price := filepath.Join(service, "pricing.json")
			originalJSON(t, price, map[string]any{"schema_version": 1, "currency": "credits", "models": models, "observed": []any{}})
			t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Подставное изображение", Kinds: []string{mediaproviders.Image}, Paid: true}))
			fake := &mediatest.Service{Dir: service}
			t.Cleanup(mediaadapters.Register("test", rulesService{Service: fake, gate: &gate{}}))
			oldLocal, oldState := tools.LocalDir, mediaadapters.StateDir
			tools.LocalDir = func() (string, error) { return state, nil }
			mediaadapters.StateDir = func() (string, error) { return state, nil }
			t.Cleanup(func() { tools.LocalDir = oldLocal; mediaadapters.StateDir = oldState })
			layer := providers.NewLayer(providers.Options{Paid: providers.PaidOptions{ValidateImage: mediafile.Decodes}})
			media, err := layer.RequirePaidMedia("test", mediaproviders.Image)
			if err != nil {
				t.Fatal(err)
			}
			journal := filepath.Join(root, filepath.FromSlash(spend.File))
			var submits, watches atomic.Int32
			interrupted := errors.New("подставной обрыв ожидания")
			var sha string
			// Читаем сам файл: Entries может восстановить запись из архива и скрыть пропуск записи до watch.
			checkJournal := func() error {
				var stored struct {
					SchemaVersion int `json:"schema_version"`
					Entries       []spend.Entry
				}
				if ok, err := projectfs.ReadJSON(journal, &stored); err != nil || !ok || stored.SchemaVersion != 1 || len(stored.Entries) != 1 {
					return errors.New("в журнале нет единственной отправки")
				}
				row := stored.Entries[0]
				if row.Source != spend.SourceCasting || row.Shot != "" || row.Provider != "test" || row.Kind != "image" ||
					row.Status != spend.StatusSent || row.GenerationID == nil || *row.GenerationID != generation ||
					row.RequestSHA256 != sha || row.UserAmount || row.At == "" || row.Note != prompt {
					return errors.New("журнал не соответствует отправке")
				}
				if mode == "без оценки" {
					if row.Quoted != nil || row.Amount != nil || row.Estimated {
						return errors.New("без оценки и списания сумма должна остаться неизвестной")
					}
					return nil
				}
				if row.Quoted == nil || *row.Quoted != 3 {
					return errors.New("потеряна одобренная цена референса")
				}
				if mode == "списание сервиса" {
					if row.Amount == nil || *row.Amount != 5 || row.Estimated {
						return errors.New("не учтено фактическое списание сервиса")
					}
				} else if row.Amount == nil || *row.Amount != 3 || !row.Estimated {
					return errors.New("не учтена оценка референса")
				}
				return nil
			}
			broken := mode == "повреждённый журнал" || mode == "каталог вместо журнала"
			run := func(ctx context.Context, project, name string, args []string) (tools.Result, error) {
				if name == "media_request" && args[0] == "submit" {
					submits.Add(1)
				}
				if name == "media_request" && args[0] == "watch" {
					watches.Add(1)
					if !broken {
						if err := checkJournal(); err != nil {
							return tools.Result{}, err
						}
					}
					if mode == "обрыв ожидания" {
						return tools.Result{}, interrupted
					}
				}
				return tools.RunContext(ctx, project, name, args)
			}
			generator := covergen.New(covergen.Options{Reference: true, AssertSelection: func(string) error { return nil }, ReadImage: covergen.ReadImage, Prepare: func(ctx context.Context, input covergen.CandidateInput) (*covergen.Candidate, error) {
				return covergen.PreparePaid(ctx, input, covergen.PaidOptions{Media: media, Run: run, PricingArgs: func() []string { return []string{"--pricing", price} }})
			}})
			t.Cleanup(func() { _ = generator.Shutdown() })
			session, err := generator.Create(root, prompt, nil)
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := generator.Prepare(session.ID, nil)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "повреждённый журнал" {
				if err := os.WriteFile(journal, []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "каталог вместо журнала" {
				if err := os.MkdirAll(journal, 0700); err != nil {
					t.Fatal(err)
				}
			}
			// Оценка может появиться, когда другой заказ с такими же
			// параметрами завершился, пока пользователь читал промпт.
			if mode == "оценка появилась" {
				if prepared.Quote == nil || prepared.Quote.Credits != nil {
					t.Fatal("цена уже была известна")
				}
				models["test-image"] = map[string]any{"per_image": 3}
				originalJSON(t, price, map[string]any{"schema_version": 1, "models": models, "observed": []any{}})
			}
			sha = *prepared.RequestSha
			approval := &covergen.Approval{ApprovalToken: *prepared.ApprovalToken, PromptConfirmed: true, AllowUnknownCost: mode == "без оценки" || mode == "оценка появилась"}
			if _, err = generator.Generate(session.ID, sha, approval); err != nil {
				t.Fatal(err)
			}
			session = awaitReference(t, generator, session.ID)
			if mode == "оценка появилась" {
				if session.Status != covergen.StatusFailed || session.Error == nil || !strings.Contains(*session.Error, "изменились") || submits.Load() != 0 || watches.Load() != 0 {
					t.Fatalf("отправка без согласия на новую оценку: %+v", session)
				}
				return
			}
			archive := filepath.Join(root, "plan", "reference-images", session.ID)
			receipt := originalReceipt(t, archive)
			if session.ApprovalToken != nil || session.RequestSha != nil || receipt.Status != session.Status {
				t.Fatalf("согласие не израсходовано или статус не сохранён: %+v", session)
			}
			if _, err := generator.Generate(session.ID, sha, approval); err == nil {
				t.Fatal("использованное согласие разрешило повтор")
			}
			if !broken {
				if err := checkJournal(); err != nil {
					t.Fatalf("после ожидания: %v", err)
				}
			}
			var original []byte
			if mode == "обрыв ожидания" {
				if session.Status != covergen.StatusFailed || session.Image != nil || session.Error == nil || *session.Error != interrupted.Error() {
					t.Fatalf("нет отказа ожидания: %+v", session)
				}
				if _, err := generator.AcceptReference(session.ID); err == nil {
					t.Fatal("принят отсутствующий оригинал")
				}
			} else {
				if session.Status != covergen.StatusReady || session.Image == nil || receipt.Image == nil {
					t.Fatalf("оригинал потерян: %+v", session)
				}
				original, err = os.ReadFile(session.Image.Path)
				if err != nil || len(original) == 0 {
					t.Fatalf("нет байтов оригинала: %v", err)
				}
				if broken {
					if receipt.Error == nil || session.Error == nil || *receipt.Error != *session.Error {
						t.Fatal("предупреждение не сохранено в квитанции")
					}
					cause := rejectedSpend(t, root, generator, session)
					if mode == "повреждённый журнал" {
						if data, err := os.ReadFile(journal); err != nil || string(data) != "{" {
							t.Fatalf("испорченный журнал перезаписан: %q, %v", data, err)
						}
						if !errors.Is(cause, spend.ErrDamagedJournal) {
							t.Fatalf("не распознано повреждение журнала: %v", cause)
						}
					} else {
						var file *os.PathError
						if !errors.As(cause, &file) || file.Path != journal {
							t.Fatalf("ошибка чтения другого файла: %v", cause)
						}
					}
				} else if session.Error != nil || receipt.Error != nil {
					t.Fatalf("ложное предупреждение: %+v", session)
				}
			}
			if err := os.Remove(journal); err != nil {
				t.Fatal(err)
			}
			// Чтение восстанавливает расход из попытки без записи. Приёмка сама
			// должна вернуть его в журнал, в том числе после запрета записи.
			before, err := projectfs.SnapshotProject(root)
			if err != nil {
				t.Fatal(err)
			}
			list, err := spend.Entries(root)
			if err != nil || len(list) != 1 || list[0].Shot != "" || list[0].Source != spend.SourceCasting ||
				list[0].RequestSHA256 != sha || list[0].GenerationID == nil || *list[0].GenerationID != generation || before.Verify(root) != nil {
				t.Fatalf("расход архива: %+v %v", list, err)
			}
			if _, err := os.Stat(journal); !os.IsNotExist(err) {
				t.Fatal("чтение записало журнал")
			}
			if mode == "повреждённый журнал" {
				projectfs.SetWriteCheck(t.Name(), func(project string) []string {
					if project == root {
						return []string{"публикация не завершена"}
					}
					return nil
				})
				defer projectfs.SetWriteCheck(t.Name(), nil)
				cause := rejectedSpend(t, root, generator, session)
				var blocked *projectfs.BlockedError
				if !errors.As(cause, &blocked) || blocked.Root != root {
					t.Fatalf("не распознан запрет записи: %v", cause)
				}
				projectfs.SetWriteCheck(t.Name(), nil)
			}
			if mode == "обрыв ожидания" {
				if err := spend.Sync(root); err != nil {
					t.Fatal(err)
				}
			} else {
				result, err := generator.AcceptReference(session.ID)
				if err != nil || result.ID != session.ID || result.Path != session.Image.Path || result.Prompt != prompt {
					t.Fatalf("приёмка: %+v, %v", result, err)
				}
				accepted := originalReceipt(t, archive)
				data, err := os.ReadFile(result.Path)
				if err != nil || !bytes.Equal(original, data) || accepted.Status != covergen.StatusAccepted || accepted.Error != nil ||
					accepted.Image == nil || filepath.Join(archive, accepted.Image.Path) != result.Path {
					t.Fatalf("приёмка изменила оригинал или не сняла предупреждение: %+v, %v", accepted, err)
				}
			}
			if err := checkJournal(); err != nil {
				t.Fatal(err)
			}
			saved, err := os.ReadFile(journal)
			if err != nil {
				t.Fatal(err)
			}
			if err := spend.Sync(root); err != nil {
				t.Fatal(err)
			}
			if after, err := os.ReadFile(journal); err != nil || !bytes.Equal(after, saved) {
				t.Fatal("повтор Sync изменил расход")
			}
			if err := generator.Close(session.ID); err != nil {
				t.Fatal(err)
			}
			if after, err := os.ReadFile(journal); err != nil || !bytes.Equal(after, saved) {
				t.Fatal("закрытие изменило расход")
			}
			want := 1
			if mode == "обрыв ожидания" {
				want = 0
			}
			if submits.Load() != 1 || watches.Load() != 1 || len(fake.Calls("submit")) != 1 ||
				len(fake.Calls("poll")) != want || len(fake.Calls("fetch")) != want {
				t.Fatalf("лишние или пропущенные вызовы: submit=%d watch=%d сервис=%v", submits.Load(), watches.Load(), fake.Calls(""))
			}
		})
	}
}

// rejectedSpend сверяет причину через цепочку ошибок, а передачу предупреждения — по сессии.
// Отказ до приёмки сохраняет и оригинал, и квитанцию, и сам неисправный журнал.
func rejectedSpend(t *testing.T, root string, generator *covergen.Generator, session covergen.Session) error {
	t.Helper()
	before, err := projectfs.SnapshotProject(root)
	if err != nil {
		t.Fatal(err)
	}
	result, err := generator.AcceptReference(session.ID)
	var warning *covergen.SpendRecordError
	if !errors.As(err, &warning) || result.ID != "" || result.Path != "" {
		t.Fatalf("ожидался отказ учёта без приёмки: %+v, %v", result, err)
	}
	current, err := generator.View(session.ID)
	if err != nil || current.Status != covergen.StatusReady || current.Image == nil || *current.Image != *session.Image ||
		session.Error == nil || current.Error == nil || strings.TrimSpace(warning.Error()) == "" ||
		*session.Error != warning.Error() || *current.Error != warning.Error() || before.Verify(root) != nil {
		t.Fatalf("при отказе потерян оригинал, изменены файлы или скрыто предупреждение: %+v, %v", current, err)
	}
	return warning
}
