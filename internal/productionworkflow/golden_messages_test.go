package productionworkflow

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/agents"
	"songframe/internal/derivedshot"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/providers"
	"songframe/internal/providers/codex"
	"songframe/internal/providers/kling"
)

// workflowMessages связывает причины из трёх наборов с текстами владельцев.
// Параметры взяты из входов сценариев. Внешние ошибки передаются дословно.
func workflowMessages(project string) map[string]string {
	var watermark string
	for _, rule := range kling.RequestRules().Enforced {
		if rule.Name == "watermark" {
			watermark = rule.Message
		}
	}
	return map[string]string{
		"acceptDescriptionFirst":                textAcceptDescriptionFirst,
		"acceptFrameFirst":                      textAcceptFrameFirstHint("${frame}"),
		"acceptedDescriptionFrames":             textAcceptedDescriptionFrames,
		"acceptedDescriptionRequired":           textAcceptedDescriptionRequired,
		"actualImagesRequired":                  TextActualImagesRequired,
		"agentRefused":                          textAgentRefused,
		"agentRequired":                         agents.TextAgentRequired,
		"applyAndAcceptDescription":             textApplyAndAcceptDescription,
		"applyPackageFolderRequired":            textApplyPackageFolderRequired,
		"applyPaidVideoRequiresRetry":           textApplyPaidVideoRequiresRetry,
		"applyPreviousUnrecovered":              textApplyPreviousUnrecovered,
		"applyResolveImageAttemptFirst":         textApplyResolveImageAttemptFirst,
		"applyUnavailable":                      TextApplyUnavailable,
		"approveScenarioFirst":                  textApproveScenarioFirst,
		"approvedFrameUnavailable":              textApprovedFrameUnavailable("${frame}"),
		"capabilitiesUnavailable":               providers.TextCapabilitiesUnavailableWith("Тестовый сервис", []string{"Тестовый сервис не подтвердил возможности."}),
		"createAndAcceptFramesFirst":            textCreateAndAcceptFramesFirst,
		"currentImageUnresolved":                textCurrentImageUnresolved,
		"derived":                               derivedshot.Reason("${shot}"),
		"descriptionInvalid":                    textDescriptionInvalid,
		"descriptionOrFramesReview":             textDescriptionOrFramesReview,
		"discardUnavailable":                    textDiscardUnavailable,
		"duplicateResolution":                   providers.TextCompatibleModelUnavailable("Тестовый сервис", "image_to_image", "test-image: "+providers.TextDuplicateParameter("resolution")),
		"durationPositiveInteger":               textDurationPositiveInteger,
		"durationRuleViolation":                 textDurationRuleViolation(8, "min_supported_strictly_greater_than_window", 8),
		"editPlanKind":                          textEditPlanKind,
		"editUnavailable":                       textEditUnavailable,
		"external":                              "${detail}",
		"frameBoundariesInvalid":                textFrameBoundariesInvalid,
		"frameCandidateOrderInvalid":            textFrameCandidateOrderInvalid,
		"frameImageRequired":                    textFrameImageRequired,
		"framePlanInvalid":                      textFramePlanInvalid,
		"frameStructureInvalid":                 textFrameStructureInvalid,
		"framesAlreadyAccepted":                 textFramesAlreadyAccepted,
		"imageProviderRequired":                 textImageProviderRequired(textProviderChoices("Kling Global", "Kling China Mainland", "Codex", "Тестовый сервис", "Тестовый агент изображений")),
		"imagesFileListMissing":                 textImagesFileListMissing("${provider}"),
		"imagesFileListMissingWithReason":       agents.WithReason(textImagesFileListMissing("${provider}"), "${reason}"),
		"imagesFrameEntryInvalid":               textImagesFrameEntryInvalid,
		"imagesFrameExtensionMismatch":          textImagesFrameExtensionMismatch("${frame}"),
		"imagesFrameImageRequired":              textImagesFrameImageRequired("${frame}"),
		"imagesFramePathInvalid":                textImagesFramePathInvalid,
		"imagesFramesIncomplete":                textImagesFramesIncomplete("${provider}"),
		"imagesJobRecordCorrupt":                textImagesJobRecordCorrupt,
		"imagesReferencesChanged":               textImagesReferencesChanged,
		"imagesRequestHashCorrupt":              textImagesRequestHashCorrupt,
		"imagesResultInvalid":                   textImagesResultInvalid,
		"imagesWorkDirUnavailable":              textImagesWorkDirUnavailable,
		"inputsChangedDuringPrep":               textInputsChangedDuringPrep,
		"invalidReference":                      codex.TextReferenceInvalid,
		"jobCancelled":                          textJobCancelled,
		"jobInterrupted":                        textJobInterrupted,
		"missingReference":                      dynvalue.FsError("lstat", filepath.Join(project, "source", "missing.png"), os.ErrNotExist).Error(),
		"operationBusy":                         textOperationBusy,
		"packageFolderRequired":                 textPackageFolderRequired,
		"packageMissingOrWrongShot":             textPackageMissingOrWrongShot,
		"packageUnavailable":                    textPackageUnavailable,
		"proposalIncomplete":                    textProposalIncomplete,
		"proposalNotJSON":                       textProposalNotJSON,
		"proposalVersionOrStage":                textProposalVersionOrStage,
		"providerAudioUnsupported":              textProviderAudioUnsupported("${provider}"),
		"recoverApplyBackupMissing":             textApplyRecoveryAllFailed(textApplyBackupMissing),
		"recoverApplyPackageFolderRequired":     textApplyRecoveryAllFailed(textApplyPackageFolderRequired),
		"recoverApplyPaidBackupBlocksRecovery":  textApplyRecoveryAllFailed(textApplyPaidBackupBlocksRecovery),
		"recoverApplyProjectUnavailable":        textApplyRecoveryAllFailed(textApplyProjectUnavailable),
		"recoverPackageContainsPaidRequest":     textApplyRecoveryAllFailed(textPackageContainsPaidRequest),
		"recoverProtectedImageChanged":          textApplyRecoveryAllFailed(textProtectedImageChanged),
		"recoverProtectedImageHistoryChanged":   textApplyRecoveryAllFailed(textProtectedImageHistoryChanged),
		"recoverProtectedImagesSnapshotInvalid": textApplyRecoveryAllFailed(textProtectedImagesSnapshotInvalid),
		"recoveryPathMismatch":                  textApplyRecoveryAllFailed(textRecoveryPathMismatch),
		"recoveryRecordInvalid":                 textApplyRecoveryAllFailed(textRecoveryRecordInvalid),
		"referenceUnavailable":                  textReferenceUnavailable("${path}"),
		"requestByApp":                          textRequestByApp,
		"resolveImageFirst":                     textResolveImageFirst,
		"resolvePackageQuestionFirst":           textResolvePackageQuestionFirst,
		"resolveProposalFirst":                  textResolveProposalFirst,
		"resolveProposalFirstError":             textResolveProposalFirstError,
		"resolveQuestionFirst":                  textResolveQuestionFirst,
		"scenarioAndSettingsRequired":           textScenarioAndSettingsRequired,
		"scenarioApprovalStale":                 textScenarioApprovalStale,
		"sceneChangedReason":                    textSceneChangedReason,
		"sceneRegistryInvalid":                  textSceneRegistryInvalid,
		"sentAttemptNeedsRetry":                 textSentAttemptNeedsRetry,
		"seriesUnsupported":                     textSeriesUnsupported("${option}"),
		"shotIDRequired":                        textShotIDRequired,
		"shotMissing":                           textShotMissing("${shot}"),
		"speechDurationRange":                   textSpeechDurationRange(5, 30),
		"speechLengthOutOfRange":                textSpeechLengthOutOfRange("${seconds}", 5, 30),
		"speechRequiredHint":                    textSpeechRequiredHint,
		"speechWindowTooLong":                   textSpeechWindowTooLong("${seconds}", "${provider}", 30),
		"stageUnavailable":                      textStageUnavailable,
		"startParametersInvalid":                textStartParametersInvalid,
		"undeclaredResolution":                  providers.TextCompatibleModelUnavailable("Тестовый сервис", "image_to_image", "test-image: "+providers.TextUndeclaredParameter("resolution", `"2k"`)),
		"unknownFields":                         textUnknownFields,
		"videoPromptRequired":                   textVideoPromptRequired,
		"videoSettingsRequired":                 textVideoSettingsRequired(textProviderChoices("Kling Global", "Kling China Mainland", "Тестовый сервис")),
		"waitForJob":                            textWaitForJob,
		"watermark":                             watermark,
	}
}

// checkError различает недоступность файла и ошибки подбора модели даже
// при одинаковом сообщении на верхнем уровне.
func (r *workflowChecks) checkError(t *testing.T, label string, problem map[string]any, err error) {
	t.Helper()
	if problem == nil {
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		return
	}
	want := golden.Message(t, problem, r.messages)
	if err == nil || err.Error() != want {
		t.Fatalf("%s: ошибка %v, ожидалась %v (%s)", label, err, problem, want)
	}
	switch problem["key"] {
	case "missingReference":
		var file *dynvalue.FileError
		if !errors.As(err, &file) || file.Code != "ENOENT" {
			t.Fatalf("%s: ожидался ENOENT, получено %T", label, err)
		}
	case "undeclaredResolution", "duplicateResolution":
		var selection *providers.ModelSelectionError
		if !errors.As(err, &selection) || len(selection.Failures) != 1 || selection.Failures[0].Model != "test-image" {
			t.Fatalf("%s: ожидался отказ модели test-image, получено %v", label, selection)
		}
		cause := selection.Failures[0].Cause
		if cause == nil || providers.TextCompatibleModelUnavailable("Тестовый сервис", "image_to_image", "test-image: "+cause.Error()) != want {
			t.Fatalf("%s: неверная причина отказа test-image: %v", label, cause)
		}
	}
}

// expand раскрывает только ожидаемые сообщения вида и записи предложения.
// Ответ задания, пользовательские данные и фактический результат остаются дословными.
func (r *workflowChecks) expand(t *testing.T, value any) {
	t.Helper()
	message := func(raw any) string {
		obj, ok := dynvalue.AsObject(raw)
		if !ok {
			t.Fatalf("ожидалась причина с ключом, получено %v", raw)
		}
		problem := map[string]any{}
		for _, k := range obj.Keys() {
			problem[k] = obj.Value(k)
		}
		return golden.Message(t, problem, r.messages)
	}
	if reasons, ok := dynvalue.AsObject(dynvalue.Get(value, "reasons")); ok {
		for _, key := range reasons.Keys() {
			if raw := reasons.Value(key); raw != nil {
				reasons.Set(key, message(raw))
			}
		}
	}
	if problems, ok := dynvalue.AsArray(dynvalue.Get(value, "problems")); ok {
		for i, raw := range problems {
			problems[i] = message(raw)
		}
	}
	if proposal, ok := dynvalue.AsObject(dynvalue.Get(value, "proposal")); ok && proposal.Has("message") {
		proposal.Set("message", message(proposal.Value("message")))
	}
}
