package productionworkflow

import "testing"

// TestManualDescriptionSingleFrame — в ручном режиме описание принимает ровно одну опору K01 на
// начале плана; обычный план тоже допускает одну опору, но не требует её.
func TestManualDescriptionSingleFrame(t *testing.T) {
	single := `{"schemaVersion":1,"stage":"description","description":"Парень поёт.","requestSeconds":5,` +
		`"keyframes":[{"id":"K01","role":"first","timeSeconds":0,"prompt":"Кадр.","referencePaths":[]}]}`
	pair := `{"schemaVersion":1,"stage":"description","description":"Парень поёт.","requestSeconds":5,` +
		`"keyframes":[{"id":"K01","role":"first","timeSeconds":0,"prompt":"Кадр.","referencePaths":[]},` +
		`{"id":"K02","role":"last","timeSeconds":5,"prompt":"Кадр.","referencePaths":[]}]}`
	late := `{"schemaVersion":1,"stage":"description","description":"Парень поёт.","requestSeconds":5,` +
		`"keyframes":[{"id":"K01","role":"first","timeSeconds":1,"prompt":"Кадр.","referencePaths":[]}]}`
	manual := Rules{Stage: "description", WindowSeconds: 4.5, DurationRule: "min_supported_strictly_greater_than_window", Manual: true}
	ordinary := manual
	ordinary.Manual = false
	if _, err := ParseProposal(single, manual); err != nil {
		t.Fatalf("одна опора в ручном режиме: %v", err)
	}
	if _, err := ParseProposal(pair, manual); err == nil || err.Error() != textManualSingleFrame {
		t.Fatalf("две опоры в ручном режиме: %v", err)
	}
	if _, err := ParseProposal(late, manual); err == nil || err.Error() != textFrameBoundariesInvalid {
		t.Fatalf("опора не на начале: %v", err)
	}
	if _, err := ParseProposal(single, ordinary); err != nil {
		t.Fatalf("одна опора в обычном плане: %v", err)
	}
	if _, err := ParseProposal(pair, ordinary); err != nil {
		t.Fatalf("две опоры в обычном плане: %v", err)
	}
	if !RulesFromTree(manual.Tree()).Manual || RulesFromTree(ordinary.Tree()).Manual || ordinary.Tree().Has("manualGeneration") {
		t.Fatal("признак ручного режима в записи правил")
	}
}

// TestParseProposalCodeFence — предложение, которое агент вернул одним блоком кода ```json, разбирается и
// проверяется как голый JSON; блок внутри текста с пояснением отклоняется, а не угадывается; блок кода не отказ.
func TestParseProposalCodeFence(t *testing.T) {
	rules := Rules{Stage: "prompt"}
	answer := `{"schemaVersion":1,"stage":"prompt","prompt":"A man walks.","translation":"Мужчина идёт."}`
	value, err := ParseProposal("```json\n"+answer+"\n```\n", rules)
	if err != nil || value.Value("prompt") != "A man walks." {
		t.Fatalf("ответ в блоке кода: %v %v", value, err)
	}
	if _, err := ParseProposal("```json\n{\"schemaVersion\":1,\"stage\":\"prompt\"}\n```", rules); err == nil || err.Error() != textVideoPromptRequired {
		t.Fatalf("содержимое блока проверяется строго: %v", err)
	}
	if _, err := ParseProposal("Готово:\n```json\n"+answer+"\n```", rules); err == nil || err.Error() != textProposalNotJSON {
		t.Fatalf("блок внутри текста: %v", err)
	}
	if IsAgentRefusal("```json\n" + answer + "\n```") {
		t.Fatal("блок кода принят за отказ")
	}
	if got := AgentResponseText("```json\n"+answer+"\n```", "prompt"); got != "A man walks." {
		t.Fatalf("показанный ответ: %q", got)
	}
}

// TestParseProposalRawNewlines — длинный текст с настоящими переводами строк внутри строкового значения
// (вместо \n) разбирается как тот же текст с \n; дальнейшие проверки предложения прежние.
func TestParseProposalRawNewlines(t *testing.T) {
	rules := Rules{Stage: "prompt"}
	value, err := ParseProposal("{\"schemaVersion\":1,\"stage\":\"prompt\",\"prompt\":\"A man walks.\nHe stops.\",\"translation\":\"Мужчина идёт.\nОн останавливается.\"}", rules)
	if err != nil || value.Value("prompt") != "A man walks.\nHe stops." || value.Value("translation") != "Мужчина идёт.\nОн останавливается." {
		t.Fatalf("переводы строк внутри строк: %v %v", value, err)
	}
	if _, err := ParseProposal("{\"schemaVersion\":1,\"stage\":\"prompt\",\"prompt\":\"A man\nwalks.\"}", Rules{Stage: "description"}); err == nil || err.Error() != textProposalVersionOrStage {
		t.Fatalf("после экранирования проверки прежние: %v", err)
	}
}
