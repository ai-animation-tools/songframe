package scenarioworkflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
)

// previousReader повторно читает один источник и проверяет оба дерева, включая
// утверждения и ожидающие предложения, после каждого успешного чтения.
func previousReader(t *testing.T, root string) func() previousSource {
	t.Helper()
	current, folder := t.TempDir(), newPreviousFolder(root)
	return func() previousSource {
		t.Helper()
		before := workflowFiles(t, root)
		got, err := readPreviousParts(current, []PreviousFolder{folder})
		if err != nil || len(got) != 1 {
			t.Fatalf("чтение части: %v", err)
		}
		checkChanges(t, "предыдущий проект", before, root)
		checkChanges(t, "новый проект", nil, current)
		return got[0]
	}
}

const previousSparePath = "heroes/other.png"

// previousSpare добавляет к фикстуре доступный вид, с которого автор снял
// выбор в кастинге. Описание и выбранный вид остаются прежними.
func previousSpare(t *testing.T, root string, other []byte) {
	t.Helper()
	manifest := adviceInputObject(t, root, "source/manifest.json")
	ref := manifest["references"].([]any)[0].(map[string]any)
	ref["files"] = append(ref["files"].([]any), map[string]any{
		"path": previousSparePath, "sha256": digestText(other), "view": "full", "note": "Другой ракурс",
	})
	adviceInputWrite(t, root, "source/manifest.json", manifest)
	if err := projectfs.WriteFile(filepath.Join(root, "source", previousSparePath), other, 0600); err != nil {
		t.Fatal(err)
	}
}

// TestStoryPreviousPartsImages отделяет выбранный вид от остальных файлов
// того же референса. У двух частей совпадают пути, коды и имена персонажей.
func TestStoryPreviousPartsImages(t *testing.T) {
	root, second := sampleProject(t), sampleProject(t)
	read := previousReader(t, root)
	const selected = "heroes/mira.png"
	path := func(name string) string { return filepath.Join(root, "source", name) }
	other, err := os.ReadFile(path("heroes/lev.png"))
	if err != nil {
		t.Fatal(err)
	}
	initial := read()
	first := dynvalue.GetPath(initial.Materials, "castImages", "0")
	if len(arrayItems(initial.Materials.Value("castImages"))) != 4 || dynvalue.Get(first, "entity") != "mira" ||
		dynvalue.Get(first, "path") != selected || dynvalue.Get(first, "view") != "full" {
		t.Fatal("потерян выбор карточки", dynvalue.Stringify(first))
	}
	if dynvalue.Get(first, "digest") == dynvalue.Undefined {
		t.Fatal("в снимке нет отпечатка оригинала")
	}

	previousSpare(t, root, other)
	if got := read(); got.Digest != initial.Digest || strings.Contains(dynvalue.Stringify(got.Materials), previousSparePath) {
		t.Fatal("лишний вид из описи попал в снимок")
	}
	if err := os.Remove(path(previousSparePath)); err != nil {
		t.Fatal(err)
	}
	if read().Digest != initial.Digest {
		t.Fatal("исчезновение невыбранного вида изменило снимок")
	}

	// При переносе файлов поверх существующей папки опись может остаться
	// прежней. Сверяем фактические байты, включая одинаковый путь во второй части.
	if err := projectfs.WriteFile(path(selected), other, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readPreviousParts(t.TempDir(), []PreviousFolder{newPreviousFolder(root), newPreviousFolder(second)})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Digest == initial.Digest || got[1].Digest != initial.Digest ||
		dynvalue.GetPath(got[0].Materials, "castImages", "0", "digest") != digestText(other) ||
		dynvalue.GetPath(got[1].Materials, "castImages", "0", "digest") != dynvalue.Get(first, "digest") {
		t.Fatal("замена по прежнему пути потеряна или затронула другую часть")
	}
	for _, data := range [][]byte{[]byte("повреждено"), nil} {
		if data == nil {
			err = os.Remove(path(selected))
		} else {
			err = projectfs.WriteFile(path(selected), data, 0600)
		}
		if err != nil {
			t.Fatal(err)
		}
		before := workflowFiles(t, root)
		got, err := readPreviousParts(t.TempDir(), []PreviousFolder{newPreviousFolder(second), newPreviousFolder(root)})
		if err == nil || len(got) != 0 || !strings.Contains(err.Error(), "№2") || !strings.Contains(err.Error(), selected) {
			t.Fatal("нет адресной причины отказа", err)
		}
		checkChanges(t, "отказ чтения изображения", before, root)
	}
}

// TestStoryPreviousPartsSelection проверяет сохранённый выбор через тот же
// расчёт последствий и публикацию, которыми пользуется редактор кастинга.
func TestStoryPreviousPartsSelection(t *testing.T) {
	root := sampleProject(t)
	other, err := os.ReadFile(filepath.Join(root, "source/heroes/lev.png"))
	if err != nil {
		t.Fatal(err)
	}
	current := earlyStoryProject(t)
	saveStorySources(t, current)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	if err := w.savePreviousFolders(current, []PreviousFolder{newPreviousFolder(root)}); err != nil {
		t.Fatal(err)
	}
	read := func() *storySnapshot { return captureStory(t, w, current, root) }
	before := read()
	previousSpare(t, root, other)
	if !before.matches(read()) {
		t.Fatal("невыбранный вид изменил снимок")
	}
	document := cast.Read(root).Value
	card := dynvalue.GetPath(document, "entities", "1").(*dynvalue.Object)
	card.Set("images", stringArray([]string{previousSparePath}))
	saveCastDraft(t, w, root, document)
	selected := read()
	after := selected.previous[0]
	if before.matches(selected) || after.Digest == before.previous[0].Digest || len(arrayItems(after.Materials.Value("castImages"))) != 4 ||
		dynvalue.GetPath(after.Materials, "castImages", "0", "path") != previousSparePath ||
		dynvalue.GetPath(after.Materials, "castImages", "0", "note") != "Другой ракурс" {
		t.Fatal("снимок не отражает выбор другого вида")
	}
	// При копировании поверх папки оригинал может смениться без правки описи.
	original, err := os.ReadFile(filepath.Join(root, "source/heroes/mira.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "source", previousSparePath), original, 0600); err != nil {
		t.Fatal(err)
	}
	if selected.matches(read()) {
		t.Fatal("не замечена замена выбранного изображения по прежнему пути")
	}
}

// TestStoryPreviousPartsIndependentOfProduction проверяет, что утверждение сохранённых
// кастинга и частей без правок не меняет основу продолжения. В образце уже
// есть принятые планы, сведения об их производстве в историю не входят.
func TestStoryPreviousPartsIndependentOfProduction(t *testing.T) {
	root := sampleProject(t)
	read := previousReader(t, root)
	before := read()
	revisionRunner(t, root)
	after := read()
	if after.Digest != before.Digest {
		t.Error("утверждение без правок изменило снимок истории")
	}
	if after.Materials.Has("shotKits") || after.Materials.Has("scenarioStatus") {
		t.Error("в историю попали сведения о производстве предыдущей части")
	}
}
