package tools_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/shotworkflow"
	"songframe/internal/tools"
)

// TestShotWorkflowProfileLazy подтверждает прежний вход без профиля: show и check
// работают при недоступном resolver tools.LocalDir. Лишь park нуждается в журнале.
func TestShotWorkflowProfileLazy(t *testing.T) {
	base, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "project")
	if err := os.CopyFS(root, os.DirFS(filepath.Join(base, "checks-base", "project"))); err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(root, "plan", "batches", "M02-attempt-01")
	if out := shotworkflow.Run(root, []string{"init", "M02", "--dir", directory, "--mode", "shot"}); out.Code != 0 {
		t.Fatalf("подготовка: %s%s", out.Stdout, out.Stderr)
	}
	original, calls := tools.LocalDir, 0
	tools.LocalDir = func() (string, error) {
		calls++
		return "", errors.New("профиль недоступен")
	}
	t.Cleanup(func() { tools.LocalDir = original })
	for _, action := range []string{"show", "check"} {
		out, err := tools.Run(root, "shot_workflow", []string{action, "--dir", directory})
		if err != nil || out.Code == nil || *out.Code != 0 {
			t.Fatalf("%s без профиля: %s, %v", action, out.Stderr, err)
		}
	}
	if calls != 0 {
		t.Fatalf("чтение пакета потребовало профиль %d раз", calls)
	}
}
