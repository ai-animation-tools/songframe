package covergen

import (
	"errors"
	"maps"
	"reflect"
	"testing"

	"songframe/internal/texttest"
)

// TestTextsMatchFrontend сверяет сообщения генератора для обоих назначений.
// У референса свой словарь заменяет только часть общих сообщений обложки.
func TestTextsMatchFrontend(t *testing.T) {
	cover := texttest.Read(t, "sources.ts", "sourcesTexts.main")
	project := texttest.Read(t, "common.ts", "commonTexts.project")
	runtime := texttest.Read(t, "common.ts", "commonTexts.runtime")
	common := map[string]string{
		"commonTexts.runtime.applicationStopping": runtime["applicationStopping"],
		"commonTexts.project.notFound":            project["notFound"],
		"commonTexts.project.manifestMissing":     project["manifestMissing"],
	}
	for key, value := range cover {
		if resolved, ok := common[value]; ok {
			cover[key] = resolved
		}
	}
	reference := maps.Clone(cover)
	maps.Copy(reference, texttest.Read(t, "reference-images.ts", "referenceGenerationMessages"))
	for _, ref := range []bool{false, true} {
		dictionary, name := cover, "обложка"
		if ref {
			dictionary, name = reference, "референс"
		}
		t.Run(name, func(t *testing.T) {
			generator := New(Options{Reference: ref})
			set := generator.texts
			messages := generationMessages(set)
			if len(messages) != reflect.TypeOf(set).NumField() {
				t.Fatal("не все сообщения генератора сопоставлены с ключами словаря")
			}
			texttest.Check(t, dictionary, messages)

			// Закрытая сессия выбирает сообщение отдельно от таблицы генератора.
			var closed *SessionClosedError
			if _, err := generator.View("closed"); !errors.As(err, &closed) || closed.Reference != ref || err.Error() != set.sessionClosed {
				t.Fatalf("просмотр закрытой сессии: %v", err)
			}
		})
	}
	texttest.Check(t, texttest.Read(t, "reference-images.ts", "referenceImageTexts"), map[string]string{
		"archiveFailed": textArchiveFailed,
		"notReady":      textReferenceNotReady,
	})
	texttest.Check(t, texttest.Read(t, "application.ts", "applicationTexts"), map[string]string{
		"coverCropFailed": textCropFailed,
	})
}

// generationMessages связывает ключи интерфейса с полями генератора для обоих назначений.
func generationMessages(set texts) map[string]string {
	return map[string]string{
		"coverGenerationStopped":          set.generationStopped,
		"coverTaskTitle":                  set.taskTitle,
		"coverPathMissing":                set.pathMissing,
		"coverResultInvalid":              set.resultInvalid,
		"applicationStopping":             set.applicationStopping,
		"projectRequired":                 set.projectRequired,
		"projectMissing":                  set.projectMissing,
		"projectPlanMissing":              set.projectPlanMissing,
		"coverPromptInvalid":              set.promptInvalid,
		"coverBusy":                       set.busy,
		"coverAlreadyAccepted":            set.alreadyAccepted,
		"coverRequestPrepareFailed":       set.requestPrepareFailed,
		"coverPrepareFailed":              set.prepareFailed,
		"coverAcceptedNeedsNewSession":    set.acceptedNeedsNewSession,
		"coverRequestRequired":            set.requestRequired,
		"coverPromptConfirmationRequired": set.promptConfirmationRequired,
		"coverProviderChanged":            set.providerChanged,
		"coverNotReady":                   set.notReady,
		"coverCropInvalid":                set.cropInvalid,
		"coverCropSaveFailed":             set.cropSaveFailed,
		"coverSessionClosed":              set.sessionClosed,
		"coverFileInvalid":                set.fileInvalid,
		"coverImageReadFailed":            set.imageReadFailed,
		"coverFileReadFailed":             set.fileReadFailed,
		"coverPreparationStopped":         set.preparationStopped,
		"coverStoppedBeforeSubmit":        set.stoppedBeforeSubmit,
		"coverResolutionConflict":         set.resolutionConflict,
		"coverAttemptUsed":                set.attemptUsed,
		"coverPriceUnconfirmed":           set.priceUnconfirmed,
		"coverPriceChanged":               set.priceChanged,
		"coverSubmitActionRequired":       set.submitActionRequired,
		"coverSubmitFailed":               set.submitFailed,
		"coverWatchFailed":                set.watchFailed,
		"coverAdapterMissing":             set.adapterMissing("${title}"),
		"coverCostBlocked":                set.costBlocked("${title}"),
		"coverStoppedAfterSubmit":         set.stoppedAfterSubmit("${title}"),
		"coverSeriesUnsupported":          set.seriesUnsupported("${series}"),
		"coverProviderRequired":           set.providerRequired("${title}"),
		"coverPriceFailed":                set.priceFailed,
		"coverSingleImageRequired":        set.singleImageRequired("${title}"),
	}
}

// GoldenMessages открывает внешнему тесту словарь выбранного назначения.
func GoldenMessages(reference bool) map[string]string {
	messages := generationMessages(textsFor(reference))
	messages["referenceNotReady"] = textReferenceNotReady
	// Состав и порядок провайдеров заданы независимо от обхода реестра.
	messages["imageProviderRequired"] = textImageProviderRequired([]string{"Kling Global", "Kling China Mainland", "Codex", "Тестовый сервис", "Тестовый агент изображений"})
	return messages
}
