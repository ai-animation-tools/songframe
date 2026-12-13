package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestLocalStateFileNames(t *testing.T) {
	dir := t.TempDir()
	project := t.TempDir()
	state := NewLocalState(dir)
	state.Now = func() time.Time { return time.Date(2026, 11, 4, 1, 2, 3, 456_000_000, time.UTC) }
	if current, err := state.Current(); err != nil || current != "" {
		t.Fatalf("пустое состояние: %q %v", current, err)
	}
	if err := state.WriteCurrent(project); err != nil {
		t.Fatal(err)
	}
	if err := state.Touch(project, "Клип"); err != nil {
		t.Fatal(err)
	}
	if err := state.Touch("/нет/такой", ""); err != nil {
		t.Fatal(err)
	}
	current, _ := os.ReadFile(filepath.Join(dir, CurrentFile))
	want := "{\n  \"schema_version\": 1,\n  \"path\": \"" + project + "\",\n  \"selected_at\": \"2026-11-04T01:02:03+00:00\"\n}\n"
	if string(current) != want {
		t.Fatalf("current-project.json:\n%s", current)
	}
	history, err := state.History()
	if err != nil || len(history) != 2 || history[0].Name != "такой" || history[0].Exists || !history[1].Exists || history[1].LastOpened != "2026-11-04T01:02:03.456Z" {
		t.Fatalf("история: %+v %v", history, err)
	}
	if err := state.Remove("/нет/такой"); err != nil {
		t.Fatal(err)
	}
	if history, _ := state.History(); len(history) != 1 || history[0].Path != project {
		t.Fatalf("после удаления: %+v", history)
	}
	if err := state.ClearCurrent(); err != nil {
		t.Fatal(err)
	}
	if err := state.ClearCurrent(); err != nil {
		t.Fatal(err)
	}
}

// TestLocalStateRejectsDamagedFiles проверяет отказ до подготовки записи.
// В истории ошибка после исправной записи не должна выдавать часть списка.
func TestLocalStateRejectsDamagedFiles(t *testing.T) {
	for _, tc := range []struct {
		name, file, data string
	}{
		{"версия выбора", CurrentFile, `{"schema_version":2,"path":"/x"}`},
		{"тип пути", CurrentFile, `{"schema_version":1,"path":42}`},
		{"пустой путь", CurrentFile, `{"schema_version":1,"path":""}`},
		{"версия истории", HistoryFile, `{"schema_version":2,"projects":[]}`},
		{"тип списка", HistoryFile, `{"schema_version":1,"projects":{}}`},
		{"тип записи", HistoryFile, `{"schema_version":1,"projects":[null]}`},
		{"нет пути", HistoryFile, `{"schema_version":1,"projects":[{"name":"x"}]}`},
		{"ошибка в конце", HistoryFile, `{"schema_version":1,"projects":[{"path":"first"},{"path":42}]}`},
		{"синтаксис выбора", CurrentFile, "{"},
		{"синтаксис истории", HistoryFile, "{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, tc.file)
			if err := os.WriteFile(path, []byte(tc.data), 0o600); err != nil {
				t.Fatal(err)
			}
			state := NewLocalState(dir)
			state.Now = func() time.Time {
				t.Fatal("началась подготовка новой записи")
				return time.Time{}
			}
			check := func(action string, err error) {
				t.Helper()
				var format *FormatError
				var syntax *json.SyntaxError
				if !json.Valid([]byte(tc.data)) {
					if !errors.As(err, &syntax) || errors.As(err, &format) {
						t.Fatalf("%s: потеряна ошибка разбора JSON: %v", action, err)
					}
				} else if !errors.As(err, &format) || format.Path != path {
					t.Fatalf("%s: ожидалась ошибка формата %s, получено %v", action, path, err)
				}
				data, readErr := os.ReadFile(path)
				entries, listErr := os.ReadDir(dir)
				if readErr != nil || string(data) != tc.data || listErr != nil || len(entries) != 1 {
					t.Fatalf("%s изменил профиль: %v, %v, %v", action, entries, readErr, listErr)
				}
			}
			if tc.file == CurrentFile {
				current, err := state.Current()
				if current != "" {
					t.Fatalf("выбран проект %q", current)
				}
				check("Current", err)
				check("WriteCurrent", state.WriteCurrent("second"))
				return
			}
			history, err := state.History()
			if history != nil {
				t.Fatalf("получена история при ошибке: %+v", history)
			}
			check("History", err)
			check("Touch", state.Touch("second", "Новый"))
			check("Rename", state.Rename("first", "Другое имя"))
			check("Remove", state.Remove("first"))
		})
	}
}

// TestLocalStateFormatMessages защищает путь и имя поля в подсказке.
// Сам путь может содержать имя поля, поэтому проверяем их по отдельности.
func TestLocalStateFormatMessages(t *testing.T) {
	for _, tc := range []struct{ file, format, key string }{
		{CurrentFile, textInvalidCurrent, "path"},
		{HistoryFile, textInvalidHistory, "projects"},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, tc.file)
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		state := NewLocalState(dir)
		var err error
		if tc.file == CurrentFile {
			_, err = state.Current()
		} else {
			_, err = state.History()
		}
		key := regexp.MustCompile(`\b` + tc.key + `\b`)
		if err == nil || err.Error() != fmt.Sprintf(tc.format, path) || !strings.Contains(err.Error(), path) ||
			!key.MatchString(strings.ReplaceAll(err.Error(), path, "")) {
			t.Fatalf("подсказка для %s и поля %s: %v", path, tc.key, err)
		}
	}
}
