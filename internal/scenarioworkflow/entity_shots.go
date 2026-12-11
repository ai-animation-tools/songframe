package scenarioworkflow

import (
	"slices"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/viewframe"
)

// Сущности по планам: факты о каждой сущности кастинга, которые приложение считает само по
// сценарию и описи исходников, — в каких планах она в кадре, где крупно, с каких сторон её снимает
// камера, какие у неё изображения и готов ли образ. Одни и те же факты получает агент рекомендаций
// по референсам (adviceContext) и видит человек в таблице «Сущности по планам» на «Кастинге»
// (EntityShots): сравнивать изображения одной сущности между собой и с её планами должен человек.
// Таблица ничего не хранит и пересчитывается при каждом открытии.

// SideCount — сколько планов сущности снято с одной стороны точки съёмки (viewframe: north, east,
// south, west, top).
type SideCount struct {
	Side  string `json:"side"`
	Count int    `json:"count"`
}

// EntityImage — изображение сущности: Path — путь внутри source/, как в кастинге; View — код вида
// из описи ("" — изображения нет в описи или вид не задан); Label — подпись, как на чипе карточки
// кастинга; Note — примечание автора целиком.
type EntityImage struct {
	Path  string `json:"path"`
	View  string `json:"view"`
	Label string `json:"label"`
	Note  string `json:"note"`
}

// EntityShotsRow — строка таблицы на сущность кастинга (кроме мира сцены). Shots — планы в кадре
// в порядке сценария; CloseShots — те из них с крупностью точки съёмки close или detail;
// CameraSides — стороны камеры в порядке первого появления; SavedLook — статус образа (ready,
// stale, missing, none), только если модель видео проекта принимает образы этого вида и статусы
// известны, иначе nil.
type EntityShotsRow struct {
	Entity      string        `json:"entity"`
	Name        string        `json:"name"`
	Kind        string        `json:"kind"`
	Shots       []string      `json:"shots"`
	CloseShots  []string      `json:"closeShots"`
	CameraSides []SideCount   `json:"cameraSides"`
	Images      []EntityImage `json:"images"`
	SavedLook   *string       `json:"savedLook"`
}

// EntityShotsView — scenarioWorkflow.entityShots: строки в порядке кастинга. HasScenes — сценарий
// есть: без него столбцы планов пусты не потому, что сущности нигде нет.
type EntityShotsView struct {
	HasScenes bool             `json:"hasScenes"`
	Rows      []EntityShotsRow `json:"rows"`
}

// entityFact — факты одной сущности для совета и таблицы; images — в порядке карточки кастинга.
type entityFact struct {
	entity, name, kind string
	shots, closeShots  []string
	cameraSides        []SideCount
	images             []checkImage
}

// entityFacts — факты сущностей кастинга в его порядке, без мира сцены: это общие правила места и
// времени, а не то, что рисуют по изображению. Планы сущности — только её явное присутствие в references;
// крупность и сторона — из точки съёмки плана, план без точки или с неразборчивой точкой
// учитывается только в shots. Изображения — castImageList (подпись и заметка из описи).
func entityFacts(input *inputs) []entityFact {
	castValue := input.documents.Cast
	facts := []entityFact{}
	index := map[string]int{}
	for _, entity := range arrayItems(dynvalue.Get(castValue, "entities")) {
		id := dynvalue.ToString(dynvalue.Get(entity, "id"))
		if id == cast.WorldID {
			continue
		}
		index[id] = len(facts)
		facts = append(facts, entityFact{
			entity: id, name: dynvalue.ToString(dynvalue.Get(entity, "name")), kind: dynvalue.ToString(dynvalue.Get(entity, "kind")),
			shots: []string{}, closeShots: []string{}, cameraSides: []SideCount{}, images: []checkImage{},
		})
	}
	for _, scene := range arrayItems(dynvalue.Get(input.documents.Scenes, "scenes")) {
		shot := dynvalue.ToString(dynvalue.Get(scene, "id"))
		var viewpoint *viewframe.Viewpoint
		if value := dynvalue.Get(scene, "viewpoint"); value != nil && value != dynvalue.Undefined {
			if parsed, err := viewframe.ParseViewpoint(dynvalue.Raw(value)); err == nil {
				viewpoint = &parsed
			}
		}
		// Закадровое изменение состояния нужно непрерывности, но не доказывает присутствие.
		scope := map[string]bool{}
		for _, reference := range arrayItems(dynvalue.Get(scene, "references")) {
			if id, ok := reference.(string); ok {
				scope[id] = true
			}
		}
		for position := range facts {
			fact := &facts[position]
			if !scope[fact.entity] {
				continue
			}
			fact.shots = append(fact.shots, shot)
			if viewpoint == nil {
				continue
			}
			if viewpoint.Size == "close" || viewpoint.Size == "detail" {
				fact.closeShots = append(fact.closeShots, shot)
			}
			if viewpoint.Side != "" {
				if side := slices.IndexFunc(fact.cameraSides, func(item SideCount) bool { return item.Side == viewpoint.Side }); side >= 0 {
					fact.cameraSides[side].Count++
				} else {
					fact.cameraSides = append(fact.cameraSides, SideCount{Side: viewpoint.Side, Count: 1})
				}
			}
		}
	}
	for _, image := range castImageList(castValue, input.manifest) {
		if position, ok := index[image.entity]; ok {
			facts[position].images = append(facts[position].images, image)
		}
	}
	return facts
}

// status — статус образа сущности вида kind для совета и таблицы: есть, только если модель
// принимает образы этого вида и статусы известны; сущность без записи — none.
func (looks AdviceLooks) status(entity, kind string) (string, bool) {
	if looks.Limit <= 0 || looks.Statuses == nil || !slices.Contains(looks.Kinds, kind) {
		return "", false
	}
	if status := looks.Statuses[entity]; status != "" {
		return status, true
	}
	return "none", true
}

// EntityShots — scenarioWorkflow.entityShots: таблица «Сущности по планам». Только чтение: агент
// не запускается, ничего не записывается. Сведения об образах — как у рекомендаций (до
// блокировки: объявления моделей могут идти по сети); их сбой оставляет таблицу без статусов.
func (w *Workflow) EntityShots(project string) (EntityShotsView, error) {
	looks := AdviceLooks{}
	if w.options.AdviceLooks != nil {
		if value, err := w.options.AdviceLooks(project); err == nil {
			looks = value
		}
	}
	input, err := readInputs(project)
	if err != nil {
		return EntityShotsView{}, err
	}
	view := EntityShotsView{HasScenes: input.documents.Scenes != nil, Rows: []EntityShotsRow{}}
	for _, fact := range entityFacts(input) {
		row := EntityShotsRow{
			Entity: fact.entity, Name: fact.name, Kind: fact.kind,
			Shots: fact.shots, CloseShots: fact.closeShots, CameraSides: fact.cameraSides, Images: []EntityImage{},
		}
		for _, image := range fact.images {
			row.Images = append(row.Images, EntityImage{Path: image.path, View: image.view, Label: image.label, Note: image.note})
		}
		if status, ok := looks.status(fact.entity, fact.kind); ok {
			row.SavedLook = &status
		}
		view.Rows = append(view.Rows, row)
	}
	return view, nil
}
