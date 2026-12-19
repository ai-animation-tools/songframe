package promptlog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/agents"
	"songframe/internal/golden"
)

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(value)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// unavailableAgent останавливает синтетическое задание на диагностике, до создания процесса.
type unavailableAgent struct{ agents.Adapter }

func (unavailableAgent) Check(context.Context, agents.Settings) (agents.CheckResult, error) {
	return agents.CheckResult{}, errors.New("подставной отказ диагностики")
}

// TestAgentJournalUsesAttachmentSnapshot удаляет вложение после проверки его байтов.
// Менеджер и журнал должны сохранить отпечатки одного снимка даже после удаления.
func TestAgentJournalUsesAttachmentSnapshot(t *testing.T) {
	project, local := t.TempDir(), t.TempDir()
	writeJSON(t, filepath.Join(project, "plan", "project.json"), map[string]any{})
	writeJSON(t, filepath.Join(local, agents.SettingsFile), map[string]any{"agent": agents.Settings{Provider: agents.Claude}})
	image := filepath.Join(project, "frame.png")
	data := []byte{137, 80, 78, 71, 13, 10, 26, 10, 42}
	if err := os.WriteFile(image, data, 0o600); err != nil {
		t.Fatal(err)
	}
	manager := agents.NewManager(agents.NewSettingsStore(local), agents.Options{
		Journal: AgentJournal{},
		Adapter: func(string) agents.Adapter { return unavailableAgent{} },
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := manager.ShutdownAndWait(ctx); err != nil {
			t.Error(err)
		}
	})
	job, err := manager.Start(agents.StartInput{
		Project: project, Task: "Проверка", Prompt: "Проверь кадр", Context: "Контекст",
		Images:      []string{image},
		BeforeStart: func(string) error { return os.Remove(image) },
	})
	if err != nil {
		t.Fatal(err)
	}
	record, err := Read(project, job.ID)
	if err != nil || record == nil {
		t.Fatalf("не удалось прочитать запись отправки: %v", err)
	}
	digest := sha256.Sum256(data)
	digestText := hex.EncodeToString(digest[:])
	contextDigest := sha256.Sum256([]byte(`{"context":"Контекст","images":["` + digestText + `"]}`))
	if job.InputHashes.Context != hex.EncodeToString(contextDigest[:]) {
		t.Fatal("история использовала другой снимок вложения")
	}
	if len(record.Attachments) != 1 || record.Attachments[0] != (Attachment{Path: "frame.png", SHA256: digestText}) {
		t.Fatal("журнал потерял отпечаток вложения, уже прочитанного менеджером")
	}
}

// TestAgentRecord — задание агента: одна запись с полным промптом без секретов, контекстом,
// вложением внутри проекта (путь от проекта) и вне его (только имя), затем итог с ответом.
// Незавершённая запись другого запуска показывается прерванной.
func TestAgentRecord(t *testing.T) {
	project := t.TempDir()
	inside := filepath.Join(project, "plan", "frame.png")
	outside := filepath.Join(t.TempDir(), "copy.png")
	insideDigest, outsideDigest := strings.Repeat("a", 64), strings.Repeat("b", 64)
	job := agents.Job{ID: "00000000-0000-4000-8000-00000000000a", Project: project, Provider: "claude", Task: "Сцена M02",
		Permissions: agents.PermissionsReadOnly, StartedAt: "2026-11-12T10:00:00.000Z"}
	journal := AgentJournal{}
	const promptPrefix, contextText = "Промпт с ключом ", "Контекст"
	place := Place{Page: "production", Shot: "M02"}
	journal.Begin(job, promptPrefix+"sk-abcdefghijklmnop", contextText, []agents.ImageAttachment{
		{Path: inside, SHA256: insideDigest},
		{Path: outside, SHA256: outsideDigest},
	}, &agents.Place{Page: place.Page, Shot: place.Shot})
	list, err := List(project, "")
	if err != nil || len(list) != 1 || list[0].ID != job.ID || list[0].Status != StatusRunning ||
		list[0].Place == nil || *list[0].Place != place || list[0].FinishedAt != nil || list[0].Error != "" {
		t.Fatalf("после запуска %+v %v", list, err)
	}
	job.Status, job.Result, job.Diagnostic, job.Message = agents.StatusFailed, "частичный ответ", agents.CodeCLIError, "сбой"
	journal.End(job)
	files, err := os.ReadDir(filepath.Join(project, Dir))
	if err != nil || len(files) != 1 || files[0].Name() != job.ID+".json" {
		t.Fatalf("ожидался один файл отправки: %v, %v", files, err)
	}
	before, err := golden.TreeDigest(project)
	if err != nil {
		t.Fatal(err)
	}
	record, err := Get(project, job.ID)
	if err != nil || record == nil || record.ID != job.ID || record.Status != StatusFailed ||
		record.FinishedAt == nil || *record.FinishedAt == "" || record.Place == nil || *record.Place != place {
		t.Fatalf("неверный итог отправки %s: %v", job.ID, err)
	}

	// Код задан контрактом агента, а объяснение и ответ приходят из задания.
	// Ожидаем тот же формат, что у agents.Error, и открытый текст перед скрытым ключом.
	failure := (&agents.Error{Code: "CLI_ERROR", Detail: job.Message}).Error()
	if record.Response != job.Result || record.Error != failure || record.Context != contextText ||
		record.Prompt != promptPrefix+"[скрыто]" || record.Truncated {
		t.Fatal("искажены ответ, диагностика или очищенные входы отправки")
	}
	if len(record.Attachments) != 2 || record.Attachments[0] != (Attachment{Path: "plan/frame.png", SHA256: insideDigest}) ||
		record.Attachments[1] != (Attachment{Path: "copy.png", SHA256: outsideDigest}) {
		t.Fatal("пути или отпечатки вложений не сохранены")
	}
	list, err = List(project, "")
	if err != nil || len(list) != 1 || list[0].ID != job.ID || list[0].Status != StatusFailed || list[0].Error != failure ||
		list[0].FinishedAt == nil || *list[0].FinishedAt != *record.FinishedAt || list[0].Place == nil || *list[0].Place != place {
		t.Fatalf("список потерял итог отправки %s: %v", job.ID, err)
	}

	// Восстановление по устаревшей истории не должно затереть даже частичный ответ.
	job.Status, job.Result, job.Diagnostic, job.Message = agents.StatusInterrupted, "", agents.CodeInterrupted, "Прервано"
	journal.End(job)
	if after, err := golden.TreeDigest(project); err != nil || after != before {
		t.Fatalf("чтение или позднее прерывание изменило файлы отправки: %v", err)
	}

	// Запись running, оставшаяся от прошлого запуска, — прервана; длинный текст обрезан.
	stale := Record{SchemaVersion: 1, ID: "stale", Kind: KindAgent, Title: "Старое", StartedAt: "2026-11-12T09:00:00.000Z", Status: StatusRunning,
		Prompt: strings.Repeat("я", TextLimit)}
	if err := write(project, stale); err != nil {
		t.Fatal(err)
	}
	shown, _ := Get(project, "stale")
	if shown.Status != StatusInterrupted || !shown.Truncated || len(shown.Prompt) > TextLimit+64 {
		t.Fatalf("прерванная запись: %s, обрезана %v, %d байт", shown.Status, shown.Truncated, len(shown.Prompt))
	}
	if list, _ := List(project, ""); len(list) != 2 || list[0].ID != job.ID {
		t.Fatalf("порядок %+v", list)
	}
}

// paidRequest — замороженный запрос видео плана M03 с промптом и опорой.
func paidRequest(t *testing.T, project string) string {
	t.Helper()
	dir := filepath.Join(project, "plan", "batches", "M03-attempt-01", "request")
	writeJSON(t, filepath.Join(dir, "request.json"), map[string]any{
		"shot": "M03", "kind": "video", "provider": "test", "model": "test-video", "parameters": map[string]any{"duration": 5},
		"prompt": map[string]any{"path": "prompt.txt"}, "inputs": []any{map[string]any{"path": "frame.png"}},
	})
	if err := os.WriteFile(filepath.Join(dir, "prompt.txt"), []byte("Камера приближается."), 0o644); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, filepath.Join(dir, "frame.png"), "png")
	writeJSON(t, filepath.Join(dir, "attempt.json"), map[string]any{"status": "prepared", "request_sha256": "abc"})
	return dir
}

// TestPaidSubmit — платная отправка: успех с номером генерации и списанием, отказ сервиса и
// отмена — по одной записи с промптом, параметрами и ответом.
func TestPaidSubmit(t *testing.T) {
	project := t.TempDir()
	dir := paidRequest(t, project)
	place := &Place{Page: "production", Shot: "M03"}
	err := PaidSubmit(context.Background(), project, dir, place, "", func() error {
		writeJSON(t, filepath.Join(dir, "attempt.json"), map[string]any{"status": "submitted", "request_sha256": "abc", "generation_id": "gen-1", "credits_consumed": 13})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rejected := errors.New("Сервис отклонил запрос до оплаты")
	if err := PaidSubmit(context.Background(), project, dir, place, "", func() error { return rejected }); !errors.Is(err, rejected) {
		t.Fatalf("отказ: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = PaidSubmit(ctx, project, dir, place, "", func() error { return ctx.Err() })
	list, err := List(project, "")
	if err != nil || len(list) != 3 {
		t.Fatalf("записи %+v %v", list, err)
	}
	statuses := map[string]int{}
	for _, item := range list {
		statuses[item.Status]++
		if !item.Paid || item.Kind != KindVideo || item.Title != "M03 · Запрос видео" || item.Executor != "test" {
			t.Fatalf("строка %+v", item)
		}
	}
	if statuses[StatusCompleted] != 1 || statuses[StatusFailed] != 1 || statuses[StatusCancelled] != 1 {
		t.Fatalf("итоги %v", statuses)
	}
	for _, item := range list {
		if item.Status != StatusCompleted {
			continue
		}
		record, _ := Get(project, item.ID)
		if record.Prompt != "Камера приближается." || record.Context != `{"duration":5}` || record.Paid.GenerationID == nil || *record.Paid.GenerationID != "gen-1" ||
			record.Paid.Amount == nil || *record.Paid.Amount != 13 || compact(record.Paid.Parameters) != `{"duration":5}` ||
			len(record.Attachments) != 1 || record.Attachments[0].Path != "plan/batches/M03-attempt-01/request/frame.png" || !strings.Contains(record.Response, `"generation_id": "gen-1"`) {
			t.Fatalf("успешная отправка %+v", record)
		}
	}
}

// TestRecordID — номер записи не выходит за папку журнала.
func TestRecordID(t *testing.T) {
	if _, err := Read(t.TempDir(), "../x"); err == nil {
		t.Fatal("ждали ошибку")
	}
}

// compact — JSON без пробелов: файл записи форматирован с отступами.
func compact(raw json.RawMessage) string {
	var buffer strings.Builder
	var value any
	_ = json.Unmarshal(raw, &value)
	data, _ := json.Marshal(value)
	buffer.Write(data)
	return buffer.String()
}

// Поиск отмечает совпадения только в сохранённом промпте, не отбрасывая остальные строки:
// у них может совпасть название задания в интерфейсе.
func TestPromptMatch(t *testing.T) {
	project := t.TempDir()
	for _, record := range []Record{
		{ID: "one", Prompt: "Вечернее небо", Context: "Лес", StartedAt: "2026-12-01T10:00:00Z"},
		{ID: "two", Prompt: "Лес", Context: "Вечернее небо", StartedAt: "2026-12-01T11:00:00Z"},
	} {
		if err := Begin(project, record); err != nil {
			t.Fatal(err)
		}
		if err := End(project, record.ID, StatusCompleted, "", "", nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{"", "  НЕБО "} {
		rows, err := List(project, query)
		if err != nil || len(rows) != 2 || rows[0].PromptMatch || rows[1].PromptMatch != (query != "") {
			t.Fatalf("поиск %q: %+v, %v", query, rows, err)
		}
	}
}
