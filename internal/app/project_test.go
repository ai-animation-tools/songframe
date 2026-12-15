package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/media"
	"songframe/internal/montage"
	"songframe/internal/status"
	"songframe/internal/store"
)

// registrySpy проверяет, что сервис регистрирует только выбранный файл и передаёт ошибку пользователю.
type registrySpy struct {
	paths []string
	roots []string
	err   error
}

func (r *registrySpy) AllowRoot(path string) error {
	r.roots = append(r.roots, path)
	return nil
}

func (r *registrySpy) Register(path string) (string, error) {
	r.paths = append(r.paths, path)
	return "http://127.0.0.1:1234/media/fixture", r.err
}

func TestProjectServiceMediaValidation(t *testing.T) {
	root := t.TempDir()
	registry := &registrySpy{}
	service := NewProjectService(registry, t.TempDir())
	for _, extension := range []string{".wav", ".MP3", ".mp4", ".webm"} {
		path := filepath.Join(root, "Файл с пробелами"+extension)
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		value, err := service.Media(path)
		if err != nil || value.URL == "" || value.Path != path {
			t.Fatalf("медиа: %+v %v", value, err)
		}
	}
	if len(registry.paths) != 4 {
		t.Fatal("неверное число регистраций")
	}
	if _, err := service.Media(filepath.Join(root, "нет.mp3")); err == nil {
		t.Fatal("отсутствующее медиа принято")
	}
	if _, err := service.Media(filepath.Join(root, "secret.txt")); err == nil {
		t.Fatal("неподдерживаемый формат принят")
	}
	if len(registry.paths) != 4 {
		t.Fatal("ошибочный путь передан серверу")
	}
	registry.err = errors.New("нет доступа")
	if _, err := service.Media(registry.paths[0]); err == nil {
		t.Fatal("потеря ошибки регистрации")
	}
}

// TestProjectServiceRejectsMissingMarker проверяет реальное открытие на копиях.
// При отсутствии маркера не должно измениться даже прежнее состояние профиля.
func TestProjectServiceRejectsMissingMarker(t *testing.T) {
	for _, item := range golden.Load(t, "status") {
		switch item.Name {
		case "missing-path", "not-a-project", "marker-broken-json", "marker-without-name":
		default:
			continue
		}
		t.Run(item.Name, func(t *testing.T) {
			target := item.CopyProject(t)
			root := filepath.Dir(target)
			previous, local := filepath.Join(root, "previous"), filepath.Join(root, "profile")
			writeFiles(t, previous, map[string]string{"plan/project.json": `{"name":"Первый"}`})
			media := &registrySpy{}
			service := NewProjectService(media, local)
			if _, err := service.Open(previous); err != nil {
				t.Fatal(err)
			}
			golden.ExpectUnchanged(t, root)
			files, dirs := treeOf(t, root)
			opened, err := service.Open(target)
			var missing *missingMarkerError
			if !errors.As(err, &missing) || missing.path != target || opened.Path != "" {
				t.Fatalf("открытие %q: %+v, %T %v", target, opened, err, err)
			}
			if strings.Count(err.Error(), target) != 1 || !strings.Contains(err.Error(), "plan/project.json") {
				t.Fatalf("нужны путь к папке и имя маркера: %v", err)
			}
			if !slices.Equal(media.roots, []string{previous}) || len(media.paths) != 0 {
				t.Fatalf("обращения к медиасерверу: %+v", media)
			}
			after, folders := treeOf(t, root)
			if !maps.Equal(files, after) || !slices.Equal(dirs, folders) {
				t.Fatal("отказ изменил профиль или папки проектов")
			}
		})
	}
}

// TestProjectServiceOpenMatchesGolden проверяет отказ или выбор папки вместе с историей.
// В этих проектах нет незавершённых публикаций. Статус до открытия независимо проверен
// на тех же входах в status.TestComputeMatchesGolden.
func TestProjectServiceOpenMatchesGolden(t *testing.T) {
	for _, item := range golden.Load(t, "status") {
		t.Run(item.Name, func(t *testing.T) {
			root := item.ReadOnlyProject(t)
			var open struct {
				Error        *string `json:"error"`
				SameAsStatus *bool   `json:"sameAsStatus"`
			}
			if err := json.Unmarshal(item.Read(t, "expected-open.json"), &open); err != nil {
				t.Fatal(err)
			}
			local := t.TempDir()
			media := &registrySpy{}
			service := NewProjectService(media, local)
			if open.Error != nil {
				missingMarker := *open.Error == "missingMarker"
				golden.ExpectUnchanged(t, local)
				value, err := service.Open(root)
				if len(media.paths) != 0 || len(media.roots) != 0 {
					t.Fatalf("лишние обращения к медиасерверу: %+v", media)
				}
				if missingMarker {
					var missing *missingMarkerError
					if !errors.As(err, &missing) || missing.path != root || err.Error() != missing.Error() {
						t.Fatalf("ожидался отказ для папки %q: %v", root, err)
					}
				} else {
					golden.AssertTypeError(t, *open.Error, err)
				}
				// На границе сервиса пустой список допустим и после wire.Done.
				if len(value.Problems) != 0 || !reflect.DeepEqual(value, status.ProjectStatus{Problems: value.Problems}) {
					t.Fatalf("при отказе вернулся статус: %+v", value)
				}
				return
			}
			if open.SameAsStatus == nil || !*open.SameAsStatus {
				t.Fatal("не задан результат открытия")
			}
			before, err := status.ComputeBase(root)
			if err != nil {
				t.Fatal(err)
			}
			previous := t.TempDir()
			if err := service.state.Touch(previous, "Первый"); err != nil {
				t.Fatal(err)
			}
			history, err := service.state.History()
			if err != nil || len(history) != 1 {
				t.Fatalf("начальная история: %v, %v", history, err)
			}
			value, err := service.Open(root)
			if err != nil {
				t.Fatal(err)
			}
			golden.AssertJSON(t, mustJSON(t, before), mustJSON(t, value))
			if current, err := service.state.Current(); err != nil || current != root {
				t.Fatalf("текущий проект %q: %v", current, err)
			}
			after, err := service.state.History()
			if err != nil || len(after) != 2 || after[0].Path != root || after[0].Name != before.Name || after[0].LastOpened == "" || after[1] != history[0] {
				t.Fatalf("история после открытия: %+v, %v", after, err)
			}
			if !slices.Equal(media.roots, []string{root}) || len(media.paths) != 0 {
				t.Fatalf("обращения к медиасерверу: %+v", media)
			}
		})
	}
}

// TestProjectStatusFailureKeepsSelection открывает папку с исправным маркером и повреждённым
// реестром поверх выбранного проекта. После исправления реестра та же папка должна открыться.
func TestProjectStatusFailureKeepsSelection(t *testing.T) {
	var target string
	var repairedScenes []byte
	for _, item := range golden.Load(t, "status") {
		switch item.Name {
		case "mini-scene-ids-non-string":
			target = item.CopyProject(t)
		case "mini-complete":
			repairedScenes = item.Read(t, "project/plan/scenes.json")
		}
	}
	if target == "" || len(repairedScenes) == 0 {
		t.Fatal("нужны исправный и повреждённый образцы")
	}
	root, local, previous := filepath.Dir(target), t.TempDir(), t.TempDir()
	const track = "source/probe.mp3"
	writeFiles(t, previous, map[string]string{"plan/project.json": `{"name":"Первый"}`, track: "ID3-first"})
	writeFiles(t, target, map[string]string{track: "ID3-second"})
	startMedia := func() *media.Server {
		t.Helper()
		server, err := media.Start()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = server.Close(context.Background()) })
		return server
	}
	checkMedia := func(server *media.Server, project string, want int) {
		t.Helper()
		response, err := http.Get(media.FileURL(server.BaseURL(), filepath.Join(project, track)))
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("медиа %s: получен статус %d, ожидался %d", project, response.StatusCode, want)
		}
	}
	server := startMedia()
	service := NewProjectService(server, local)
	if _, err := service.Open(previous); err != nil {
		t.Fatal(err)
	}
	profile, profileDirs := treeOf(t, local)
	files, dirs := treeOf(t, root)
	_, err := service.Open(target)
	golden.AssertTypeError(t, "nonStringPath", err)
	if after, folders := treeOf(t, local); !maps.Equal(profile, after) || !slices.Equal(profileDirs, folders) {
		t.Fatal("отказ изменил выбор или историю на диске")
	}
	if after, folders := treeOf(t, root); !maps.Equal(files, after) || !slices.Equal(dirs, folders) {
		t.Fatal("отказ изменил повреждённый проект")
	}
	checkMedia(server, previous, http.StatusOK)
	checkMedia(server, target, http.StatusNotFound)

	// Новый экземпляр читает сохранённый выбор и разрешает его на новом медиасервере.
	restarted := startMedia()
	app := NewAppService(fakeProfile{path: local}, restarted, false, nil)
	snapshot, err := app.State()
	if err != nil || snapshot.Current == nil || *snapshot.Current != previous || len(snapshot.History) != 1 || snapshot.History[0].Path != previous {
		t.Fatalf("снимок после перезапуска: %+v, %v", snapshot, err)
	}
	service = NewProjectService(restarted, local)
	if view, err := service.Status(*snapshot.Current); err != nil || view.Path != previous {
		t.Fatalf("прежний проект нельзя показать: %q, %v", view.Path, err)
	}
	checkMedia(restarted, previous, http.StatusOK)
	checkMedia(restarted, target, http.StatusNotFound)

	writeFiles(t, target, map[string]string{"plan/scenes.json": string(repairedScenes)})
	if view, err := service.Open(target); err != nil || view.Path != target {
		t.Fatalf("повтор после исправления: %q, %v", view.Path, err)
	}
	snapshot, err = app.State()
	if err != nil || snapshot.Current == nil || *snapshot.Current != target || len(snapshot.History) != 2 ||
		snapshot.History[0].Path != target || snapshot.History[1].Path != previous {
		t.Fatalf("снимок после успешного повтора: %+v, %v", snapshot, err)
	}
	checkMedia(restarted, target, http.StatusOK)
}

func TestProjectServiceHistoryAndClose(t *testing.T) {
	item := golden.Load(t, "status")[0]
	for _, candidate := range golden.Load(t, "status") {
		if candidate.Name == "sample" {
			item = candidate
		}
	}
	root := item.CopyProject(t)
	local := t.TempDir()
	service := NewProjectService(&registrySpy{}, local)
	if _, err := service.Open(root); err != nil {
		t.Fatal(err)
	}
	state := store.NewLocalState(local)
	if history, _ := state.History(); len(history) != 1 || history[0].Path != root {
		t.Fatalf("история: %+v", history)
	}
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
	if current, _ := state.Current(); current != "" {
		t.Fatalf("после close текущий %q", current)
	}
	if _, err := service.Open(root); err != nil {
		t.Fatal(err)
	}
	if err := service.Forget(root); err != nil {
		t.Fatal(err)
	}
	if history, _ := state.History(); len(history) != 0 {
		t.Fatalf("после forget: %+v", history)
	}
	if current, _ := state.Current(); current != "" {
		t.Fatalf("forget не снял текущий %q", current)
	}
}

// TestProjectServiceDamagedProfile проверяет отказ до смены выбора и выдачи доступа к медиа.
// Переименование и удаление из списка требуют исправной истории. Обход восстановления
// должен дождаться обоих документов, даже если текущий проект уже известен.
func TestProjectServiceDamagedProfile(t *testing.T) {
	for _, file := range []string{store.CurrentFile, store.HistoryFile} {
		t.Run(file, func(t *testing.T) {
			root := t.TempDir()
			local, previous, project := filepath.Join(root, "profile"), filepath.Join(root, "first"), filepath.Join(root, "second")
			writeFiles(t, previous, map[string]string{"plan/project.json": `{"name":"Первый"}`})
			writeFiles(t, project, map[string]string{"plan/project.json": `{"name":"Второй"}`})
			state := store.NewLocalState(local)
			if err := state.WriteCurrent(previous); err != nil {
				t.Fatal(err)
			}
			if err := state.Touch(previous, "Первый"); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(local, file)
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			writeFiles(t, local, map[string]string{file: "{}"})
			files, dirs := treeOf(t, root)
			media := &registrySpy{}
			service := NewProjectService(media, local)
			check := func(action string, err error) {
				t.Helper()
				var format *store.FormatError
				if !errors.As(err, &format) || format.Path != path {
					t.Fatalf("%s: ожидалась ошибка формата %s, получено %v", action, path, err)
				}
				if len(media.roots) != 0 || len(media.paths) != 0 {
					t.Fatalf("%s: лишние обращения к медиасерверу: %+v", action, media)
				}
				after, folders := treeOf(t, root)
				if !maps.Equal(files, after) || !slices.Equal(dirs, folders) {
					t.Fatalf("%s изменил проект или профиль", action)
				}
			}
			opened, err := service.Open(project)
			if opened.Path != "" {
				t.Fatalf("проект открыт при отказе: %q", opened.Path)
			}
			check("Open", err)
			check("восстановление при запуске", RecoverStartupEdits(service))
			_, err = NewAppService(fakeProfile{path: local}, nil, false, nil).State()
			check("снимок приложения", err)
			check("EachKnownProject", montage.EachKnownProject(local, func(target string) error {
				t.Fatalf("началось восстановление %q", target)
				return nil
			}))
			if file == store.HistoryFile {
				_, err := service.Rename(previous, "Другое имя")
				check("Rename", err)
				check("Forget", service.Forget(previous))
			}

			// После возврата исходного документа открытие разрешено без сброса профиля.
			writeFiles(t, local, map[string]string{file: string(original)})
			if err := RecoverStartupEdits(service); err != nil {
				t.Fatal(err)
			}
			snapshot, err := NewAppService(fakeProfile{path: local}, nil, false, nil).State()
			if err != nil || snapshot.Current == nil || *snapshot.Current != previous || len(snapshot.History) != 1 || snapshot.History[0].Path != previous {
				t.Fatalf("снимок после восстановления повреждённого файла: %+v, %v", snapshot, err)
			}
			opened, err = service.Open(project)
			if err != nil || opened.Path != project || !slices.Equal(media.roots, []string{project}) || len(media.paths) != 0 {
				t.Fatalf("повторное открытие: %q, %v, %+v", opened.Path, err, media)
			}
			if current, err := state.Current(); err != nil || current != project {
				t.Fatalf("выбор после открытия: %q, %v", current, err)
			}
			if history, err := state.History(); err != nil || len(history) != 2 || history[0].Path != project || history[1].Path != previous {
				t.Fatalf("история после открытия: %+v, %v", history, err)
			}
		})
	}
}
