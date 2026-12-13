package scenesave

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/production"
)

// packageFailure позволяет отличить отказ подменённой записи от другой ошибки
// с тем же текстом и проверить, что нет автоматического повтора.
type packageFailure struct {
	cause   error
	calls   int
	restore func()
}

// failPackageWrites подменяет запись файлов так, что запись workflow.json пакетов падает, как при
// переполненном диске; прежняя запись возвращается по завершении теста.
func failPackageWrites(t *testing.T) *packageFailure {
	t.Helper()
	failure := &packageFailure{cause: errors.New("нет места на диске")}
	original := writeFile
	writeFile = func(path string, data []byte) error {
		if filepath.Base(path) == "workflow.json" {
			failure.calls++
			return failure.cause
		}
		return original(path, data)
	}
	failure.restore = func() { writeFile = original }
	t.Cleanup(failure.restore)
	return failure
}

// readBytes — содержимое файла проекта.
func readBytes(t *testing.T, project, relative string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(relative)))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// assertKeptAccepted — план id принят по текущей постановке, отличной от прежней, а пакет M02 в работе
// перештампован на неё.
func assertKeptAccepted(t *testing.T, project string, before map[string]string, ids ...string) {
	t.Helper()
	accepted := acceptedFingerprints(project)
	for _, id := range ids {
		if now := current(t, project, id); accepted[id] != now || now == before[id] {
			t.Fatalf("%s: принят %q, текущий %q, прежний %q", id, accepted[id], now, before[id])
		}
	}
	if got := packageFingerprint(t, project, "batches/M02-attempt-01"); got != current(t, project, "M02") {
		t.Fatalf("пакет M02 не перештампован: %q", got)
	}
	states, err := production.ShotStates(project)
	if err != nil {
		t.Fatal(err)
	}
	if !states["M02"].Accepted || states["M02"].State != production.StateCompleted {
		t.Fatalf("M02 после сохранения: %+v", states["M02"])
	}
}

// TestCastSaveRetryAfterFailedTransfer: сбой записи при переносе отпечатков оставляет кастинг на диске
// прежним, а повтор того же сохранения доделывает перенос — принятие не теряется.
func TestCastSaveRetryAfterFailedTransfer(t *testing.T) {
	project := castCase(t)
	acceptedBefore := acceptedFingerprints(project)
	castBefore := readBytes(t, project, "plan/cast.json")
	document := readCastDocument(t, project)
	addLamp(document, map[string]any{"condition": "горит"})
	input := castInput(t, document)

	failure := failPackageWrites(t)
	if _, err := SaveCastKeeping(project, dynvalue.DeepClone(input), nil); !errors.Is(err, failure.cause) || failure.calls != 1 {
		t.Fatalf("записей пакета %d, ожидался отказ: %v", failure.calls, err)
	}
	failure.restore()
	if !bytes.Equal(readBytes(t, project, "plan/cast.json"), castBefore) {
		t.Fatal("кастинг записан, хотя перенос отпечатков не завершён")
	}

	if _, err := SaveCastKeeping(project, dynvalue.DeepClone(input), nil); err != nil {
		t.Fatal(err)
	}
	assertKeptAccepted(t, project, acceptedBefore, "M01", "M02")
}

// TestScenesSaveRetryAfterFailedTransfer: то же для сценария с выбором «оставить принятым» — сбой
// переноса не записывает реестр, повтор сохраняет принятие выбранного плана.
func TestScenesSaveRetryAfterFailedTransfer(t *testing.T) {
	project := castCase(t)
	acceptedBefore := acceptedFingerprints(project)
	scenesBefore := readBytes(t, project, "plan/scenes.json")
	var registry map[string]any
	if err := json.Unmarshal(scenesBefore, &registry); err != nil {
		t.Fatal(err)
	}
	changed := false
	for _, scene := range registry["scenes"].([]any) {
		if scene.(map[string]any)["id"] == "M02" {
			scene.(map[string]any)["action"] = dynvalue.ToString(scene.(map[string]any)["action"]) + " Медленно."
			changed = true
		}
	}
	if !changed {
		t.Fatal("нет плана M02")
	}
	input := castInput(t, registry)

	failure := failPackageWrites(t)
	if _, err := SaveScenesKeeping(project, dynvalue.DeepClone(input), []string{"M02"}); !errors.Is(err, failure.cause) || failure.calls != 1 {
		t.Fatalf("записей пакета %d, ожидался отказ: %v", failure.calls, err)
	}
	failure.restore()
	if !bytes.Equal(readBytes(t, project, "plan/scenes.json"), scenesBefore) {
		t.Fatal("сценарий записан, хотя перенос отпечатков не завершён")
	}

	if _, err := SaveScenesKeeping(project, dynvalue.DeepClone(input), []string{"M02"}); err != nil {
		t.Fatal(err)
	}
	assertKeptAccepted(t, project, acceptedBefore, "M02")
}
