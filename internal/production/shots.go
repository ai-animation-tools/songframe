// Package production ведёт страницу «Производство» и данные страницы «Расход»: вид планов и
// рабочих пакетов по файлам проекта, решения пользователя (через shot_workflow), согласование
// стоимости и платную отправку зафиксированного запроса, получение результата или загрузку своего
// и ручного, сборку плана из опор, приёмку в assets и смену участка принятого плана, повтор по
// сохранённому запросу и расход планов. Длинные операции — задания internal/jobs, инструменты
// комплекса вызываются в процессе через internal/tools.
//
// Этот файл — срез вида, нужный оценке сохранения сценария (scenario.saveImpact): состояние плана
// и признак «есть принятый комплект или пакет» по тем же правилам пакета, что у полного вида.
package production

import (
	"path/filepath"

	"songframe/internal/dynvalue"
	"songframe/internal/shotstatus"
)

// Состояния плана ShotProductionState.
const (
	StatePlanned   = "planned"
	StateProgress  = "progress"
	StateCompleted = "completed"
	StateStale     = "stale"
	StateUnknown   = "unknown"
	// StateOutdated — плана нет в принятых, а его попытка готовилась по прежней постановке.
	// Признак сводки — прежняя постановка; StateUnknown обозначает повреждённые рабочие документы.
	StateOutdated = "outdated"
)

// ShotState — состояние плана, нужное оценке сохранения сценария.
type ShotState struct {
	// State — состояние плана, как на странице «Производство».
	State string
	// Produced — есть принятый комплект (asset) или хотя бы один пакет плана.
	Produced bool
	// Accepted — есть принятый комплект (manifest): без него Produced означает лишь попытку в работе.
	Accepted bool
}

// ShotStates — состояние каждого плана сохранённого реестра plan/scenes.json по тем же
// правилам, что поле State в ViewProduction, и наличие комплекта/пакетов. Без реестра — пусто.
// Ключ — id плана строкой (dynvalue.ToString). Ничего не пишет.
func ShotStates(project string) (map[string]ShotState, error) {
	result := map[string]ShotState{}
	if !dynvalue.Truthy(readJSON(filepath.Join(project, "plan", "scenes.json"))) {
		return result, nil
	}
	states, err := shotstatus.ReadStates(project)
	if err != nil {
		return nil, err
	}
	for id, state := range states {
		result[id] = ShotState{State: state.State, Produced: state.Produced, Accepted: state.Accepted}
	}
	return result, nil
}
