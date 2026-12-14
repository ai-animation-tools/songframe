package referenceimage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/agents"
	"songframe/internal/dynvalue"
	"songframe/internal/texttest"
)

// contextProject — синтетический проект для ReadContext: plan/project.json с названием и
// plan/scenes.json с данным содержимым; возвращает канонический путь.
func contextProject(t *testing.T, scenes string) string {
	t.Helper()
	dir, err := dynvalue.Realpath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "plan"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plan", "project.json"), []byte(`{"name":"Клип"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if scenes != "" {
		if err := os.WriteFile(filepath.Join(dir, "plan", "scenes.json"), []byte(scenes), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// largeScenes — сценарий больше agents.TextLimit за счёт длинного списка планов с заданным
// визуальным стилем.
func largeScenes(t *testing.T, style string) string {
	t.Helper()
	shots := &dynvalue.Array{}
	for index := 0; index < 2000; index++ {
		shot := dynvalue.NewObject()
		shot.Set("id", "M0001")
		shot.Set("description", strings.Repeat("кадр ", 40))
		shots.Items = append(shots.Items, shot)
	}
	document := dynvalue.NewObject()
	document.Set("visual_direction", style)
	document.Set("shots", shots)
	text := dynvalue.Stringify(document)
	if len(text) <= agents.TextLimit {
		t.Fatalf("сценарий %d байт не превышает предел", len(text))
	}
	return text
}

// TestReadContextLargeScenes — служебный сценарий больше предела не мешает: в контекст идёт
// только короткий визуальный стиль.
func TestReadContextLargeScenes(t *testing.T) {
	dir := contextProject(t, largeScenes(t, "Тёплая плёнка"))
	result, err := ReadContext(dir, nil)
	if err != nil {
		t.Fatalf("ReadContext: %v", err)
	}
	if result.ClipName != "Клип" || result.VisualStyle != "Тёплая плёнка" {
		t.Fatalf("контекст: %+v", result)
	}
}

// TestReadContextClipName отличает повреждённое название от слишком длинного.
// В последнем случае нужно сократить именно название, даже если итоговый JSON тоже велик.
func TestReadContextClipName(t *testing.T) {
	for name, want := range map[string]string{"": TextContextInvalid, strings.Repeat("x", agents.TextLimit+1): TextClipNameTooLarge} {
		dir := contextProject(t, "")
		if err := os.WriteFile(filepath.Join(dir, "plan", "project.json"), []byte(`{"name":"`+name+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadContext(dir, nil); err == nil || err.Error() != want {
			t.Errorf("название из %d байт: %v, ожидалось %s", len(name), err, want)
		}
	}
}

// TestReadContextNamesLargeSource — превышение предела называет источник: идею (черновик и файл),
// текст песни, визуальный стиль сценария; общий размер — TextContextTooLarge.
func TestReadContextNamesLargeSource(t *testing.T) {
	long := strings.Repeat("x", agents.TextLimit+1)
	half := strings.Repeat("y", agents.TextLimit/2+1)
	t.Run("idea-draft", func(t *testing.T) {
		_, err := ReadContext(contextProject(t, ""), &ContextDrafts{Idea: &long})
		if err == nil || err.Error() != TextIdeaTooLarge {
			t.Fatalf("ошибка: %v", err)
		}
	})
	t.Run("idea-file", func(t *testing.T) {
		dir := contextProject(t, "")
		if err := os.MkdirAll(filepath.Join(dir, "source"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "source", "description.md"), []byte(long), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := ReadContext(dir, nil)
		if err == nil || err.Error() != TextIdeaTooLarge {
			t.Fatalf("ошибка: %v", err)
		}
	})
	t.Run("lyrics-draft", func(t *testing.T) {
		_, err := ReadContext(contextProject(t, ""), &ContextDrafts{Lyrics: &long})
		if err == nil || err.Error() != TextLyricsTooLarge {
			t.Fatalf("ошибка: %v", err)
		}
	})
	t.Run("visual-style", func(t *testing.T) {
		document := dynvalue.NewObject()
		document.Set("visual_direction", long)
		_, err := ReadContext(contextProject(t, dynvalue.Stringify(document)), nil)
		if err == nil || err.Error() != TextVisualStyleTooLarge {
			t.Fatalf("ошибка: %v", err)
		}
	})
	t.Run("total", func(t *testing.T) {
		_, err := ReadContext(contextProject(t, ""), &ContextDrafts{Idea: &half, Lyrics: &half})
		if err == nil || err.Error() != TextContextTooLarge {
			t.Fatalf("ошибка: %v", err)
		}
	})
}

// TestContextTextsMatchFrontend отличает общий размер полей от размера готового
// контекста изображения. Каждый совет должен указывать на своё поле.
func TestContextTextsMatchFrontend(t *testing.T) {
	texttest.Check(t, texttest.Read(t, "reference-images.ts", "referenceGenerationMessages"), map[string]string{
		"referenceContextInvalid":       TextContextInvalid,
		"referenceContextTotalTooLarge": TextContextTooLarge,
		"referenceClipNameTooLarge":     TextClipNameTooLarge,
		"referenceIdeaTooLarge":         TextIdeaTooLarge,
		"referenceLyricsTooLarge":       TextLyricsTooLarge,
		"referenceVisualStyleTooLarge":  TextVisualStyleTooLarge,
	})
}
