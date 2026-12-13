package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"songframe/internal/golden"
	"songframe/internal/montage"
	"songframe/internal/projectfs"
	"songframe/internal/scenarioworkflow"
	"songframe/internal/store"
)

// writeFiles создаёт файлы проекта по относительным путям.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// interruptedMontage оставляет две опубликованные записи и рабочую копию.
// При конфликте реестра нельзя удалить даже проверенный первым новый монтажный список.
func interruptedMontage(t *testing.T, project, current string) string {
	t.Helper()
	id := strings.Repeat("a", 32)
	history := "plan/montage-history/" + id
	writeFiles(t, project, map[string]string{
		"plan/project.json":                   `{"name":"Тест"}`,
		"plan/scenes.json":                    current,
		"plan/edit-list.md":                   "список",
		history + "/before/plan/scenes.json":  "старый",
		history + "/staging/plan/scenes.json": "новый",
		history + "/journal.json": `{"schema_version":1,"id":"` + id + `","state":"publishing","files":[` +
			`{"path":"plan/edit-list.md","before":null,"after":"` + hashText("список") + `"},` +
			`{"path":"plan/scenes.json","before":"` + hashText("старый") + `","after":"` + hashText("новый") + `"}]}`,
	})
	return filepath.Join(project, filepath.FromSlash(history), "journal.json")
}

// TestOpenRecoversMontagePublication проверяет открытие как после обеих замен,
// так и после прерывания самого отката, когда реестр уже вернулся к прежним байтам.
func TestOpenRecoversMontagePublication(t *testing.T) {
	for _, current := range []string{"новый", "старый"} {
		t.Run(current, func(t *testing.T) {
			local, project := t.TempDir(), t.TempDir()
			journal := interruptedMontage(t, project, current)
			media := &registrySpy{}
			opened, err := NewProjectService(media, local).Open(project)
			if err != nil || opened.Path != project || !slices.Equal(media.roots, []string{project}) || len(media.paths) != 0 {
				t.Fatalf("открытие после отката: %q, %v, %+v", opened.Path, err, media)
			}
			state := store.NewLocalState(local)
			if selected, err := state.Current(); err != nil || selected != project {
				t.Fatalf("выбран проект %q: %v", selected, err)
			}
			if history, err := state.History(); err != nil || len(history) != 1 || history[0].Path != project {
				t.Fatalf("история после открытия: %+v, %v", history, err)
			}
			if data, err := os.ReadFile(filepath.Join(project, "plan", "scenes.json")); err != nil || string(data) != "старый" {
				t.Fatalf("реестр не восстановлен: %q, %v", data, err)
			}
			for _, path := range []string{filepath.Join(project, "plan", "edit-list.md"), filepath.Join(filepath.Dir(journal), "staging")} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("после отката остался %s: %v", path, err)
				}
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

// TestMontageRecoveryConflict проверяет отказ при открытии и обходе истории.
// После первой ошибки обход должен остановиться до отката следующего проекта.
func TestMontageRecoveryConflict(t *testing.T) {
	for _, path := range []string{"plan/scenes.json", "plan/edit-list.md"} {
		t.Run(path, func(t *testing.T) {
			root := t.TempDir()
			local, project, other := filepath.Join(root, "profile"), filepath.Join(root, "Клип"), filepath.Join(root, "Другой")
			journal := interruptedMontage(t, project, "новый")
			writeFiles(t, project, map[string]string{path: "руками"})
			state := store.NewLocalState(local)
			interruptedMontage(t, other, "новый")
			if err := state.Touch(other, "Другой"); err != nil {
				t.Fatal(err)
			}
			if err := state.WriteCurrent(other); err != nil {
				t.Fatal(err)
			}
			media := &registrySpy{}
			service := NewProjectService(media, local)
			check := func(action string, run func() error) {
				t.Helper()
				files, dirs := treeOf(t, root)
				err := run()
				var conflict *montage.FileConflictError
				if !errors.As(err, &conflict) || conflict.Path != path || conflict.Directory != filepath.Dir(journal) {
					t.Fatalf("%s: ожидался конфликт %s в %s, получено %v", action, path, journal, err)
				}
				// Для ручного восстановления в объяснении нужны оба пути.
				if !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), filepath.Dir(journal)) {
					t.Fatalf("%s: потерян путь файла или каталога резервов: %v", action, err)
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
				opened, err := service.Open(project)
				if opened.Path != "" || len(media.roots) != 0 || len(media.paths) != 0 {
					t.Fatalf("проект открыт или зарегистрированы медиа: %q, %+v", opened.Path, media)
				}
				return err
			})
			// При запуске конфликт в текущем проекте должен оставить следующий журнал нетронутым.
			if err := state.WriteCurrent(project); err != nil {
				t.Fatal(err)
			}
			check("RecoverProjects", func() error { return montage.RecoverProjects(local) })
		})
	}
}

// TestRecoverProjectsCoversHistory — при пустом выборе восстановление доходит до истории.
func TestRecoverProjectsCoversHistory(t *testing.T) {
	local := t.TempDir()
	project := filepath.Join(t.TempDir(), "Клип")
	interruptedMontage(t, project, "новый")
	state := store.NewLocalState(local)
	if err := state.Touch(project, "Тест"); err != nil {
		t.Fatal(err)
	}
	if err := montage.RecoverProjects(local); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(project, "plan", "scenes.json")); string(data) != "старый" {
		t.Fatalf("реестр не восстановлен: %s", data)
	}
}

// TestSaveVideoChecksProbeBeforeDialog — неготовая проба отклоняется до диалога; отмена диалога —
// nil; выбранный путь получает копию с суффиксом .mp4.
func TestSaveVideoChecksProbeBeforeDialog(t *testing.T) {
	project := t.TempDir()
	service := NewMontageService(nil, nil)
	asked := 0
	choice := ""
	service.saveDialog = func(application.Window) (string, error) {
		asked++
		return choice, nil
	}
	video := "plan/batches/review-manual-x/review.mp4"
	if _, err := service.SaveVideo(context.Background(), project, video); err == nil || asked != 0 {
		t.Fatalf("неготовая проба: %v, диалогов %d", err, asked)
	}
	writeFiles(t, project, map[string]string{
		video: "ролик", "plan/batches/review-manual-x/review.json": `{"video_sha256":"h","total_frames":3}`,
	})
	if path, err := service.SaveVideo(context.Background(), project, video); err != nil || path != nil {
		t.Fatalf("отмена: %v %v", path, err)
	}
	choice = filepath.Join(t.TempDir(), "проба")
	path, err := service.SaveVideo(context.Background(), project, video)
	if err != nil || path == nil || *path != choice+".mp4" {
		t.Fatalf("копия: %v %v", path, err)
	}
	if data, _ := os.ReadFile(*path); string(data) != "ролик" {
		t.Fatalf("содержимое копии: %s", data)
	}
}

// TestMontageViewScenarioReview — пока сценарий требует пересмотра, вид монтажа несёт ту же
// причину, с которой Apply отказывает (blockedReason и строка проблем со ссылкой на «Сценарий»);
// утверждённый сценарий причины не даёт.
func TestMontageViewScenarioReview(t *testing.T) {
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(t.TempDir(), "Клип")
	if err := os.CopyFS(project, os.DirFS(filepath.Join(root, "checks-base", "project"))); err != nil {
		t.Fatal(err)
	}
	workflow := scenarioworkflow.New(scenarioworkflow.Options{LocalDir: t.TempDir(), Agents: noAgents{}})
	service := NewMontageService(nil, workflow)
	if _, err := workflow.ApproveCurrent(project); err != nil {
		t.Fatal(err)
	}
	approved, err := service.View(project)
	if err != nil {
		t.Fatal(err)
	}
	if approved.BlockedReason != nil || slices.Contains(approved.Problems, textScenarioReviewRequired) {
		t.Fatalf("утверждённый сценарий не блокирует применение: %v %v", approved.BlockedReason, approved.Problems)
	}

	cast := filepath.Join(project, "plan", "cast.json")
	data, err := os.ReadFile(cast)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cast, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := service.View(project)
	if err != nil {
		t.Fatal(err)
	}
	if changed.BlockedReason == nil || *changed.BlockedReason != textScenarioReviewRequired || !slices.Contains(changed.Problems, textScenarioReviewRequired) {
		t.Fatalf("после правки кастинга: %v %v", changed.BlockedReason, changed.Problems)
	}
	if _, err := service.Apply(project, json.RawMessage(`{}`)); err == nil || err.Error() != *changed.BlockedReason {
		t.Fatalf("Apply отказывает с той же причиной: %v", err)
	}
}
