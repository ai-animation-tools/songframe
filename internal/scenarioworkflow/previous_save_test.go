package scenarioworkflow

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/production"
	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenesave"
	"songframe/internal/store"
)

// savePreviousFolders проверяет путь редактора без правок постановки.
func (w *Workflow) savePreviousFolders(project string, folders []PreviousFolder) error {
	_, err := w.SaveWithPrevious(project, nil, folders, scenesave.ModeProduction, nil, "")
	return err
}

// earlyStoryProject — проект до создания сценария и кастинга, с собственной частотой.
func earlyStoryProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := projectfs.WriteFile(filepath.Join(root, "plan/project.json"), []byte(`{"name":"Новая часть","fps":24}`), 0600); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestStoryPreviousPartsSave проверяет явное сохранение, перестановку
// одноимённых частей и удаление последней ссылки на раннем проекте.
func TestStoryPreviousPartsSave(t *testing.T) {
	root := earlyStoryProject(t)
	a, b := previousProject(t, "Начало", "Китель"), previousProject(t, "Середина", "Плащ")
	before, first, second := workflowFiles(t, root), workflowFiles(t, a), workflowFiles(t, b)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	rows := []PreviousFolder{newPreviousFolder(a), newPreviousFolder(b)}
	sources, err := readPreviousParts(root, rows)
	if err != nil {
		t.Fatal(err)
	}
	want := slices.Clone(rows)
	for i, source := range sources {
		want[i].Part.Title = "Маяк"
		want[i].Part.Snapshot = source.Digest
	}
	save := func() {
		t.Helper()
		if err := w.savePreviousFolders(root, rows); err != nil {
			t.Fatal(err)
		}
		checkEarlyStatus(t, root)
		doc := revisionScenes(t, root)
		got, err := w.PreviousFolders(root, doc)
		if err != nil || !slices.Equal(got, want) || strings.Contains(dynvalue.Stringify(doc), a) || strings.Contains(dynvalue.Stringify(doc), b) {
			t.Fatal("потеряны порядок или происхождение", got, err)
		}
		doc.Delete("story")
		if dynvalue.Stringify(doc) != `{"schema_version":1,"fps":24,"logline":"","sequences":[],"scenes":[]}` {
			t.Fatal(dynvalue.Stringify(doc))
		}
		checkChanges(t, "ранний проект", before, root, "plan/scenes.json")
		rows = got
	}
	save()
	slices.Reverse(rows)
	slices.Reverse(want)
	save()
	rows, want = nil, nil
	save()
	if paths, err := store.NewLocalState(w.options.LocalDir).PreviousFolders(root); err != nil || len(paths) != 0 {
		t.Fatal(paths, err)
	}
	checkChanges(t, "начало", first, a)
	checkChanges(t, "середина", second, b)
}

// TestStoryPreviousPartsProduction сравнивает сами файлы, отпечатки и состояния
// планов. Пустая оценка последствий сама по себе не доказывает сохранность.
func TestStoryPreviousPartsProduction(t *testing.T) {
	for _, test := range []struct{ domain, name, third string }{
		{"status", "mini-complete", production.StateCompleted},
		{"status", "mini-derived-source-changed", production.StateStale},
		{"scenario-scenes", "mini-state-keep", production.StateProgress},
	} {
		t.Run(test.name, func(t *testing.T) {
			var root string
			for _, item := range golden.Load(t, test.domain) {
				if item.Name == test.name {
					root = item.CopyProject(t)
					break
				}
			}
			if root == "" {
				t.Fatal("нет проекта", test.name)
			}
			// В производственных примерах нет идеи и текста. Добавляем их
			// до снимка, чтобы пройти и ручное утверждение сюжета.
			manifest, err := readManifest(root)
			if err != nil {
				t.Fatal(err)
			}
			for key, path := range map[string]string{"idea": "description.md", "lyrics": "text.md"} {
				data := []byte("Вечер на вокзале.\n")
				if err := projectfs.WriteFile(filepath.Join(root, "source", path), data, 0600); err != nil {
					t.Fatal(err)
				}
				manifest.Set(key, agentCutObject("path", path, "sha256", digestText(data)))
			}
			if err := projectfs.WriteFile(filepath.Join(root, "source/manifest.json"), jsonBytes(manifest), 0600); err != nil {
				t.Fatal(err)
			}
			states, err := production.ShotStates(root)
			if err != nil || states["M01"].State != production.StateCompleted || states["M03"].State != test.third {
				t.Fatal(states, err)
			}
			before := workflowFiles(t, root)
			current := revisionScenes(t, root)
			accepted, err := acceptance.Compute(root, current)
			if err != nil || accepted.Problem != nil || len(accepted.Fingerprints) != 3 {
				t.Fatal(accepted, err)
			}
			w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
			folder := newPreviousFolder(previousProject(t, "Начало", "Китель"))
			_, changes, err := scenesave.PreviousPartsChange(root, current, []scenario.PreviousPart{folder.Part})
			if err != nil || len(changes) != 1 || changes[0].Path != "plan/scenes.json" {
				t.Fatal("ожидалась замена только сценария", err)
			}
			draft, err := dynvalue.Parse(changes[0].Next)
			if err != nil {
				t.Fatal(err)
			}
			if impact, err := scenesave.SaveImpact(root, draft); err != nil || len(impact.Shots) != 0 {
				t.Fatal(impact, err)
			}
			if err := w.savePreviousFolders(root, []PreviousFolder{folder}); err != nil {
				t.Fatal(err)
			}
			checkChanges(t, "производство", before, root, "plan/scenes.json")
			saved := revisionScenes(t, root)
			if dynvalue.GetPath(saved, "story", "previousParts", "0", "id") != folder.Part.ID {
				t.Fatal("список не записан")
			}
			checkProduction := func() {
				t.Helper()
				doc := revisionScenes(t, root)
				after, err := acceptance.Compute(root, doc)
				if err != nil || !reflect.DeepEqual(accepted, after) {
					t.Fatal(after, err)
				}
				if got, err := production.ShotStates(root); err != nil || !reflect.DeepEqual(states, got) {
					t.Fatal(got, err)
				}
			}
			checkProduction()
			reply, err := dynvalue.Parse([]byte(nightStory))
			if err != nil {
				t.Fatal(err)
			}
			edit := StoryEdit{Project: root, Logline: "Последний рейс", Outline: dynvalue.Raw(dynvalue.Get(reply, "outline"))}
			if _, err := w.ApproveStory(edit); err != nil {
				t.Fatal(err)
			}
			checkChanges(t, "утверждение сюжета", before, root, "plan/scenes.json", StatePath)
			checkStoryApproval(t, w, root, true, folder.Path)
			checkProduction()
		})
	}
}

// TestStoryPreviousPartsApproval проверяет, что после добавления предыдущего
// клипа кастинг и части остаются утверждёнными, а те же планы — принятыми.
func TestStoryPreviousPartsApproval(t *testing.T) {
	root := sampleProject(t)
	w, _ := revisionRunner(t, root)
	before := workflowFiles(t, root)
	if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(previousProject(t, "Начало", "Китель"))}); err != nil {
		t.Fatal(err)
	}
	view, err := w.View(root)
	if err != nil || !view.TreatmentApproved || view.ScenesNeedReview || !slices.Equal(view.AcceptedShots, []string{"M01", "M02"}) {
		t.Fatal(view, err)
	}
	checkChanges(t, "утверждение и приёмка", before, root, "plan/scenes.json")
}

// TestStoryPreviousPartsWriteFailure снимает право записи в каталог,
// куда приложение должно положить временный файл перед заменой.
func TestStoryPreviousPartsWriteFailure(t *testing.T) {
	for _, target := range []string{"профиль", "проект", "первая запись"} {
		t.Run(target, func(t *testing.T) {
			var root string
			local, agents := t.TempDir(), &fakeAgents{}
			w := New(Options{LocalDir: local, Agents: agents})
			if target == "первая запись" {
				root = earlyStoryProject(t)
			} else {
				root = sampleProject(t)
				if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(previousProject(t, "Первая", "Китель"))}); err != nil {
					t.Fatal(err)
				}
				// Автор получил предложение до изменения списка. Отказ записи
				// должен оставить и предложение, и его основу пригодными.
				if _, err := w.ApproveCurrent(root); err != nil {
					t.Fatal(err)
				}
				view := finishRevision(t, w, agents, root, "M03", revisePatch, nil)
				if view.Proposal.Status != "ready" || view.Proposal.Stale {
					t.Fatal(view.Proposal)
				}
			}
			folders := []PreviousFolder{newPreviousFolder(previousProject(t, "Вторая", "Плащ"))}
			draft := slices.Clone(folders)
			before, profile := workflowFiles(t, root), workflowFiles(t, local)
			dir := filepath.Join(root, "plan")
			if target == "профиль" {
				dir = filepath.Join(local, "previous-parts")
			}
			if err := os.Chmod(dir, 0500); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(dir, 0700)
			if f, err := os.CreateTemp(dir, "probe"); err == nil {
				f.Close()
				t.Skip("среда разрешает запись без права записи в каталог")
			}
			err := w.savePreviousFolders(root, folders)
			if !errors.Is(err, os.ErrPermission) {
				t.Fatalf("ожидался отказ записи в %s: %v", target, err)
			}
			checkChanges(t, "проект", before, root)
			checkChanges(t, "профиль", profile, local)
			if !slices.Equal(folders, draft) || scenarioapply.NewStore(local).Pending(root) {
				t.Fatal("изменён черновик или остался журнал")
			}
			if target != "первая запись" {
				view, err := w.View(root)
				if err != nil || view.Proposal == nil || view.Proposal.Status != "ready" || view.Proposal.Stale {
					t.Fatal(view.Proposal, err)
				}
			}
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := w.savePreviousFolders(root, folders); err != nil {
				t.Fatal(err)
			}
			got, err := w.PreviousFolders(root, revisionScenes(t, root))
			if err != nil || len(got) != 1 || got[0].Path != folders[0].Path {
				t.Fatal(got, err)
			}
		})
	}
}

// TestStoryPreviousPartsInvalid не позволяет заменить повреждённый документ
// ранним сценарием либо потерять корректные строки из-за недоступного источника.
func TestStoryPreviousPartsInvalid(t *testing.T) {
	root := earlyStoryProject(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	folders := []PreviousFolder{newPreviousFolder(previousProject(t, "Начало", "Китель"))}
	refuse := func() {
		t.Helper()
		before, profile := workflowFiles(t, root), workflowFiles(t, w.options.LocalDir)
		if err := w.savePreviousFolders(root, folders); err == nil {
			t.Fatal("ожидался отказ")
		}
		checkChanges(t, "проект", before, root)
		checkChanges(t, "привязки", profile, w.options.LocalDir)
	}
	if err := w.savePreviousFolders(root, folders); err != nil {
		t.Fatal(err)
	}
	folders = append(folders, newPreviousFolder(filepath.Join(t.TempDir(), "Перенесена")))
	refuse()
	folders = folders[:1]
	for _, raw := range []string{"{", "null", `{"schema_version":1,"fps":24,"sequences":[],"scenes":[],"story":null}`} {
		if err := os.WriteFile(filepath.Join(root, "plan/scenes.json"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		refuse()
	}
}

// TestStoryPreviousPartsMixed меняет постановку двух принятых планов
// одновременно со списком. При отказе записи в plan черновик можно повторить.
func TestStoryPreviousPartsMixed(t *testing.T) {
	for _, mode := range []string{scenesave.ModeProduction, scenesave.ModeKeep} {
		t.Run(mode, func(t *testing.T) {
			root := sampleProject(t)
			w, _ := revisionRunner(t, root)
			folders := []PreviousFolder{newPreviousFolder(previousProject(t, "Вечер", "Плащ")), newPreviousFolder(previousProject(t, "Утро", "Китель"))}
			draft := revisionScenes(t, root)
			for _, id := range []string{"M01", "M02"} {
				revisionShot(draft, id).Set("action", "Изменена постановка "+id)
			}
			impact, err := w.PreviousImpact(root, draft, folders)
			if err != nil {
				t.Fatal(err)
			}
			// Производный M05 использует M02 и тоже входит в оценку.
			plain, err := scenesave.SaveImpact(root, draft)
			if err != nil || !reflect.DeepEqual(plain.Shots, impact.Shots) || len(impact.Shots) != 3 ||
				impact.Shots[0].ID != "M01" || !impact.Shots[0].Accepted || impact.Shots[1].ID != "M02" || !impact.Shots[1].Accepted ||
				impact.Shots[2].ID != "M05" || impact.Shots[2].Produced {
				t.Fatal(impact, err)
			}
			before, profile := workflowFiles(t, root), workflowFiles(t, w.options.LocalDir)
			keep := []string{"M02"}
			if mode == scenesave.ModeKeep {
				keep = nil
			}
			save := func(rows []PreviousFolder) (*dynvalue.Object, error) {
				return w.SaveWithPrevious(root, draft, rows, mode, keep, impact.ProductionVersion)
			}
			if _, err := save([]PreviousFolder{folders[1], folders[0]}); err == nil || !strings.Contains(err.Error(), "после оценки") {
				t.Fatal("перестановка после показа последствий", err)
			}
			dir := filepath.Join(root, "plan")
			if err := os.Chmod(dir, 0500); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(dir, 0700)
			if f, err := os.CreateTemp(dir, "probe"); err == nil {
				f.Close()
				t.Skip("среда разрешает запись без права записи в каталог")
			}
			if _, err := save(folders); !errors.Is(err, os.ErrPermission) {
				t.Fatalf("ожидался отказ записи в plan: %v", err)
			}
			checkChanges(t, "проект", before, root)
			checkChanges(t, "профиль", profile, w.options.LocalDir)
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			saved, err := save(folders)
			if err != nil {
				t.Fatal(err)
			}
			doc := revisionScenes(t, root)
			if !dynvalue.DeepStrictEqual(doc, saved) || revisionShot(doc, "M01").Value("action") != "Изменена постановка M01" || revisionShot(doc, "M02").Value("action") != "Изменена постановка M02" {
				t.Fatal("не записана постановка")
			}
			rows, err := w.PreviousFolders(root, doc)
			if err != nil || len(rows) != 2 || rows[0].Path != folders[0].Path || rows[1].Path != folders[1].Path || rows[0].Part.Snapshot == "" {
				t.Fatal(rows, err)
			}
			states, err := production.ShotStates(root)
			first := production.StateStale
			if mode == scenesave.ModeKeep {
				first = production.StateCompleted
			}
			if err != nil || states["M01"].State != first || states["M02"].State != production.StateCompleted {
				t.Fatal(states, err)
			}
		})
	}
}
