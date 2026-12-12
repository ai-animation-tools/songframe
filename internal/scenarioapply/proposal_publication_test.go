package scenarioapply

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/projectfs"
)

// proposalPublication готовит сцены, готовое предложение и прежние отметки утверждения,
// проверки и производства. Неизвестные поля, null и форматирование намеренно входят в байты:
// журнал не должен пересобирать JSON ни при публикации, ни при восстановлении.
func proposalPublication(t *testing.T) (string, []Change) {
	t.Helper()
	project := newProject(t)
	files := []struct {
		path, before, next string
	}{
		{"plan/scenes.json", "{\n  \"scenes\": [{\"id\":\"M01\",\"description\":\"Прежде\",\"extension\":null}],\n  \"modelExtra\": {\"source\":null}\n}\n", "{\n  \"scenes\": [{\"id\":\"M01\",\"description\":\"После\",\"extension\":null}],\n  \"modelExtra\": {\"source\":null}\n}\n"},
		{"plan/scenario-workflow.json", `{"approved":false, "modelExtra":{"note":null}}` + "\n", `{"approved":true, "modelExtra":{"note":null}}` + "\n"},
		{"plan/batches/proposals/scenario.json", `{"id":"proposal-01", "status":"ready", "response":{"extra":null}}` + "\n", `{"id":"proposal-01", "status":"applied", "response":{"extra":null}}` + "\n"},
		{"plan/scenario-check.json", `{"status":"ready", "issues":[{"id":"I01","status":"open","extra":null}], "modelExtra":null}` + "\n", `{"status":"ready", "issues":[{"id":"I01","status":"fixed","extra":null}], "modelExtra":null}` + "\n"},
		{"plan/production-status.json", `{"shots":{"M01":{"scenarioSha":"before","keep":true,"extra":null}}, "modelExtra":null}` + "\n", `{"shots":{"M01":{"scenarioSha":"after","keep":true,"extra":null}}, "modelExtra":null}` + "\n"},
		{"plan/batches/shot-01/workflow.json", `{"stage":"description_ready", "scenarioSha":"before", "modelExtra":{"value":null}}` + "\n", `{"stage":"description_ready", "scenarioSha":"after", "modelExtra":{"value":null}}` + "\n"},
		{"plan/awaiting/shot-02/workflow.json", `{"stage":"accepted", "scenarioSha":"before", "modelExtra":{"value":null}}` + "\n", `{"stage":"accepted", "scenarioSha":"after", "modelExtra":{"value":null}}` + "\n"},
	}
	changes := make([]Change, 0, len(files))
	for _, file := range files {
		path := filepath.Join(project, filepath.FromSlash(file.path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(file.before), 0o640); err != nil {
			t.Fatal(err)
		}
		changes = append(changes, Change{Path: file.path, Next: []byte(file.next)})
	}
	return project, changes
}

// TestProposalPublicationAllowedTargets ограничивает публикацию каноническими документами
// и рабочими записями известных видов. Файлы кандидатов и чужие служебные записи запрещены.
func TestProposalPublicationAllowedTargets(t *testing.T) {
	for _, path := range []string{
		"plan/scenario-workflow.json", "plan/batches/proposals/scenario.json",
		"plan/batches/proposals/M03.json", "plan/batches/proposals/M03.2.json",
		"plan/scenario-check.json", "plan/production-status.json",
		"plan/batches/shot-01/workflow.json", "plan/awaiting/shot-02/workflow.json",
	} {
		if !AllowedTarget(path) {
			t.Errorf("метаданные публикации запрещены: %s", path)
		}
	}
	for _, path := range []string{
		"plan/batches/proposals/workflow.json", "plan/awaiting/proposals/workflow.json",
		"plan/batches/proposals/M03/image.png", "plan/awaiting/proposals/M03.json",
		"plan/batches/proposals/other.json", "plan/scenario-workflow.json/child",
		"plan/batches/shot-01/request.json", "plan/batches/shot-01/nested/workflow.json",
		"plan/awaiting/shot-02/workflow.json/child", "plan/batches/../workflow.json",
		"plan/project.json", "plan/other/workflow.json",
	} {
		if AllowedTarget(path) {
			t.Errorf("лишний путь разрешён: %s", path)
		}
	}
}

// TestProposalPublicationCommitsScenesAndMetadata публикует единым журналом сцены и все
// отметки, сохраняя неизвестные поля, null и права побайтовой сверкой полного дерева проекта.
func TestProposalPublicationCommitsScenesAndMetadata(t *testing.T) {
	project, changes := proposalPublication(t)
	store := newStore(t)
	expected := tree(t, project)
	for _, change := range changes {
		expected[change.Path] = os.FileMode(0o640).String() + " " + string(change.Next)
	}
	if err := store.Publish(project, changes); err != nil {
		t.Fatal(err)
	}
	assertTree(t, expected, tree(t, project))
	if store.Pending(project) || len(store.WriteProblems(project)) != 0 {
		t.Fatal("успешная публикация оставила запрет записи")
	}
	if _, err := os.Stat(store.directory(project)); !os.IsNotExist(err) {
		t.Fatalf("журнал и резервы не убраны: %v", err)
	}
}

// TestProposalPublicationMetadataFailuresRollBackScenes ломает каждую замену метаданных
// после сцен: готовое предложение, старые утверждения и отчёты должны вернуться вместе со сценами.
func TestProposalPublicationMetadataFailuresRollBackScenes(t *testing.T) {
	_, changes := proposalPublication(t)
	for index := 1; index < len(changes); index++ {
		t.Run(changes[index].Path, func(t *testing.T) {
			project, changes := proposalPublication(t)
			store := newStore(t)
			before := tree(t, project)
			failOn(t, index+1, false)
			if err := store.Publish(project, changes); err == nil || !strings.Contains(err.Error(), "диск переполнен") {
				t.Fatalf("сбой метаданных не обнаружен: %v", err)
			}
			assertTree(t, before, tree(t, project))
			if store.Pending(project) || len(store.WriteProblems(project)) != 0 {
				t.Fatal("полный откат оставил запрет записи")
			}
		})
	}
}

// TestProposalPublicationStickyFailureRecoversAllMetadata сохраняет журнал версии 1 при
// неудачном откате; новое хранилище восстанавливает сцены, предложение и все метаданные из резервов.
func TestProposalPublicationStickyFailureRecoversAllMetadata(t *testing.T) {
	project, changes := proposalPublication(t)
	store := newStore(t)
	before := tree(t, project)
	original := replaceFile
	failOn(t, len(changes), true)
	if err := store.Publish(project, changes); err == nil {
		t.Fatal("сбой замены и отката не обнаружен")
	}
	if !store.Pending(project) {
		t.Fatal("незавершённый откат удалил журнал")
	}
	if data, err := os.ReadFile(filepath.Join(project, "plan", "scenes.json")); err != nil || string(data) != string(changes[0].Next) {
		t.Fatalf("сцены не были заменены до сбоя: %s, %v", data, err)
	}
	data, err := os.ReadFile(filepath.Join(store.directory(project), "pending.json"))
	if err != nil {
		t.Fatal(err)
	}
	var record journal
	if err := json.Unmarshal(data, &record); err != nil || record.SchemaVersion != 1 || len(record.Files) != len(changes) {
		t.Fatalf("формат журнала изменён: %s, %v", data, err)
	}
	writeBlocked(t, project)
	if err := projectfs.CheckWrite(project); err == nil {
		t.Fatal("шлюз разрешил запись при неполном откате")
	}
	replaceFile = original
	restarted := NewStore(store.localDir)
	if err := restarted.Recover(project); err != nil {
		t.Fatal(err)
	}
	assertTree(t, before, tree(t, project))
	if restarted.Pending(project) || len(restarted.WriteProblems(project)) != 0 {
		t.Fatal("восстановление не сняло запрет")
	}
	if err := projectfs.CheckWrite(project); err != nil {
		t.Fatalf("шлюз не разрешил запись после восстановления: %v", err)
	}
}
