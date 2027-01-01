package productionworkflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/production"
)

func TestShootingModelFromOwnDescription(t *testing.T) {
	tests := []struct {
		name, preferred, want, reason string
		frames                        int
	}{
		{name: "приоритет над настройками проекта", preferred: "test-keyframes", want: "test-keyframes", frames: 2},
		{name: "добавлена промежуточная опора", preferred: "test-cheap", want: "test-keyframes", reason: "keyframe_1", frames: 3},
		{name: "модель исчезла из каталога", preferred: "test-discontinued", want: "test-cheap", reason: "image_to_video", frames: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			run := ownRun(t)
			preferModel(t, run, "test-cheap")
			w := requestWorkflow(t, run)
			configPath := filepath.Join(run.project, "plan", "project.json")
			before, err := os.ReadFile(configPath)
			if err != nil {
				t.Fatal(err)
			}
			view, err := w.SaveOwn(ctx, OwnInput{
				Project: run.project, Shot: "M01", Stage: "description", ShootingModel: tt.preferred,
				Description: "Лодка возвращается к причалу.", RequestSeconds: 9, Keyframes: ownFrames(tt.frames, 9),
			})
			if err != nil || view.PackageDir == nil {
				t.Fatalf("новое описание: %v, %v", view.PackageDir, err)
			}
			dir := *view.PackageDir
			if got := workflowOf(t, run, dir).Value(shootingModelKey); got != tt.preferred {
				t.Fatalf("сохранённый выбор модели: %v", got)
			}
			decideApprove(t, run, dir)
			for index := 1; index <= tt.frames; index++ {
				id := "K" + twoDigits(index)
				path := editPNG(t, run, "source/props/"+id+".png", id)
				runTool(t, run.project, "shot_workflow", "approve", "--dir", dir, id, path)
			}
			prompt := OwnInput{Project: run.project, Shot: "M01", PackageDir: dir, Stage: "prompt", Prompt: "Лодка возвращается к причалу.", ShootingModel: "test-short"}
			if _, err := w.SaveOwn(ctx, prompt); err == nil || err.Error() != textShootingModelNewAttempt {
				t.Fatalf("модель попытки поменялась при сохранении промпта: %v", err)
			}
			prompt.ShootingModel = ""
			if _, err := w.SaveOwn(ctx, prompt); err != nil {
				t.Fatal(err)
			}
			decideApprove(t, run, dir)
			w = requestWorkflow(t, run)
			view, err = w.PrepareRequest(ctx, run.project, "M01", dir, nil)
			if err != nil || view.Stage == nil || *view.Stage != "request_choice" {
				t.Fatalf("перед оплатой: %v, %v", view.Stage, err)
			}
			request := requestFile(t, dir, "request-01")
			selection := request.Value("model_selection")
			if request.Value("model") != tt.want || dynvalue.Get(selection, "preferredModel") != tt.preferred ||
				dynvalue.Get(selection, "selectedModel") != tt.want ||
				!strings.Contains(dynvalue.ToString(dynvalue.Get(selection, "reason")), tt.reason) {
				t.Fatalf("выбор модели и объяснение: %s", dynvalue.Stringify(selection))
			}
			pkg, err := production.ReadPackage(run.project, dir)
			if err != nil || pkg.Pending() == nil || pkg.Request == nil ||
				pkg.Request.GenerationID != nil || len(pkg.Request.ModelSelection) == 0 {
				t.Fatalf("альтернатива требует обычного подтверждения: %+v, %v", pkg, err)
			}
			if tt.preferred == tt.want {
				if _, err := w.PrepareRequest(ctx, run.project, "M01", dir, &RequestChange{Model: "test-cheap"}); err != nil {
					t.Fatal(err)
				}
				if changed := requestFile(t, dir, "request-02"); changed.Value("model") != "test-cheap" ||
					dynvalue.Get(changed.Value("model_selection"), "preferredModel") != "test-cheap" {
					t.Fatalf("ручной выбор модели: %s", dynvalue.Stringify(changed.Value("model_selection")))
				}
				if preserved := requestFile(t, dir, "request-01"); !dynvalue.DeepStrictEqual(preserved, request) {
					t.Fatal("перестроение изменило прежний запрос")
				}
			}
			if after, err := os.ReadFile(configPath); err != nil || string(after) != string(before) {
				t.Fatal("выбор модели поменял настройки проекта", err)
			}
		})
	}
}

func TestShootingModelFromAgentStart(t *testing.T) {
	ctx := t.Context()
	run := ownRun(t)
	preferModel(t, run, "test-cheap")
	w := requestWorkflow(t, run)
	view, err := w.Start(ctx, StartInput{Project: run.project, Shot: "M01", Action: "prepare", ShootingModel: "test-keyframes"})
	if err != nil || view.Retry == nil || view.Retry.ShootingModel != "test-keyframes" {
		t.Fatalf("выбор для повтора подготовки: %+v, %v", view.Retry, err)
	}
	started := run.agents.starts[len(run.agents.starts)-1]
	tree, err := dynvalue.Parse([]byte(started.Context))
	if err != nil || dynvalue.GetPath(tree, "settings", "model") != "test-keyframes" {
		t.Fatalf("контекст выбранной модели: %s, %v", started.Context, err)
	}
	job := run.agents.last(t)
	job.Result = `{"schemaVersion":1,"stage":"description","description":"Лодка возвращается к причалу.","requestSeconds":9,"keyframes":[` +
		`{"id":"K01","role":"first","timeSeconds":0,"prompt":"Лодка вдали","referencePaths":[]},` +
		`{"id":"K02","role":"last","timeSeconds":9,"prompt":"Лодка у причала","referencePaths":[]}]}`
	job.Status = "completed"
	exitCode := 0
	job.ExitCode = &exitCode
	if _, err := w.View(run.project, "M01", ""); err != nil {
		t.Fatal(err)
	}
	view, err = w.Apply(ctx, run.project, "M01", "", w.store.Read(run.project, "M01").ID())
	if err != nil || view.PackageDir == nil {
		t.Fatalf("применение описания агента: %v, %v", view.PackageDir, err)
	}
	if got := workflowOf(t, run, *view.PackageDir).Value(shootingModelKey); got != "test-keyframes" {
		t.Fatalf("закреплённая модель: %v", got)
	}
}

func TestShootingModelKeepsExplicitChoiceWithMarkedLook(t *testing.T) {
	run := ownRun(t)
	w, service, store := looksWorkflow(t, run, looksCaps)
	if model, err := w.ExpectedLookModelForChoice(t.Context(), run.project, "", "test-keyframes"); err != nil || model.Model != "test-keyframes" || model.Limit != 0 {
		t.Fatalf("предупреждения об образах для выбранной модели: %+v, %v", model, err)
	}
	dir := promptReady(t, run, 2)
	markedPrompt(t, dir, "Лодка [@boat] плывёт к причалу.\n")
	bindLook(t, run, service, store, "boat", "look-3", "Лодка", true)
	workflow := workflowOf(t, run, dir)
	workflow.Set(shootingModelKey, "test-keyframes")
	if err := writeProjectJSON(filepath.Join(dir, "workflow.json"), workflow); err != nil {
		t.Fatal(err)
	}
	if _, err := w.PrepareRequest(t.Context(), run.project, "M01", dir, nil); err != nil {
		t.Fatal(err)
	}
	request := requestFile(t, dir, "request-01")
	if request.Value("model") != "test-keyframes" || request.Has("saved_looks") {
		t.Fatalf("выбранную модель с двумя опорами подменили моделью с образами: %v", request.Value("model"))
	}
}
