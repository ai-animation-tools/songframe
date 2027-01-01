package productionworkflow

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediatest"
	"songframe/internal/production"
)

// Назначение панелей, текст и вход относятся к одной утверждённой попытке.
// Неподходящий каталог не должен её изменить или подставить модель обычных опор.
func TestSheetRequestSelection(t *testing.T) {
	run := ownRun(t)
	t.Cleanup(mediaadapters.Register(mediatest.ID, requestRules{Service: &mediatest.Service{Dir: t.TempDir()}}))
	catalog := strings.Replace(requestCaps, `"resolution":{"allowed":["720p","1080p"]}`, `"resolution":{"allowed":["480p","1080p"]},"aspect_ratio":{"allowed":["16:9"]}`, 1)
	w := requestWorkflowWithCatalog(t, run, mediatest.ID, catalog)
	sheet := testSheet(t, 80)
	sheet.Panels = []production.SheetPanel{{Source: "portrait.png", Role: "Актёр", Width: 0.5, Height: 1}}
	ctx := t.Context()
	view, err := w.SaveOwn(ctx, OwnInput{Project: run.project, Shot: "M02", Stage: "description", Method: methodSheet, Description: "Актёр открывает дверь.", RequestSeconds: 9, Sheet: sheet})
	if err != nil {
		t.Fatal(err)
	}
	if view.SheetModel != "test-keyframes" || view.SheetReason != "" {
		t.Fatalf("Модель до первой проверки %s, %s", view.SheetModel, view.SheetReason)
	}
	dir := *view.PackageDir
	decideApprove(t, run, dir)
	const prompt = "Cut from the sheet to the actor opening the door."
	if _, err := w.SaveOwn(ctx, OwnInput{Project: run.project, Shot: "M02", Stage: "prompt", PackageDir: dir, Prompt: prompt}); err != nil {
		t.Fatal(err)
	}
	decideApprove(t, run, dir)
	before := workflowOf(t, run, dir)
	settings := filepath.Join(run.project, "plan", "project.json")
	project, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ catalog, reason string }{
		{strings.Replace(requestCaps, "test-keyframes", "another-model", 1), "test-keyframes"},
		{strings.Replace(requestCaps, `["9","10"]`, `["10"]`, 1), "9 с"},
		// После утверждённых 9 с нужна ровно 10-я секунда. Нельзя
		// убрать запас или автоматически оплатить следующий вариант 12 с.
		{strings.Replace(requestCaps, `["9","10"]`, `["9","12"]`, 1), "10 с"},
	} {
		other := requestWorkflowWithCatalog(t, run, mediatest.ID, tc.catalog)
		if _, err := other.PrepareRequest(ctx, run.project, "M02", dir, nil); err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Fatalf("Нужна причина отказа %q, получено %v", tc.reason, err)
		}
		if tc.reason == "test-keyframes" {
			now, err := other.View(run.project, "M02", dir)
			if err != nil || now.SheetModel != "" || !strings.Contains(now.SheetReason, tc.reason) {
				t.Fatalf("После обновления каталога %s, %s, %v", now.SheetModel, now.SheetReason, err)
			}
		}
		if !dynvalue.DeepStrictEqual(before, workflowOf(t, run, dir)) {
			t.Fatal("Отказ изменил попытку")
		}
	}
	if _, err := w.PrepareRequest(ctx, run.project, "M02", dir, nil); err != nil {
		t.Fatal(err)
	}
	options, err := w.RequestOptions(ctx, run.project, "M02", dir)
	if err != nil || len(options.Models) != 1 || options.Models[0].ID != "test-keyframes" || !slices.Equal(options.Models[0].Resolutions, []string{"1080p", "480p"}) {
		t.Fatalf("Варианты по листу %+v, %v", options, err)
	}
	if _, err := w.PrepareRequest(ctx, run.project, "M02", dir, &RequestChange{Model: "test-cheap"}); err == nil {
		t.Fatal("Выбрана модель обычной опоры")
	}
	if _, err := w.PrepareRequest(ctx, run.project, "M02", dir, &RequestChange{Model: "test-keyframes", Resolution: "480p"}); err != nil {
		t.Fatal(err)
	}
	for name, resolution := range map[string]string{"request-01": "1080p", "request-02": "480p"} {
		req := requestFile(t, dir, name)
		if dynvalue.GetPath(req, "parameters", "duration") != float64(10) || req.Value("model") != "test-keyframes" || dynvalue.Get(req.Value("parameters"), "resolution") != resolution || dynvalue.Get(req.Value("parameters"), "aspect_ratio") != "16:9" ||
			!slices.Equal(inputSlots(req), []string{"first_image:Лист"}) || !dynvalue.DeepStrictEqual(req.Value("sheet"), before.Value("sheet")) {
			t.Fatalf("Заказ %s расходится с листом или параметрами: %s", name, dynvalue.Stringify(req))
		}
		data, err := os.ReadFile(filepath.Join(dir, name, "prompt.txt"))
		if err != nil || string(data) != prompt {
			t.Fatalf("Отправляемый текст изменился %q, %v", data, err)
		}
	}
	if after, err := os.ReadFile(settings); err != nil || string(after) != string(project) {
		t.Fatal("Подбор изменил настройки проекта", err)
	}
}
