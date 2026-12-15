package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"songframe/internal/montage"
	"songframe/internal/productionworkflow"
	"songframe/internal/scenarioapply"
	"songframe/internal/store"
)

// TestRecoverStartupEditsKeepsUnrelatedSelection проверяет, как запуск обрабатывает
// неразрешённый конфликт журнала в текущем проекте и в другом проекте из истории.
func TestRecoverStartupEditsKeepsUnrelatedSelection(t *testing.T) {
	for _, tc := range []struct {
		name      string
		setup     func(*testing.T, string) string
		path      string
		published string
	}{
		{"монтаж", func(t *testing.T, project string) string { return interruptedMontage(t, project, "новый") }, "plan/scenes.json", "новый"},
		{"производный план", interruptedDerived, "assets/shots/M01/manifest.json", "новый"},
	} {
		for _, place := range []string{"текущий", "история"} {
			t.Run(tc.name+"/"+place, func(t *testing.T) {
				local, healthy, affected := t.TempDir(), t.TempDir(), t.TempDir()
				journal := tc.setup(t, affected)
				writeFiles(t, affected, map[string]string{tc.path: "правка после сбоя"})
				writeFiles(t, healthy, map[string]string{"plan/project.json": `{"name":"Исправный проект"}`})
				service := NewProjectService(nil, local)
				if _, err := service.Open(healthy); err != nil {
					t.Fatal(err)
				}
				if err := service.state.Touch(affected, "Проект из истории"); err != nil {
					t.Fatal(err)
				}
				wantCurrent := healthy
				profile, _ := treeOf(t, local)
				if place == "текущий" {
					if err := service.state.WriteCurrent(affected); err != nil {
						t.Fatal(err)
					}
					delete(profile, store.CurrentFile)
					wantCurrent = ""
				}
				files, dirs := treeOf(t, affected)
				err := RecoverStartupEdits(service)
				var recovery *montage.ProjectRecoveryError
				if !errors.As(err, &recovery) || recovery.Project != affected || !strings.Contains(err.Error(), filepath.Dir(journal)) {
					t.Fatalf("потеряна причина ошибки восстановления: %v", err)
				}
				if after, _ := treeOf(t, local); !maps.Equal(profile, after) {
					t.Fatal("восстановление неожиданно изменило выбор или историю")
				}
				if after, folders := treeOf(t, affected); !maps.Equal(files, after) || !slices.Equal(dirs, folders) {
					t.Fatal("конфликт изменил файлы проекта, журнал или резервы")
				}
				registry := &registrySpy{}
				app := NewAppService(fakeProfile{path: local}, registry, false, nil)
				snapshot, err := app.State()
				if err != nil || len(snapshot.History) != 2 {
					t.Fatalf("снимок запуска: %+v, %v", snapshot, err)
				}
				if wantCurrent == "" {
					if snapshot.Current != nil || len(registry.roots) != 0 {
						t.Fatal("проект с конфликтом автоматически открылся")
					}
				} else if snapshot.Current == nil || *snapshot.Current != wantCurrent || !slices.Equal(registry.roots, []string{healthy}) {
					t.Fatal("конфликт в истории закрыл исправный проект")
				}
				writeFiles(t, affected, map[string]string{tc.path: tc.published})
				if err := RecoverStartupEdits(service); err != nil {
					t.Fatalf("повтор восстановления: %v", err)
				}
				if opened, err := service.Open(affected); err != nil || opened.Path != affected {
					t.Fatalf("открытие после восстановления: %q, %v", opened.Path, err)
				}
			})
		}
	}
}

// interruptedScenario оставляет в каталоге состояния журнал прерванной публикации сценария:
// plan/cast.json уже заменён (current), резерв хранит прежние байты (old).
func interruptedScenario(t *testing.T, local, project, old, current string) string {
	t.Helper()
	for name, text := range map[string]string{"plan/project.json": `{"name":"Тест"}`, "plan/cast.json": current} {
		path := filepath.Join(project, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hash := func(text string) string {
		sum := sha256.Sum256([]byte(text))
		return hex.EncodeToString(sum[:])
	}
	key := sha256.Sum256([]byte(project))
	directory := filepath.Join(local, "scenario-apply", hex.EncodeToString(key[:]))
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "0.bak"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	pending, _ := json.Marshal(map[string]any{
		"schemaVersion": 1, "project": project,
		"files": []any{map[string]any{"path": "plan/cast.json", "backup": "0.bak", "mode": 0o644, "before": hash(old), "next": hash(`{"cast":"new"}`)}},
	})
	path := filepath.Join(directory, "pending.json")
	if err := os.WriteFile(path, pending, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestOpenRecoversScenarioPublication: открытие сначала восстанавливает прерванную
// публикацию сценария и лишь затем делает проект текущим.
func TestOpenRecoversScenarioPublication(t *testing.T) {
	local := t.TempDir()
	project := filepath.Join(t.TempDir(), "Клип")
	pending := interruptedScenario(t, local, project, `{"cast":"old"}`, `{"cast":"new"}`)
	media := &registrySpy{}
	if _, err := NewProjectService(media, local).Open(project); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(media.roots, []string{project}) || len(media.paths) != 0 {
		t.Fatalf("регистрация медиа после восстановления: %v, %v", media.roots, media.paths)
	}
	if data, _ := os.ReadFile(filepath.Join(project, "plan", "cast.json")); string(data) != `{"cast":"old"}` {
		t.Fatalf("кастинг не восстановлен: %s", data)
	}
	if _, err := os.Stat(pending); !os.IsNotExist(err) {
		t.Fatal("журнал не удалён")
	}
	if current, _ := store.NewLocalState(local).Current(); current != project {
		t.Fatalf("текущий проект: %q", current)
	}
}

// TestOpenRefusesConflictingScenarioRecovery — внешняя правка после сбоя: открытие отказывает,
// файл и журнал не трогаются, проект не становится текущим.
func TestOpenRefusesConflictingScenarioRecovery(t *testing.T) {
	root := t.TempDir()
	local, previous, project := filepath.Join(root, "profile"), filepath.Join(root, "previous"), filepath.Join(root, "Клип")
	pending := interruptedScenario(t, local, project, `{"cast":"old"}`, `{"cast":"руками"}`)
	state := store.NewLocalState(local)
	// Первый отказ не должен создавать выбор, повторный — сбрасывать другой открытый проект.
	for _, currentProject := range []string{"", previous} {
		if currentProject != "" {
			if err := os.MkdirAll(previous, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := state.WriteCurrent(previous); err != nil {
				t.Fatal(err)
			}
			if err := state.Touch(previous, "Прежний"); err != nil {
				t.Fatal(err)
			}
		}
		before := recoveryFiles(t, root)
		media := &registrySpy{}
		_, err := NewProjectService(media, local).Open(project)
		var conflict *scenarioapply.FileConflictError
		if !errors.As(err, &conflict) || conflict.Path != "plan/cast.json" || conflict.Directory != filepath.Dir(pending) {
			t.Fatalf("ожидался конфликт кастинга в %s: %v", pending, err)
		}
		// В сообщении важны оба пути, по которым пользователь разрешает конфликт.
		if !strings.Contains(err.Error(), "plan/cast.json") || !strings.Contains(err.Error(), pending) {
			t.Fatalf("потерян путь файла или журнала: %v", err)
		}
		if len(media.roots) != 0 || len(media.paths) != 0 {
			t.Fatalf("регистрация медиа при отказе: %v, %v", media.roots, media.paths)
		}
		if current, err := state.Current(); err != nil || current != currentProject {
			t.Fatalf("текущий проект: %q, %v", current, err)
		}
		if after := recoveryFiles(t, root); !reflect.DeepEqual(before, after) {
			t.Fatalf("отказ изменил проект или профиль: до=%v, после=%v", before, after)
		}
	}
}

// interruptedProduction создаёт журнал замены пакета с резервом прежнего описания.
// Отсутствующий резерв имитирует сбой, который нельзя исправить при открытии проекта.
func interruptedProduction(t *testing.T, local, project string, backup bool) string {
	t.Helper()
	packageDir := "plan/batches/shot-01"
	target := filepath.Join(project, filepath.FromSlash(packageDir))
	key := sha256.Sum256([]byte(project + "\x00" + target))
	directory := filepath.Join(local, productionworkflow.ApplyFolder, hex.EncodeToString(key[:]))
	files := map[string]string{
		filepath.Join(project, "plan", "project.json"): `{"name":"Испытательный клип"}`,
		filepath.Join(target, "description.md"):        "Применённое описание",
	}
	if backup {
		files[filepath.Join(directory, "package", "description.md")] = "Прежнее описание"
	}
	record, err := json.Marshal(map[string]any{
		"schemaVersion": 2, "project": project, "packageDir": packageDir,
		"existed": true, "protectedImages": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	pending := filepath.Join(directory, "pending.json")
	files[pending] = string(record)
	for path, text := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return pending
}

// recoveryFiles фиксирует байты всех файлов дерева: проверка чтения или отказа замечает
// изменение проекта, резерва, журнала и текущего выбора, а также удаление любого файла.
func recoveryFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err == nil {
			result[path] = string(data)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// TestOpenRecoversProductionPublication проверяет адресное восстановление пакета до смены
// текущего проекта; медиасервер заменён реестром без HTTP и внешних зависимостей.
func TestOpenRecoversProductionPublication(t *testing.T) {
	local, project := t.TempDir(), t.TempDir()
	pending := interruptedProduction(t, local, project, true)
	media := &registrySpy{}
	if _, err := NewProjectService(media, local).Open(project); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(project, "plan", "batches", "shot-01", "description.md"))
	if err != nil || string(data) != "Прежнее описание" {
		t.Fatalf("описание не восстановлено: %q, %v", data, err)
	}
	if _, err := os.Stat(pending); !os.IsNotExist(err) {
		t.Fatalf("журнал остался: %v", err)
	}
	if current, err := store.NewLocalState(local).Current(); err != nil || current != project {
		t.Fatalf("текущий проект: %q, %v", current, err)
	}
	if !reflect.DeepEqual(media.roots, []string{project}) {
		t.Fatalf("корни медиа: %v", media.roots)
	}
}

// TestOpenProductionRecoveryFailureKeepsSelection сохраняет прежний выбор и все байты,
// если прерванная публикация выбранного проекта не имеет резерва.
func TestOpenProductionRecoveryFailureKeepsSelection(t *testing.T) {
	root := t.TempDir()
	local, previous, project := filepath.Join(root, "profile"), filepath.Join(root, "previous"), filepath.Join(root, "target")
	interruptedProduction(t, local, project, false)
	if err := os.MkdirAll(previous, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := store.NewLocalState(local).WriteCurrent(previous); err != nil {
		t.Fatal(err)
	}
	before := recoveryFiles(t, root)
	media := &registrySpy{}
	if _, err := NewProjectService(media, local).Open(project); err == nil {
		t.Fatal("проект без резерва открыт")
	}
	if after := recoveryFiles(t, root); !reflect.DeepEqual(before, after) {
		t.Fatalf("отказ изменил файлы: до=%v, после=%v", before, after)
	}
	if current, err := store.NewLocalState(local).Current(); err != nil || current != previous || len(media.roots) != 0 {
		t.Fatalf("выбор или медиа изменены: current=%q, roots=%v, err=%v", current, media.roots, err)
	}
}

// TestStateRecoveryProblemsAreProjectScoped проверяет оба журнала: чужая ошибка не закрывает
// выбранный проект, а собственная незавершённая публикация видна без попытки её восстановить.
func TestStateRecoveryProblemsAreProjectScoped(t *testing.T) {
	for _, kind := range []string{"scenario", "production"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			local, projectA, projectB := filepath.Join(root, "profile"), filepath.Join(root, "project-a"), filepath.Join(root, "project-b")
			if kind == "scenario" {
				interruptedScenario(t, local, projectA, `{"cast":"old"}`, `{"cast":"ручная правка"}`)
			} else {
				interruptedProduction(t, local, projectA, false)
			}
			if err := os.MkdirAll(projectB, 0o755); err != nil {
				t.Fatal(err)
			}
			localState := store.NewLocalState(local)
			if err := localState.WriteCurrent(projectB); err != nil {
				t.Fatal(err)
			}
			var recoveryErr error
			if kind == "scenario" {
				recoveryErr = scenarioapply.NewStore(local).RecoverAll()
			} else {
				recoveryErr = productionworkflow.RecoverInterrupted(local)
			}
			if recoveryErr == nil {
				t.Fatal("невосстановимый журнал принят")
			}
			for _, current := range []string{projectB, projectA} {
				if err := localState.WriteCurrent(current); err != nil {
					t.Fatal(err)
				}
				before := recoveryFiles(t, root)
				media := &registrySpy{}
				state, err := NewAppService(fakeProfile{path: local}, media, false, nil).State()
				if err != nil {
					t.Fatal(err)
				}
				wantProblems := 0
				if current == projectA {
					wantProblems = 1
				}
				if state.Current == nil || *state.Current != current || len(state.Problems) != wantProblems {
					t.Fatalf("current=%v problems=%v, ожидался %s и %d проблем", state.Current, state.Problems, current, wantProblems)
				}
				if !reflect.DeepEqual(media.roots, []string{current}) {
					t.Fatalf("неверный корень медиа: %v", media.roots)
				}
				if after := recoveryFiles(t, root); !reflect.DeepEqual(before, after) {
					t.Fatalf("чтение состояния изменило файлы: до=%v, после=%v", before, after)
				}
			}
		})
	}
}
