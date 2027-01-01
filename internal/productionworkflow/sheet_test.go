package productionworkflow

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/production"
)

// testSheet создаёт обычный RGB PNG со сплошной меткой, чтобы проверять
// копирование после переноса внешнего файла и замены рабочей композиции.
func testSheet(t *testing.T, red uint8) *production.Sheet {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Лист.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = red
		img.Pix[i+3] = 255
	}
	img.Set(100, 50, color.White)
	if err = png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	return &production.Sheet{Path: path, Notes: "Слева актёр, справа здание."}
}

// TestSheetAttempt проверяет весь ручной путь через публичные действия страницы.
func TestSheetAttempt(t *testing.T) {
	run := ownRun(t)
	w := requestWorkflow(t, run)
	choice, err := w.View(run.project, "M02", "")
	if err != nil || !choice.SheetAvailable || choice.SheetModel != "test-keyframes" || choice.SheetReason != "" {
		t.Fatalf("Доступность листа: %v %s %s %v", choice.SheetAvailable, choice.SheetModel, choice.SheetReason, err)
	}
	input := OwnInput{Project: run.project, Shot: "M02", Stage: "description", Method: "sheet", Description: "На площади открывают ворота.", RequestSeconds: 9, Sheet: testSheet(t, 80)}
	view, err := w.SaveOwn(ctxBackground, input)
	if err != nil {
		t.Fatal(err)
	}
	dir := *view.PackageDir
	if err = os.Rename(input.Sheet.Path, input.Sheet.Path+".moved"); err != nil {
		t.Fatal(err)
	}
	decideApprove(t, run, dir)
	pkg, err := production.ReadPackage(run.project, dir)
	if err != nil || pkg.Sheet == nil || pkg.Sheet.Notes != input.Sheet.Notes || len(pkg.Keyframes) != 0 || pkg.GenerationMethod != "sheet" || !matchesDigest(pkg.Sheet.Path, pkg.Sheet.Version) {
		t.Fatalf("Лист после открытия: %+v, %v", pkg, err)
	}
	prompt := OwnInput{Project: run.project, Shot: "M02", Stage: "prompt", PackageDir: dir, Prompt: "A single wide shot of the square."}
	approve := func() {
		t.Helper()
		if _, err = w.SaveOwn(ctxBackground, prompt); err != nil {
			t.Fatal(err)
		}
		decideApprove(t, run, dir)
	}
	approve()
	input.PackageDir = dir
	input.Sheet = testSheet(t, 120)
	for _, notes := range []string{"Сверху портреты.", "Справа портрет, слева общий план."} {
		input.Sheet.Notes = notes
		if _, err = w.SaveOwn(ctxBackground, input); err != nil {
			t.Fatal(err)
		}
		decideApprove(t, run, dir)
		if _, err = w.PrepareRequest(ctxBackground, run.project, input.Shot, dir, nil); err == nil {
			t.Fatal("Утверждение перенеслось на другое изображение или назначение")
		}
		if data, err := os.ReadFile(filepath.Join(dir, promptOriginalFile)); err != nil || string(data) != prompt.Prompt {
			t.Fatalf("Текст потерян: %q, %v", data, err)
		}
		approve()
	}
	if _, err = w.PrepareRequest(ctxBackground, run.project, input.Shot, dir, nil); err != nil {
		t.Fatal(err)
	}
	req := requestFile(t, dir, "request-01")
	if dynvalue.Get(req.Value("sheet"), "notes") != input.Sheet.Notes || len(inputSlots(req)) != 1 || req.Value("model") != "test-keyframes" {
		t.Fatalf("Заказ: %s", dynvalue.Stringify(req))
	}
	pkg, err = production.ReadPackage(run.project, dir)
	if err != nil || pkg.Request == nil || pkg.Request.Sheet == nil || pkg.Request.Sheet.Notes != input.Sheet.Notes || !matchesDigest(pkg.Request.Inputs[0].ImagePath, pkg.Sheet.Version) {
		t.Fatalf("Повторное чтение: %+v, %v", pkg, err)
	}
}

// У двух попыток один план и одинаковый текст. Замена листа второй
// попытки не должна менять первый заказ или переносить его утверждение.
func TestSheetTwoOrders(t *testing.T) {
	run := ownRun(t)
	w := requestWorkflow(t, run)
	input := OwnInput{Project: run.project, Shot: "M02", Stage: "description", Method: "sheet", Description: "Путник входит в здание.", RequestSeconds: 9}
	var first string
	for i, red := range []uint8{80, 160} {
		input.Sheet = testSheet(t, red)
		input.Sheet.Panels = []production.SheetPanel{{Source: "portrait.png", Role: "Путник", X: float64(i) * .5, Width: .5, Height: 1}, {Source: "facade.png", Role: "Фон", X: float64(1-i) * .5, Width: .5, Height: 1}}
		view, err := w.SaveOwn(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}
		dir := *view.PackageDir
		if i == 0 {
			first = dir
		} else if first == dir {
			t.Fatal("Новая постановка перезаписала первую")
		}
		decideApprove(t, run, dir)
		if _, err = w.PrepareRequest(t.Context(), run.project, input.Shot, dir, nil); err == nil {
			t.Fatal("Принят старый текст без решения")
		}
		if _, err = w.SaveOwn(t.Context(), OwnInput{Project: run.project, Shot: input.Shot, Stage: "prompt", PackageDir: dir, Prompt: "The traveller opens the door."}); err != nil {
			t.Fatal(err)
		}
		decideApprove(t, run, dir)
		if _, err = w.PrepareRequest(t.Context(), run.project, input.Shot, dir, nil); err != nil {
			t.Fatal(err)
		}
		pkg, err := production.ReadPackage(run.project, dir)
		if err != nil || pkg.Request.Sheet.Panels[0].X != float64(i)*.5 {
			t.Fatal("Смещение панели в запросе", err)
		}
	}
	pkg, err := production.ReadPackage(run.project, first)
	if err != nil || pkg.Request.Sheet.Panels[0].X != 0 || !matchesDigest(pkg.Request.Inputs[0].ImagePath, pkg.Sheet.Version) {
		t.Fatal("Изменился исходный заказ", err)
	}
}

// TestSheetAgent проверяет два штатных прохода с локальным ответом агента.
// Новый лист после перестановки должен получить свою версию текста.
func TestSheetAgent(t *testing.T) {
	run := ownRun(t)
	w := requestWorkflow(t, run)
	sheet := testSheet(t, 80)
	sheet.Panels = []production.SheetPanel{{Source: "Лицо", Role: "Портрет", Width: .5, Height: .5}, {Source: "Второе лицо", Role: "Второй портрет", X: .5, Width: .5, Height: .5}, {Source: "Улица", Role: "Панорама", Y: .5, Width: 1, Height: .5}}
	_, err := w.Start(t.Context(), StartInput{Project: run.project, Shot: "M02", Method: methodSheet, Action: "prepare", Sheet: sheet})
	if err != nil {
		t.Fatal(err)
	}
	check := func(stage string, n int) {
		t.Helper()
		task := run.agents.starts[len(run.agents.starts)-1]
		if len(task.Images) == 0 || filepath.Base(task.Images[0]) != "sheet.jpg" || !strings.Contains(task.Prompt, "stage="+stage) || !strings.Contains(task.Prompt, "sheet.panels") {
			t.Fatalf("Вложения или инструкция: %v", task.Images)
		}
		v, err := dynvalue.Parse([]byte(task.Context))
		if err != nil {
			t.Fatal(err)
		}
		data := v.(*dynvalue.Object)
		panels, _ := dynvalue.AsArray(dynvalue.Get(data.Value("sheet"), "panels"))
		if len(panels) != n || data.Has("referencesVideo") || data.Has("attachedReferences") || data.Has("keyframes") || data.Has("savedLooks") || strings.Contains(dynvalue.Stringify(data.Value("capabilities")), "test-cheap") {
			t.Fatalf("Способ или раскладка: %s", task.Context)
		}
		if len(panels) > 0 && dynvalue.Get(panels[0], "role") != sheet.Panels[0].Role {
			t.Fatal("Роли перепутаны")
		}
	}
	check("description", 3)
	view := refsFinish(t, run, w, "M02", `{"schemaVersion":1,"stage":"description","description":"Прохожий пересекает улицу.","requestSeconds":9}`)
	dir := *view.PackageDir
	decideApprove(t, run, dir)
	if _, err = refsPrompt(t, run, w, dir, "Cut to the street. Use both portraits at the top."); err != nil {
		t.Fatal(err)
	}
	check("prompt", 3)
	decideApprove(t, run, dir)
	sheet.Panels = append([]production.SheetPanel{{Source: "Знак", Role: "Деталь слева", Width: .2, Height: 1}}, sheet.Panels...)
	for i := 1; i < len(sheet.Panels); i++ {
		sheet.Panels[i].X = .2 + .8*sheet.Panels[i].X
		sheet.Panels[i].Width *= .8
	}
	if _, err = w.SaveOwn(t.Context(), OwnInput{Project: run.project, Shot: "M02", Stage: "description", PackageDir: dir, Description: "Прохожий пересекает улицу.", RequestSeconds: 9, Sheet: sheet}); err != nil {
		t.Fatal(err)
	}
	decideApprove(t, run, dir)
	if len(run.agents.starts) != 2 {
		t.Fatal("Движение рамок запустило агента")
	}
	if _, err = w.PrepareRequest(t.Context(), run.project, "M02", dir, nil); err == nil {
		t.Fatal("Перенеслось утверждение")
	}
	if _, err = refsPrompt(t, run, w, dir, "Use the sign at the left. Cut to the street."); err != nil {
		t.Fatal(err)
	}
	check("prompt", 4)
	decideApprove(t, run, dir)
	if _, err = w.PrepareRequest(t.Context(), run.project, "M02", dir, nil); err != nil {
		t.Fatal(err)
	}
	if got := dynvalue.GetPath(requestFile(t, dir, "request-01"), "parameters", "duration"); got != float64(10) {
		t.Fatalf("Заказ после описания агента и правки листа: %v с, ожидалось 9 + 1", got)
	}
}

// Для речевого плана и сборки из опор лист не должен вытеснить их входы.
func TestSheetChoice(t *testing.T) {
	run := ownRun(t)
	w := requestWorkflow(t, run)
	scenes := filepath.Join(run.project, "plan", "scenes.json")
	data, err := os.ReadFile(scenes)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(data), `"id": "M03"`, `"static_shot": true, "id": "M03"`, 1)
	if err = os.WriteFile(scenes, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	for _, shot := range []string{"M03", "M04"} {
		view, err := w.View(run.project, shot, "")
		if err != nil || view.SheetAvailable || view.SheetReason == "" {
			t.Fatalf("%s: доступность листа %v, %s, %v", shot, view.SheetAvailable, view.SheetReason, err)
		}
	}
}
