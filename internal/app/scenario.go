package app

import (
	"encoding/json"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenarioworkflow"
	"songframe/internal/scenesave"
	"songframe/internal/wire"
)

// Документы сценария (кастинг, сценарий с частями и планами) передаются как json.RawMessage: Go разбирает
// их в упорядоченное дерево dynvalue, чтобы проверки и записанные байты совпадали с эталонами
// (порядок ключей, лишние поля, числа), и возвращает записанный документ тем же JSON.

// parseDocument — документ из renderer; пустое тело — null, как отсутствующий аргумент.
func parseDocument(raw json.RawMessage) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	return dynvalue.Parse(raw)
}

// document — записанный документ для ответа. Срез json.RawMessage всегда непустой («null» при
// ошибке): wire.Fill превратил бы nil в пустой срез, а это не JSON.
func document(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return json.RawMessage("null"), err
	}
	return dynvalue.Raw(value), nil
}

// CastService реализует группу window.api.cast: просмотр, создание из исходников, оценку и сохранение
// plan/cast.json вместе с каноническими описаниями в source/manifest.json. Состояния нет:
// каждый вызов читает файлы проекта заново; запись проходит шлюз projectfs.
type CastService struct{ saver scenesave.Saver }

// NewCastService подключает кастинг к журналу каталога состояния приложения.
func NewCastService(localDir string) *CastService {
	return &CastService{saver: scenesave.Saver{Journal: scenarioapply.NewStore(localDir), ViewApprovals: scenarioworkflow.ViewApprovalChanges}}
}

// View — cast.view: кастинг, опись исходников, пути изображений и проблемы без записи.
func (s *CastService) View(project string) (cast.View, error) {
	return wire.Done(cast.ViewProject(project))
}

// Init — cast.init: кастинг из референсов исходников или дополнение существующего.
func (s *CastService) Init(project string) (json.RawMessage, error) {
	return wire.Done(document(cast.Init(project)))
}

// Save — cast.save: нормализация, проверка изображений и запись кастинга с описаниями. Планы, где
// изменённые начальные состояния не участвуют, сохраняют принятие; остальные затронутые принятые
// планы получают «Постановка изменена». expectedVersion обязателен: это версия последней SaveImpact.
func (s *CastService) Save(project string, input json.RawMessage, expectedVersion string) (json.RawMessage, error) {
	value, err := parseDocument(input)
	if err != nil {
		return json.RawMessage("null"), err
	}
	return wire.Done(document(s.saver.SaveCastKeeping(project, value, nil, expectedVersion)))
}

// SaveKeeping — cast.saveKeeping: запись кастинга с выбором по плану, как у сценария: планы из keep
// тоже сохраняют принятие (видео подходит новому начальному состоянию) или продолжают текущую попытку.
// expectedVersion связывает этот выбор с производством и черновиком, показанными SaveImpact.
func (s *CastService) SaveKeeping(project string, input json.RawMessage, keep []string, expectedVersion string) (json.RawMessage, error) {
	value, err := parseDocument(input)
	if err != nil {
		return json.RawMessage("null"), err
	}
	return wire.Done(document(s.saver.SaveCastKeeping(project, value, keep, expectedVersion)))
}

// SaveImpact — cast.saveImpact: какие планы по смыслу затронет сохранение кастинга, без записи.
// Возвращает также обязательную productionVersion для последующего Save или SaveKeeping.
func (s *CastService) SaveImpact(project string, input json.RawMessage) (scenesave.VersionedImpact, error) {
	value, err := parseDocument(input)
	if err != nil {
		return wire.Fill(scenesave.VersionedImpact{}), err
	}
	return wire.Done(s.saver.CastSaveImpact(project, value))
}

// ScenarioService реализует группу window.api.scenario: просмотр и готовность реестра,
// сохранение сценария (с режимом production/keep и оценкой затронутых планов),
// проверку черновика и врезку непрерывности. Без состояния; запись — через шлюз projectfs.
type ScenarioService struct {
	saver    scenesave.Saver
	workflow *scenarioworkflow.Workflow
}

// NewScenarioService подключает сценарий к журналу каталога состояния приложения.
func NewScenarioService(localDir string, workflow *scenarioworkflow.Workflow) *ScenarioService {
	return &ScenarioService{workflow: workflow, saver: scenesave.Saver{Journal: scenarioapply.NewStore(localDir)}}
}

// Status — scenario.status: missing, empty, invalid или ready.
func (s *ScenarioService) Status(project string) string {
	return string(scenario.RegistryStatus(project))
}

// ScenarioView дополняет документы проекта локальными путями редактора.
// Ошибка привязок не должна закрывать доступ к планам.
type ScenarioView struct {
	scenario.View
	PreviousFolders []scenarioworkflow.PreviousFolder `json:"previousFolders"`
}

// View — scenario.view: пути подбираются по той же версии списка, что видит автор.
func (s *ScenarioService) View(project string) (ScenarioView, error) {
	base, err := scenario.ViewProject(project)
	view := ScenarioView{View: base}
	if err != nil {
		return wire.Fill(view), err
	}
	scenes, err := parseDocument(base.Scenes)
	if err == nil {
		view.PreviousFolders, err = s.workflow.PreviousFolders(project, scenes)
	}
	if err != nil {
		view.Problems = append(view.Problems, err.Error())
	}
	return wire.Fill(view), nil
}

// PreviousImpact — оценка постановки при одновременной правке списка.
func (s *ScenarioService) PreviousImpact(project string, input json.RawMessage, folders []scenarioworkflow.PreviousFolder) (scenesave.VersionedImpact, error) {
	value, err := parseDocument(input)
	if err != nil {
		return wire.Fill(scenesave.VersionedImpact{}), err
	}
	return wire.Done(s.workflow.PreviousImpact(project, value, folders))
}

// SaveWithPrevious — запись изменённого списка с постановкой или отдельно (input = null).
func (s *ScenarioService) SaveWithPrevious(project string, input json.RawMessage, folders []scenarioworkflow.PreviousFolder, mode string, keep []string, version string) (json.RawMessage, error) {
	value, err := parseDocument(input)
	if err != nil {
		return json.RawMessage("null"), err
	}
	return wire.Done(document(s.workflow.SaveWithPrevious(project, value, folders, mode, keep, version)))
}

// SaveScenes — scenario.saveScenes: запись реестра; mode=keep переносит новые отпечатки в
// принятые комплекты и пакеты затронутых планов.
// expectedVersion — обязательная версия производства и черновика из SaveImpact.
func (s *ScenarioService) SaveScenes(project string, input json.RawMessage, mode string, expectedVersion string) (json.RawMessage, error) {
	value, err := parseDocument(input)
	if err != nil {
		return json.RawMessage("null"), err
	}
	return wire.Done(document(s.saver.SaveScenesWithMode(project, value, mode, expectedVersion)))
}

// SaveScenesKeeping — запись сценария с выбором по плану: принятые планы из keep остаются
// принятыми (видео подходит новой постановке), остальные задетые принятые планы получают
// «Постановка изменена». Так правка части или плана спрашивает о каждом принятом плане отдельно.
// expectedVersion связывает выбор с прежней оценкой и отклоняет сохранение после нового производства.
func (s *ScenarioService) SaveScenesKeeping(project string, input json.RawMessage, keep []string, expectedVersion string) (json.RawMessage, error) {
	value, err := parseDocument(input)
	if err != nil {
		return json.RawMessage("null"), err
	}
	return wire.Done(document(s.saver.SaveScenesKeeping(project, value, keep, expectedVersion)))
}

// SaveImpact — scenario.saveImpact: какие планы затронет сохранение черновика, без записи.
// productionVersion возвращается вместе с оценкой и обязательна в сохраняющем вызове.
func (s *ScenarioService) SaveImpact(project string, input json.RawMessage) (scenesave.VersionedImpact, error) {
	value, err := parseDocument(input)
	if err != nil {
		return wire.Fill(scenesave.VersionedImpact{}), err
	}
	return wire.Done(s.saver.SaveImpact(project, value))
}

// ValidateScenes — scenario.validateScenes: проблемы черновика с кастингом проекта, без записи.
func (s *ScenarioService) ValidateScenes(project string, input json.RawMessage) ([]string, error) {
	value, err := parseDocument(input)
	if err != nil {
		return []string{}, err
	}
	return wire.Done(scenario.ValidateProjectScenes(project, value))
}

// Brief — scenario.brief: врезка непрерывности плана в фазе before или after.
func (s *ScenarioService) Brief(project string, input json.RawMessage, shot, phase string) (scenario.Brief, error) {
	value, err := parseDocument(input)
	if err != nil {
		return scenario.Brief{}, err
	}
	brief, err := scenario.ProjectBrief(project, value, shot, phase)
	if err != nil {
		return scenario.Brief{}, err
	}
	return wire.Fill(brief), nil
}
