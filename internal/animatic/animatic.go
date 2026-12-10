// Package animatic проверяет сборку аниматика plan/animatic/latest: собрана ли она, свежа ли по
// сценарию и фактическим входам и принята ли именно она в plan/production-status.json.
//
// Один разбор (inspect) даёт и вид страницы «Аниматик», и признаки built/fresh/approved статуса
// проекта; порядок проверок и ошибки (например, нестроковый путь в манифесте) зафиксированы
// эталоном testdata/golden/animatic-view, потому что такая ошибка прерывает и страницу, и
// status.Compute. Чтение не меняет файлов; хеши входов берутся из кэша filedigest. Запись —
// только SetStatus в plan/production-status.json; задания — Service.Build (сборка latest) и
// Service.Fragment (просмотр подряд идущих планов).
package animatic

import (
	"songframe/internal/animaticfresh"
	"songframe/internal/dynvalue"
	"songframe/internal/filedigest"
)

// Тексты animaticTexts.main и commonTexts.scenario: проблемы вида страницы «Аниматик» (Problems);
// scenarioRequired — и отказ задания сборки без реестра.
const (
	scenarioRequired = "Сначала нужен сценарий. Создайте его на странице «Сценарий»."
	registryChanged  = "Сценарий изменился после сборки: аниматик устарел, нужна пересборка."
	manifestCorrupt  = "plan/animatic/latest/manifest.json повреждён."
)

func videoMissing(filename any) string {
	return "MP4 сборки не найден: " + dynvalue.ToString(dynvalue.Coalesce(filename, "имя не записано")) + ". Соберите аниматик заново."
}

// State — признаки сборки для статуса проекта и страницы аниматика.
type State struct {
	// Built — манифест сборки читается и содержит массив shots.
	Built bool
	// Fresh — сборка соответствует текущим байтам scenes.json, MP4 на месте и все входы совпадают.
	Fresh bool
	// Approved — принята именно эта свежая сборка (approval.current).
	Approved bool
	// ApprovalStatus — approved, review или none из current_animatic_status.
	ApprovalStatus string
	// CardsFresh — квитанция карточек построена по текущему реестру.
	CardsFresh bool
	// Problems — проблемы сборки в порядке проверок, зафиксированном эталоном.
	Problems []string
}

// readJSON читает JSON-файл; при любой ошибке возвращает nil.
func readJSON(path string) any {
	value, _ := dynvalue.ReadJSONFile(path)
	return value
}

// Inspect возвращает признаки и проблемы сборки для статуса проекта. Это тот же разбор, что и
// ViewAnimatic (inspect в view.go); ошибка означает повреждённые данные сборки или реестра.
func Inspect(project string) (State, error) {
	_, state, err := inspect(project)
	return state, err
}

// inputProblems сохраняет порядок диагностики общего проверяющего для вида страницы.
func inputProblems(project string, manifest *dynvalue.Object) ([]string, error) {
	return animaticfresh.InputProblems(project, manifest)
}

// digestOf возвращает отпечаток файла для локальных проверок аниматика.
func digestOf(path string) any {
	if digest, ok := filedigest.File(path); ok {
		return digest
	}
	return nil
}
