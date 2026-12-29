package scenarioworkflow

import (
	"strconv"
	"strings"
	"testing"

	"songframe/internal/agents"
)

// TestParseCheckReport — граничные случаи разбора отчёта проверки: каждое нарушение правил
// промпта отклоняет весь ответ с текстом первого нарушенного правила.
func TestParseCheckReport(t *testing.T) {
	issue := func(extra string) string {
		return `{"schemaVersion":1,"summary":"Итог.","issues":[{"group":"state","severity":"low","shots":["M01"],"entities":["mira"],"title":"Т","problem":"П","why":"П","fix":"И","changes":[]` + extra + `}]}`
	}
	change := func(body string) string {
		return strings.Replace(issue(""), `"changes":[]`, `"changes":[`+body+`]`, 1)
	}
	cases := map[string]string{
		issue(""): "",
		change(`{"shot":"M01","phase":"before","entity":"mira","property":"facing","value":"смотрит на дверь"}`):                                                                  "",
		change(`{"shot":"M01","phase":"after","entity":"mira","property":"facing","value":null}`):                                                                                 "",
		change(`{"shot":"M02","phase":"before","entity":"mira","property":"facing","value":"к двери"}`):                                                                           "правка 1: план M02 не указан в shots проблемы",
		change(`{"shot":"M01","phase":"middle","entity":"mira","property":"facing","value":"к двери"}`):                                                                           "кадр правки",
		change(`{"shot":"M01","phase":"before","entity":"mira","property":"mood","value":"к двери"}`):                                                                             "у сущности mira нет свойства mood",
		change(`{"shot":"M01","phase":"before","entity":"mira","property":"facing","value":" "}`):                                                                                 "value: пустой текст",
		change(`{"shot":"M01","phase":"before","entity":"mira","property":"facing"}`):                                                                                             "поля правки не того вида",
		change(`{"shot":"M01","phase":"before","entity":"mira","property":"facing","value":"а"},{"shot":"M01","phase":"before","entity":"mira","property":"facing","value":"б"}`): "то же место правится дважды",
		`{"schemaVersion":1,"summary":"Итог.","issues":[]}`:                                                                                                                       "",
		issue(`,"extra":1`): "поля не того вида",
		strings.Replace(issue(""), `"M01"`, `"M01","M01"`, 1):                                                    "поля не того вида",
		strings.Replace(issue(""), `"state"`, `"style"`, 1):                                                      "неизвестная группа",
		strings.Replace(issue(""), `"low"`, `"critical"`, 1):                                                     "неизвестная важность",
		strings.Replace(issue(""), `"mira"`, `"anna"`, 1):                                                        "неизвестная сущность anna",
		strings.Replace(issue(""), `"fix":"И"`, `"fix":"  "`, 1):                                                 "fix: пустой текст",
		strings.Replace(issue(""), `"title":"Т"`, `"title":"`+strings.Repeat("а", checkTitleMaxLength+1)+`"`, 1): "title: 161 знаков при пределе 160",
		`{"schemaVersion":2,"summary":"Итог.","issues":[]}`:                                                      "Отчёт агента не того вида",
		`{"schemaVersion":1,"summary":"","issues":[]}`:                                                           "Итог отчёта агента не принят: пустой текст",
		"```json\n{}\n```": "Отчёт агента не того вида",
		"```json\n{\"schemaVersion\":1,\"summary\":\"Итог.\",\"issues\":[]}\n```":         "",
		"Отчёт:\n```json\n{\"schemaVersion\":1,\"summary\":\"Итог.\",\"issues\":[]}\n```": "не в формате JSON",
	}
	known := checkKnown{shots: []string{"M01", "M02"}, entities: []string{"mira"}, properties: map[string][]string{"mira": {"position", "facing"}}}
	for input, want := range cases {
		_, err := parseCheckReport(input, known)
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: неожиданный отказ %v", input, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%s: отказ %v, ожидалось %q", input, err, want)
		}
	}
}

// TestCheckTooLarge меняет только действие первого плана. В задании оно встречается
// один раз, поэтому размер остального контекста можно взять из первого успешного запуска.
func TestCheckTooLarge(t *testing.T) {
	project := checkProject(t)
	scenes := revisionScenes(t, project)
	first := revisionShot(scenes, "M01")
	// Уже короткая правка снимает M01 из списка принятых. Дальше состав списка постоянен.
	const short = "Новое действие."
	first.Set("action", short)
	writeRevisionScenes(t, project, scenes)
	w := runFixCheck(t, project)
	agent := w.options.Agents.(*fakeAgents)
	base := agents.ScenarioInputSize(agent.inputs[0].Prompt, agent.inputs[0].Context) - len(short)
	const limit = agents.ScenarioInputLimit
	if base >= limit {
		t.Fatalf("нет места для действия: %d байт", base)
	}
	exact := strings.Repeat("x", limit-base)
	for _, action := range []string{strings.Repeat("Длинное действие. ", 40000), exact + "x"} {
		first.Set("action", action)
		writeRevisionScenes(t, project, scenes)
		want := checkTooLarge{base + len(action), limit}
		expectRefusal(t, project, w, want, func() error {
			_, err := w.StartCheck(project)
			return err
		})
		view, err := w.CheckView(project)
		if err != nil || !view.CanStart || view.Status != CheckReady || view.Report == nil || !view.Stale {
			t.Fatalf("потерян прежний отчёт или повтор проверки: %v %+v", err, view)
		}
		for _, n := range []int{want.size, limit} {
			if !strings.Contains(want.Error(), strconv.Itoa(n)) {
				t.Fatalf("не показан размер или предел: %v", want)
			}
		}
	}
	first.Set("action", exact)
	writeRevisionScenes(t, project, scenes)
	view, err := w.StartCheck(project)
	if err != nil || view.Status != CheckRunning || view.CanStart || agent.starts != 2 || len(agent.inputs) != 2 || agents.ScenarioInputSize(agent.inputs[1].Prompt, agent.inputs[1].Context) != limit {
		t.Fatalf("запуск на пределе: %v, статус %s, вызовов %d", err, view.Status, agent.starts)
	}
}
