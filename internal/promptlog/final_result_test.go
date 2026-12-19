package promptlog

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/agents"
)

// TestPaidSubmitSuccessAfterCancellation проверяет позднюю отмену после успешной
// отправки: журнал сохраняет успех, номер и расход, а платный callback не повторяется.
func TestPaidSubmitSuccessAfterCancellation(t *testing.T) {
	project := t.TempDir()
	requestDir := paidRequest(t, project)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	err := PaidSubmit(ctx, project, requestDir, nil, "", func() error {
		calls++
		writeJSON(t, filepath.Join(requestDir, "attempt.json"), map[string]any{
			"status": "submitted", "request_sha256": "synthetic-request",
			"generation_id": "synthetic-generation", "credits_consumed": 13,
		})
		cancel()
		return nil
	})
	if err != nil {
		t.Fatalf("успешная отправка вернула ошибку: %v", err)
	}
	if calls != 1 {
		t.Errorf("callback вызван %d раз, ожидался один вызов", calls)
	}
	list, err := List(project, "")
	if err != nil || len(list) != 1 {
		t.Fatalf("ожидалась одна запись отправки: записей %d, ошибка %v", len(list), err)
	}
	record, err := Read(project, list[0].ID)
	if err != nil || record == nil {
		t.Fatalf("не удалось прочитать отправку: %v", err)
	}
	if record.Status != StatusCompleted || record.Error != "" {
		t.Errorf("успешная отправка после поздней отмены: статус %q, ошибка %q; ожидался completed без ошибки", record.Status, record.Error)
	}
	if record.Paid == nil || record.Paid.GenerationID == nil || *record.Paid.GenerationID != "synthetic-generation" ||
		record.Paid.Amount == nil || *record.Paid.Amount != 13 {
		t.Errorf("номер генерации или расход потеряны: %+v", record.Paid)
	}
}

// TestAgentJournalKeepsCompletedRecord проверяет восстановление по устаревшей истории:
// повторный interrupted с неполным ответом не должен менять байты сохранённого итога.
func TestAgentJournalKeepsCompletedRecord(t *testing.T) {
	for _, staleResult := range []struct {
		name string
		text string
	}{
		{name: "частичный ответ", text: "Начало ответа"},
		{name: "пустой ответ", text: ""},
	} {
		t.Run(staleResult.name, func(t *testing.T) {
			project := t.TempDir()
			job := agents.Job{
				ID: "00000000-0000-4000-8000-000000000028", Project: project,
				Provider: agents.Codex, Task: "Синтетическое задание", Permissions: agents.PermissionsReadOnly,
				StartedAt: "2026-01-01T10:00:00.000Z", Status: agents.StatusRunning,
			}
			journal := AgentJournal{}
			journal.Begin(job, "Синтетический промпт", "Синтетический контекст", nil, nil)
			job.Status, job.Result = agents.StatusCompleted, "Начало ответа. Полный окончательный ответ сохранён."
			journal.End(job)
			record, err := Read(project, job.ID)
			if err != nil || record == nil || record.Status != StatusCompleted || record.Response != job.Result {
				t.Fatalf("не подготовлена окончательная запись: %+v, ошибка %v", record, err)
			}
			file, err := path(project, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			job.Status, job.Result = agents.StatusInterrupted, staleResult.text
			job.Diagnostic, job.Message = agents.CodeInterrupted, "Прервано прошлым запуском."
			journal.End(job)
			after, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatalf("повторное interrupted изменило готовую запись completed: до\n%s\nпосле\n%s", before, after)
			}
		})
	}
}

// TestAgentJournalRestartKeepsPublishedOutcome воспроизводит два хранилища: прежняя
// running-история переживает отказ финальной записи, журнал содержит полный итог.
// Восстановление менеджера не запускает исполнителя и не переписывает готовую отправку.
func TestAgentJournalRestartKeepsPublishedOutcome(t *testing.T) {
	project, local := t.TempDir(), t.TempDir()
	job := agents.Job{SchemaVersion: 1, ID: "00000000-0000-4000-8000-000000000029", Project: project, Provider: agents.Codex,
		Task: "Синтетическое восстановление", Permissions: agents.PermissionsReadOnly,
		InputHashes: agents.InputHashes{Prompt: strings.Repeat("a", 64), Context: strings.Repeat("b", 64)},
		StartedAt:   "2026-01-01T10:00:00.000Z", Status: agents.StatusRunning, Phase: "working"}
	history := agents.NewHistory(local)
	if err := history.Write(job); err != nil {
		t.Fatal(err)
	}
	journal := AgentJournal{}
	journal.Begin(job, "Промпт", "Контекст", nil, nil)
	file := filepath.Join(local, "jobs", "agent-"+job.ID+".json")
	backup := file + ".saved"
	if err := os.Rename(file, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0700); err != nil {
		t.Fatal(err)
	}
	job.Status, job.Result = agents.StatusCompleted, "Полный ответ сохранён в отправке."
	if err := history.Write(job); err == nil {
		t.Fatal("финальная история должна отказать")
	}
	journal.End(job)
	recordPath, _ := path(project, job.ID)
	before, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(backup, file); err != nil {
		t.Fatal(err)
	}
	restored := agents.NewManager(agents.NewSettingsStore(local), agents.Options{Journal: journal, Adapter: func(string) agents.Adapter {
		t.Fatal("восстановление запустило исполнителя")
		return nil
	}})
	snapshot, ok := restored.Get(job.ID)
	if !ok || snapshot.Status != agents.StatusInterrupted {
		t.Fatalf("история: %+v", snapshot)
	}
	after, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("перезапуск затёр готовую отправку")
	}
}

// TestAgentJournalReadFailureStopsLiveState проверяет снятие признака выполнения даже
// при недоступном файле отправки: восстановившееся чтение не показывает завершённое живым.
func TestAgentJournalReadFailureStopsLiveState(t *testing.T) {
	project := t.TempDir()
	job := agents.Job{ID: "00000000-0000-4000-8000-000000000030", Project: project, Provider: agents.Codex, Status: agents.StatusRunning}
	journal := AgentJournal{}
	journal.Begin(job, "Промпт", "", nil, nil)
	file, _ := path(project, job.ID)
	backup := file + ".saved"
	if err := os.Rename(file, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0700); err != nil {
		t.Fatal(err)
	}
	job.Status, job.Result = agents.StatusCompleted, "Готовый ответ"
	journal.End(job)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(backup, file); err != nil {
		t.Fatal(err)
	}
	shown, err := Get(project, job.ID)
	if err != nil || shown == nil || shown.Status != StatusInterrupted {
		t.Fatalf("живой признак остался: %+v %v", shown, err)
	}
	journal.End(job)
	shown, err = Get(project, job.ID)
	if err != nil || shown == nil || shown.Status != StatusCompleted || shown.Response != job.Result {
		t.Fatalf("повтор завершения: %+v %v", shown, err)
	}
}
