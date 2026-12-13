package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"songframe/internal/derivedworkflow"
	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/mediacmd"
	"songframe/internal/projectfs"
	"songframe/internal/store"
)

// hashText — SHA-256 текста.
func hashText(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// interruptedDerived оставляет опубликованный комплект первой приёмки и новый монтажный список.
// При конфликте даже исправный резерв списка должен остаться нетронутым до разрешения конфликта.
func interruptedDerived(t *testing.T, project string) string {
	t.Helper()
	id := strings.Repeat("a", 32)
	history := "plan/derived-history/" + id
	writeFiles(t, project, map[string]string{
		"plan/project.json":                   `{"name":"Тест"}`,
		"assets/shots/M01/manifest.json":      "новый",
		"plan/edit-list.md":                   "новый список",
		history + "/before/plan/edit-list.md": "прежний список",
		history + "/staging/mark.txt":         "копия",
		history + "/journal.json": `{"schema_version":1,"id":"` + id + `","shot":"M01","state":"publishing","files":[` +
			`{"path":"plan/edit-list.md","before":"` + hashText("прежний список") + `","after":"` + hashText("новый список") + `"}],"directory":{` +
			`"path":"assets/shots/M01","backup":"` + history + `/before-kit","retired":"assets/replaced/M01/` + id + `","before_files":null,` +
			`"after_files":{"manifest.json":"` + hashText("новый") + `"}}}`,
	})
	return filepath.Join(project, filepath.FromSlash(history), "journal.json")
}

// TestOpenRecoversDerivedPublication проверяет откат первой приёмки до выбора проекта.
// Работа продолжается и после обрыва самого отката, когда новый комплект уже удалён.
func TestOpenRecoversDerivedPublication(t *testing.T) {
	for _, tc := range []struct {
		name    string
		removed bool
	}{{"опубликован", false}, {"удалён", true}} {
		t.Run(tc.name, func(t *testing.T) {
			local, project := t.TempDir(), t.TempDir()
			journal := interruptedDerived(t, project)
			kit := filepath.Join(project, "assets", "shots", "M01")
			if tc.removed {
				if err := os.RemoveAll(kit); err != nil {
					t.Fatal(err)
				}
			}
			media := &registrySpy{}
			opened, err := NewProjectService(media, local).Open(project)
			if err != nil || opened.Path != project || !slices.Equal(media.roots, []string{project}) || len(media.paths) != 0 {
				t.Fatalf("открытие после отката: %q, %v, %+v", opened.Path, err, media)
			}
			state := store.NewLocalState(local)
			if current, err := state.Current(); err != nil || current != project {
				t.Fatalf("выбран проект %q: %v", current, err)
			}
			if history, err := state.History(); err != nil || len(history) != 1 || history[0].Path != project {
				t.Fatalf("история после открытия: %+v, %v", history, err)
			}
			for _, path := range []string{kit, filepath.Join(filepath.Dir(journal), "staging")} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("после отката остался %s: %v", path, err)
				}
			}
			if data, err := os.ReadFile(filepath.Join(project, "plan", "edit-list.md")); err != nil || string(data) != "прежний список" {
				t.Fatalf("монтажный список не восстановлен: %q, %v", data, err)
			}
			var record struct{ State string }
			if found, err := projectfs.ReadJSON(journal, &record); err != nil || !found || record.State != "rolled_back" {
				t.Fatalf("состояние журнала после отката: %q, %v", record.State, err)
			}
			if err := projectfs.CheckWrite(project); err != nil {
				t.Fatalf("запись после отката запрещена: %v", err)
			}
		})
	}
}

// TestDerivedRecoveryConflict отличает внешнюю правку комплекта от порчи резерва документа.
// Обе причины дают одинаковое сообщение, обе должны остановить восстановление до первой записи.
func TestDerivedRecoveryConflict(t *testing.T) {
	for _, tc := range []struct {
		name, path  string
		kitConflict bool
	}{
		{"правка", "assets/shots/M01/manifest.json", true},
		{"добавление", "assets/shots/M01/notes.txt", true},
		{"резерв", "before/plan/edit-list.md", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			local, project, other := filepath.Join(root, "profile"), filepath.Join(root, "Клип"), filepath.Join(root, "Другой")
			journal := interruptedDerived(t, project)
			base := project
			if !tc.kitConflict {
				base = filepath.Dir(journal)
			}
			writeFiles(t, base, map[string]string{tc.path: "руками"})
			interruptedDerived(t, other)
			state := store.NewLocalState(local)
			if err := state.Touch(other, "Другой"); err != nil {
				t.Fatal(err)
			}
			if err := state.WriteCurrent(other); err != nil {
				t.Fatal(err)
			}
			check := func(action string, run func() error) {
				t.Helper()
				files, dirs := treeOf(t, root)
				err := run()
				var conflict *derivedworkflow.KitConflictError
				if err == nil || errors.As(err, &conflict) != tc.kitConflict {
					t.Fatalf("%s: неверная причина отказа при изменении %s: %v", action, tc.path, err)
				}
				if conflict != nil && (conflict.Shot != "M01" || conflict.Journal != journal) {
					t.Fatalf("%s: конфликт другого плана или журнала: %s, %s", action, conflict.Shot, conflict.Journal)
				}
				// В объяснении нужен путь, по которому можно найти журнал этой приёмки.
				if !strings.Contains(err.Error(), journal) {
					t.Fatalf("%s: потерян путь журнала %s: %v", action, journal, err)
				}
				var blocked *projectfs.BlockedError
				if !errors.As(projectfs.CheckWrite(project), &blocked) || blocked.Root != project {
					t.Fatalf("%s: журнал не блокирует запись в проект", action)
				}
				after, folders := treeOf(t, root)
				if !maps.Equal(files, after) || !slices.Equal(dirs, folders) {
					t.Fatalf("%s: изменились проекты или профиль", action)
				}
			}
			check("Open", func() error {
				media := &registrySpy{}
				opened, err := NewProjectService(media, local).Open(project)
				if opened.Path != "" || len(media.roots) != 0 || len(media.paths) != 0 {
					t.Fatalf("проект открыт или зарегистрированы медиа: %q, %+v", opened.Path, media)
				}
				return err
			})
			// При запуске первая ошибка должна остановить обход до проекта из истории.
			if err := state.WriteCurrent(project); err != nil {
				t.Fatal(err)
			}
			check("RecoverProjects", func() error { return derivedworkflow.RecoverProjects(local) })
		})
	}
}

// TestDerivedShotFlow — страница целиком на настоящем менеджере и FFmpeg: сборка заданием даёт
// свежую пробу, приёмка публикует комплект, а принятие видно и без журнала заданий.
func TestDerivedShotFlow(t *testing.T) {
	if _, err := exec.LookPath(mediacmd.FFmpeg()); err != nil {
		t.Skip("нет FFmpeg")
	}
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(t.TempDir(), "Клип")
	if err := os.CopyFS(project, os.DirFS(filepath.Join(root, "checks-base", "project"))); err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []struct {
			Name  string `json:"name"`
			Setup []struct {
				Path string `json:"path"`
				Text string `json:"text"`
			} `json:"setup"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(golden.ReadFile(t, "derive-shot", "cases.json"), &file); err != nil {
		t.Fatal(err)
	}
	for _, item := range file.Cases {
		if item.Name == "build-still" { // Короткое окно M05: сборка занимает доли секунды.
			for _, op := range item.Setup {
				writeFiles(t, project, map[string]string{op.Path: op.Text})
			}
		}
	}
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	service := NewDerivedShotService(manager)
	finish := func(id string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		info, err := manager.Wait(ctx, id)
		if err != nil || info.Status != jobs.StatusDone {
			t.Fatalf("задание: %v %+v %s", err, info, info.Log)
		}
	}
	view, err := service.Build(project, "M05", json.RawMessage(`{"mode":"still","frame":3}`))
	if err != nil {
		t.Fatal(err)
	}
	if view.Job == nil {
		t.Fatal("нет задания сборки")
	}
	finish(view.Job.ID)
	view, err = service.View(project, "M05")
	if err != nil {
		t.Fatal(err)
	}
	if view.Preview == nil || !view.Preview.Fresh || view.Preview.Accepted {
		t.Fatalf("проба: %+v", view.Preview)
	}
	view, err = service.Accept(project, "M05", view.Preview.ID, view.Preview.ResultToken, view.TargetVersion, true)
	if err != nil {
		t.Fatal(err)
	}
	finish(view.Job.ID)
	view, err = NewDerivedShotService(jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})).View(project, "M05")
	if err != nil {
		t.Fatal(err)
	}
	if view.Preview == nil || !view.Preview.Accepted || !view.HasAsset {
		t.Fatalf("приёмка: %+v", view.Preview)
	}
}
