package agents

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"songframe/internal/texttest"
)

// frontendFile читает исходник renderer: реестр и тексты Go обязаны совпадать с ним.
func frontendFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "shared", path))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

var providerBlock = regexp.MustCompile(`(?s)\n  (\w+): \{\n    title: '([^']*)',\n    executable: '([^']*)',\n    loginCommand: '([^']*)',\n    statusCommand: '([^']*)',\n    installUrl: '([^']*)',\n    loginUrl: '([^']*)',\n    accountUrl: '([^']*)',\n    reviewImageBudgetBytes: (\d+) \* 1024 \* 1024\n  \}`)

func TestRegistryMatchesFrontend(t *testing.T) {
	blocks := providerBlock.FindAllStringSubmatch(frontendFile(t, "agent-providers.ts"), -1)
	if len(blocks) != len(ProviderIDs) {
		t.Fatalf("в реестре renderer %d агентов, в Go %d", len(blocks), len(ProviderIDs))
	}
	for index, block := range blocks {
		megabytes, _ := strconv.Atoi(block[9])
		want := ProviderInfo{Title: block[2], Executable: block[3], LoginCommand: block[4], StatusCommand: block[5], InstallURL: block[6], LoginURL: block[7], AccountURL: block[8], ReviewImageBudgetBytes: megabytes * 1024 * 1024,
			// Предел входа генератора опор живёт только в Go-реестре.
			ImageGenerationInputLimit: Providers[block[1]].ImageGenerationInputLimit}
		if ProviderIDs[index] != block[1] || Providers[block[1]] != want {
			t.Fatalf("агент %s: Go %+v, renderer %+v", block[1], Providers[block[1]], want)
		}
	}
	if Title("") != textAgentLabel || Title(Codex) != "Codex" {
		t.Fatal("Title")
	}
}

// TestTextsMatchFrontend сверяет подписи по месту использования. Общие фразы
// читаем по ссылкам из agentsTexts, чтобы заметить и подмену самой ссылки.
func TestTextsMatchFrontend(t *testing.T) {
	agent := texttest.Read(t, "agents.ts", "agentsTexts")
	phase := texttest.Read(t, "agents.ts", "agentsTexts.phase")
	status := texttest.Read(t, "agents.ts", "agentsTexts.status")
	settings := texttest.Read(t, "settings.ts", "settingsTexts.main")
	access := texttest.Read(t, "ai-access.ts", "aiAccessTexts")
	main := texttest.Read(t, "ai-access.ts", "aiAccessTexts.main")

	common := map[string]string{}
	for _, group := range []string{"agent", "runtime", "project", "job"} {
		path := "commonTexts." + group
		for key, value := range texttest.Read(t, "common.ts", path) {
			common[path+"."+key] = value
		}
	}
	for _, fields := range []map[string]string{agent, phase, status} {
		for key, ref := range fields {
			if value, ok := common[ref]; ok {
				fields[key] = value
			}
		}
	}
	if len(statusPhase) != len(status) {
		t.Fatalf("статусов в Go %d, в TypeScript %d", len(statusPhase), len(status))
	}
	texttest.Check(t, status, statusPhase)

	messages := texttest.Constants(t)
	if len(messages) < 68 {
		t.Fatalf("проверено только %d текстов", len(messages))
	}
	for name, value := range messages {
		fields, key := agent, texttest.Key(name)
		switch name {
		case "textMediaImageRequired", "textMediaVideoRequired", "textAvailableImageRequired", "textAvailableVideoRequired":
			// Эти четыре строки получаются из двух шаблонов ниже.
			continue
		case "textAgentLabel":
			fields, key = common, "commonTexts.agent.label"
		case "textInvalidCandidateDir":
			key = "invalidCandidateDirectory"
		case "textInvalidJSONLines":
			key = "invalidJsonLines"
		case "phaseRestartInterrupted", "phaseChecking", "phaseWorking", "phaseReceiving", "phaseReading":
			fields, key = phase, texttest.Key(strings.TrimPrefix(name, "phase"))
		case "textSessionClosed":
			fields, key = settings, "diagnosticsSessionClosed"
		case "textInvalidAgentSettings", "textSelectAgent", "textInvalidModel", "textInvalidProfiles", "textUnknownAgent",
			"textProfileAgentMismatch", "textProfileRequired", "textImageAgentRequired", "textPartialAccount", "textUnlimitedCredits",
			"textNoCredits", "textAvailableCredits", "textDiagnosticsFailed":
			fields = settings
		case "textAgentUnchecked", "textProviderUnchecked", "textManualVideoReady", "textProviderUnsupported",
			"textSettingsReadFailed", "textAgentCheckFailed", "textProviderCheckFailed", "textSettingsChanged":
			fields = main
		case "TextAgentRequired":
			fields, key = access, "agentRequired"
		case "textAvailableAgentRequired":
			fields = access
		}
		texttest.Check(t, fields, map[string]string{key: value})
	}

	// Проверяем обе ветви каждого шаблона через штатный выбор сообщения.
	// Слова для видов медиа берём из шаблона, чтобы согласованная редактура проходила.
	slot := regexp.MustCompile(`\$\{kind === 'image' \? '([^']+)' : '([^']+)'\}`)
	for _, item := range []struct{ key, template, image, video string }{
		{"mediaSelectionRequired", main["mediaSelectionRequired"], mediaSelectionRequired(KindImage), mediaSelectionRequired(KindVideo)},
		{"mediaProviderRequired", access["mediaProviderRequired"], ActionProblem(Access{}, KindImage), ActionProblem(Access{}, KindVideo)},
	} {
		if slot.ReplaceAllString(item.template, "$1") != "`"+item.image+"`" || slot.ReplaceAllString(item.template, "$2") != "`"+item.video+"`" {
			t.Errorf("%s: Go %q и %q, TypeScript %q", item.key, item.image, item.video, item.template)
		}
	}
}
