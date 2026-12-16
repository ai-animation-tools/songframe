package scenarioworkflow

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
)

// previousProject создаёт отдельную часть без трека и разметки.
// Одинаковые ID и названия в двух частях не связывают их персонажей.
func previousProject(t *testing.T, name, appearance string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), name)
	for path, content := range map[string]string{
		"plan/project.json":    `{"name":"Маяк","fps":25}`,
		"plan/scenes.json":     `{"schema_version":1,"fps":25,"logline":"Смена","scenes":[],"sequences":[],"story":{"outline":{"summary":"Зажёг свет","episodes":[],"questions":[]},"previousParts":[{"id":"remote","title":"Другая часть"}]}}`,
		"plan/cast.json":       `{"schema_version":1,"properties":{},"entities":[{"id":"keeper","kind":"character","name":"Смотритель","short_name":"Смотритель","role":"дежурит","appearance":"из карточки","images":[],"initial_state":{}}]}`,
		"source/manifest.json": `{"schema_version":1,"references":[{"id":"keeper","description":"` + appearance + `","files":[]}]}`,
	} {
		if err := projectfs.WriteFile(filepath.Join(root, path), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// TestStoryPreviousPartsReadOnly сверяет порядок и файлы двух частей.
// Чтение не создаёт профиль и не запрашивает вложенные части.
func TestStoryPreviousPartsReadOnly(t *testing.T) {
	current := t.TempDir()
	w := New(Options{LocalDir: filepath.Join(t.TempDir(), "Профиль"), Agents: &fakeAgents{}})
	if folders, err := w.PreviousFolders(current, nil); err != nil || len(folders) != 0 {
		t.Fatal(folders, err)
	}
	a, b := previousProject(t, "Январь", "Плащ"), previousProject(t, "Август", "Китель")
	writeFreshnessScheme(t, a, freshnessScheme)
	folders := []PreviousFolder{newPreviousFolder(a), newPreviousFolder(b)}
	before := workflowFiles(t, current)
	first, second := workflowFiles(t, a), workflowFiles(t, b)
	check := func(want ...string) []previousSource {
		t.Helper()
		got, err := readPreviousParts(current, folders)
		if err != nil || len(got) != len(want) {
			t.Fatal(got, err)
		}
		for i, source := range got {
			doc := source.Materials
			if source.Part.ID != folders[i].Part.ID || source.Part.Title != "Маяк" ||
				dynvalue.GetPath(doc, "scenes", "story", "outline", "summary") != "Зажёг свет" ||
				dynvalue.GetPath(doc, "cast", "entities", "0", "id") != "keeper" ||
				dynvalue.GetPath(doc, "cast", "entities", "0", "appearance") != want[i] {
				t.Fatalf("часть %d: %s", i, dynvalue.Stringify(doc))
			}
		}
		return got
	}
	initial := check("Плащ", "Китель")
	if initial[0].Part.ID == initial[1].Part.ID || initial[0].Digest == initial[1].Digest ||
		!initial[0].Materials.Has("schemes") || initial[1].Materials.Has("schemes") {
		t.Fatal("потеряно происхождение материалов")
	}
	folders[0], folders[1] = folders[1], folders[0]
	reversed := check("Китель", "Плащ")
	if reversed[1].Digest != initial[0].Digest || reversed[0].Digest != initial[1].Digest {
		t.Fatal("перестановка изменила материалы отдельных частей")
	}
	if !reflect.DeepEqual(before, workflowFiles(t, current)) || !reflect.DeepEqual(first, workflowFiles(t, a)) ||
		!reflect.DeepEqual(second, workflowFiles(t, b)) {
		t.Fatal("изменены файлы проектов")
	}
	if _, err := os.Stat(w.options.LocalDir); !os.IsNotExist(err) {
		t.Fatal("создан профиль")
	}
}

// TestStoryPreviousPartsPending читает действующий проект без story с готовой
// правкой. Её отклонение в исходном проекте не меняет материалы продолжения.
func TestStoryPreviousPartsPending(t *testing.T) {
	p := prepare(t, "treatment", "", nil)
	view, err := p.workflow.View(p.project)
	if err != nil || view.Proposal == nil || view.Proposal.Status != "ready" ||
		!strings.Contains(string(view.Proposal.After), "Новый логлайн.") {
		t.Fatal("нет готового предложения", err)
	}
	current := t.TempDir()
	folders := []PreviousFolder{newPreviousFolder(p.project)}
	before := workflowFiles(t, p.project)
	source, err := readPreviousParts(current, folders)
	if err != nil {
		t.Fatal(err)
	}
	doc := source[0].Materials
	if !dynvalue.DeepStrictEqual(doc.Value("scenes"), revisionScenes(t, p.project)) ||
		strings.Contains(dynvalue.Stringify(doc), "Новый логлайн.") ||
		!reflect.DeepEqual(before, workflowFiles(t, p.project)) {
		t.Fatal("чтение изменило проект или использовало непринятое предложение")
	}
	if _, err := p.workflow.Discard(p.project, p.id); err != nil {
		t.Fatal(err)
	}
	again, err := readPreviousParts(current, folders)
	if err != nil || again[0].Digest != source[0].Digest {
		t.Fatal("отклонение предложения изменило снимок", err)
	}
}

// TestStoryPreviousPartsRoundTrip переносит сценарий на другую машину
// и перепривязывает перемещённую часть без изменения сохранённого снимка.
func TestStoryPreviousPartsRoundTrip(t *testing.T) {
	current := earlyStoryProject(t)
	saveStorySources(t, current)
	old := previousProject(t, "Исходная", "Плащ")
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	folder := newPreviousFolder(old)
	if err := w.savePreviousFolders(current, []PreviousFolder{folder}); err != nil {
		t.Fatal(err)
	}
	scenes := revisionScenes(t, current)
	rows, err := w.PreviousFolders(current, scenes)
	if err != nil || len(rows) != 1 || rows[0].Part.Snapshot == "" || rows[0].Part.ID != folder.Part.ID {
		t.Fatal(rows, err)
	}
	part := rows[0].Part
	reopen := func(path string) {
		t.Helper()
		rows, err := w.PreviousFolders(current, revisionScenes(t, current))
		if err != nil || len(rows) != 1 || rows[0].Part != part || rows[0].Path != path {
			t.Fatal(rows, err)
		}
	}
	// Путь изменился только на этой машине. Перепривязка не должна
	// переформатировать даже компактную запись сценария.
	if err := os.WriteFile(filepath.Join(current, "plan", "scenes.json"), []byte(dynvalue.Stringify(scenes)), 0600); err != nil {
		t.Fatal(err)
	}
	before := workflowFiles(t, current)
	reopen(old)
	initial := captureStory(t, w, current, old)
	moved := filepath.Join(filepath.Dir(old), "Перенос 夜")
	if err := os.Rename(old, moved); err != nil {
		t.Fatal(err)
	}
	refuse := func(path, reason string) {
		t.Helper()
		reopen(path)
		got, err := w.readStorySnapshot(current)
		if got != nil || err == nil || !strings.Contains(err.Error(), "№1 «Маяк»") || !strings.Contains(err.Error(), reason) {
			t.Fatalf("ожидался адресный отказ: %v", err)
		}
		checkChanges(t, "отказ чтения", before, current)
	}
	refuse(old, "недоступна")
	w = New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	refuse("", "Выберите папку")
	rows[0].Path = moved
	if err := w.savePreviousFolders(current, rows); err != nil {
		t.Fatal(err)
	}
	checkChanges(t, "перепривязка", before, current)
	reopen(moved)
	got := captureStory(t, w, current, moved)
	if !initial.matches(got) || got.previous[0].Digest != part.Snapshot {
		t.Fatal("перенос изменил материалы")
	}
	changed := revisionScenes(t, moved)
	changed.Set("logline", "Утро")
	writeRevisionScenes(t, moved, changed)
	reopen(moved)
	got = captureStory(t, w, current, moved)
	if initial.matches(got) || got.previous[0].Digest == part.Snapshot || got.previous[0].Part != part {
		t.Fatal("обновлён сохранённый снимок или не замечена правка")
	}
}

// TestStoryPreviousPartsRefusal не выдаёт начало списка при ошибке дальше.
// Журнал publishing остаётся для штатного восстановления при открытии клипа.
func TestStoryPreviousPartsRefusal(t *testing.T) {
	current := t.TempDir()
	first := previousProject(t, "Начало", "Китель")
	check := func(t *testing.T, path, reason string) {
		t.Helper()
		folders := []PreviousFolder{newPreviousFolder(first), newPreviousFolder(path)}
		got, err := readPreviousParts(current, folders)
		if err == nil || len(got) != 0 || !strings.Contains(err.Error(), "№2") || !strings.Contains(err.Error(), reason) {
			t.Fatalf("ожидался отказ %q для второй папки, получено %v", reason, err)
		}
	}
	check(t, first, "уже выбрана")
	check(t, current, "текущего проекта")
	check(t, t.TempDir(), "plan/project.json")
	t.Run("ссылка", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "Другое имя")
		if err := os.Symlink(first, link); err != nil {
			t.Skip(err)
		}
		check(t, link, "уже выбрана")
	})
	for _, test := range []struct{ path, data, reason string }{
		{"plan/montage-history/change/journal.json", `{"state":"publishing"}`, "Незавершённая публикация plan/montage-history/change"},
		{"plan/scenes.json", "{", "plan/scenes.json"},
		{"source/manifest.json", "null", "source/manifest.json"},
	} {
		source := previousProject(t, "Следующая", "Плащ")
		if err := projectfs.WriteFile(filepath.Join(source, test.path), []byte(test.data), 0600); err != nil {
			t.Fatal(err)
		}
		before := workflowFiles(t, source)
		check(t, source, test.reason)
		if !reflect.DeepEqual(before, workflowFiles(t, source)) {
			t.Fatal("отказ изменил источник", test.path)
		}
	}
}

// TestStoryPreviousPartsProfileGate моделирует проверку журнала сценария
// из профиля. Его ключ зависит от пути, с которым началась публикация.
func TestStoryPreviousPartsProfileGate(t *testing.T) {
	current, source := t.TempDir(), previousProject(t, "Предыдущая", "Плащ")
	link := filepath.Join(t.TempDir(), "Ссылка")
	if err := os.Symlink(source, link); err != nil {
		t.Skip(err)
	}
	root, err := filepath.EvalSymlinks(source)
	if err != nil {
		t.Fatal(err)
	}
	const name = "previous-parts-test"
	defer projectfs.SetWriteCheck(name, nil)
	for _, blocked := range []string{root, link} {
		projectfs.SetWriteCheck(name, func(path string) []string {
			if path == blocked {
				return []string{"Не завершена публикация сценария."}
			}
			return nil
		})
		if _, err := readPreviousParts(current, []PreviousFolder{newPreviousFolder(link)}); err == nil ||
			!strings.Contains(err.Error(), "Не завершена публикация сценария.") {
			t.Fatal("пропущен журнал по пути", blocked, err)
		}
	}
}
