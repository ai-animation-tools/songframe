package scenarioworkflow

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
)

// freshnessScheme — синтетическая схема для проверки смыслового входа без цвета редактора.
const freshnessScheme = `{"schema_version":1,"schemes":[{"id":"s1","location":"square","title":"Площадь","objects":[{"id":"o1","name":"Помост","shape":{"type":"rect","center":[0,15],"size":[20,4]},"height":1,"color":"#795548"}]}]}`

// writeFreshnessScheme меняет только схему временного проекта, не вызывая редактор и приложение.
func writeFreshnessScheme(t *testing.T, project, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(project, "plan"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "plan", "schemes.json"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Снимок и последняя проверка публикации сравнивают ту же проекцию, что видит агент:
// геометрия, удаление и первая схема меняют вход, цвет и форматирование — нет.
func TestScenarioSchemesSemanticSnapshot(t *testing.T) {
	for _, test := range []struct {
		name, before, after string
		changed             bool
	}{
		{"первая схема", "", freshnessScheme, true},
		{"геометрия", freshnessScheme, strings.Replace(freshnessScheme, "[0,15]", "[0,16]", 1), true},
		{"объём", freshnessScheme, strings.Replace(freshnessScheme, `"height":1`, `"height":2`, 1), true},
		{"удаление", freshnessScheme, "", true},
		{"цвет", freshnessScheme, strings.Replace(freshnessScheme, "#795548", "#00ff00", 1), false},
		{"пробелы", freshnessScheme, "\n " + freshnessScheme + "\n", false},
		{"отсутствие и null", "", `{"schema_version":1,"schemes":null}`, false},
		{"повреждение", freshnessScheme, "{", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			project := t.TempDir()
			if test.before != "" {
				writeFreshnessScheme(t, project, test.before)
			}
			before, err := fileHash(project, schemesKey)
			if err != nil {
				t.Fatal(err)
			}
			expected := newHashes()
			expected.set(schemesKey, before)
			if test.after == "" {
				if err := os.Remove(filepath.Join(project, "plan", "schemes.json")); err != nil {
					t.Fatal(err)
				}
			} else {
				writeFreshnessScheme(t, project, test.after)
			}
			matches, err := snapshotMatches(project, expected)
			if err != nil || matches == test.changed {
				t.Fatalf("снимок: matches=%v, err=%v", matches, err)
			}
			if err := verifyHashes(project, expected); (err != nil) != test.changed {
				t.Fatalf("последняя граница публикации: %v", err)
			}
		})
	}
}

// Изменение схемы делает готовое предложение доработки устаревшим, но не снимает
// утверждение кастинга и частей: проход частей схемы не читает.
func TestScenarioSchemesStaleProposalKeepsPairApproval(t *testing.T) {
	called := false
	item := prepare(t, "revise", revisePatch, func(options *Options) {
		options.Publish = func(Publication) error { called = true; return nil }
	})
	writeFreshnessScheme(t, item.project, freshnessScheme)
	before := treeDigest(t, item.project)
	view, err := item.workflow.View(item.project)
	if err != nil || view.Proposal == nil || !view.Proposal.Stale || !view.TreatmentApproved {
		t.Fatalf("вид после первой схемы: %+v, %v", view, err)
	}
	if _, err := item.workflow.Apply(item.project, item.id); err == nil || called {
		t.Fatalf("устаревшее предложение дошло до публикации: called=%v, err=%v", called, err)
	}
	if treeDigest(t, item.project) != before {
		t.Fatal("опрос или отказ применения изменил проект")
	}
}

// Совет хранит использованную модель, возможности и ID образов. Опрос читает только локальный
// источник, а неизвестность после перезапуска не выдаётся за совпадение с сохранённым снимком.
func TestAdviceLocalInputsFreshness(t *testing.T) {
	for _, change := range []string{"нет изменений", "модель", "предел", "виды", "статус", "ID", "настройки", "неизвестно", "nil статусы", "пустые статусы", "без локального источника", "порядок карт"} {
		t.Run(change, func(t *testing.T) {
			project := sampleProject(t)
			looks := AdviceLooks{Model: "video-local", Limit: 2, Kinds: []string{"character"}, Statuses: map[string]string{"actor": "ready", "other": "none"}, IDs: map[string]string{"actor": "look-a"}}
			if change == "пустые статусы" {
				looks.Statuses = nil
			}
			networkCalls := 0
			unknown := false
			agent := &fakeAgents{}
			options := Options{LocalDir: t.TempDir(), Agents: agent, AdviceLooks: func(string) (AdviceLooks, error) {
				networkCalls++
				return looks, nil
			}, LocalAdviceLooks: func(string) (AdviceLooks, error) {
				if unknown {
					return AdviceLooks{}, errors.New("локальные объявления ещё неизвестны")
				}
				return looks, nil
			}}
			workflow := New(options)
			if _, err := workflow.StartAdvice(project); err != nil {
				t.Fatal(err)
			}
			agent.update(func(job *AgentJob) {
				job.Status, job.ExitCode, job.Result = "completed", new(int), `{"schemaVersion":1,"summary":"Нужны дополнительные ракурсы.","items":[]}`
			})
			view, err := workflow.AdviceView(project)
			if err != nil || view.Status != CheckReady || view.Stale {
				t.Fatalf("новый совет: %+v, %v", view, err)
			}
			// Неизвестные поля и отсутствие/null принадлежат сохранённому документу: опрос их
			// не нормализует и не создаёт новый файл, даже когда вычисленный stale меняется.
			record := readAdvice(project)
			record.doc.Set("extension", dynvalue.NewObject())
			record.doc.Set("nullable", nil)
			if err := writeAdvice(project, record); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(project, filepath.FromSlash(AdvicePath))
			saved, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "модель":
				looks.Model = "video-new"
			case "предел":
				looks.Limit++
			case "виды":
				looks.Kinds = []string{"character", "prop"}
			case "статус":
				looks.Statuses = map[string]string{"actor": "stale", "other": "none"}
			case "ID":
				looks.IDs = map[string]string{"actor": "look-b"}
			case "настройки":
				path := filepath.Join(project, "plan", "project.json")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				value, err := dynvalue.Parse(data)
				if err != nil {
					t.Fatal(err)
				}
				video, ok := dynvalue.AsObject(dynvalue.GetPath(value, "generation", "video"))
				if !ok {
					t.Fatal("нет настроек видео")
				}
				video.Set("model", "video-selected-new")
				if err := os.WriteFile(path, []byte(dynvalue.Stringify(value)), 0o644); err != nil {
					t.Fatal(err)
				}
			case "неизвестно":
				unknown = true
			case "nil статусы":
				looks.Statuses = nil
			case "пустые статусы":
				looks.Statuses = map[string]string{}
			case "без локального источника":
				options.LocalAdviceLooks = nil
			case "порядок карт":
				looks.Statuses = map[string]string{"other": "none", "actor": "ready"}
			}
			workflow = New(options)
			before := treeDigest(t, project)
			wantStale := change != "нет изменений" && change != "порядок карт"
			for range 2 {
				view, err = workflow.AdviceView(project)
				if err != nil || view.Stale != wantStale || view.Status != CheckReady {
					t.Fatalf("повторное чтение: %+v, %v; stale=%v", view, err, wantStale)
				}
			}
			if networkCalls != 1 {
				t.Fatalf("опрос вызвал сетевой источник: %d", networkCalls)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(saved, after) || treeDigest(t, project) != before {
				t.Fatalf("опрос переписал файлы: %v", err)
			}
		})
	}
}

// Без подключённых источников образов нулевые Options означают известное отсутствие образов.
func TestAdviceWithoutLooksSourceIsKnown(t *testing.T) {
	project := sampleProject(t)
	agent := &fakeAgents{}
	workflow := New(Options{LocalDir: t.TempDir(), Agents: agent})
	view, err := workflow.StartAdvice(project)
	if err != nil || view.Stale {
		t.Fatalf("совет без образов: %+v, %v", view, err)
	}
}

// Снимок запуска принадлежит данным, переданным агенту: более свежие локальные сведения
// сразу делают совет устаревшим, но не подменяют сохранённые входы запуска.
func TestAdviceSnapshotsUsedLooks(t *testing.T) {
	project := sampleProject(t)
	agent := &fakeAgents{}
	used := AdviceLooks{Model: "video-used", Limit: 1, Kinds: []string{"character"}}
	current := AdviceLooks{Model: "video-current", Limit: 2, Kinds: []string{"character"}}
	workflow := New(Options{LocalDir: t.TempDir(), Agents: agent,
		AdviceLooks:      func(string) (AdviceLooks, error) { return used, nil },
		LocalAdviceLooks: func(string) (AdviceLooks, error) { return current, nil },
	})
	view, err := workflow.StartAdvice(project)
	if err != nil || !view.Stale {
		t.Fatalf("изменившийся локальный источник: %+v, %v", view, err)
	}
	if !strings.Contains(agent.inputs[0].Context, `"model":"video-used"`) {
		t.Fatal("агент получил другой источник")
	}
	input, err := readInputs(project)
	if err != nil {
		t.Fatal(err)
	}
	if !hashesFrom(readAdvice(project).doc.Value("hashes")).matches(adviceHashes(input, &used)) {
		t.Fatal("сохранён снимок текущего источника вместо использованного")
	}
}
