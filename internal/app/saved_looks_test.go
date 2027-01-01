package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"songframe/internal/golden"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediatest"
	"songframe/internal/productionworkflow"
	"songframe/internal/savedlooks"
	"songframe/internal/toolrt"
)

// looksProject — проект с выбранным провайдером видео и одним сохранённым референсом из трёх
// снимков.
func looksProject(t *testing.T, provider string) string {
	t.Helper()
	project := t.TempDir()
	for _, dir := range []string{"plan", "source/heroes"} {
		if err := os.MkdirAll(filepath.Join(project, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	document := `{"name": "Клип", "generation": {"video": {"provider": "` + provider + `", "provider_selected": true}}}`
	manifest := `{"schema_version": 1, "track": null, "lyrics": null, "idea": null, "cover": null, "references": [
		{"id": "hero", "kind": "character", "name": "Герой", "short_name": "Герой", "description": "", "prompt": null, "files": [
			{"path": "heroes/front.png", "sha256": "s1", "bytes": 1, "view": "front", "note": ""},
			{"path": "heroes/side.png", "sha256": "s2", "bytes": 1, "view": "side", "note": ""},
			{"path": "heroes/back.png", "sha256": "s3", "bytes": 1, "view": "back", "note": ""}]}], "updated_at": ""}`
	for path, text := range map[string]string{"plan/project.json": document, "source/manifest.json": manifest} {
		if err := os.WriteFile(filepath.Join(project, path), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return project
}

// TestSavedLooksService — путь окна образа на тестовом провайдере: статусы, создание из снимков
// референса, отвязка, привязка готового образа, удаление из аккаунта; проект не меняется.
func TestSavedLooksService(t *testing.T) {
	ctx := context.Background()
	service, err := mediatest.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Register())
	state := t.TempDir()
	looks := &SavedLooksService{stateDir: func() (string, error) { return state, nil }}
	project := looksProject(t, mediatest.ID)
	writeFiles(t, project, map[string]string{
		"source/heroes/front.png": string(mediatest.BuiltinPNG),
		"source/heroes/side.png":  string(mediatest.BuiltinPNG),
	})
	before := treeDigest(t, project)

	view, err := looks.View(ctx, project, false)
	if err != nil || !view.Supported || view.Report == nil || view.Report.States[0].Status != savedlooks.StatusNone || view.Rules.ExtraMax != 2 {
		t.Fatalf("начальный вид %+v %v", view, err)
	}
	if _, err := looks.Create(ctx, project, "hero", SavedLookInput{Name: "Герой", Kind: "character", Cover: "heroes/front.png", Extra: []string{"heroes/elsewhere.png"}}); err == nil || err != errLookFile {
		t.Fatalf("чужой снимок: %v", err)
	}
	if _, err := looks.Create(ctx, project, "nobody", SavedLookInput{Name: "Х", Kind: "character", Cover: "heroes/front.png"}); err != errLookReference {
		t.Fatalf("несохранённый референс: %v", err)
	}
	view, err = looks.Create(ctx, project, "hero", SavedLookInput{Name: "Герой", Description: "Man.", Kind: "character", Cover: "heroes/front.png", Extra: []string{"heroes/side.png"}})
	if err != nil || view.Report.States[0].Status != savedlooks.StatusReady || view.Report.States[0].Look != "look-1" {
		t.Fatalf("после создания %+v %v", view, err)
	}
	created := service.Calls("create_look")
	if len(created) != 1 || created[0].Value("cover") != "front.png" {
		t.Fatalf("создание %v", created)
	}
	if view, err = looks.Unbind(ctx, project, "hero"); err != nil || view.Report.States[0].Status != savedlooks.StatusNone || len(view.Report.Looks) != 1 {
		t.Fatalf("после отвязки %+v %v", view, err)
	}
	if _, err := looks.Bind(ctx, project, "hero", "look-404", false); err != errLookNotInAccount {
		t.Fatalf("чужой образ: %v", err)
	}
	if view, err = looks.Bind(ctx, project, "hero", "look-1", false); err != nil || view.Report == nil ||
		view.Report.Account != mediatest.DefaultAccount || view.Report.Count != 1 || len(view.Report.Looks) != 1 ||
		view.Report.Looks[0].ID != "look-1" || len(view.Report.States) != 1 || view.Report.States[0].Status != savedlooks.StatusReady {
		t.Fatalf("после привязки %+v %v", view, err)
	}
	t.Run("bound", func(t *testing.T) {
		checkLookListFailure(t, service, state, project, view)
	})
	if view, err = looks.Remove(ctx, project, "look-1"); err != nil || view.Report.States[0].Status != savedlooks.StatusNone || len(view.Report.Looks) != 0 {
		t.Fatalf("после удаления %+v %v", view, err)
	}
	if treeDigest(t, project) != before {
		t.Fatal("действия с образами изменили проект")
	}

	t.Run("removed", func(t *testing.T) {
		checkLookListFailure(t, service, state, project, view)
	})
	t.Run("unknown", func(t *testing.T) {
		checkLookListFailure(t, service, t.TempDir(), project, SavedLooksView{})
	})
}

// TestSavedLooksCache — повторный вид, вид после действия и отвязка берут библиотеку из памяти;
// создание, привязка и удаление берут один свежий список, явное обновление тоже просит список.
func TestSavedLooksCache(t *testing.T) {
	ctx := context.Background()
	service, err := mediatest.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Register())
	state := t.TempDir()
	looks := &SavedLooksService{stateDir: func() (string, error) { return state, nil }}
	project := looksProject(t, mediatest.ID)
	lists := func() int { return len(service.Calls("list_looks")) }

	view, err := looks.View(ctx, project, false)
	if err != nil || view.CheckedAt == "" || view.Previous || lists() != 1 {
		t.Fatalf("первый вид %+v %v, списков %d", view, err, lists())
	}
	if _, err := looks.View(ctx, project, false); err != nil || lists() != 1 {
		t.Fatalf("повторный вид: списков %d, %v", lists(), err)
	}
	listsBeforeCreate := lists()
	view, err = looks.Create(ctx, project, "hero", SavedLookInput{Name: "Герой", Kind: "character", Cover: "heroes/front.png", Extra: []string{"heroes/side.png"}})
	if err != nil || len(view.Report.Looks) != 1 || lists() != listsBeforeCreate+1 {
		t.Fatalf("создание %+v %v, списков %d", view, err, lists())
	}
	if view, err = looks.Unbind(ctx, project, "hero"); err != nil || len(view.Report.Looks) != 1 || lists() != listsBeforeCreate+1 {
		t.Fatalf("отвязка %+v %v, списков %d", view, err, lists())
	}
	if view, err = looks.Bind(ctx, project, "hero", "look-1", false); err != nil || view.Report.States[0].Status != savedlooks.StatusReady || lists() != listsBeforeCreate+2 {
		t.Fatalf("привязка %+v %v, списков %d", view, err, lists())
	}
	if view, err = looks.Remove(ctx, project, "look-1"); err != nil || len(view.Report.Looks) != 0 || lists() != listsBeforeCreate+3 {
		t.Fatalf("удаление %+v %v, списков %d", view, err, lists())
	}
	if _, err := looks.View(ctx, project, true); err != nil || lists() != listsBeforeCreate+4 {
		t.Fatalf("явное обновление: списков %d, %v", lists(), err)
	}
}

// TestSavedLooksForeign — образ героя другого клипа: виден с владельцем, без подтверждения не
// привязывается, с подтверждением привязывается и становится подходящим этому референсу.
func TestSavedLooksForeign(t *testing.T) {
	ctx := context.Background()
	service, err := mediatest.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Register())
	state := t.TempDir()
	looks := &SavedLooksService{stateDir: func() (string, error) { return state, nil }}
	project := looksProject(t, mediatest.ID)
	garden := filepath.Join(t.TempDir(), "ogorod")
	if err := os.Rename(looksProject(t, mediatest.ID), garden); err != nil {
		t.Fatal(err)
	}
	manifest := `{"schema_version": 1, "track": null, "lyrics": null, "idea": null, "cover": null, "references": [
		{"id": "ivan", "kind": "character", "name": "Иван", "short_name": "Иван", "description": "", "prompt": null, "files": [
			{"path": "heroes/ivan.png", "sha256": "i1", "bytes": 1, "view": "front", "note": ""},
			{"path": "heroes/ivan-2.png", "sha256": "i2", "bytes": 1, "view": "side", "note": ""}]}], "updated_at": ""}`
	if err := os.WriteFile(filepath.Join(garden, "source", "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := looks.Create(ctx, garden, "ivan", SavedLookInput{Name: "Иван", Kind: "character", Cover: "heroes/ivan.png", Extra: []string{"heroes/ivan-2.png"}}); err != nil {
		t.Fatal(err)
	}
	view, err := looks.View(ctx, project, false)
	if err != nil || len(view.Report.Looks) != 1 || len(view.Report.Looks[0].Owners) != 1 || view.Report.Looks[0].Owners[0] != (savedlooks.Owner{Clip: "ogorod", Hero: "Иван"}) {
		t.Fatalf("образ другого клипа %+v %v", view.Report, err)
	}
	if len(view.Report.States[0].Matches) != 0 {
		t.Fatalf("образ Ивана подходит Герою: %+v", view.Report.States[0])
	}
	look := view.Report.Looks[0].ID
	if _, err := looks.Bind(ctx, project, "hero", look, false); err != errLookForeign {
		t.Fatalf("привязка без подтверждения: %v", err)
	}
	if view, err = looks.Bind(ctx, project, "hero", look, true); err != nil || view.Report.States[0].Status != savedlooks.StatusReady || len(view.Report.States[0].Matches) != 1 {
		t.Fatalf("привязка с подтверждением %+v %v", view.Report, err)
	}
}

// TestSavedLooksUnsupported — если провайдер не выбран или не поддерживает образы, блок скрыт.
// Даже прямой вызов из уже открытого окна не должен затронуть аккаунт и прежние привязки.
func TestSavedLooksUnsupported(t *testing.T) {
	ctx := context.Background()
	check := func(t *testing.T, project, wantProvider string) {
		service, err := mediatest.New(t.TempDir(), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(service.Register())

		state := t.TempDir()
		writeFiles(t, project, map[string]string{
			"source/heroes/front.png": string(mediatest.BuiltinPNG),
			"source/heroes/side.png":  string(mediatest.BuiltinPNG),
		})
		store := savedlooks.Store{Dir: state}
		binding := savedlooks.Binding{Account: mediatest.DefaultAccount, Project: project, Reference: "hero", Look: "look-1", Images: []string{"s1"}}
		if err := store.Bind(mediatest.ID, binding); err != nil {
			t.Fatal(err)
		}
		files, bindings := treeDigest(t, project), treeDigest(t, state)
		looks := &SavedLooksService{models: unexpectedLookModel{t}, stateDir: func() (string, error) {
			t.Error("запрошен каталог привязок без поддержки образов")
			return state, nil
		}}
		checkEffects := func(action string) {
			t.Helper()
			if calls := service.Calls(""); len(calls) != 0 {
				t.Fatalf("%s: вызовов провайдера %d, первый — %v", action, len(calls), calls[0].Value("action"))
			}
			if treeDigest(t, project) != files || treeDigest(t, state) != bindings {
				t.Fatalf("%s: изменились файлы проекта или привязки", action)
			}
		}
		for _, refresh := range []bool{false, true} {
			view, err := looks.View(ctx, project, refresh)
			if err != nil || view != (SavedLooksView{Provider: wantProvider}) {
				t.Fatalf("View при refresh=%v: %+v %v", refresh, view, err)
			}
			checkEffects("View")
		}
		shot, err := looks.Shot(ctx, project, "M01", "references", "")
		if err != nil || !reflect.DeepEqual(shot, ShotLooksView{Kinds: []string{}, Heroes: []ShotLook{}}) {
			t.Fatalf("Shot: %+v %v", shot, err)
		}
		checkEffects("Shot")

		denied := func(action string, view SavedLooksView, err error) {
			t.Helper()
			if !errors.Is(err, errLooksUnsupported) || view != (SavedLooksView{}) {
				t.Fatalf("%s: ожидался отказ без результата, получено %+v %v", action, view, err)
			}
			// Окно получает объяснение сервиса целиком, на любом языке.
			if strings.TrimSpace(err.Error()) == "" || err.Error() != errLooksUnsupported.Error() {
				t.Fatalf("%s: потеряно или изменено объяснение отказа: %q", action, err)
			}
			checkEffects(action)
		}
		input := SavedLookInput{Name: "Герой", Kind: "character", Cover: "heroes/front.png", Extra: []string{"heroes/side.png"}}
		view, err := looks.Create(ctx, project, "hero", input)
		denied("Create", view, err)
		view, err = looks.Bind(ctx, project, "hero", "look-1", false)
		denied("Bind", view, err)
		view, err = looks.Unbind(ctx, project, "hero")
		denied("Unbind", view, err)
		view, err = looks.Remove(ctx, project, "look-1")
		denied("Remove", view, err)
	}

	t.Run("empty", func(t *testing.T) {
		check(t, looksProject(t, ""), "")
	})
	t.Run("unknown", func(t *testing.T) {
		check(t, looksProject(t, "none"), "none")
	})
	t.Run("without-library", func(t *testing.T) {
		const provider = "test-basic"
		t.Cleanup(mediaadapters.Register(provider, rulesOnly{}))
		check(t, looksProject(t, provider), provider)
	})
	t.Run("unconfirmed", func(t *testing.T) {
		// Рабочая библиотека подключена, но одного ID в настройках недостаточно.
		project := looksProject(t, mediatest.ID)
		writeFiles(t, project, map[string]string{
			"plan/project.json": `{"name":"Клип","generation":{"video":{"provider":"test","provider_selected":false}}}`,
		})
		check(t, project, "")
	})
}

// unexpectedLookModel замечает лишний подбор модели даже при пустом ответе Shot.
type unexpectedLookModel struct{ t *testing.T }

func (m unexpectedLookModel) ExpectedLookModelForChoice(context.Context, string, string, string) (productionworkflow.LookModel, error) {
	m.t.Error("запрошена модель плана без поддержки образов")
	return productionworkflow.LookModel{}, nil
}

// treeDigest — пути и байты всех файлов папки: проверка, что проект не изменился.
func treeDigest(t *testing.T, dir string) string {
	t.Helper()
	var builder strings.Builder
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		relative, _ := filepath.Rel(dir, path)
		builder.WriteString(relative + "\x00" + string(data) + "\x00")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return builder.String()
}

// TestSavedLooksShot — герои «В кадре» плана со статусами образов: мир не входит, привязанный
// образ — ready, остальные — none; провайдер без образов — Supported false.
func TestSavedLooksShot(t *testing.T) {
	ctx := context.Background()
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	if err := os.CopyFS(project, os.DirFS(filepath.Join(root, "checks-base", "project"))); err != nil {
		t.Fatal(err)
	}
	document := `{"schema_version":1,"name":"Клип","fps":30,"generation":{"video":{"provider":"test","provider_selected":true}}}`
	if err := os.WriteFile(filepath.Join(project, "plan", "project.json"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	service, err := mediatest.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Register())
	state := t.TempDir()
	looks := &SavedLooksService{stateDir: func() (string, error) { return state, nil }, models: fixedLookModel{Model: "test-cheap", Limit: 3, Kinds: []string{"character"}}}
	entry := toolrt.NewDict()
	entry.Set("id", "look-9")
	entry.Set("name", "Лодка")
	values := toolrt.NewDict()
	values.Set("saved_looks", []any{entry})
	if err := service.Configure(values); err != nil {
		t.Fatal(err)
	}
	if _, err := looks.Bind(ctx, project, "boat", "look-9", false); err != nil {
		t.Fatal(err)
	}
	view, err := looks.Shot(ctx, project, "M01", "", "chosen")
	if err != nil || !view.Supported || view.Error != "" || view.Model != "chosen" || view.Limit != 3 || len(view.Kinds) != 1 {
		t.Fatalf("вид %+v %v", view, err)
	}
	want := []ShotLook{{Code: "boat", Name: "Лодка", Kind: "vehicle", Status: savedlooks.StatusReady, Look: "look-9", LookName: "Лодка"}, {Code: "pier", Name: "Причал", Kind: "location", Status: savedlooks.StatusNone}}
	if len(view.Heroes) != len(want) || view.Heroes[0] != want[0] || view.Heroes[1] != want[1] {
		t.Fatalf("герои %+v", view.Heroes)
	}
	unsupported := looksProject(t, "none")
	if view, err := looks.Shot(ctx, unsupported, "M01", "", ""); err != nil || view.Supported || view.Heroes == nil || len(view.Heroes) != 0 {
		t.Fatalf("без образов %+v %v", view, err)
	}
}

// fixedLookModel — ожидаемая модель плана без прохода производства.
type fixedLookModel productionworkflow.LookModel

func (m fixedLookModel) ExpectedLookModelForChoice(_ context.Context, _, _, choice string) (productionworkflow.LookModel, error) {
	model := productionworkflow.LookModel(m)
	if choice != "" {
		model.Model = choice
	}
	return model, nil
}

// failedLookList следит за обращениями к провайдеру при недоступной библиотеке.
type failedLookList struct {
	*mediatest.Service
	reason          string
	err             error
	before, creates int
}

// ListSavedLooks сохраняет ошибку текущего запроса для проверки через errors.Is.
func (s *failedLookList) ListSavedLooks(ctx context.Context, timeout time.Duration) (mediaapi.SavedLookLibrary, error) {
	library, err := s.Service.ListSavedLooks(ctx, timeout)
	s.err = err
	return library, err
}

// При looks_error тестовый сервис отказывает до записи create_look в журнал.
func (s *failedLookList) CreateSavedLook(ctx context.Context, draft mediaapi.SavedLookDraft, timeout time.Duration) (mediaapi.SavedLook, error) {
	s.creates++
	return s.Service.CreateSavedLook(ctx, draft, timeout)
}

// failLookLists ограничивает сбой одним подтестом, чтобы затем проверить успешное действие.
func failLookLists(t *testing.T, service *mediatest.Service, message string) *failedLookList {
	t.Helper()
	set := func(value string) {
		t.Helper()
		config := toolrt.NewDict()
		config.Set("looks_error", value)
		if err := service.Configure(config); err != nil {
			t.Fatal(err)
		}
	}
	set(message)
	t.Cleanup(func() { set("") })
	probe := &failedLookList{Service: service, reason: message, before: len(service.Calls(""))}
	t.Cleanup(mediaadapters.Register(mediatest.ID, probe))
	return probe
}

// checkList допускает ровно один запрос списка с заданной ошибкой за действие.
func (s *failedLookList) checkList(t *testing.T, action string) {
	t.Helper()
	calls := s.Calls("")
	if len(calls) != s.before+1 || calls[s.before].Value("action") != "list_looks" || s.creates != 0 {
		t.Fatalf("%s: ожидался только запрос списка, вызовов до %d, после %d, попыток создания %d", action, s.before, len(calls), s.creates)
	}
	s.before = len(calls)
	if s.err == nil || s.err.Error() != s.reason {
		t.Fatalf("%s: провайдер не вернул заданную ошибку списка: %v", action, s.err)
	}
}

// denied отличает исходный отказ провайдера от подмены причины и потери объяснения.
func (s *failedLookList) denied(t *testing.T, action string, view SavedLooksView, err error) {
	t.Helper()
	s.checkList(t, action)
	if !errors.Is(err, s.err) || view != (SavedLooksView{}) {
		t.Fatalf("%s: ожидался отказ из-за сбоя списка без результата, получено %+v %v", action, view, err)
	}
	if err.Error() != s.reason {
		t.Fatalf("%s: изменено объяснение провайдера: %q", action, err)
	}
}

// checkLookListFailure различает пустую и неизвестную библиотеку. Прежние данные годятся
// для показа, но не разрешают создать образ или привязать его без свежего списка.
func checkLookListFailure(t *testing.T, service *mediatest.Service, state, project string, previous SavedLooksView) {
	ctx := context.Background()
	probe := failLookLists(t, service, "Войдите в тестовый сервис.")
	looks := &SavedLooksService{stateDir: func() (string, error) { return state, nil }}
	files, bindings := treeDigest(t, project), treeDigest(t, state)
	checkFiles := func(action string) {
		t.Helper()
		if treeDigest(t, project) != files || treeDigest(t, state) != bindings {
			t.Fatalf("%s: изменились исходники или привязки", action)
		}
	}

	known := previous.Report != nil
	rules := service.SavedLookRules()
	view, err := looks.View(ctx, project, known)
	probe.checkList(t, "View")
	checkFiles("View")
	if err != nil || !view.Supported || view.Provider != mediatest.ID || !reflect.DeepEqual(view.Rules, &rules) || view.Previous != known {
		t.Fatalf("вид при сбое списка: %+v %v", view, err)
	}
	if (known && previous.CheckedAt == "") || view.CheckedAt != previous.CheckedAt || !reflect.DeepEqual(view.Report, previous.Report) {
		t.Fatalf("статусы и время: %+v %q, ожидались %+v %q", view.Report, view.CheckedAt, previous.Report, previous.CheckedAt)
	}
	if view.Error != probe.reason {
		t.Fatalf("потеряно объяснение провайдера: %q", view.Error)
	}

	input := SavedLookInput{Name: "Другой", Kind: "character", Cover: "heroes/front.png", Extra: []string{"heroes/side.png"}}
	view, err = looks.Create(ctx, project, "hero", input)
	probe.denied(t, "Create", view, err)
	checkFiles("Create")
	view, err = looks.Bind(ctx, project, "hero", "look-1", false)
	probe.denied(t, "Bind", view, err)
	checkFiles("Bind")
}
