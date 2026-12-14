package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/timing"
)

// TestTimingServiceSave — сохранение через Wails-метод: тот же документ JSON на входе
// (json.RawMessage), побайтно тот же timing.json, что в эталоне timing-save, и ответ —
// сохранённый документ без потери неизвестных полей.
func TestTimingServiceSave(t *testing.T) {
	service := NewTimingService(nil, nil, nil, t.TempDir())
	for _, item := range golden.Load(t, "timing-save") {
		t.Run(item.Name, func(t *testing.T) {
			project := item.CopyProject(t)
			raw := item.Read(t, "timing-input.json")
			var want struct {
				Error golden.Problems `json:"error"`
			}
			if err := json.Unmarshal(item.Expected(t), &want); err != nil {
				t.Fatal(err)
			}
			if want.Error != nil {
				// Ключи и параметры проверены в timing. Сервис должен передать весь отказ,
				// сохранить файлы и не вернуть частичный документ редактору.
				view, err := timing.ViewProject(project)
				if err != nil {
					t.Fatal(err)
				}
				input, err := dynvalue.Parse(raw)
				if err != nil {
					t.Fatal(err)
				}
				problems, err := timing.Validate(input, view.Lyrics, view.Duration)
				if err != nil || len(problems) != len(want.Error) {
					t.Fatalf("проблемы разметки: %v, %v", problems, err)
				}
				before := treeDigest(t, project)
				result, err := service.Save(project, raw)
				if result != nil || err == nil || err.Error() != strings.Join(problems, " ") {
					t.Fatalf("сервис вернул %s, %v при проблемах %v", result, err, problems)
				}
				if treeDigest(t, project) != before {
					t.Fatal("сервис изменил файлы при отказе в сохранении")
				}
				return
			}
			result, err := service.Save(project, raw)
			if err != nil {
				t.Fatal(err)
			}
			written, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(timing.TimingPath)))
			if err != nil {
				t.Fatal(err)
			}
			if string(written) != string(item.Read(t, "expected-timing.json")) || string(result) != string(written) {
				t.Fatalf("сохранение отличается от эталона:\n%s", written)
			}
		})
	}
	if _, err := service.Save(t.TempDir(), []byte("{")); err == nil {
		t.Fatal("битый JSON должен отклоняться")
	}
}
