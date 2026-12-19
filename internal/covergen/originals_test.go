package covergen_test

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/covergen"
	"songframe/internal/mediaproviders"
)

// coverOriginalEnv создаёт подставного платного исполнителя без сети и внешних программ.
// Каждый запрос и номер генерации лежат рядом с настоящим синтетическим PNG полного размера.
func coverOriginalEnv(t *testing.T, failSecond bool) (*covergen.Generator, string, string) {
	t.Helper()
	t.Cleanup(mediaproviders.Register("test-original", mediaproviders.Info{Title: "Подставное изображение", Kinds: []string{mediaproviders.Image}, Paid: true}))
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "plan"), 0700); err != nil {
		t.Fatal(err)
	}
	originalJSON(t, filepath.Join(root, "plan", "project.json"), map[string]any{"name": "Проверка оригинала", "generation": map[string]any{"image": map[string]any{"provider": "test-original", "provider_selected": true}}})
	count := 0
	generator := covergen.New(covergen.Options{
		AssertSelection: func(string) error { return nil }, ReadImage: covergen.ReadImage, CropImage: covergen.CropImage,
		Prepare: func(ctx context.Context, input covergen.CandidateInput) (*covergen.Candidate, error) {
			count++
			index := count
			if err := os.MkdirAll(filepath.Join(input.WorkDir, "request"), 0700); err != nil {
				return nil, err
			}
			originalJSON(t, filepath.Join(input.WorkDir, "request", "request.json"), map[string]any{"prompt": input.Prompt, "provider": "test-original", "attempt": index})
			return &covergen.Candidate{Provider: "test-original", RequestSha: strings.Repeat("a", 64), Quote: &covergen.Quote{Verdict: covergen.VerdictOK}, Generate: func(context.Context, bool) (string, error) {
				originalJSON(t, filepath.Join(input.WorkDir, "request", "attempt.json"), map[string]any{"status": "downloaded", "generation_id": "generation-original", "attempt": index})
				if failSecond && index == 2 {
					return "", errors.New("подставной отказ после отправки")
				}
				target := filepath.Join(input.WorkDir, "full.png")
				if err := originalPNG(target); err != nil {
					return "", err
				}
				return target, nil
			}}, nil
		},
	})
	t.Cleanup(func() { _ = generator.Shutdown() })
	session, err := generator.Create(root, "Полный оригинал", nil)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(root, "plan", "cover-images", session.ID)
	return generator, session.ID, archive
}

// originalPNG пишет узнаваемое изображение 8×6; квадрат обложки заведомо меньше оригинала.
func originalPNG(target string) error {
	data := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 8; x++ {
			data.Set(x, y, color.RGBA{R: uint8(x * 30), G: uint8(y * 40), B: 90, A: 255})
		}
	}
	file, err := os.Create(target)
	if err != nil {
		return err
	}
	encodeErr := png.Encode(file, data)
	closeErr := file.Close()
	if encodeErr != nil {
		return encodeErr
	}
	return closeErr
}

// originalGenerate проходит согласование подготовленного запроса и ждёт только подставной работы.
func originalGenerate(t *testing.T, generator *covergen.Generator, id string) covergen.Session {
	t.Helper()
	prepared, err := generator.Prepare(id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := generator.Generate(id, *prepared.RequestSha, &covergen.Approval{ApprovalToken: *prepared.ApprovalToken, PromptConfirmed: true}); err != nil {
		t.Fatal(err)
	}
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
	t.Fatal("подставное изображение не завершилось")
	return covergen.Session{}
}

// TestCoverOriginalSurvivesLifecycle проверяет Accept, Close, «Ещё», отказ следующей отправки
// и Shutdown: ни одна ветка не удаляет оплаченный оригинал, request и номер генерации.
func TestCoverOriginalSurvivesLifecycle(t *testing.T) {
	for _, operation := range []string{"accept", "close", "again", "failed-again", "shutdown"} {
		t.Run(operation, func(t *testing.T) {
			generator, id, archive := coverOriginalEnv(t, operation == "failed-again")
			session := originalGenerate(t, generator, id)
			if session.Image == nil {
				t.Fatal("нет полного результата")
			}
			full := session.Image.Path
			bytes, err := os.ReadFile(full)
			if err != nil {
				t.Fatal(err)
			}
			job := filepath.Dir(full)
			request, err := os.ReadFile(filepath.Join(job, "request", "request.json"))
			if err != nil {
				t.Fatal(err)
			}
			attempt, err := os.ReadFile(filepath.Join(job, "request", "attempt.json"))
			if err != nil {
				t.Fatal(err)
			}
			switch operation {
			case "accept":
				accepted, err := generator.Accept(id, &covergen.Crop{X: 1, Y: 1, Size: 4})
				if err != nil {
					t.Fatal(err)
				}
				if accepted.Path == full {
					t.Fatal("квадрат заменил полный оригинал")
				}
				if width, height, ok := covergen.ReadImage(accepted.Path); !ok || width != 4 || height != 4 {
					t.Fatalf("квадрат: %dx%d", width, height)
				}
				receipt := originalReceipt(t, archive)
				if receipt.Image == nil || receipt.Image.Width != 8 || receipt.Image.Height != 6 || filepath.Join(archive, filepath.FromSlash(receipt.Image.Path)) != full {
					t.Fatalf("квитанция потеряла полный оригинал: %+v", receipt.Image)
				}
				if err := generator.Close(id); err != nil {
					t.Fatal(err)
				}
			case "again", "failed-again":
				next := originalGenerate(t, generator, id)
				if operation == "again" && (next.Image == nil || next.Image.Path == full) {
					t.Fatal("повтор не создал отдельный результат")
				}
				if operation == "failed-again" && next.Status != covergen.StatusFailed {
					t.Fatal("ожидался подставной отказ")
				}
				if err := generator.Close(id); err != nil {
					t.Fatal(err)
				}
			case "close":
				if err := generator.Close(id); err != nil {
					t.Fatal(err)
				}
			case "shutdown":
				if err := generator.Shutdown(); err != nil {
					t.Fatal(err)
				}
			}
			for name, want := range map[string][]byte{full: bytes, filepath.Join(job, "request", "request.json"): request, filepath.Join(job, "request", "attempt.json"): attempt} {
				got, err := os.ReadFile(name)
				if err != nil || string(got) != string(want) {
					t.Fatalf("оригинал или сведения попытки изменены: %s %v", filepath.Base(name), err)
				}
			}
			receipt := originalReceipt(t, archive)
			if receipt.Image != nil && filepath.IsAbs(receipt.Image.Path) {
				t.Fatal("в архиве абсолютный путь")
			}
		})
	}
}

// TestCoverArchiveFailureKeepsOriginal проверяет отказ квитанции до закрытия/приёмки и повтор
// после исправления файловой ошибки: новый платный запуск не требуется.
func TestCoverArchiveFailureKeepsOriginal(t *testing.T) {
	generator, id, archive := coverOriginalEnv(t, false)
	session := originalGenerate(t, generator, id)
	full := session.Image.Path
	receipt := filepath.Join(archive, "session.json")
	if err := os.Remove(receipt); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(receipt, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := generator.Accept(id, &covergen.Crop{Size: 4}); err == nil {
		t.Fatal("отказ квитанции проигнорирован")
	}
	if _, err := os.Stat(full); err != nil {
		t.Fatal("отказ удалил оригинал")
	}
	if err := os.Remove(receipt); err != nil {
		t.Fatal(err)
	}
	if _, err := generator.Accept(id, &covergen.Crop{Size: 4}); err != nil {
		t.Fatal(err)
	}
	if err := generator.Close(id); err != nil {
		t.Fatal(err)
	}
	if originalReceipt(t, archive).Image.Width != 8 {
		t.Fatal("повтор потерял оригинальные размеры")
	}
}

// originalReceipt читает сохранённую квитанцию новым читателем, независимо от сессии в памяти.
func originalReceipt(t *testing.T, archive string) covergen.Session {
	t.Helper()
	bytes, err := os.ReadFile(filepath.Join(archive, "session.json"))
	if err != nil {
		t.Fatal(err)
	}
	var receipt covergen.Session
	if err := json.Unmarshal(bytes, &receipt); err != nil {
		t.Fatal(err)
	}
	return receipt
}

// originalJSON сохраняет только синтетические документы подставного исполнителя.
func originalJSON(t *testing.T, name string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Error(err)
		return
	}
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Error(err)
	}
}
