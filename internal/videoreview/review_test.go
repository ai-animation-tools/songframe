package videoreview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"songframe/internal/agents"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/projectfs"
	"songframe/internal/texttest"
	"songframe/resources"
)

// promptDigest — закреплённый SHA-256 промпта проверки видео: встроенного скилла с подставленными
// пределами отчёта.
const promptDigest = "c0e4dcc0a3b561ebd15aa5ca2e604598b106d812d69a6fa86828a7726da47833"

// TestPromptDigest фиксирует байты промпта: правка встроенного SKILL.md или пределов отчёта
// меняет вход агента и должна быть осознанной.
func TestPromptDigest(t *testing.T) {
	sum := sha256.Sum256([]byte(prompt))
	if got := hex.EncodeToString(sum[:]); got != promptDigest {
		t.Fatalf("SHA-256 промпта %s, ожидался %s", got, promptDigest)
	}
}

// TestPromptLimits — пределы отчёта попадают в промпт из констант: в собранном тексте нет
// неподставленных плейсхолдеров, каждый плейсхолдер есть в скилле, а правила называют те же числа,
// что проверяет ParseReport.
func TestPromptLimits(t *testing.T) {
	if strings.Contains(prompt, "{{") || strings.Contains(prompt, "}}") {
		t.Fatal("в промпте остался неподставленный плейсхолдер")
	}
	skill := mustSkill(resources.SkillVideoReview)
	for _, name := range []string{"summaryMaxLength", "findingsMin", "findingsMax", "descriptionMaxLength",
		"limitationsMin", "limitationsMax", "limitationMaxLength", "frameIdsMin", "frameIdsMax"} {
		if !strings.Contains(skill, "{{"+name+"}}") {
			t.Errorf("в скилле нет плейсхолдера {{%s}}", name)
		}
	}
	for _, phrase := range []string{
		fmt.Sprintf("frameIds содержит от %d до %d разных ID", frameIdsMin, frameIdsMax),
		fmt.Sprintf("От %d до %d содержательных наблюдений", findingsMin, findingsMax),
		fmt.Sprintf("summary — непустой текст до %d знаков", summaryMaxLength),
		fmt.Sprintf("findings — от %d до %d наблюдений, description каждого — непустой текст до %d знаков",
			findingsMin, findingsMax, descriptionMaxLength),
		fmt.Sprintf("limitations — от %d до %d непустых пунктов до %d знаков", limitationsMin, limitationsMax, limitationMaxLength),
	} {
		if !strings.Contains(prompt, phrase) {
			t.Errorf("в промпте нет %q", phrase)
		}
	}
}

// TestParseReportReasons — отказ называет нарушенное правило с номером наблюдения или пункта
// (случаи, которых нет в эталоне video-review), а формы слов согласуются с числом.
func TestParseReportReasons(t *testing.T) {
	frames := []Frame{{ID: "F001", TimeSeconds: 0}, {ID: "F002", TimeSeconds: 0.5}}
	finding := `{"verdict":"match","timeSeconds":0.5,"description":"Лодка.","frameIds":["F002"]}`
	report := func(findings, limitations string) string {
		return `{"schemaVersion":1,"summary":"Итог.","findings":[` + findings + `],"limitations":[` + limitations + `]}`
	}
	nine := `["F001","F002","F001","F002","F001","F002","F001","F002","F001"]`
	cases := []struct{ input, want string }{
		{report(finding+","+finding+","+strings.Replace(finding, `["F002"]`, nine, 1), `"Выборка."`),
			"Ответ агента отклонён: в наблюдении 3 указано 9 кадров, допускается от 1 до 8."},
		{report(strings.Replace(finding, `["F002"]`, `"F002"`, 1), `"Выборка."`),
			"Ответ агента отклонён: в наблюдении 1 frameIds должен быть списком ID кадров."},
		{report(finding+`,"текст"`, `"Выборка."`),
			"Ответ агента отклонён: наблюдение 2 должно быть объектом только с полями verdict, timeSeconds, description и frameIds."},
		{report(finding, `"Выборка.",2`),
			"Ответ агента отклонён: в пункте 2 limitations нет текста, нужен текст до 1000 знаков."},
		{report(finding+","+strings.Replace(finding, `"Лодка."`, `" "`, 1), `"Выборка."`),
			"Ответ агента отклонён: в description наблюдения 2 нет текста, нужен текст до 2000 знаков."},
		{`{"schemaVersion":1,"summary":"Итог.","limitations":["Выборка."]}`,
			"Ответ агента отклонён: findings должен быть списком от 1 до 40 наблюдений."},
		{`{"schemaVersion":1,"findings":[` + finding + `],"limitations":["Выборка."]}`,
			"Ответ агента отклонён: в summary нет текста, нужен текст до 4000 знаков."},
		{`{"summary":"Итог.","findings":[` + finding + `],"limitations":["Выборка."]}`,
			"Ответ агента отклонён: schemaVersion должен быть равен 1."},
	}
	for _, item := range cases {
		if _, err := ParseReport(item.input, frames, 1); err == nil || err.Error() != item.want {
			t.Errorf("%s: %v, ожидалось %q", item.input, err, item.want)
		}
	}
}

// TestTextsMatchGolden разделяет подписи интерфейса и сообщения подготовки кадров.
// Перенос фразы в посторонний ключ или словарь не должен скрыть пропуск.
func TestTextsMatchGolden(t *testing.T) {
	review := texttest.Read(t, "video-review.ts", "videoReviewTexts")
	main := texttest.Read(t, "video-review.ts", "videoReviewTexts.main")
	proposal := texttest.Read(t, "production.ts", "productionTexts.main.proposal")
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", "video-review-frames", "texts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var golden map[string]string
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatal(err)
	}
	messages := texttest.Constants(t)
	if len(golden) != 22 || len(messages)-len(golden) != 14 {
		t.Errorf("ожидалось 14 подписей и 22 сообщения подготовки, получено %d строк Go и %d записей texts.json", len(messages), len(golden))
	}
	for name, value := range messages {
		var fields map[string]string
		switch name {
		case "textHeading":
			fields = review
		case "textPathRequired", "textParentMissing":
			fields = proposal
		case "textInvalidPackage", "textVideoRequired", "textReferencesRequired", "textBusy", "textToolsMissing",
			"textPreparationFailed", "textInvalidFrames", "textInvalidReport", "textInterrupted", "textCancelled", "textSourceChanged":
			fields = main
		default:
			// В эталоне записан исходник. Сверяем всю строку в кавычках вместе с местом подстановки ошибки.
			if name == "textFramesPrefix" {
				value += "{error}"
			}
			if !strings.Contains(golden[name], strconv.Quote(value)) {
				t.Errorf("%s: нет сообщения %q в %q", name, value, golden[name])
			}
			delete(golden, name)
			continue
		}
		texttest.Check(t, fields, map[string]string{texttest.Key(name): value})
	}
	for name := range golden {
		t.Errorf("в texts.json лишний текст %s", name)
	}
}

// countingExtract считает вызовы подготовки кадров.
type countingExtract struct{ calls int }

func (c *countingExtract) run(context.Context, ExtractInput) (Manifest, error) {
	c.calls++
	return Manifest{}, errors.New("не должно вызываться")
}

// TestViewDoesNotStartAgent — просмотр (в том числе готового и устаревшего отчёта) не запускает
// ни подготовку кадров, ни агента, а представление готового отчёта не меняет latest.json.
func TestViewDoesNotStartAgent(t *testing.T) {
	h := newHarness(t)
	review := h.service(nil)
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	h.wait(review, StatusRunning)
	complete(h, 0, reportJSON())
	if view, err := review.View(h.project, h.directory); err != nil || view.Status != StatusCompleted || view.Report == nil {
		t.Fatalf("%+v %v", view, err)
	}
	before := readFile(t, filepath.Join(h.directory, "video-review", "latest.json"))
	counter := &countingExtract{}
	viewer := New(Options{Agents: h.agents, Tools: func() (Tools, bool) { return Tools{}, true }, Extract: counter.run, Brief: h.brief})
	writeFile(t, h.original, []byte("Изменённый оригинал"))
	for range 3 {
		view, err := viewer.View(h.project, h.directory)
		if err != nil || !view.Stale || view.Status != StatusCompleted || !view.CanStart {
			t.Fatalf("%+v %v", view, err)
		}
	}
	if counter.calls != 0 || len(h.agents.starts) != 1 {
		t.Fatalf("просмотр запустил подготовку (%d) или агента (%d)", counter.calls, len(h.agents.starts))
	}
	if after := readFile(t, filepath.Join(h.directory, "video-review", "latest.json")); string(after) != string(before) {
		t.Fatal("просмотр изменил latest.json")
	}
	if _, err := os.Stat(filepath.Join(h.project, "assets", "shots", "M01", "manifest.json")); err == nil {
		t.Fatal("проверка приняла видео")
	}
}

// TestInvalidAnswerKeepsReportEmpty различает причину при разборе ответа и проверяет,
// что просмотр передаёт объяснение целиком и разрешает новый запуск только по запросу.
func TestInvalidAnswerKeepsReportEmpty(t *testing.T) {
	for _, tc := range []struct {
		name, answer string
		cause        error
	}{
		{"empty", "", errReportNotObject},
		{"json", "{", errReportNotObject},
		{"summary", `{"schemaVersion":1}`, emptyReportText{"summary", 4000}},
		{"frame", strings.Replace(reportJSON(), `"F002"`, `"F009"`, 1), unknownReportFrame{1, "F009"}},
		{"accept", strings.Replace(reportJSON(), `"limitations"`, `"accept":true,"limitations"`, 1), errReportExtraKeys},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			review := h.service(nil)
			if _, err := review.Start(h.project, h.directory); err != nil {
				t.Fatal(err)
			}
			h.wait(review, StatusRunning)
			review.wg.Wait()
			running, err := read(h.directory)
			if err != nil || running == nil || running.duration() == nil || running.doc.Value("report") != nil {
				t.Fatalf("нет выборки агента: %v", err)
			}
			report, err := ParseReport(tc.answer, running.frames(), *running.duration())
			if report != nil || !errors.Is(err, tc.cause) {
				t.Fatalf("разбор вернул %v, %v, ожидался отказ %T", report, err, tc.cause)
			}
			// После ответа могут измениться лишь статус и объяснение текущей выборки.
			latest := filepath.Join(h.directory, reviewDir, "latest.json")
			before, err := projectfs.SnapshotProjectSelected(h.project, func(name string) bool {
				return filepath.Join(h.project, name) != latest
			})
			if err != nil {
				t.Fatal(err)
			}
			message := tc.cause.Error()
			running.doc.Set("status", StatusFailed)
			running.doc.Set("error", message)
			want := []byte(dynvalue.Stringify(running.doc))
			writes := 0
			projectfs.SetWriteCheck(t.Name(), func(root string) []string {
				if root == h.project {
					writes++
				}
				return nil
			})
			t.Cleanup(func() { projectfs.SetWriteCheck(t.Name(), nil) })
			complete(h, 0, tc.answer)
			for range 2 {
				view, err := review.View(h.project, h.directory)
				if err != nil || view.Status != StatusFailed || view.Report != nil || view.Stale ||
					!view.CanStart || view.Busy || view.Reason != nil || message == "" || deref(view.Error) != message {
					t.Fatalf("отказ или повтор проверки: %+v, %v, сообщение %q", view, err, deref(view.Error))
				}
				if writes != 1 || !sameJSON(t, readFile(t, latest), want) {
					t.Fatalf("неверный итог проверки, обращений к записи: %d", writes)
				}
				if err := before.Verify(h.project); err != nil {
					t.Fatalf("изменились материалы проверки: %v", err)
				}
				// Одна выборка и два контекста (до и после плана) на одно задание.
				if len(h.agents.starts) != 1 || len(h.toolCalls) != 3 || h.toolCalls[0]["name"] != "video_review" ||
					h.toolCalls[1]["name"] != "continuity_brief" || h.toolCalls[2]["name"] != "continuity_brief" {
					t.Fatalf("запусков агента: %d, вызовы: %v", len(h.agents.starts), h.toolCalls)
				}
			}
		})
	}
	t.Run("latest", func(t *testing.T) {
		h := newHarness(t)
		latest := filepath.Join(h.directory, reviewDir, "latest.json")
		writeFile(t, latest, []byte(`{"schemaVersion":1,"status":"completed"}`))
		before, err := golden.TreeDigest(h.project)
		if err != nil {
			t.Fatal(err)
		}
		if record, err := read(h.directory); record != nil || !errors.Is(err, errInvalidReport) {
			t.Fatalf("повреждённая запись: %+v, %v", record, err)
		}
		view, err := h.service(nil).View(h.project, h.directory)
		if err != nil || view.Status != StatusFailed || view.Report != nil || !view.Stale ||
			!view.CanStart || view.Busy || view.Reason != nil || deref(view.Error) != textInvalidReport {
			t.Fatalf("повреждённая запись при просмотре: %+v %v", view, err)
		}
		if after, err := golden.TreeDigest(h.project); err != nil || after != before || len(h.agents.starts) != 0 || len(h.toolCalls) != 0 {
			t.Fatalf("чтение изменило проект или запустило проверку: %v", err)
		}
	})
}

// TestCancelStopsBeforeAgent — отмена во время подготовки не создаёт задание агента даже после
// того, как инструмент завершился; отмена задания вызывает менеджер.
func TestCancelStopsBeforeAgent(t *testing.T) {
	h := newHarness(t)
	h.block()
	review := h.service(nil)
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	view, err := review.Cancel(h.project, h.directory)
	if err != nil || view.Status != StatusCancelled || view.CanStart {
		t.Fatalf("%+v %v", view, err)
	}
	h.open()
	review.Shutdown()
	if len(h.agents.starts) != 0 {
		t.Fatal("после отмены запущен агент")
	}
	if view, err := review.View(h.project, h.directory); err != nil || view.Status != StatusCancelled || !view.CanStart {
		t.Fatalf("%+v %v", view, err)
	}
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	h.wait(review, StatusRunning)
	view, err = review.Cancel(h.project, h.directory)
	if err != nil || view.Status != StatusCancelled || deref(view.Error) != textCancelled {
		t.Fatalf("%+v %v", view, err)
	}
	if job, _ := h.agents.Get(h.agents.order[0]); job.Status != "cancelled" {
		t.Fatalf("задание агента не отменено: %s", job.Status)
	}
}

// TestBusyPackageRejectsStart — занятый пакет, идущая подготовка или задание агента проекта
// запрещают новый запуск без записи latest.json.
func TestBusyPackageRejectsStart(t *testing.T) {
	h := newHarness(t)
	h.busy = true
	review := h.service(nil)
	if _, err := review.Start(h.project, h.directory); err == nil || err.Error() != textBusy {
		t.Fatalf("ожидался отказ «занято»: %v", err)
	}
	if _, err := os.Stat(filepath.Join(h.directory, "video-review")); err == nil {
		t.Fatal("отказ создал папку проверки")
	}
	h.busy = false
	h.block()
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	if _, err := review.Start(h.project, h.directory); err == nil || err.Error() != textBusy {
		t.Fatalf("второй запуск: %v", err)
	}
	h.open()
	h.wait(review, StatusRunning)
	if _, err := review.Start(h.project, h.directory); err == nil || err.Error() != textBusy {
		t.Fatalf("запуск при задании агента: %v", err)
	}
	if len(h.agents.starts) != 1 {
		t.Fatalf("запусков агента %d", len(h.agents.starts))
	}
}

// TestViewReportsBusy — вид отмечает чужое задание проекта, чтобы интерфейс перечитывал его до
// освобождения: занятая попытка блокирует запуск, после освобождения запуск снова доступен.
func TestViewReportsBusy(t *testing.T) {
	h := newHarness(t)
	review := h.service(nil)
	h.busy = true
	view, err := review.View(h.project, h.directory)
	if err != nil {
		t.Fatal(err)
	}
	if !view.Busy || view.CanStart || view.Reason == nil || *view.Reason != textBusy {
		t.Fatalf("занятая попытка: %+v", view)
	}
	h.busy = false
	if view, err = review.View(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	if view.Busy || !view.CanStart || view.Reason != nil {
		t.Fatalf("свободная попытка: %+v", view)
	}
}

// TestBudgetRejectedBeforeProcesses — неверный бюджет и пути отклоняются до запуска FFmpeg.
func TestBudgetRejectedBeforeProcesses(t *testing.T) {
	dir := t.TempDir()
	video := filepath.Join(dir, "video.mkv")
	writeFile(t, video, []byte("x"))
	missing := Tools{FFmpeg: filepath.Join(dir, "нет-ffmpeg"), FFprobe: filepath.Join(dir, "нет-ffprobe")}
	for _, budget := range []int{0, -1, DefaultImageBudget + 1} {
		_, err := Extract(context.Background(), ExtractInput{Tools: missing, Video: video, Out: filepath.Join(dir, "out"), BudgetBytes: budget})
		if err == nil || err.Error() != textFramesPrefix+textBudgetRange {
			t.Fatalf("бюджет %d: %v", budget, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "out")); err == nil {
		t.Fatal("результат создан")
	}
	// Бюджет передаётся подготовке как есть: выбранный CLI задаёт свою долю.
	h := newHarness(t)
	review := h.service(intPointer(agents.Providers[agents.Claude].ReviewImageBudgetBytes))
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	h.wait(review, StatusRunning)
	if args, _ := h.toolCalls[0]["args"].([]any); args[6] != "6291456" || len(h.agents.starts[0].Images) != 5 {
		t.Fatalf("бюджет %v, изображений %d", args[6], len(h.agents.starts[0].Images))
	}
}

// TestRealFramesThroughService — сквозная проверка на настоящем FFmpeg: шумовые кадры больше
// прежних 20 МиБ PNG упаковываются в бюджет, агент получает все 21 кадр и 2 опоры с реальными PTS,
// исходники и workflow.json не меняются, видео не принимается.
func TestRealFramesThroughService(t *testing.T) {
	tools := mediaTools(t)
	h := newHarness(t)
	for _, path := range h.references {
		if output, err := exec.Command(tools.FFmpeg, "-v", "error", "-nostdin", "-y", "-f", "lavfi", "-i", "color=c=gray:s=960x540,noise=alls=100:allf=t+u",
			"-frames:v", "1", "-pix_fmt", "rgb24", path).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, output)
		}
	}
	if output, err := exec.Command(tools.FFmpeg, "-v", "error", "-nostdin", "-y", "-f", "lavfi", "-i", "color=c=gray:s=960x540:r=2,noise=alls=100:allf=t+u",
		"-frames:v", "21", "-c:v", "ffv1", "-f", "matroska", h.original).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, output)
	}
	before := map[string]string{}
	for _, path := range append([]string{h.original, filepath.Join(h.directory, "workflow.json")}, h.references...) {
		before[path] = fileSHA(t, path)
	}
	review := New(Options{Agents: h.agents, Tools: func() (Tools, bool) { return tools, true }, Brief: h.brief})
	h.services = append(h.services, review)
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	for attempt := 0; ; attempt++ {
		view, err := review.View(h.project, h.directory)
		if err != nil || attempt > 600 {
			t.Fatalf("%+v %v", view, err)
		}
		if view.Status == StatusRunning {
			break
		}
		if view.Status != StatusPreparing {
			t.Fatalf("подготовка завершилась %s: %v", view.Status, deref(view.Error))
		}
		time.Sleep(50 * time.Millisecond)
	}
	complete(h, 0, reportJSON())
	view, err := review.View(h.project, h.directory)
	if err != nil || view.Status != StatusCompleted || view.Stale || *view.DurationSeconds != 10.5 {
		t.Fatalf("%+v %v", view, err)
	}
	if len(view.Frames) != 21 {
		t.Fatalf("кадров %d", len(view.Frames))
	}
	for index, frame := range view.Frames {
		if frame.TimeSeconds != float64(index)/2 {
			t.Fatalf("кадр %s: %v", frame.ID, frame.TimeSeconds)
		}
	}
	images := h.agents.starts[0].Images
	total := int64(0)
	jpegs := 0
	for _, path := range images {
		info, err := os.Stat(path)
		if err != nil || info.Size() == 0 || info.Size() > 5*1024*1024 {
			t.Fatalf("%s: %v", path, err)
		}
		total += info.Size()
		if strings.HasSuffix(path, ".jpg") {
			jpegs++
		}
	}
	if len(images) != 23 || jpegs == 0 || total > DefaultImageBudget {
		t.Fatalf("изображений %d, JPEG %d, байт %d", len(images), jpegs, total)
	}
	for path, digest := range before {
		if fileSHA(t, path) != digest {
			t.Fatalf("%s изменён", path)
		}
	}
	if _, err := os.Stat(filepath.Join(h.project, "assets")); err == nil {
		t.Fatal("проверка приняла видео")
	}
}
