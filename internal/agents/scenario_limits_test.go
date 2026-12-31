package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// scenarioCLI запускает настоящие адаптеры на подставных процессах. До регистрации
// отказ не должен даже проверять CLI. После запуска разрешено одно рабочее обращение.
type scenarioCLI struct {
	provider                string
	input                   StartInput
	rule                    fakeRule
	journal                 Journal
	wantResult, wantMessage string
}

func (s scenarioCLI) run(t *testing.T) (Job, string) {
	t.Helper()
	ready, flag := codexReady, "-a"
	if s.provider == Claude {
		ready, flag = claudeReady, "-p"
	}
	s.rule.Prefix, s.rule.Record = []string{flag}, "run.json"
	rules := append(append([]fakeRule{}, ready...), s.rule)
	dir := fakeDir(t, map[string]fakeScenario{s.provider: {Rules: rules}})
	check := fakeOptions(t, dir)
	calls := filepath.Join(check.Home, "calls")
	writeTestFile(t, calls, nil)
	check.Env = append(check.Env, fakeCallsEnv+"="+calls)
	settings := NewSettingsStore(t.TempDir())
	if _, err := settings.SaveAgent(&Settings{Provider: s.provider}); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(settings, Options{Check: check, Journal: s.journal})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := manager.ShutdownAndWait(ctx); err != nil {
			t.Error(err)
		}
	}()
	events := watch(manager)
	registered := 0
	s.input.BeforeStart = func(string) error { registered++; return nil }
	job, err := manager.Start(s.input)
	readCalls := func() string {
		data, err := os.ReadFile(calls)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if err != nil {
		if codeOf(err) != CodeInvalidInput || err.Error() != "[INVALID_INPUT] "+s.wantMessage ||
			registered != 0 || len(manager.List("")) != 0 || readCalls() != "" {
			t.Fatalf("отказ до запуска: %v, регистраций %d, вызовы %q", err, registered, readCalls())
		}
		return Job{}, dir
	}
	if s.wantMessage == textScenarioInputTooLarge || s.wantMessage == textImageAttachmentsTooLarge || s.wantMessage == textClaudeInputTooLarge {
		t.Fatal("вместо отказа зарегистрировано задание")
	}
	if s.rule.Hang {
		waitFor(t, "предварительный ответ", func() bool {
			snapshot, _ := manager.Get(job.ID)
			return snapshot.Result != ""
		})
		if _, err := manager.Cancel(job.ID); err != nil {
			t.Fatal(err)
		}
	}
	final := events.wait(t)
	status, code := StatusCompleted, ""
	switch s.wantMessage {
	case textCancelled:
		status, code = StatusCancelled, CodeCancelled
	case textLineTooLarge, textJobOutputLimit, textResultTooLarge:
		status, code = StatusFailed, CodeOutputLimit
	}
	if registered != 1 || strings.Count(readCalls(), flag+"\n") != 1 {
		t.Fatalf("регистраций %d, вызовы %q", registered, readCalls())
	}
	if final.Job.ID != job.ID || final.Job.Status != status || final.Job.Diagnostic != code ||
		final.Job.Message != s.wantMessage || final.Job.Result != s.wantResult {
		t.Fatalf("получено %s %s %q, %d байт, ожидалось %s %s %q, %d байт", final.Job.Status, final.Job.Diagnostic,
			final.Job.Message, len(final.Job.Result), status, code, s.wantMessage, len(s.wantResult))
	}
	saved := NewHistory(settings.LocalDir()).Read()
	if len(saved) != 1 || saved[0].ID != job.ID || saved[0].Status != status || saved[0].Result != s.wantResult {
		t.Fatal("после открытия истории потерян итог задания")
	}
	return *final.Job, dir
}

// scenarioLines добавляет к ответу отдельное сообщение о ходе работы. В итоговый
// размер входит только сам ответ, даже если с комментарием вместе он уже не помещается.
func scenarioLines(provider, answer string) []string {
	data, _ := json.Marshal(answer)
	if provider == Codex {
		return []string{
			`{"type":"item.completed","item":{"id":"a","type":"agent_message","text":"Читаю."}}`,
			`{"type":"item.completed","item":{"id":"b","type":"agent_message","text":` + string(data) + `}}`,
			`{"type":"turn.completed"}`,
		}
	}
	return []string{
		`{"type":"assistant","message":{"id":"a","content":[{"type":"text","text":"Читаю."}]}}`,
		`{"type":"result","subtype":"success","result":` + string(data) + `}`,
	}
}

// RunScenarioJournal позволяет внешнему тесту подключить настоящий журнал без цикла импортов.
func RunScenarioJournal(t *testing.T, provider string, journal Journal, prompt, answer string) Job {
	t.Helper()
	s := scenarioCLI{provider: provider, journal: journal, wantResult: answer,
		input: StartInput{Project: testProject(t, "{}"), Task: "ai-clip-scenario:scenes", Prompt: prompt, Context: answer},
		rule:  fakeRule{Lines: scenarioLines(provider, answer)}}
	job, _ := s.run(t)
	return job
}

// TestScenarioLimits проверяет границы в байтах UTF-8. Поле с управляющими символами
// даёт шестикратное экранирование и в событии CLI, и в файле истории.
func TestScenarioLimits(t *testing.T) {
	const prompt, instructions = "Сцена\n\"Дверь\"", "Сохрани развязку."
	const sample = "{\n\"план\":\"Финал\"\n}"
	for _, provider := range []string{Codex, Claude} {
		project := testProject(t, `{"agent_instructions":"`+instructions+`"}`)
		input := StartInput{Project: project, Task: "ai-clip-scenario:check", Prompt: prompt}
		for _, change := range []int{-1, 0, 1} {
			base := func() scenarioCLI {
				return scenarioCLI{provider: provider, input: input, wantResult: sample, rule: fakeRule{Lines: scenarioLines(provider, sample)}}
			}
			t.Run(fmt.Sprintf("%s/%+d", provider, change), func(t *testing.T) {
				t.Run("input", func(t *testing.T) {
					s := base()
					s.input.Task = "ai-clip-reference-advice"
					empty := composePrompt(false, instructions, prompt, sample)
					s.input.Context = sample + strings.Repeat("x", ScenarioInputLimit+change-len(empty))
					if change > 0 {
						s.wantMessage = textScenarioInputTooLarge
					}
					_, dir := s.run(t)
					if change <= 0 {
						data, err := os.ReadFile(filepath.Join(dir, "run.json"))
						var record struct{ Stdin string }
						if err != nil || json.Unmarshal(data, &record) != nil || len(record.Stdin) != ScenarioInputLimit+change ||
							record.Stdin != composePrompt(false, instructions, prompt, s.input.Context) {
							t.Fatal("CLI получил другой текст")
						}
					}
				})
				t.Run("result", func(t *testing.T) {
					s := base()
					s.wantResult = sample + strings.Repeat("\x01", ScenarioResultLimit+change-len(sample))
					s.rule.Lines = scenarioLines(provider, s.wantResult)
					if provider == Codex {
						// CLI может прислать turn.completed отдельным чтением, пока
						// менеджер ещё разбирает предыдущие три МиБ JSON.
						s.rule.LineDelayMs = 30
					}
					if change > 0 {
						s.wantMessage, s.wantResult = textResultTooLarge, ""
					}
					s.run(t)
				})
				t.Run("line", func(t *testing.T) {
					s := base()
					line := s.rule.Lines[1]
					s.rule.Lines[1] = line + strings.Repeat(" ", ScenarioLineBytes+change-len(line))
					if change > 0 {
						s.wantMessage, s.wantResult = textLineTooLarge, ""
					}
					s.run(t)
				})
				t.Run("output", func(t *testing.T) {
					s := base()
					service := codexImageCommand
					if provider == Claude {
						service = claudeImageResult
					}
					size := len(strings.Join(s.rule.Lines, "\n"))
					// Несколько больших событий заполняют почти весь бюджет перед
					// служебным событием. Его начало может прийти отдельным фрагментом.
					s.rule.Stderr = "warning"
					remaining := DefaultOutputBytes + change - size - len(s.rule.Stderr)
					var lines []string
					for remaining > 0 {
						n := min(remaining, ScenarioLineBytes)
						lines = append(lines, "{}"+strings.Repeat(" ", n-3))
						remaining -= n
					}
					lines = append(lines, service(ScenarioLineBytes+1), service(DefaultLineBytes+1))
					// Финал без LF учитывается при закрытии потока.
					s.rule.Stdout = strings.Join(append(lines, s.rule.Lines...), "\n")
					s.rule.Lines = nil
					if change > 0 {
						s.wantMessage, s.wantResult = textJobOutputLimit, ""
					}
					s.run(t)
				})
			})
		}
		t.Run(provider+"/cancel", func(t *testing.T) {
			s := scenarioCLI{provider: provider, input: input, wantMessage: textCancelled, wantResult: "Читаю.",
				rule: fakeRule{Hang: true, Lines: scenarioLines(provider, sample)[:1]}}
			s.run(t)
		})
	}
}

// TestScenarioAttachments проверяет три независимых предела менеджера. Для Claude
// допустимые 20 МиБ уже не помещаются в stdin с base64 — это отказ до рабочего запуска.
func TestScenarioAttachments(t *testing.T) {
	project := testProject(t, "{}")
	image := func(size int) string {
		path := filepath.Join(project, fmt.Sprintf("frame-%d.jpg", size))
		data := make([]byte, size)
		copy(data, jpegMagic)
		writeTestFile(t, path, data)
		return path
	}
	tiny, full := image(8), image(imageBytes)
	for _, provider := range []string{Codex, Claude} {
		for _, change := range []int{-1, 0, 1} {
			for _, limit := range []string{"count", "file", "total", "stdin"} {
				if provider == Codex && limit == "stdin" {
					continue
				}
				t.Run(fmt.Sprintf("%s/%s/%+d", provider, limit, change), func(t *testing.T) {
					s := scenarioCLI{provider: provider, wantResult: "Готово", rule: fakeRule{Lines: scenarioLines(provider, "Готово")},
						input: StartInput{Project: project, Task: "ai-clip-scenario:check", Prompt: "Проверка"}}
					switch limit {
					case "count":
						for range imageCount + change {
							s.input.Images = append(s.input.Images, tiny)
						}
					case "file":
						s.input.Images = []string{image(imageBytes + change)}
					case "total":
						s.input.Images = []string{full, full, full, image(imageTotalBytes - 3*imageBytes - 8 + change), tiny}
						if provider == Claude {
							s.wantMessage, s.wantResult = textClaudeInputTooLarge, ""
						}
					case "stdin":
						s.input.Images = []string{full, image(2 << 20)}
						images, err := readImages(s.input.Images)
						if err != nil {
							t.Fatal(err)
						}
						data, err := NewAdapter(Claude).(InputEncoder).Input(composePrompt(false, "", s.input.Prompt, ""), images)
						if err != nil {
							t.Fatal(err)
						}
						s.input.Prompt += strings.Repeat("x", claudeInputLimit+change-len(data))
					}
					if change > 0 {
						s.wantMessage, s.wantResult = textImageAttachmentsTooLarge, ""
						if limit == "stdin" {
							s.wantMessage = textClaudeInputTooLarge
						}
					}
					_, dir := s.run(t)
					if limit == "stdin" && change <= 0 {
						data, err := os.ReadFile(filepath.Join(dir, "run.json"))
						var record struct{ Stdin string }
						if err != nil || json.Unmarshal(data, &record) != nil || len(record.Stdin) != claudeInputLimit+change {
							t.Fatal("размер stdin не совпал с ожидаемым")
						}
					}
				})
			}
		}
	}
}

// TestScenarioHistoryFileLimit проверяет именно размер файла: добавочные пробелы
// в конце JSON не меняют результат и позволяют отделить этот предел от лимита CLI.
func TestScenarioHistoryFileLimit(t *testing.T) {
	for _, provider := range []string{Codex, Claude} {
		for _, tc := range []struct {
			task  string
			limit int
		}{{"ai-clip-scenario:scenes", scenarioHistoryLimit}, {"ai-clip-video-review", historyLimit}} {
			job := Job{SchemaVersion: 1, ID: randomUUID(), Provider: provider, Task: tc.task,
				Permissions: PermissionsReadOnly, InputHashes: InputHashes{Prompt: hashText("p"), Context: hashText("c")},
				Status: StatusCompleted, Result: "Финал"}
			dir := t.TempDir()
			text := mustJSON(t, job)
			for _, change := range []int{-1, 0, 1} {
				file := filepath.Join(dir, "jobs", "agent-"+job.ID+".json")
				writeTestFile(t, file, []byte(text+strings.Repeat(" ", tc.limit+change-len(text))))
				jobs := NewHistory(dir).Read()
				if change <= 0 && (len(jobs) != 1 || jobs[0].Result != job.Result) || change > 0 && len(jobs) != 0 {
					t.Fatalf("%s %s %+d: записей %d", provider, tc.task, change, len(jobs))
				}
			}
		}
	}
}
