package productionworkflow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediatest"
)

// withTranslation — утверждённый к отправке перевод в попытке dir: video-prompt.ru.txt, ключи
// original и translation записи prompt, path и SHA-256 — по переводу.
func withTranslation(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, promptTranslationFile), []byte(text), 0o664); err != nil {
		t.Fatal(err)
	}
	workflow, err := packageDocument(dir, textWorkflowNotCreated)
	if err != nil {
		t.Fatal(err)
	}
	record := proposedPrompt(true)
	record.Set("path", promptTranslationFile)
	record.Set("approved", true)
	workflow.Set("prompt", record)
	digest := sha256.Sum256([]byte(text))
	workflow.Set("approved_prompt_sha256", hex.EncodeToString(digest[:]))
	if err := writeProjectJSON(filepath.Join(dir, "workflow.json"), workflow); err != nil {
		t.Fatal(err)
	}
}

// Утверждённый к отправке перевод становится текстом запроса: запрос читает выбранный prompt.path.
func TestPrepareRequestTranslation(t *testing.T) {
	run := ownRun(t)
	workflow := requestWorkflow(t, run)
	dir := promptReady(t, run, 2)
	translation := "Лодка подходит к пристани, перевод.\n"
	withTranslation(t, dir, translation)
	if _, err := workflow.PrepareRequest(context.Background(), run.project, "M01", dir, nil); err != nil {
		t.Fatal(err)
	}
	request := requestFile(t, dir, "request-01")
	path := dynvalue.ToString(dynvalue.Get(request.Value("prompt"), "path"))
	data, err := os.ReadFile(filepath.Join(dir, "request-01", path))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != translation {
		t.Fatalf("текст запроса: %q", data)
	}
}

// Новая попытка с теми же опорами переносит оба варианта видеопромпта и их ключи; к отправке снова
// выбран оригинал, утверждения нет.
func TestRetryWithFramesTranslation(t *testing.T) {
	run := ownRun(t)
	source := paidAttempt(t, run, "downloaded")
	withTranslation(t, source, "Лодка плывёт, перевод.\n")
	if _, err := run.workflow.RetryWithFrames(context.Background(), run.project, "M01", source); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(run.project, "plan", "batches", "M01-attempt-02")
	before, copied := treeBytes(t, source), treeBytes(t, target)
	for _, path := range []string{promptOriginalFile, promptTranslationFile} {
		if copied[path] == nil || !bytes.Equal(copied[path], before[path]) {
			t.Fatalf("%s не перенесён теми же байтами", path)
		}
	}
	c, err := ReadContext(run.project, "M01", target)
	if err != nil {
		t.Fatal(err)
	}
	if got := dynvalue.Stringify(c.workflowValue("prompt")); got != `{"path":"video-prompt.txt","approved":false,"original":"video-prompt.txt","translation":"video-prompt.ru.txt"}` {
		t.Fatalf("запись промпта: %s", got)
	}
	if stage := c.Workflow.Value("stage"); stage != "prompt_review" {
		t.Fatalf("этап: %v", stage)
	}
}

// Свой промпт заменяет утверждённый и до отправки, когда запрос уже подготовлен и открыт вопрос
// об отправке: подготовленная папка запроса остаётся неотправленной, вопрос переходит к новому
// промпту, а следующий запрос собирается по нему.
func TestSaveOwnPromptPreparedRequest(t *testing.T) {
	t.Run("текущий", func(t *testing.T) { saveOwnPromptPreparedRequest(t, false) })
	t.Run("сохранённый", func(t *testing.T) { saveOwnPromptPreparedRequest(t, true) })
}

// Свой текст меняется на месте независимо от расположения попытки.
func saveOwnPromptPreparedRequest(t *testing.T, saved bool) {
	run := ownRun(t)
	workflow := requestWorkflow(t, run)
	dir := promptReady(t, run, 2)
	withTranslation(t, dir, "Лодка подходит к пристани, перевод.\n")
	if _, err := workflow.PrepareRequest(context.Background(), run.project, "M01", dir, nil); err != nil {
		t.Fatal(err)
	}
	if saved {
		dir = mediatest.SavedRequest(t, run.project, dir, false)
	}
	own := "The boat glides to the pier."
	if _, err := workflow.SaveOwn(context.Background(), OwnInput{Project: run.project, Shot: "M01", PackageDir: dir, Stage: "prompt", Prompt: own}); err != nil {
		t.Fatalf("свой промпт при подготовленном запросе: %v", err)
	}
	c, err := ReadContext(run.project, "M01", dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.workflowValue("request_dir") != nil || c.workflowValue("stage") != "prompt_review" ||
		dynvalue.Get(c.workflowValue("pending_decision"), "stage") != "prompt_review" {
		t.Fatalf("попытка после своего промпта: %s", dynvalue.Stringify(c.Workflow))
	}
	if _, err := os.Stat(filepath.Join(dir, promptTranslationFile)); !os.IsNotExist(err) {
		t.Fatalf("перевод прежнего промпта остался: %v", err)
	}
	runTool(t, run.project, "shot_workflow", "decide", "--dir", dir, "--verdict", "approve")
	if _, err := workflow.PrepareRequest(context.Background(), run.project, "M01", dir, nil); err != nil {
		t.Fatal(err)
	}
	request := requestFile(t, dir, "request-02")
	data, err := os.ReadFile(filepath.Join(dir, "request-02", dynvalue.ToString(dynvalue.Get(request.Value("prompt"), "path"))))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != own {
		t.Fatalf("текст нового запроса: %q", data)
	}
}

// Доработка утверждённого видеопромпта агентом доступна и при вопросе об отправке подготовленного
// запроса: до применения предложения промпт остаётся утверждённым, а запрос и вопрос — на месте;
// применение сбрасывает запрос (папка остаётся в попытке) и спрашивает о новом промпте.
func TestRevisePromptPreparedRequest(t *testing.T) {
	run := ownRun(t)
	workflow := requestWorkflow(t, run)
	dir := promptReady(t, run, 2)
	if _, err := workflow.PrepareRequest(context.Background(), run.project, "M01", dir, nil); err != nil {
		t.Fatal(err)
	}
	view, err := workflow.View(run.project, "M01", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !view.CanRevise || view.ReviseStage == nil || *view.ReviseStage != "prompt" {
		t.Fatalf("доработка при подготовленном запросе: canRevise=%v reviseStage=%v", view.CanRevise, view.ReviseStage)
	}
	note := "Короче, без титров"
	if _, err := workflow.Start(context.Background(), StartInput{Project: run.project, Shot: "M01", PackageDir: dir, Action: "revise", Note: &note}); err != nil {
		t.Fatalf("доработка видеопромпта при подготовленном запросе: %v", err)
	}
	c, err := ReadContext(run.project, "M01", dir)
	if err != nil {
		t.Fatal(err)
	}
	approved, err := c.PromptApproved()
	if err != nil || !approved || c.workflowValue("request_dir") != "request-01" ||
		dynvalue.Get(c.workflowValue("pending_decision"), "stage") != "request_choice" {
		t.Fatalf("попытка до применения доработки: %s", dynvalue.Stringify(c.Workflow))
	}
	revised := "The boat slows down at the pier."
	job := run.agents.last(t)
	job.Result, job.Status = `{"schemaVersion":1,"stage":"prompt","prompt":`+dynvalue.Stringify(revised)+`}`, "completed"
	code := 0
	job.ExitCode = &code
	if _, err := workflow.View(run.project, "M01", dir); err != nil {
		t.Fatal(err)
	}
	if _, err := workflow.Apply(context.Background(), run.project, "M01", dir, workflow.store.Read(run.project, "M01").ID()); err != nil {
		t.Fatalf("применение доработанного промпта: %v", err)
	}
	if c, err = ReadContext(run.project, "M01", dir); err != nil {
		t.Fatal(err)
	}
	if c.workflowValue("request_dir") != nil || c.workflowValue("stage") != "prompt_review" ||
		dynvalue.Get(c.workflowValue("pending_decision"), "stage") != "prompt_review" {
		t.Fatalf("попытка после доработки: %s", dynvalue.Stringify(c.Workflow))
	}
	if _, err := os.Stat(filepath.Join(dir, "request-01", "attempt.json")); err != nil {
		t.Fatalf("неотправленный запрос не остался в попытке: %v", err)
	}
}

// Пока доработка видеопромпта при вопросе об отправке не применена, ответ на этот вопрос
// делает её предложение устаревшим: применить его нельзя.
func TestRevisePromptPreparedRequestSentMeanwhile(t *testing.T) {
	run := ownRun(t)
	workflow := requestWorkflow(t, run)
	dir := promptReady(t, run, 2)
	if _, err := workflow.PrepareRequest(context.Background(), run.project, "M01", dir, nil); err != nil {
		t.Fatal(err)
	}
	note := "Короче"
	if _, err := workflow.Start(context.Background(), StartInput{Project: run.project, Shot: "M01", PackageDir: dir, Action: "revise", Note: &note}); err != nil {
		t.Fatal(err)
	}
	job := run.agents.last(t)
	job.Result, job.Status = `{"schemaVersion":1,"stage":"prompt","prompt":"The boat stops."}`, "completed"
	code := 0
	job.ExitCode = &code
	runTool(t, run.project, "shot_workflow", "decide", "--dir", dir, "--verdict", "send")
	if _, err := workflow.View(run.project, "M01", dir); err != nil {
		t.Fatal(err)
	}
	if _, err := workflow.Apply(context.Background(), run.project, "M01", dir, workflow.store.Read(run.project, "M01").ID()); err == nil {
		t.Fatal("предложение применилось к попытке с подтверждённой отправкой")
	}
}
