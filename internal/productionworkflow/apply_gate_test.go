package productionworkflow

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/projectfs"
)

// TestProposalJournalBlocksUntilRecovered оставляет неудачный откат в том же сеансе:
// шлюз запрещает новые записи, повторное открытие возвращает резерв и снимает запрет.
func TestProposalJournalBlocksUntilRecovered(t *testing.T) {
	local, project := t.TempDir(), t.TempDir()
	target := filepath.Join(project, "plan", "batches", "M01-attempt-01")
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(project, "plan", "project.json")
	put(marker, `{"name":"Проверка"}`)
	put(filepath.Join(target, "workflow.json"), `{}`)
	put(filepath.Join(target, "description.md"), "до")
	RegisterApplyWriteCheck(local)
	t.Cleanup(func() { projectfs.SetWriteCheck("production-apply", nil) })
	err := applyPackage(local, project, target, func() error {
		if err := projectfs.CheckWrite(project); err != nil {
			t.Fatalf("живой писатель заблокирован: %v", err)
		}
		put(filepath.Join(target, "description.md"), "после")
		if err := os.Remove(marker); err != nil {
			t.Fatal(err)
		}
		return errors.New("сбой применения")
	})
	if err == nil {
		t.Fatal("нет отказа отката")
	}
	if err := projectfs.CheckWrite(project); err == nil {
		t.Fatal("оставшийся журнал не закрыл запись")
	}
	other := t.TempDir()
	if err := projectfs.CheckWrite(other); err != nil {
		t.Fatalf("заблокирован другой проект: %v", err)
	}
	if err := RecoverProject(local, other); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(target, "description.md")); string(data) != "после" {
		t.Fatal("восстановление другого проекта изменило пакет")
	}
	put(marker, `{"name":"Проверка"}`)
	if err := RecoverProject(local, project); err != nil {
		t.Fatal(err)
	}
	if err := projectfs.CheckWrite(project); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(target, "description.md")); string(data) != "до" {
		t.Fatal("резерв не восстановлен")
	}
}

// TestProposalJournalGateRejectsMalformedOwner сохраняет непригодный журнал до разбора,
// не приписывая читаемого владельца другому проекту.
func TestProposalJournalGateRejectsMalformedOwner(t *testing.T) {
	local, project := t.TempDir(), t.TempDir()
	target := filepath.Join(project, "plan", "batches", "M01-attempt-01")
	directory := journalDirectory(local, project, target)
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "pending.json")
	if err := os.WriteFile(path, []byte(`{"project":`+`"`+project+`","schemaVersion":0}`), 0600); err != nil {
		t.Fatal(err)
	}
	if len(ApplyWriteProblems(local, project)) == 0 {
		t.Fatal("непригодный журнал разрешил запись")
	}
	if len(ApplyWriteProblems(local, t.TempDir())) != 0 {
		t.Fatal("чужой непригодный журнал блокирует проект")
	}
	if err := RecoverProject(local, project); err == nil {
		t.Fatal("нет диагностики непригодного журнала")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("журнал потерян")
	}
}
