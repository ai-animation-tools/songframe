package production_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/production"
)

// TestKeepAcceptedForScene — принятый план, ставший «постановка изменена» после правки формулировки,
// возвращается в «Готово» одной операцией: меняется только принятый отпечаток в
// plan/production-status.json, прочие файлы проекта и поля статуса остаются байт в байт.
func TestKeepAcceptedForScene(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "Проект клипа")
	copyTree(t, filepath.Join("..", "..", "testdata", "golden", "checks-base", "project"), project)
	service := production.New(production.Options{Jobs: jobs.New(filepath.Join(root, "jobs"), jobs.Options{SkipRestore: true})})
	state := func(shot string) (string, string) {
		t.Helper()
		view, err := production.ViewProduction(project)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range view.Shots {
			if item.ID == shot {
				code := ""
				if item.StaleCode != nil {
					code = *item.StaleCode
				}
				return item.State, code
			}
		}
		t.Fatalf("нет плана %s", shot)
		return "", ""
	}
	if got, _ := state("M01"); got != production.StateCompleted {
		t.Fatalf("M01 до правки: %s", got)
	}
	if err := service.KeepAcceptedForScene(project, "M01"); err == nil {
		t.Fatal("отпечаток переписан у плана с неизменной постановкой")
	}

	// Уточнение формулировки «Действия» под снятый ролик делает принятый план устаревшим.
	scenesPath := filepath.Join(project, "plan", "scenes.json")
	scenes, err := os.ReadFile(scenesPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(scenes), `"action": "`, `"action": "Уточнено под снятый ролик. `, 1)
	if edited == string(scenes) {
		t.Fatal("в образце нет поля action")
	}
	if err := os.WriteFile(scenesPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, code := state("M01"); got != production.StateStale || code != "scene_changed" {
		t.Fatalf("M01 после правки: %s %q", got, code)
	}
	statusPath := filepath.Join(project, "plan", "production-status.json")
	statusBefore, err := os.ReadFile(statusPath)
	if err != nil {
		t.Fatal(err)
	}
	// Дерево проекта без файла принятия: оно не должно измениться.
	treeWithout := func() string {
		t.Helper()
		data, err := os.ReadFile(statusPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(statusPath); err != nil {
			t.Fatal(err)
		}
		digest, err := golden.TreeDigest(project)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(statusPath, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return digest
	}
	before := treeWithout()

	for _, shot := range []string{"M03", "../M01"} {
		if err := service.KeepAcceptedForScene(project, shot); err == nil {
			t.Fatalf("%s без принятого комплекта оставлен", shot)
		}
	}
	if err := service.KeepAcceptedForScene(project, "M01"); err != nil {
		t.Fatal(err)
	}
	if got, _ := state("M01"); got != production.StateCompleted {
		t.Fatalf("M01 после подтверждения: %s", got)
	}
	if after := treeWithout(); after != before {
		t.Fatal("кроме файла принятия изменились другие файлы проекта")
	}
	statusAfter, err := os.ReadFile(statusPath)
	if err != nil {
		t.Fatal(err)
	}
	// Отпечаток M02 и прочие поля статуса не тронуты; изменился только отпечаток M01.
	for _, kept := range []string{`"current_animatic": "plan/animatic/latest/manifest.json"`, `"current_animatic_status": "review"`, `"277499fd8f9387443cb75cc72ad2d0e2fb47afcca1d50ba9911c40c4f67c841d"`} {
		if !strings.Contains(string(statusAfter), kept) {
			t.Fatalf("статус потерял %s: %s", kept, statusAfter)
		}
	}
	if string(statusAfter) == string(statusBefore) || strings.Contains(string(statusAfter), "a6cb3fb499ac2caf1589f2ecd4127504a1a9d766598493d9a61547a3fe720366") {
		t.Fatalf("отпечаток M01 не переписан: %s", statusAfter)
	}
	if err := service.KeepAcceptedForScene(project, "M01"); err == nil {
		t.Fatal("повторное подтверждение принятого плана")
	}
}
