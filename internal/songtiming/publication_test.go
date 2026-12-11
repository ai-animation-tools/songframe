package songtiming

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/jobs"
	"songframe/internal/projectfs"
)

// TestVocalAttemptPublicationBoundary запускает настоящий владелец публикации через jobs,
// подставляя текстовые байты и писатель JSON. Отмена до публикации удаляет попытку;
// успешная итоговая запись переживает позднюю отмену с done/0, без запуска медиа и ML.
func TestVocalAttemptPublicationBoundary(t *testing.T) {
	for _, phase := range []string{"prepare_cancel", "publish_cancel", "publish_error", "prepare_error"} {
		t.Run(phase, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "attempt")
			manager := jobs.New(t.TempDir(), jobs.Options{})
			writes := 0
			info, err := manager.Start(jobs.Spec{Kind: jobs.KindTool, Title: "Публикация вокала", Steps: []jobs.Step{{Tool: "synthetic_vocals", Run: func(ctx context.Context, step *jobs.StepContext) error {
				return publishVocalAttempt(ctx, output, func() (metadata, error) {
					if err := os.WriteFile(filepath.Join(output, "vocals.wav"), []byte("синтетические байты без кодека"), 0600); err != nil {
						return metadata{}, err
					}
					if phase == "prepare_cancel" {
						manager.Cancel(step.JobID(), "Отменено до публикации")
					}
					if phase == "prepare_error" {
						return metadata{}, errors.New("подготовка не удалась")
					}
					return metadata{SchemaVersion: 1, AudioFile: "vocals.wav"}, nil
				}, func(path string, data any) error {
					writes++
					if phase == "publish_error" {
						return errors.New("писатель недоступен")
					}
					if err := projectfs.WriteJSON(path, data); err != nil {
						return err
					}
					manager.Cancel(step.JobID(), "Поздняя отмена")
					return nil
				})
			}}}})
			if err != nil {
				t.Fatal(err)
			}
			final := wait(t, manager, info.ID)
			if phase == "publish_cancel" {
				if final.Status != jobs.StatusDone || final.Code == nil || *final.Code != 0 || final.Error != nil || writes != 1 {
					t.Fatalf("опубликовано: %+v, записей %d", final, writes)
				}
				if _, err := os.Stat(filepath.Join(output, "result.json")); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(output, "vocals.wav")); err != nil {
					t.Fatal(err)
				}
			} else {
				if final.Status != jobs.StatusFailed || final.Code == nil || *final.Code == 0 || final.Error == nil {
					t.Fatalf("отказ: %+v", final)
				}
				if _, err := os.Stat(output); !os.IsNotExist(err) {
					t.Fatalf("частичный результат остался: %v", err)
				}
				if phase != "publish_error" && writes != 0 {
					t.Fatal("запись после раннего отказа")
				}
			}
		})
	}
}
