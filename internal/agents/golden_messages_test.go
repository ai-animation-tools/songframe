package agents

import (
	"bytes"
	"encoding/json"
	"testing"

	"songframe/internal/golden"
)

// Эталон выбирает причину и параметры, включая команду входа и очищенную цитату
// агента. Код отказа сверяется отдельно, один код может означать разные причины.
var agentMessages = map[string]string{
	"invalidAgentSettings": textInvalidAgentSettings,
	"invalidModel":         textInvalidModel,
	"selectAgent":          textSelectAgent,
	"unknownAgent":         textUnknownAgent,
	"profileRequired":      textProfileRequired,
	"invalidAgentFile":     textInvalidAgentFile("${path}"),
	"invalidSettingsFile":  textInvalidSettingsFile("${path}"),
	"readFailed":           readFailed("${path}", "${reason}").Error(),

	"unsupportedVersion":        textUnsupportedVersion,
	"unsupportedWriteMode":      textUnsupportedWriteMode,
	"imageAttachmentsReadOnly":  textImageAttachmentsReadOnly,
	"claudeInputTooLarge":       textClaudeInputTooLarge,
	"codexRewritten":            textCodexRewritten,
	"invalidJSONLines":          textInvalidJSONLines,
	"eventObjectRequired":       textEventObjectRequired,
	"lineTooLarge":              textLineTooLarge,
	"authorizationFailed":       textAuthorizationFailed(""),
	"authorizationFailedReason": textAuthorizationFailed("${reason}"),
	"rateLimited":               textRateLimited(""),
	"rateLimitedReason":         textRateLimited("${reason}"),
	"taskFailed":                textTaskFailed(""),
	"taskFailedReason":          textTaskFailed("${reason}"),

	"claudeAuthenticated":         textCheckAuthenticated(Claude),
	"codexAuthenticated":          textCheckAuthenticated(Codex),
	"login":                       textLogin("${command}"),
	"notFound":                    textNotFound("${provider}", false),
	"versionCheckFailed":          textVersionCheckFailed("${provider}"),
	"versionUnknown":              textCheckVersionUnknown("${provider}"),
	"checkConnectionFailed":       textCheckConnectionFailed,
	"authorizationUnknown":        textAuthorizationUnknown,
	"checkOutputLimit":            textCheckOutputLimit,
	"accountVersionUnsupported":   textAccountVersionUnsupported("${provider}"),
	"partialAccount":              textPartialAccount,
	"usageRestricted":             textUsageRestricted("${provider}"),
	"codexLoggedOut":              textCodexLoggedOut,
	"accountAuthorizationUnknown": textAccountAuthorizationUnknown("${provider}"),
	"modelsUnavailable":           textModelsUnavailable("${provider}"),
	"modelsEmpty":                 textModelsEmpty("${provider}"),

	"chooseAgentInSettings":    textChooseAgentInSettings,
	"inputRequired":            textInputRequired,
	"invalidInputSize":         textInvalidInputSize,
	"projectNotFound":          textProjectNotFound,
	"imageAttachmentsInvalid":  textImageAttachmentsInvalid,
	"imageAttachmentsTooLarge": textImageAttachmentsTooLarge,
	"retryUnavailable":         textRetryUnavailable,
	"projectManifestMissing":   textProjectManifestMissing,
}

// expandAgentMessages раскрывает только диагностику в ответе или списке обновлений.
// Вложенные данные CLI, сообщения в снимках заданий и байты истории остаются дословными.
func expandAgentMessages(t testing.TB, data json.RawMessage) json.RawMessage {
	t.Helper()
	if !bytes.Contains(data, []byte(`"key"`)) {
		return data
	}
	var root any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		t.Fatal(err)
	}
	items, ok := root.([]any)
	if !ok {
		items = []any{root}
	}
	for _, item := range items {
		fields, _ := item.(map[string]any)
		for _, raw := range []any{fields, fields["throws"], fields["error"], fields["diagnostic"]} {
			object, _ := raw.(map[string]any)
			for _, name := range []string{"message", "detail"} {
				if problem, ok := object[name].(map[string]any); ok {
					object[name] = golden.Message(t, problem, agentMessages)
				}
			}
		}
	}
	result, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
