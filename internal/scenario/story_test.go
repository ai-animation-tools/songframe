package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
)

// TestContractStory проверяет общий с адаптером пример на границе ViewProject.
// Просмотр клипа и подготовка изменений в памяти не записывают сценарий.
func TestContractStory(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/contracts/story.json")
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(t.TempDir(), "Линия 夜")
	if err := os.MkdirAll(filepath.Join(project, "plan"), 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(project, "plan", "scenes.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	view, err := ViewProject(project)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := dynvalue.Parse(view.Scenes)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := dynvalue.Parse(raw)
	if err != nil || dynvalue.Stringify(expected) != dynvalue.Stringify(doc) {
		t.Fatalf("просмотр изменил документ: %s", view.Scenes)
	}
	story, err := StoryOf(doc)
	if err != nil || story == nil {
		t.Fatalf("сюжет: %v", err)
	}
	reordered, err := WithPreviousParts(doc, []PreviousPart{{"a", "夜行列車", ""}, {"z", "Станция № 2", "снимок-1"}}, 25)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"a","title":"夜行列車"},{"id":"z","title":"Станция № 2","snapshot":"снимок-1","extra":[]}]`
	if got := dynvalue.Stringify(dynvalue.GetPath(reordered, "story", "previousParts")); got != want {
		t.Fatal(got)
	}
	// Автор добавил пометки в сюжет. Агент переставил эпизоды, но
	// ничего не знает о пометках из дополнительного поля.
	before := dynvalue.DeepClone(reordered)
	outline := dynvalue.GetPath(before, "story", "outline").(*dynvalue.Object)
	proposed := dynvalue.DeepClone(outline).(*dynvalue.Object)
	outline.Set("extra", nil)
	dynvalue.GetPath(outline, "episodes", "0").(*dynvalue.Object).Set("custom", "пометка")
	episodes, _ := dynvalue.AsArray(proposed.Value("episodes"))
	episodes[0], episodes[1] = episodes[1], episodes[0]
	revised, err := WithOutline(before, "Изменение", proposed, 25)
	if err != nil {
		t.Fatal(err)
	}
	updated := dynvalue.GetPath(revised, "story", "outline")
	if dynvalue.Get(updated, "extra") != nil ||
		dynvalue.GetPath(updated, "episodes", "1", "custom") != "пометка" ||
		dynvalue.GetPath(updated, "episodes", "0", "custom") != dynvalue.Undefined {
		t.Fatal("перестановка потеряла или перенесла чужую пометку")
	}
	if dynvalue.Stringify(doc) != dynvalue.Stringify(expected) {
		t.Fatal("изменён исходный документ")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != string(raw) {
		t.Fatalf("изменён файл: %v", err)
	}
}

// TestStoryDraft проходит от пустого проекта до привязки состава без
// обязательного трека и без нормализации уже существующей постановки.
func TestStoryDraft(t *testing.T) {
	if story, err := StoryOf(frameObject("extra", nil)); story != nil || err != nil {
		t.Fatal(story, err)
	}
	doc, err := WithPreviousParts(nil, nil, 25)
	if err != nil || dynvalue.Stringify(doc) != `{"schema_version":1,"fps":25,"logline":"","sequences":[],"scenes":[],"story":{"previousParts":[]}}` {
		t.Fatal(doc, err)
	}
	if _, err := WithPreviousParts(nil, nil, 0); err == nil {
		t.Fatal("нет частоты проекта")
	}
	parts, _ := dynvalue.Parse([]byte(`[{"id":"V01","start":0,"end":2.123456,"direction":"  Свет  ","extra":null}]`))
	doc.Set("sequences", parts)
	doc.Set("custom", nil)
	before := dynvalue.Stringify(doc)
	outline := frameObject("summary", "История", "episodes", &dynvalue.Array{}, "questions", &dynvalue.Array{})
	next, err := WithOutline(doc, "  Туман  ", outline, 25)
	if err != nil {
		t.Fatal(err)
	}
	result, err := WithBindings(next, frameObject("смотритель", "ID_02"))
	if err != nil {
		t.Fatal(err)
	}
	if dynvalue.Stringify(doc) != before || dynvalue.GetPath(next, "story", "bindings") != dynvalue.Undefined {
		t.Fatal("изменена предыдущая версия")
	}
	want := `{"schema_version":1,"fps":25,"logline":"  Туман  ","sequences":[{"id":"V01","start":0,"end":2.123456,"direction":"  Свет  ","extra":null}],"scenes":[],"story":{"previousParts":[],"outline":{"summary":"История","episodes":[],"questions":[]},"bindings":{"смотритель":"ID_02"}},"custom":null}`
	if got := dynvalue.Stringify(result); got != want {
		t.Fatal(got)
	}
}

// TestStoryShape отделяет повреждение сюжетного раздела от его отсутствия.
func TestStoryShape(t *testing.T) {
	for raw, field := range map[string]string{
		`null`: "story:", `[]`: "story:", `{"logline":"ещё один"}`: "story.logline",
		`{"previousParts":null}`: "story.previousParts",
		`{"previousParts":[{"id":"a","title":"А"},{"id":"a","title":"Б"}]}`: "previousParts[1].id",
		`{"outline":null}`: "story.outline",
		`{"outline":{"summary":"","episodes":[],"questions":[null]}}`:                                           "story.outline",
		`{"outline":{"summary":"","episodes":[{"id":"A","action":"","music":"","needs":null}],"questions":[]}}`: "episodes[0]",
		`{"bindings":[]}`: "story.bindings", `{"bindings":{"место":null}}`: "story.bindings",
	} {
		value, err := dynvalue.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		doc := frameObject("story", value)
		if _, err := StoryOf(doc); err == nil || !strings.Contains(err.Error(), field) {
			t.Errorf("%s: %v", raw, err)
		}
		if _, err := WithPreviousParts(doc, nil, 30); err == nil {
			t.Errorf("затёрто повреждение %s", raw)
		}
	}
}
