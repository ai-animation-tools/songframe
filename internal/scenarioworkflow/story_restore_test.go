package scenarioworkflow

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/process"
	"songframe/internal/projectgit"
)

// initStoryHistory отделяет точки временного клипа от настроек и авторства пользователя.
func initStoryHistory(t *testing.T, root string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git не установлен")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, key := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(key+"_NAME", "Тест")
		t.Setenv(key+"_EMAIL", "test@example.invalid")
	}
	if _, err := process.Run(t.Context(), process.Command{Path: "git", Args: []string{"init", "-q"}, Dir: root}); err != nil {
		t.Fatal(err)
	}
}

// TestStoryRestore переносит обе точки вместе с проектом. Повторный опрос
// должен увидеть утверждения именно выбранной точки без достройки сюжета.
func TestStoryRestore(t *testing.T) {
	root := sampleProject(t)
	initStoryHistory(t, root)
	w, _ := revisionRunner(t, root)
	ctx := t.Context()
	save := func(title string) string {
		t.Helper()
		s, err := projectgit.Save(ctx, root, title)
		if err != nil || s.Head == nil {
			t.Fatal(title, err)
		}
		return s.Head.ID
	}
	before := workflowFiles(t, root)
	first := save("Пара без сюжета")
	saveOutline(t, w, root, revisionScenes(t, root).Value("logline").(string), "Друг зажигает фонарь.")
	bindFriend(t, w, root, "lev")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	second := save("Утверждён сюжет")
	after := workflowFiles(t, root)
	moved := filepath.Join(t.TempDir(), "Новая папка 夜")
	if err := os.CopyFS(moved, os.DirFS(root)); err != nil {
		t.Fatal(err)
	}
	w = New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	check := func(want map[string][]byte, story bool) {
		t.Helper()
		files := workflowFiles(t, moved)
		for _, file := range []string{"plan/scenes.json", StatePath} {
			if !bytes.Equal(files[file], want[file]) {
				t.Fatal("не восстановлен", file)
			}
		}
		for path, data := range before {
			if path == "plan/production-status.json" || strings.HasSuffix(path, "/workflow.json") || strings.HasSuffix(path, "/original.mp4") {
				if !bytes.Equal(files[path], data) {
					t.Fatal("возврат изменил производство", path)
				}
			}
		}
		v, err := New(w.options).View(moved)
		approved := v.CastStage != nil && v.CastStage.StoryApproved && v.CastStage.Approved
		if err != nil || !v.TreatmentApproved || !v.CanStartScenes || revisionScenes(t, moved).Has("story") != story || approved != story {
			t.Fatal("открытие", story, err, v.Problems)
		}
		checkChanges(t, "опрос", files, moved)
	}
	check(after, true)
	for _, point := range []string{first, second} {
		diff, err := projectgit.CompareScenario(ctx, moved, point)
		if err != nil || diff.Missing || len(diff.Shots)+len(diff.Removed) != 0 {
			t.Fatal(diff, err)
		}
		result, err := projectgit.Restore(ctx, moved, point, projectgit.SectionScenario)
		if err != nil || result.ViewsError != "" {
			t.Fatal(err, result.ViewsError)
		}
		if point == first {
			check(before, false)
		} else {
			check(after, true)
		}
	}
}

// TestStoryCompareDirection воспроизводит ответ агента с пробелами вокруг
// описания части. После утверждения меняется только словесный сюжет.
func TestStoryCompareDirection(t *testing.T) {
	w, root, _, template := planProject(t)
	if _, err := w.Start(StartInput{Project: root, Pass: "scenes"}); err != nil {
		t.Fatal(err)
	}
	reply := planAnswer(t, w.options.Agents.(*fakeAgents).inputs[0], template)
	dynvalue.GetPath(reply, "scenes", "sequences", "0").(*dynvalue.Object).Set("direction", "  Свет у окна.  ")
	p := completeProposal(t, w, root, dynvalue.Stringify(reply))
	if _, err := w.Apply(root, p.ID); err != nil {
		t.Fatal(err)
	}
	initStoryHistory(t, root)
	point, err := projectgit.Save(t.Context(), root, "Постановка")
	if err != nil || point.Head == nil {
		t.Fatal(err)
	}
	if _, err := w.ApproveStory(StoryEdit{Project: root, Logline: "Утро", Outline: []byte(`{"summary":"Рассвет","episodes":[{"id":"A","music":"Припев","action":"Светает.","needs":["друг"]}],"questions":[]}`)}); err != nil {
		t.Fatal(err)
	}
	if dynvalue.GetPath(revisionScenes(t, root), "sequences", "0", "direction") != "  Свет у окна.  " {
		t.Fatal("описание изменилось")
	}
	diff, err := projectgit.CompareScenario(t.Context(), root, point.Head.ID)
	if err != nil || diff.Missing || len(diff.Shots)+len(diff.Removed) != 0 {
		t.Fatal(diff, err)
	}

	// Обычное сохранение черновика обрезает пробелы. Теперь при возврате
	// изменится направление первой части, а вместе с ним и отпечаток M01.
	saveStoryDraft(t, w, root, revisionScenes(t, root))
	diff, err = projectgit.CompareScenario(t.Context(), root, point.Head.ID)
	if err != nil || len(diff.Shots) != 1 || diff.Shots[0].ID != "M01" {
		t.Fatal(diff, err)
	}
}
