package deriveshot

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/projectfs"
	"songframe/internal/toolrt"
)

// confirmedTarget читает согласованный targetVersion существующим владельцем папки.
func confirmedTarget(t *testing.T, root, shot string) (string, bool) {
	t.Helper()
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	version, exists, err := TargetVersion(root, shot)
	if err != nil {
		t.Fatal(err)
	}
	return version, exists
}

// targetWrite задаёт текстовую ревизию цели, не привлекая медиа-исполнителей.
func targetWrite(t *testing.T, root, name, text string) {
	t.Helper()
	path := filepath.Join(root, "assets/shots/M05", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestDerivedTargetRevisionTracksWholeKit отличает отсутствие, пустую папку и изменение
// вложенного файла с сохранённым временем. Версия не зависит от расположения проекта.
func TestDerivedTargetRevisionTracksWholeKit(t *testing.T) {
	root := t.TempDir()
	missing, exists := confirmedTarget(t, root, "M05")
	if exists || missing != MissingTargetVersion {
		t.Fatal("отсутствие не имеет явной версии")
	}
	if err := os.MkdirAll(filepath.Join(root, "assets/shots/M05"), 0o755); err != nil {
		t.Fatal(err)
	}
	empty, exists := confirmedTarget(t, root, "M05")
	if !exists || empty == missing {
		t.Fatal("пустая папка приравнена отсутствию")
	}
	targetWrite(t, root, "revisions/first/video.mp4", "первая версия")
	before, _ := confirmedTarget(t, root, "M05")
	path := filepath.Join(root, "assets/shots/M05/revisions/first/video.mp4")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	targetWrite(t, root, "revisions/first/video.mp4", "вторая версия")
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	after, _ := confirmedTarget(t, root, "M05")
	if after == before {
		t.Fatal("версия не заметила вложенную подмену")
	}
	moved := filepath.Join(t.TempDir(), "Перенесённый проект")
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	version, _ := confirmedTarget(t, moved, "M05")
	if version != after {
		t.Fatal("перенос изменил версию цели")
	}
}

// TestDerivedTargetConfirmationRejectsChangedSelection использует publicationFixture только
// как подставной builder. Старые media/golden harness не вызываются; отказы предшествуют журналу.
func TestDerivedTargetConfirmationRejectsChangedSelection(t *testing.T) {
	for _, change := range []string{"changed", "appeared", "disappeared", "empty-version", "invalid-version"} {
		t.Run(change, func(t *testing.T) {
			f := publicationFixture(t)
			if change != "appeared" {
				targetWrite(t, f.project, "user-note.txt", "показанная цель")
			}
			version, _ := confirmedTarget(t, f.project, "M05")
			want := errTargetChanged
			switch change {
			case "changed":
				targetWrite(t, f.project, "user-note.txt", "изменённая цель")
			case "appeared":
				targetWrite(t, f.project, "user-note.txt", "появившаяся цель")
			case "disappeared":
				if err := os.RemoveAll(filepath.Join(f.project, "assets/shots/M05")); err != nil {
					t.Fatal(err)
				}
			case "empty-version":
				want = errInvalidTargetVersion
				version = ""
			case "invalid-version":
				want = errInvalidTargetVersion
				version = "не версия"
			}
			before := treeSnapshot(t, f.project, f.project)
			injectIDs(t, nil)
			forbidPublication(t)
			result, err := accept(context.Background(), f.work, f.token, version, true, f.project)
			if result != nil || !errors.Is(err, want) || !toolrt.Is(err, toolrt.ValueError) {
				t.Fatalf("неверная причина отказа по показанной цели: %v, ожидалась %v", err, want)
			}
			if strings.TrimSpace(err.Error()) == "" || err.Error() != textTargetChanged {
				t.Fatal("потеряно объяснение повторного подтверждения")
			}
			sameState(t, before, treeSnapshot(t, f.project, f.project))
		})
	}
}

// TestDerivedTargetConfirmationKeepsCandidate принимает ту же ещё не принятую пробу после
// нового согласия на текущую цель. Старая цель сохраняется целиком в существующей истории.
func TestDerivedTargetConfirmationKeepsCandidate(t *testing.T) {
	f := publicationFixture(t)
	targetWrite(t, f.project, "user-note.txt", "показанная цель")
	shown, _ := confirmedTarget(t, f.project, "M05")
	targetWrite(t, f.project, "user-note.txt", "новая цель")
	if _, err := accept(context.Background(), f.work, f.token, shown, true, f.project); err == nil {
		t.Fatal("старое согласие принято")
	}
	current, _ := confirmedTarget(t, f.project, "M05")
	result, err := accept(context.Background(), f.work, f.token, current, true, f.project)
	if err != nil {
		t.Fatal(err)
	}
	if result.Value("result_token") != f.token || result.Value("idempotent") != false {
		t.Fatalf("заменён кандидат: %+v", result)
	}
	history := result.Value("history").(string)
	backup, err := os.ReadFile(filepath.Join(f.project, filepath.FromSlash(history), "before-kit/user-note.txt"))
	if err != nil || string(backup) != "новая цель" {
		t.Fatalf("потерян заменяемый комплект: %s %v", backup, err)
	}
}

// TestDerivedTargetConfirmationPreservesIdempotence сохраняет прежний контракт completed:
// тот же after возвращает успех без записи, чужая ревизия всё ещё требует новой пробы.
func TestDerivedTargetConfirmationPreservesIdempotence(t *testing.T) {
	f := publicationFixture(t)
	shown, _ := confirmedTarget(t, f.project, "M05")
	if _, err := accept(context.Background(), f.work, f.token, shown, false, f.project); err != nil {
		t.Fatal(err)
	}
	before := f.state(t)
	result, err := accept(context.Background(), f.work, f.token, shown, false, f.project)
	if err != nil || result.Value("idempotent") != true {
		t.Fatalf("повтор: %+v %v", result, err)
	}
	if len(journals(f.project)) != 1 {
		t.Fatal("повтор создал другую транзакцию")
	}
	sameState(t, before, f.state(t))
	targetWrite(t, f.project, "user-note.txt", "чужая ревизия после приёмки")
	current, _ := confirmedTarget(t, f.project, "M05")
	before = f.state(t)
	if _, err := accept(context.Background(), f.work, f.token, current, true, f.project); err == nil || err.Error() != textAcceptedChanged {
		t.Fatalf("расширен replay прежней приёмки: %v", err)
	}
	sameState(t, before, f.state(t))
	if len(journals(f.project)) != 1 {
		t.Fatal("чужая ревизия захвачена новой транзакцией")
	}
}

// TestDerivedTargetConfirmationFinalSnapshot меняет цель в уже подготовленной копии вне
// общего замка. Существующая финальная граница остаётся владельцем отказа до публикации.
func TestDerivedTargetConfirmationFinalSnapshot(t *testing.T) {
	f := publicationFixture(t)
	targetWrite(t, f.project, "user-note.txt", "показанная цель")
	shown, _ := confirmedTarget(t, f.project, "M05")
	changed := false
	projectfs.SetWriteCheck("derived-target-confirmation", func(root string) []string {
		if !changed && strings.Contains(filepath.ToSlash(root), History+"/") {
			changed = true
			lock := projectfs.LockProject(f.project)
			targetWrite(t, f.project, "user-note.txt", "правка во время подготовки")
			lock.Changed()
			lock.Unlock()
		}
		return nil
	})
	t.Cleanup(func() { projectfs.SetWriteCheck("derived-target-confirmation", nil) })
	_, err := accept(context.Background(), f.work, f.token, shown, true, f.project)
	if err == nil || !changed {
		t.Fatalf("поздняя правка не отозвала приёмку: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(f.project, "assets/shots/M05/user-note.txt"))
	if err != nil || string(data) != "правка во время подготовки" {
		t.Fatalf("цель затёрта: %s %v", data, err)
	}
	for _, path := range journals(f.project) {
		raw, err := readJSON(path)
		if err != nil {
			t.Fatal(err)
		}
		if raw.(*toolrt.Dict).Value("state") == "committed" {
			t.Fatal("устаревшая приёмка зафиксирована")
		}
	}
}

// TestDerivedTargetCLIArguments проверяет только три адресных пути разбора аргументов.
// Данные читаются напрямую: loadGolden/requireMedia и сборки эталонного набора не вызываются.
func TestDerivedTargetCLIArguments(t *testing.T) {
	var input goldenFile
	if err := json.Unmarshal(golden.ReadFile(t, "derive-shot", "cases.json"), &input); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, item := range input.Cases {
		if item.Name != "help-accept" && item.Name != "args-accept-required" && item.Name != "args-value" {
			continue
		}
		t.Run(item.Name, func(t *testing.T) {
			if len(item.Steps) != 1 || len(item.Expected.Steps) != 1 {
				t.Fatal("изменился адресный CLI-вход")
			}
			output := Run(context.Background(), t.TempDir(), item.Steps[0].Args)
			want := item.Expected.Steps[0]
			if output.Code != want.Code || output.Stdout != want.Stdout || output.Stderr != want.Stderr {
				t.Fatalf("CLI: %+v; ожидалось %+v", output, want)
			}
		})
		checked++
	}
	if checked != 3 {
		t.Fatalf("проверено %d CLI-входов вместо трёх", checked)
	}
}
