package store

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

// TestPreviousFolders проверяет независимые привязки, повторное открытие
// через ссылку и отказ от перезаписи повреждённого профиля.
func TestPreviousFolders(t *testing.T) {
	one, two := t.TempDir(), t.TempDir()
	dir := filepath.Join(t.TempDir(), "Профиль")
	state := NewLocalState(dir)
	if folders, err := state.PreviousFolders(one); err != nil || len(folders) != 0 {
		t.Fatal(folders, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("чтение создало профиль")
	}
	first := map[string]string{"a": filepath.Join(one, "Старый путь")}
	second := map[string]string{"a": t.TempDir()}
	write := func(project string, folders map[string]string) error {
		return state.PublishPreviousFolders(project, folders, func() error { return nil })
	}
	if err := write(one, first); err != nil {
		t.Fatal(err)
	}
	if err := write(two, second); err != nil {
		t.Fatal(err)
	}
	check := func(project string, want map[string]string) {
		t.Helper()
		if got, err := NewLocalState(dir).PreviousFolders(project); err != nil || !maps.Equal(got, want) {
			t.Fatal(got, err)
		}
	}
	check(one, first)
	check(two, second)
	if err := write(one, map[string]string{"a": "relative"}); err == nil {
		t.Fatal("сохранён относительный путь")
	}
	check(one, first)
	t.Run("ссылка", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "Ссылка")
		if err := os.Symlink(one, link); err != nil {
			t.Skip(err)
		}
		check(link, first)
	})
	path, err := state.previousPath(one)
	if err != nil {
		t.Fatal(err)
	}
	for _, damaged := range []string{"{", `{"schema_version":1,"folders":null}`, `{"schema_version":1,"folders":{"a":"relative"}}`} {
		if err := os.WriteFile(path, []byte(damaged), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := state.PreviousFolders(one); err == nil {
			t.Fatal("прочитаны повреждённые привязки")
		}
		if err := write(one, second); err == nil {
			t.Fatal("заменены повреждённые привязки")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != damaged {
			t.Fatal("изменён файл привязок", err)
		}
		check(two, second)
	}
}
