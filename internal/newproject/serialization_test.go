package newproject

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"songframe/internal/status"
)

// TestCopyTemplatePreservesJSONStringValues проверяет строковые подстановки во всём JSON,
// включая неизвестные вложенные поля, и обычный текст Markdown без повторной подстановки.
func TestCopyTemplatePreservesJSONStringValues(t *testing.T) {
	for _, name := range []string{
		`Эскиз "Север"`,
		`Арка\новая\точка`,
		"Полоса\tА\nБ\rВ\x00Г",
		`Вид {{animatic_video}} {{unknown}}`,
		`Эскиз ", "injected": true, "other": "`,
	} {
		t.Run(name, func(t *testing.T) {
			const marker = "{\r\n  \"name\": \"{{project_name}}\",\r\n  \"animatic_video\": \"{{animatic_video}}\",\r\n  \"fps\": {{fps}},\r\n  \"extra\": {\"label\": \"До {{project_name}} после\", \"unknown\": \"{{unknown}}\", \"n\": 1e+07, \"empty\": [], \"unset\": null}\r\n}\r\n"
			binary := []byte{0xff, 0, '{', '{', 'p', 'r', 'o', 'j', 'e', 'c', 't', '_', 'n', 'a', 'm', 'e', '}', '}'}
			template := fstest.MapFS{
				"plan/project.json": {Data: []byte(marker)},
				"README.md":         {Data: []byte("# Клип «{{project_name}}»\r\n")},
				"cover.bin":         {Data: binary},
			}
			target := t.TempDir()
			if err := CopyTemplate(template, target, Placeholders{"project_name": name, "animatic_video": "draft.mp4", "fps": "25"}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(target, "plan", "project.json"))
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Name          string `json:"name"`
				AnimaticVideo string `json:"animatic_video"`
				FPS           int    `json:"fps"`
				Extra         struct {
					Label   string `json:"label"`
					Unknown string `json:"unknown"`
				} `json:"extra"`
			}
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatalf("маркер не читается: %v", err)
			}
			if got.Name != name || got.AnimaticVideo != "draft.mp4" || got.FPS != 25 || got.Extra.Label != "До "+name+" после" || got.Extra.Unknown != "{{unknown}}" {
				t.Fatalf("подстановка изменила значения: %+v", got)
			}
			if !bytes.HasPrefix(data, []byte("{\r\n  \"name\": ")) || !bytes.Contains(data, []byte(`"n": 1e+07, "empty": [], "unset": null`)) || !bytes.HasSuffix(data, []byte("}\r\n")) {
				t.Fatalf("подстановка изменила оформление или дополнительные поля: %s", data)
			}
			readme, err := os.ReadFile(filepath.Join(target, "README.md"))
			if err != nil || string(readme) != "# Клип «"+name+"»\r\n" {
				t.Fatalf("название в Markdown изменилось: %q, %v", readme, err)
			}
			copied, err := os.ReadFile(filepath.Join(target, "cover.bin"))
			if err != nil || !bytes.Equal(copied, binary) {
				t.Fatalf("двоичный файл изменился: %v", err)
			}
		})
	}
}

// TestCreateRejectsInvalidMarkerBeforePublish проверяет отказ до rename и очистку staging:
// после ошибки ни целевая папка, ни временное дерево не занимают выбранный путь.
func TestCreateRejectsInvalidMarkerBeforePublish(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, marker := range []string{`{"name":`, `[]`, `{"name":42}`, `{"name":""}`, `{"other":true}`, ""} {
		t.Run(marker, func(t *testing.T) {
			template := fstest.MapFS{"README.md": {Data: []byte("# {{project_name}}\n")}}
			if marker != "" {
				template["plan/project.json"] = &fstest.MapFile{Data: []byte(marker)}
			}
			parent := t.TempDir()
			target := filepath.Join(parent, "новый проект")
			if _, err := Create(context.Background(), template, Input{Name: "Эскиз", Path: target}); err == nil || !strings.Contains(err.Error(), "plan/project.json") {
				t.Fatalf("ожидалась ошибка маркера, получено %v", err)
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatalf("путь нового проекта занят после отказа: %v", err)
			}
			entries, err := os.ReadDir(parent)
			if err != nil || len(entries) != 0 {
				t.Fatalf("staging остался после отказа: %v, %v", entries, err)
			}
		})
	}
}

// TestCreatePublishesReadableName проходит настоящий путь создания без Git и открывает
// опубликованный маркер тем же читателем, который использует сервис проекта.
func TestCreatePublishesReadableName(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	const name = `Эскиз "Лестница" \ {{animatic_video}}`
	template := fstest.MapFS{"plan/project.json": {Data: []byte(`{"name":"{{project_name}}","animatic_video":"{{animatic_video}}","fps":{{fps}}}`)}}
	target := filepath.Join(t.TempDir(), "Проект с Юникодом")
	created, err := Create(context.Background(), template, Input{Name: "  " + name + "  ", Path: target})
	if err != nil {
		t.Fatal(err)
	}
	marker := status.ReadMarker(created)
	if created != target || marker == nil || marker.Name != name || marker.FPS == nil || *marker.FPS != 30 || marker.AnimaticVideo == nil || *marker.AnimaticVideo != "animatic-video-animatic.mp4" {
		t.Fatalf("новый проект не открывается с исходными значениями: %q, %+v", created, marker)
	}
	if _, err := os.Stat(filepath.Join(created, GitFailedFile)); !os.IsNotExist(err) {
		t.Fatalf("без Git создана служебная заметка: %v", err)
	}
}
