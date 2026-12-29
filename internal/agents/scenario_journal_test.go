package agents_test

import (
	"fmt"
	"strings"
	"testing"

	"songframe/internal/agents"
	"songframe/internal/promptlog"
)

// TestScenarioJournal проверяет реальный журнал после работы обоих CLI. При выходе
// за границу на один байт обрезка не должна разрезать кириллицу или изменить ответ задания.
func TestScenarioJournal(t *testing.T) {
	for _, provider := range []string{agents.Codex, agents.Claude} {
		for _, change := range []int{-1, 0, 1} {
			t.Run(fmt.Sprintf("%s/%+d", provider, change), func(t *testing.T) {
				const sample = "Сцена\n\"Дверь\""
				answer := sample + strings.Repeat("x", promptlog.TextLimit+change-len(sample)-2) + "я"
				// В журнал вместе с промптом входит префикс менеджера.
				prefix := agents.ScenarioInputSize("", "")
				prompt := answer[prefix:]
				job := agents.RunScenarioJournal(t, provider, promptlog.AgentJournal{}, prompt, answer)
				record, err := promptlog.Read(job.Project, job.ID)
				if err != nil || record == nil || record.Status != agents.StatusCompleted {
					t.Fatalf("не записан итог: %v", err)
				}
				want := answer
				if change > 0 {
					want = strings.TrimSuffix(answer, "я") + "\n…[обрезано]"
				}
				if record.Truncated != (change > 0) || record.Response != want || record.Context != want || job.Result != answer ||
					len(record.Prompt) != len(want) || !strings.HasSuffix(record.Prompt, want[prefix:]) {
					t.Fatalf("история %d, ответ %d, контекст %d, ожидалось %d", len(job.Result), len(record.Response), len(record.Context), len(want))
				}
			})
		}
	}
}
