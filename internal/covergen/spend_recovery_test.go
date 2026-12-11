package covergen_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"songframe/internal/covergen"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediafile"
	"songframe/internal/mediaproviders"
	"songframe/internal/mediatest"
	"songframe/internal/providers"
	"songframe/internal/spend"
	"songframe/internal/tools"
)

// TestReferenceSpendBeforeWatch проходит реальную общую попытку с подставным сервисом.
// Журнал проверяется прямо на входе watch; отказ учёта сохраняет оригинал и повторяется
// при приёмке, не оплачивая второй запрос. Вариант обрыва оставляет расход в архиве.
func TestReferenceSpendBeforeWatch(t *testing.T) {
	for _, mode := range []string{"успех", "повреждённый журнал", "отказ записи", "обрыв ожидания"} {
		t.Run(mode, func(t *testing.T) {
			root, service, state := t.TempDir(), t.TempDir(), t.TempDir()
			mkdirs(t, filepath.Join(root, "plan"))
			originalJSON(t, filepath.Join(root, "plan", "project.json"), map[string]any{"name": "Проверка расхода", "generation": map[string]any{"image": map[string]any{"provider": "test", "provider_selected": true}}})
			originalJSON(t, filepath.Join(service, "service.json"), map[string]any{"balance": 100})
			price := filepath.Join(service, "pricing.json")
			originalJSON(t, price, map[string]any{"schema_version": 1, "currency": "credits", "models": map[string]any{"test-image": map[string]any{"per_image": 3}}, "observed": []any{}})
			t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Подставное изображение", Kinds: []string{mediaproviders.Image}, Paid: true}))
			t.Cleanup(mediaadapters.Register("test", rulesService{Service: &mediatest.Service{Dir: service}, gate: &gate{}}))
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
			run := func(ctx context.Context, project, name string, args []string) (tools.Result, error) {
				if name == "media_request" && args[0] == "submit" {
					submits.Add(1)
				}
				if name == "media_request" && args[0] == "watch" {
					watches.Add(1)
					if mode == "успех" || mode == "обрыв ожидания" {
						list, err := spend.Entries(root)
						if err != nil || len(list) != 1 || list[0].Source != spend.SourceCasting || list[0].GenerationID == nil {
							return tools.Result{}, errors.New("расход не записан до ожидания")
						}
						if _, err := os.Stat(journal); err != nil {
							return tools.Result{}, errors.New("журнал не сохранён до ожидания")
						}
					}
					if mode == "обрыв ожидания" {
						return tools.Result{}, errors.New("подставной обрыв ожидания")
					}
				}
				return tools.RunContext(ctx, project, name, args)
			}
			generator := covergen.New(covergen.Options{Reference: true, AssertSelection: func(string) error { return nil }, ReadImage: covergen.ReadImage, Prepare: func(ctx context.Context, input covergen.CandidateInput) (*covergen.Candidate, error) {
				return covergen.PreparePaid(ctx, input, covergen.PaidOptions{Media: media, Run: run, PricingArgs: func() []string { return []string{"--pricing", price} }})
			}})
			t.Cleanup(func() { _ = generator.Shutdown() })
			session, err := generator.Create(root, "Предмет на нейтральном фоне", nil)
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := generator.Prepare(session.ID)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "повреждённый журнал" {
				if err := os.WriteFile(journal, []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "отказ записи" {
				if err := os.MkdirAll(journal, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if _, err = generator.Generate(session.ID, *prepared.RequestSha, &covergen.Approval{ApprovalToken: *prepared.ApprovalToken, PromptConfirmed: true}); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				session, err = generator.View(session.ID)
				if err != nil {
					t.Fatal(err)
				}
				if session.Status != covergen.StatusGenerating {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("подставная генерация зависла")
				}
				time.Sleep(time.Millisecond)
			}
			if submits.Load() != 1 || watches.Load() != 1 {
				t.Fatalf("submit=%d watch=%d", submits.Load(), watches.Load())
			}
			broken := mode == "повреждённый журнал" || mode == "отказ записи"
			if mode == "обрыв ожидания" {
				if session.Status != covergen.StatusFailed {
					t.Fatalf("нет отказа ожидания: %+v", session)
				}
			} else {
				if session.Status != covergen.StatusReady || session.Image == nil {
					t.Fatalf("оригинал потерян: %+v", session)
				}
				if broken && (session.Error == nil || !strings.Contains(*session.Error, "расход")) {
					t.Fatalf("сбой учёта скрыт: %+v", session)
				}
				if broken {
					if _, err := generator.AcceptReference(session.ID); err == nil {
						t.Fatal("отказ учёта исчез при приёмке")
					}
				}
			}
			if err := os.RemoveAll(journal); err != nil {
				t.Fatal(err)
			}
			// Entries восстанавливает расход без записи; Sync и приёмка повторяют только сохранение.
			list, err := spend.Entries(root)
			if err != nil || len(list) != 1 || list[0].Shot != "" || list[0].Source != spend.SourceCasting {
				t.Fatalf("расход архива: %+v %v", list, err)
			}
			if _, err := os.Stat(journal); !os.IsNotExist(err) {
				t.Fatal("чтение записало журнал")
			}
			if err := spend.Sync(root); err != nil {
				t.Fatal(err)
			}
			if mode != "обрыв ожидания" {
				if _, err := generator.AcceptReference(session.ID); err != nil {
					t.Fatal(err)
				}
			}
			if submits.Load() != 1 {
				t.Fatal("восстановление повторило оплату")
			}
			data, err := os.ReadFile(journal)
			if err != nil {
				t.Fatal(err)
			}
			var stored struct{ Entries []spend.Entry }
			if json.Unmarshal(data, &stored) != nil || len(stored.Entries) != 1 || stored.Entries[0].Amount == nil {
				t.Fatalf("не восстановлена сумма: %s", data)
			}
			if err := spend.Sync(root); err != nil {
				t.Fatal(err)
			}
			after, _ := os.ReadFile(journal)
			if string(after) != string(data) {
				t.Fatal("повтор Sync изменил расход")
			}
		})
	}
}
