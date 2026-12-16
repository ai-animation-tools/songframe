package scenarioworkflow

import (
	"bytes"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenesave"
)

// previousReader повторно читает один источник и проверяет оба дерева, включая
// утверждения и ожидающие предложения, после каждого успешного чтения.
func previousReader(t *testing.T, root string) func() previousSource {
	t.Helper()
	current, folder := t.TempDir(), newPreviousFolder(root)
	return func() previousSource {
		t.Helper()
		before := workflowFiles(t, root)
		got, err := readPreviousParts(current, []previousFolder{folder})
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
	revisionRunner(t, root)
	revisionRunner(t, second)
	read := previousReader(t, root)
	const selected = "heroes/mira.png"
	path := func(name string) string { return filepath.Join(root, "source", name) }
	other, err := os.ReadFile(path("heroes/lev.png"))
	if err != nil {
		t.Fatal(err)
	}
	initial := read()
	first := dynvalue.GetPath(initial.Materials, "castImages", "0")
	if len(initial.Images) != 4 || dynvalue.Get(first, "entity") != "mira" ||
		dynvalue.Get(first, "path") != selected || dynvalue.Get(first, "view") != "full" {
		t.Fatal("потерян выбор карточки", dynvalue.Stringify(first))
	}
	if _, err := jpeg.Decode(bytes.NewReader(initial.Images[selected])); err != nil {
		t.Fatal("снимок не содержит JPEG-копию", err)
	}

	previousSpare(t, root, other)
	if got := read(); got.Digest != initial.Digest || got.Images[previousSparePath] != nil {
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
	got, err := readPreviousParts(t.TempDir(), []previousFolder{newPreviousFolder(root), newPreviousFolder(second)})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Digest == initial.Digest || got[1].Digest != initial.Digest ||
		!bytes.Equal(got[0].Images[selected], initial.Images["heroes/lev.png"]) ||
		!bytes.Equal(got[1].Images[selected], initial.Images[selected]) {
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
		got, err := readPreviousParts(t.TempDir(), []previousFolder{newPreviousFolder(second), newPreviousFolder(root)})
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
	previousSpare(t, root, other)
	workflow, _ := revisionRunner(t, root)
	read := previousReader(t, root)
	before := read()
	document := cast.Read(root).Value
	card := dynvalue.GetPath(document, "entities", "1").(*dynvalue.Object)
	card.Set("images", stringArray([]string{previousSparePath}))
	saver := scenesave.Saver{Journal: scenarioapply.NewStore(workflow.options.LocalDir)}
	impact, err := saver.CastSaveImpact(root, document)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saver.SaveCastKeeping(root, document, nil, impact.ProductionVersion); err != nil {
		t.Fatal(err)
	}
	after := read()
	if after.Digest == before.Digest || len(after.Images) != 4 || after.Images[previousSparePath] == nil || after.Images["heroes/mira.png"] != nil ||
		dynvalue.GetPath(after.Materials, "castImages", "0", "note") != "Другой ракурс" ||
		dynvalue.GetPath(after.Materials, "scenarioStatus", "matchesApprovedCast") != false {
		t.Fatal("снятый выбор остался в снимке или не замечена правка кастинга")
	}
}

// TestStoryPreviousPartsAcceptance меняет направление двух частей. Для M01
// автор выбирает пересъёмку, для M02 сохраняет приёмку. Последующее
// утверждение всего сценария не должно отменять этот выбор.
func TestStoryPreviousPartsAcceptance(t *testing.T) {
	root := sampleProject(t)
	read := previousReader(t, root)
	initial := read()
	if dynvalue.GetPath(initial.Materials, "scenarioStatus", "hasScenesApproval") != false ||
		dynvalue.GetPath(initial.Materials, "shotKits", "M01", "status") != "completed" ||
		dynvalue.GetPath(initial.Materials, "shotKits", "M01", "matchesStaging") != true ||
		dynvalue.GetPath(initial.Materials, "shotKits", "M03") != dynvalue.Undefined {
		t.Fatal("смешаны отсутствие утверждения и приёмка комплектов")
	}
	workflow, _ := revisionRunner(t, root)
	approved := read()
	if initial.Digest == approved.Digest || dynvalue.GetPath(approved.Materials, "scenarioStatus", "hasTreatmentApproval") != true {
		t.Fatal("не замечено утверждение пары")
	}
	saver := scenesave.Saver{Journal: scenarioapply.NewStore(workflow.options.LocalDir)}
	doc := revisionScenes(t, root)
	const direction = "Свет гаснет по всему берегу."
	dynvalue.GetPath(doc, "sequences", "0").(*dynvalue.Object).Set("direction", direction)
	dynvalue.GetPath(doc, "sequences", "1").(*dynvalue.Object).Set("direction", "Остаётся только свет звёзд.")
	impact, err := saver.SaveImpact(root, doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saver.SaveScenesKeeping(root, doc, []string{"M02"}, impact.ProductionVersion); err != nil {
		t.Fatal(err)
	}
	changed := read()
	if dynvalue.GetPath(changed.Materials, "scenarioStatus", "matchesApprovedParts") != false {
		t.Fatal("не замечена правка частей")
	}
	if _, err := workflow.ApproveCurrent(root); err != nil {
		t.Fatal(err)
	}
	review := read()
	if dynvalue.GetPath(review.Materials, "scenarioStatus", "reviewRequested") != true {
		t.Fatal("потеряно требование пересмотра")
	}
	if _, err := workflow.ApproveScenes(root); err != nil {
		t.Fatal(err)
	}
	final := read()
	if dynvalue.GetPath(final.Materials, "scenarioStatus", "matchesApprovedDocument") != true ||
		dynvalue.GetPath(final.Materials, "scenarioStatus", "reviewRequested") != false {
		t.Fatal("не замечено утверждение планов")
	}
	for _, source := range []previousSource{changed, review, final} {
		kits := source.Materials.Value("shotKits")
		if dynvalue.GetPath(source.Materials, "scenes", "sequences", "0", "direction") != direction ||
			dynvalue.GetPath(kits, "M01", "status") != "stale" || dynvalue.GetPath(kits, "M01", "reason") != "scene_changed" ||
			dynvalue.GetPath(kits, "M01", "matchesStaging") != false || dynvalue.GetPath(kits, "M02", "status") != "completed" ||
			dynvalue.GetPath(kits, "M02", "matchesStaging") != true {
			t.Fatal("новая постановка подменила сведения о приёмке", dynvalue.Stringify(kits))
		}
	}
}

// TestStoryPreviousPartsMissingReceipt моделирует неполную копию проекта:
// комплект без записи приёмки сам по себе не доказывает смену постановки.
func TestStoryPreviousPartsMissingReceipt(t *testing.T) {
	root := sampleProject(t)
	if err := os.Remove(filepath.Join(root, "plan/production-status.json")); err != nil {
		t.Fatal(err)
	}
	source := previousReader(t, root)()
	kit := dynvalue.GetPath(source.Materials, "shotKits", "M01")
	if dynvalue.Get(kit, "status") != "stale" || dynvalue.Get(kit, "matchesStaging") != dynvalue.Undefined ||
		dynvalue.Get(kit, "reason") == "scene_changed" {
		t.Fatal("без квитанции сделан вывод о постановке")
	}
}
