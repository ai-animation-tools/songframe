// Package animatic показывает самостоятельную монтажную пробу всех планов и проверяет
// её свежесть по сценарию и фактическим входам. Проба не участвует в готовности проекта,
// не требует принятия и не изменяет решения о планах. Задания Service.Build и Service.Fragment
// собирают полную пробу или выбранный диапазон; чтение не меняет файлы проекта.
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

// State — диагностические признаки самой пробы, без влияния на готовность проекта.
type State struct {
	// Built — манифест сборки читается и содержит массив shots.
	Built bool
	// Fresh — сборка соответствует текущим байтам scenes.json, MP4 на месте и все входы совпадают.
	Fresh bool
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

// Inspect возвращает диагностические признаки и проблемы самой сборки. Это тот же разбор, что и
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
