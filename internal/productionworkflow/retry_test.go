package productionworkflow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/providers"
	"songframe/internal/tools"
)

// textRetryRun использует только синтетический проект и заглушки: ни один инструмент или
// каталог не проваливается к настоящему исполнителю. Извлечение кадра пишет текстовый маркер.
func textRetryRun(t *testing.T) *goldenRun {
	t.Helper()
	run := ownRun(t)
	t.Cleanup(mediaadapters.Register(mediatest.ID, refsTestRules{requestRules{Service: &mediatest.Service{Dir: t.TempDir()}}}))
	stub := func(_ context.Context, _, name string, args []string) (tools.Result, error) {
		code := 0
		switch {
		case name == "continuity_brief":
			return tools.Result{Code: &code, Stdout: `{}`}, nil
		case name == "media_request" && len(args) > 0 && args[0] == "capabilities":
			return tools.Result{Code: &code, Stdout: refsCaps}, nil
		default:
			return tools.Result{}, fmt.Errorf("неожиданный инструмент синтетического теста: %s %v", name, args)
		}
	}
	run.workflow.options.Run = stub
	run.workflow.options.Catalog = &providers.Catalogs{Run: stub}
	run.workflow.options.ExtractFrame = fakeExtractFrame
	paid, ok := providers.PaidAdapter(mediatest.ID)
	if !ok {
		t.Fatal("нет тестового адаптера")
	}
	video := providers.NewPaidMedia(paid, "video", providers.PaidOptions{
		Run: stub, Catalogs: &providers.Catalogs{Run: stub}, ValidateImage: func(string) bool { return true },
	})
	run.workflow.options.VideoMedia = func(provider string) (*providers.PaidMedia, bool) { return video, provider == mediatest.ID }
	state := t.TempDir()
	previousState := mediaadapters.StateDir
	mediaadapters.StateDir = func() (string, error) { return state, nil }
	t.Cleanup(func() { mediaadapters.StateDir = previousState })
	return run
}

// textRetryPackage создаёт только JSON для текстовой доработки описания; видео, картинки,
// кодеки и инструменты подготовки опор этому сценарию не нужны.
func textRetryPackage(t *testing.T, run *goldenRun) string {
	t.Helper()
	directory := filepath.Join(run.project, "plan", "batches", "M01-attempt-01")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	workflow := dynvalue.NewObject()
	workflow.Set("schema_version", float64(1))
	workflow.Set("shot", "M01")
	workflow.Set("stage", "description_review")
	workflow.Set("scene_sha256", production.CurrentShotFingerprint(run.project, "M01"))
	decision := dynvalue.NewObject()
	decision.Set("stage", "description_review")
	decision.Set("verdict", "revise")
	workflow.Set("decision", decision)
	if err := writeJSON(filepath.Join(directory, "workflow.json"), workflow); err != nil {
		t.Fatal(err)
	}
	return directory
}

// TestTextRetryStartParameters доказывает постоянную запись исходных параметров всех текстовых
// действий. Перезапуск без истории заданий и повторное чтение не меняют готовую failed-запись.
func TestTextRetryStartParameters(t *testing.T) {
	for _, action := range []string{"prepare", "revise", "continue", "references"} {
		t.Run(action, func(t *testing.T) {
			run := textRetryRun(t)
			note, stage, count := "  Сохранить паузу.\n", "description", 2
			input := StartInput{Project: run.project, Shot: "M01", Action: action, Note: &note, Stage: &stage,
				Keyframes: &count, Looks: []string{"mira", "boat"}, Method: "keyframes"}
			if action == "references" {
				input.Action, input.Method, count = "prepare", "references", 0
			} else if action != "prepare" {
				input.PackageDir = textRetryPackage(t, run)
			}
			want := fmt.Sprintf(`{"action":%q,"note":"  Сохранить паузу.\n","stage":"description","keyframes":%d,"looks":["mira","boat"],"method":%q}`, input.Action, count, input.Method)
			view, err := run.workflow.Start(context.Background(), input)
			if err != nil {
				t.Fatal(err)
			}
			assertTextRetry(t, view.Retry, want)
			stored := run.workflow.store.Read(run.project, "M01")
			if stored == nil || dynvalue.Stringify(stored.Tree.Value("retry")) != want {
				t.Fatal("параметры отсутствуют на постоянной границе запуска")
			}
			stored.Proposal().Set("status", "failed")
			stored.Tree.Set("unknown", "сохранить неизвестное поле")
			stored.Tree.Value("retry").(*dynvalue.Object).Set("future", "расширение параметров")
			if err := run.workflow.store.Write(run.project, "M01", stored); err != nil {
				t.Fatal(err)
			}
			path := run.workflow.store.Path(run.project, "M01")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			options := run.workflow.options
			options.Agents = &fakeAgents{}
			fresh := New(options)
			for range 2 {
				view, err = fresh.View(run.project, "M01", input.PackageDir)
				if err != nil {
					t.Fatal(err)
				}
				assertTextRetry(t, view.Retry, want)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("чтение переписало предложение или его расширения: %v", err)
			}
		})
	}
}

// assertTextRetry сравнивает DTO с ожидаемыми исходными параметрами, включая пробелы заметки,
// нулевое число опор и порядок выбранных образов. Пути контекста в DTO не входят.
func assertTextRetry(t *testing.T, retry *RetryInput, want string) {
	t.Helper()
	data, err := json.Marshal(retry)
	if err != nil {
		t.Fatal(err)
	}
	var value, expected any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(value, expected) {
		t.Fatalf("параметры повтора: %s, ожидались %s", data, want)
	}
}

// assertStoredTextRetry проверяет также отсутствие ошибки чтения параметров сохранённой записи.
func assertStoredTextRetry(t *testing.T, stored *Stored, want string) {
	t.Helper()
	retry, err := stored.Retry()
	if err != nil {
		t.Fatal(err)
	}
	assertTextRetry(t, retry, want)
}

// TestTextRetryCorruptionDoesNotFallback отличает повреждённое поле от старой записи без retry.
// View и Start отказывают до refresh даже при running без истории задания: байты не меняются.
func TestTextRetryCorruptionDoesNotFallback(t *testing.T) {
	for _, corrupt := range []string{
		`null`, `false`, `"повреждено"`, `[]`, `{}`, `{"action":"unknown"}`,
		`{"action":"prepare","note":null}`, `{"action":"prepare","stage":null}`,
		`{"action":"prepare","stage":"request"}`, `{"action":"prepare","keyframes":null}`,
		`{"action":"prepare","keyframes":0.5}`, `{"action":"prepare","keyframes":"2"}`,
		`{"action":"prepare","looks":null}`, `{"action":"prepare","looks":[null]}`,
		`{"action":"prepare","looks":[1]}`, `{"action":"prepare","method":null}`,
		`{"action":"prepare","method":"unknown"}`, `{"action":"prepare","method":""}`,
	} {
		t.Run(corrupt, func(t *testing.T) {
			run := textRetryRun(t)
			stored := inputProposal(t, run, "M01")
			stored.Proposal().Set("status", "running")
			value, err := dynvalue.Parse([]byte(corrupt))
			if err != nil {
				t.Fatal(err)
			}
			stored.Tree.Set("retry", value)
			if err := run.workflow.store.Write(run.project, "M01", stored); err != nil {
				t.Fatal(err)
			}
			path := run.workflow.store.Path(run.project, "M01")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			fresh := New(run.workflow.options)
			if _, err := fresh.View(run.project, "M01", ""); err == nil || err.Error() != textRetryParametersInvalid {
				t.Fatalf("повреждение скрыто при чтении: %v", err)
			}
			if _, err := fresh.Start(context.Background(), StartInput{Project: run.project, Shot: "M01", Action: "prepare"}); err == nil || err.Error() != textRetryParametersInvalid {
				t.Fatalf("повреждение позволило повтор с другим выбором: %v", err)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("ошибка чтения изменила исходную запись: %v", err)
			}
			if len(run.agents.starts) != 0 {
				t.Fatal("ошибка чтения запустила новое задание")
			}
		})
	}
}

// TestTextRetryOptionalAndLegacy различает отсутствие выбора и пустой список и доказывает,
// что старая запись без retry читается без миграции и без записи значений по умолчанию.
func TestTextRetryOptionalAndLegacy(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		t.Run(fmt.Sprint(explicit), func(t *testing.T) {
			run := textRetryRun(t)
			input := StartInput{Project: run.project, Shot: "M01", Action: "prepare"}
			want := `{"action":"prepare"}`
			if explicit {
				zero := 0
				input.Keyframes, input.Looks = &zero, []string{}
				want = `{"action":"prepare","keyframes":0,"looks":[]}`
			}
			view, err := run.workflow.Start(context.Background(), input)
			if err != nil {
				t.Fatal(err)
			}
			assertTextRetry(t, view.Retry, want)
			stored := run.workflow.store.Read(run.project, "M01")
			stored.Proposal().Set("status", "failed")
			stored.Tree.Delete("retry")
			if err := run.workflow.store.Write(run.project, "M01", stored); err != nil {
				t.Fatal(err)
			}
			path := run.workflow.store.Path(run.project, "M01")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			view, err = New(run.workflow.options).View(run.project, "M01", "")
			if err != nil || view.Retry != nil {
				t.Fatalf("старой записи приписаны параметры: %+v, %v", view.Retry, err)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("чтение мигрировало старую запись: %v", err)
			}
		})
	}
}

// TestTextRetryInputSnapshot меняет исходные указатели во время подготовки: сохранённый повтор
// должен остаться снимком начала Start, а не случайным состоянием вызывающей стороны после ожидания.
func TestTextRetryInputSnapshot(t *testing.T) {
	run := textRetryRun(t)
	note, stage, count := "Первое замечание", "description", 2
	looks := []string{"mira"}
	input := StartInput{Project: run.project, Shot: "M01", Action: "prepare", Note: &note, Stage: &stage, Keyframes: &count, Looks: looks}
	want := `{"action":"prepare","note":"Первое замечание","stage":"description","keyframes":2,"looks":["mira"]}`
	stub := run.workflow.options.Run
	run.workflow.options.Run = func(ctx context.Context, project, name string, args []string) (tools.Result, error) {
		note, stage, count, looks[0] = "Другое замечание", "prompt", 0, "boat"
		return stub(ctx, project, name, args)
	}
	view, err := run.workflow.Start(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	assertTextRetry(t, view.Retry, want)
}
