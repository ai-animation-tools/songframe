package scenarioworkflow

import (
	"slices"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
)

// TestProposalEditionBranch моделирует возврат к версии 2 после просмотра 3.
// Для следующего запроса нужны только результат 4 и замечания цепочки 1→2→4.
func TestProposalEditionBranch(t *testing.T) {
	versions := []proposalEdition{}
	add := func(id, parent, note, summary string) {
		outline := agentCutObject("summary", summary, "episodes", stringArray(nil), "questions", stringArray(nil))
		doc, err := scenario.WithOutline(nil, "Сигнал", outline, 25)
		if err != nil {
			t.Fatal(err)
		}
		versions = append(versions, proposalEdition{ID: id, ParentID: parent, Pass: "story", Note: note, After: Documents{Scenes: doc}})
	}
	add("1", "", "", "Исходный вариант")
	add("2", "1", "Оставь финал открытым", "Сигнал затихает.")
	add("3", "2", "Введи нового героя", "Приходит курьер.")
	note := "Сохрани финал.\r\n  Покажи письмо."
	request, err := revisionFor(versions, "story", "2", note)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"previous":{"pass":"story","logline":"Сигнал","outline":{"summary":"Сигнал затихает.","episodes":[],"questions":[]}},"previousNotes":["Оставь финал открытым"],"note":"Сохрани финал.\r\n  Покажи письмо."}`
	if got := agentCutJSON(t, request); got != want {
		t.Fatal(got)
	}
	add("4", "2", note, "В кадре письмо.")
	request, err = revisionFor(versions, "story", "4", "Смести акцент")
	if err != nil || !slices.Equal(request.PreviousNotes, []string{"Оставь финал открытым", note}) || dynvalue.GetPath(request.Previous, "outline", "summary") != "В кадре письмо." {
		t.Fatal(request, err)
	}
	other, err := revisionFor(versions, "story", "3", "Ещё один вариант")
	if err != nil || !slices.Equal(other.PreviousNotes, []string{"Оставь финал открытым", "Введи нового героя"}) {
		t.Fatal(other, err)
	}
	for _, tc := range []struct{ pass, selected, note string }{
		{"cast", "2", "Сменить роль"}, {"story", "5", "Уточнить"}, {"story", "2", " \n "},
	} {
		if _, err := revisionFor(versions, tc.pass, tc.selected, tc.note); err == nil {
			t.Errorf("принято: %+v", tc)
		}
	}
	if _, err := revisionFor(versions[1:], "story", "4", "Уточнить"); err == nil {
		t.Fatal("потеряны ранние замечания")
	}
}

// TestProposalEditionScope проверяет состав предыдущего решения для каждого
// прохода. Исходники и сохранённые документы идут в основных входах задания.
func TestProposalEditionScope(t *testing.T) {
	_, docs := agentCutDocuments(t, 30)
	outline := agentCutObject("summary", "Рассвет", "episodes", &dynvalue.Array{Items: []any{agentCutObject("id", "A", "action", "Ждёт", "music", "Куплет", "needs", stringArray([]string{"друг"}))}}, "questions", stringArray(nil))
	doc, err := scenario.WithOutline(docs.Scenes, "Утро", outline, 30)
	if err != nil {
		t.Fatal(err)
	}
	docs.Scenes, err = scenario.WithBindings(doc, friendBindings("code"))
	if err != nil {
		t.Fatal(err)
	}
	for pass, keys := range map[string]string{
		"story": "pass logline outline", "cast": "pass cast bindings", "scenes": "pass sequences visual_direction scenes",
	} {
		versions := []proposalEdition{{ID: "1", Pass: pass, After: docs}}
		request, err := revisionFor(versions, pass, "1", "Правка")
		if err != nil || strings.Join(request.Previous.Keys(), " ") != keys || len(request.PreviousNotes) != 0 {
			t.Fatalf("%s: %+v, %v", pass, request, err)
		}
		for _, field := range []string{"previousParts", "idea", "story", "logline", "cast", "scenes"} {
			if request.Previous.Has(field) {
				continue
			}
			changed := request.Previous.Clone()
			changed.Set(field, "подмена")
			if err := checkEdition(pass, changed); err == nil || !strings.Contains(err.Error(), field) {
				t.Errorf("%s разрешил изменить %s: %v", pass, field, err)
			}
		}
		other := request.Previous.Clone()
		other.Set("pass", "revise")
		if err := checkEdition(pass, other); err == nil {
			t.Errorf("%s: принята замена шага", pass)
		}
	}
}
