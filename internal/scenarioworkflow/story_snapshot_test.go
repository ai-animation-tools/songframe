package scenarioworkflow

import (
	"slices"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/referenceimage"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenesave"
	"songframe/internal/sourceedit"
)

// captureStory проверяет, что сбор материалов не меняет ни один из проектов.
func captureStory(t *testing.T, w *Workflow, root string, parts ...string) *storySnapshot {
	t.Helper()
	for _, path := range append([]string{root}, parts...) {
		defer checkChanges(t, "чтение сюжета", workflowFiles(t, path), path)
	}
	got, err := w.readStorySnapshot(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.previous) != len(parts) {
		t.Fatalf("получено частей: %d, ожидалось: %d", len(got.previous), len(parts))
	}
	return got
}

// TestStorySnapshotTexts меняет по одному полю в форме исходников до создания сценария.
func TestStorySnapshotTexts(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	before := captureStory(t, w, root)
	for _, input := range []sourceedit.Input{
		{Idea: &sourceedit.TextInput{Text: new("Встреча в депо")}},
		{Lyrics: &sourceedit.TextInput{Text: new("[Куплет]\nПоследний вагон")}},
	} {
		if _, err := saver.SaveSources(t.Context(), root, input, ""); err != nil {
			t.Fatal(err)
		}
		after := captureStory(t, w, root)
		if before.sameSources(after) || before.matches(after) || after.current.scenes != nil {
			t.Fatal("правка текста не отражена в снимке или появился сценарий")
		}
		before = after
	}
}

// TestStorySnapshotOrder исправляет порядок двух частей, затем удаляет одну.
func TestStorySnapshotOrder(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	a, b := previousProject(t, "Зима", "Пальто"), previousProject(t, "Лето", "Рубашка")
	save := func(rows []PreviousFolder) *storySnapshot {
		t.Helper()
		if err := w.savePreviousFolders(root, rows); err != nil {
			t.Fatal(err)
		}
		paths := make([]string, len(rows))
		for i, row := range rows {
			paths[i] = row.Path
		}
		return captureStory(t, w, root, paths...)
	}
	first := save([]PreviousFolder{newPreviousFolder(b), newPreviousFolder(a)})
	rows := slices.Clone(first.current.folders)
	slices.Reverse(rows)
	next := save(rows)
	if first.sameSources(next) || first.matches(next) || next.previous[0].Part.ID != rows[0].Part.ID ||
		dynvalue.GetPath(next.previous[0].Materials, "cast", "entities", "0", "appearance") != "Пальто" ||
		dynvalue.GetPath(next.previous[1].Materials, "cast", "entities", "0", "appearance") != "Рубашка" {
		t.Fatal("потерян порядок частей")
	}
	if next.sameSources(save(rows[:1])) {
		t.Fatal("не замечено удаление части")
	}
}

// TestStorySnapshotScenes различает правку предыдущего клипа и правку
// постановки, которую нельзя потерять при записи в текущий проект.
func TestStorySnapshotScenes(t *testing.T) {
	root, part := sampleProject(t), sampleProject(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(part)}); err != nil {
		t.Fatal(err)
	}
	edit := func(path string) {
		t.Helper()
		doc := revisionScenes(t, path)
		revisionShot(doc, "M01").Set("action", "Пассажир закрывает окно.")
		saver := scenesave.Saver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
		impact, err := saver.SaveImpact(path, doc)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := saver.SaveScenesKeeping(path, doc, nil, impact.ProductionVersion); err != nil {
			t.Fatal(err)
		}
	}
	before := captureStory(t, w, root, part)
	edit(root)
	current := captureStory(t, w, root, part)
	if !before.sameSources(current) || before.matches(current) {
		t.Fatal("правка постановки должна менять только основу для записи")
	}
	edit(part)
	changed := captureStory(t, w, root, part)
	if current.sameSources(changed) || current.matches(changed) || current.previous[0].Part != changed.previous[0].Part {
		t.Fatal("не замечена правка предыдущей части или подменён сохранённый снимок")
	}
}
