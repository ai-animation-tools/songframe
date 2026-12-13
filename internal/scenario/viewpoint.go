package scenario

import (
	"math"
	"slices"
	"strings"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
)

// Точка съёмки плана — необязательное поле scene.viewpoint: откуда снимает камера и где стоят герои
// относительно схем локации (plan/schemes.json).
//
//   - location — локация кастинга; size — крупность; fov — свой угол обзора по горизонтали в градусах
//     (без него угол следует за крупностью).
//   - side — где стоит камера: «с юга» значит камера на юге смотрит на север, как одноимённый вид схемы.
//     Без точек камеры и героев сторона задаёт направление взгляда; с ними камера целится в середину
//     героев (все входят в кадр при наименьшем угле), а side редактор держит равной стороне по этому прицелу.
//   - camera — место камеры на схеме локации в метрах: start на первом кадре, end — на последнем, если
//     камера движется.
//   - heading — своё направление взгляда камеры в градусах против часовой стрелки от востока, [0, 360):
//     start на первом кадре, end — на последнем, если камера поворачивается. Без него камера целится в героев;
//     с ним — куда указал человек, когда в кадре не только герои.
//   - camera_height — своя высота камеры над землёй в метрах, (0, 500]: start на первом кадре, end — на
//     последнем, если камера поднимается или опускается (кран, дрон). Без неё камера на уровне глаз — 1,6 м.
//   - tilt — свой наклон взгляда в градусах, [-90, 90], минус — вниз: start на первом кадре, end — на
//     последнем, если камера наклоняется за план. Без него наклон считается по главному герою.
//   - subjects — герои плана на схеме: entity из references плана, start, необязательный end и необязательный
//     facing — куда герой смотрит передом, градусы как у heading; нужен стоящей машине (kind «vehicle»), у
//     движущейся направление следует из хода, без него машина стоит передом к камере. Необязательный pose —
//     поза человека: start на первом кадре и end — на последнем, если герой садится или встаёт за план; каждое —
//     «standing» или «sitting». Без поля герой стоит, поэтому «стоя» без смены позы не записывается; у машины позы
//     нет. Сидящий герой — фигура в три четверти роста (viewframe.SittingShare). Первый —
//     главный: на середину его фигуры наклоняется камера без своего наклона. Со своим направлением без поворота наклон первого
//     кадра держится весь план (viewframe.Viewpoint.Pitch).
//
// Хранится только то, что ввёл человек; расстояния, стороны кадра и заслонение считаются из точек.

// ViewpointSides — стороны точки съёмки в порядке интерфейса; top — камера сверху.
var ViewpointSides = []string{"north", "east", "south", "west", "top"}

// ViewpointSizes — крупности точки съёмки: общий, средний, крупный план и деталь.
var ViewpointSizes = []string{"wide", "medium", "close", "detail"}

// viewpointKeys, pathKeys, subjectKeys — допустимые ключи; остальные запрещены, чтобы опечатка не терялась молча.
var (
	viewpointKeys = []string{"location", "side", "size", "fov", "camera", "heading", "camera_height", "tilt", "subjects"}
	pathKeys      = []string{"start", "end"}
	phaseKeys     = []string{"start", "end"}
	subjectKeys   = []string{"entity", "start", "end", "facing", "pose"}
)

// ViewpointPoses — позы героя точки съёмки: стоя (по умолчанию) и сидя.
var ViewpointPoses = []string{"standing", "sitting"}

func textViewpointShape(shot string) string {
	return shot + ": точка съёмки — объект с локацией, стороной и крупностью (location, side, size), необязательными fov, camera, heading, camera_height, tilt и subjects."
}
func textViewpointCameraHeight(shot string) string {
	return shot + ": высота камеры camera_height — объект со start и необязательным end, каждый — метры больше 0 и не больше 500."
}
func textViewpointTilt(shot string) string {
	return shot + ": наклон камеры tilt — объект со start и необязательным end, каждый — градусы от −90 до 90."
}
func textViewpointHeading(shot string) string {
	return shot + ": направление камеры heading — объект со start и необязательным end, каждый — градусы от 0 до 360 (360 не входит)."
}
func textViewpointLocation(shot, location string) string {
	return shot + ": точка съёмки ссылается на «" + location + "», а это не локация кастинга."
}
func textViewpointSide(shot, side string) string {
	return shot + ": сторона точки съёмки — " + strings.Join(ViewpointSides, ", ") + ", а не «" + side + "»."
}
func textViewpointSize(shot, size string) string {
	return shot + ": крупность точки съёмки — " + strings.Join(ViewpointSizes, ", ") + ", а не «" + size + "»."
}
func textViewpointFov(shot string) string {
	return shot + ": угол обзора fov — число градусов больше 0 и меньше 180."
}
func textViewpointCamera(shot string) string {
	return shot + ": место камеры camera — объект со start и необязательным end, каждый — два числа в метрах [x, y]."
}
func textViewpointSubjects(shot string) string {
	return shot + ": герои точки съёмки subjects — список объектов с entity, start, необязательными end, facing и pose; точки — два числа в метрах [x, y], facing — градусы от 0 до 360 (360 не входит)."
}
func textViewpointPose(shot, entity string) string {
	return shot + ": поза героя «" + entity + "» pose — объект со start и необязательным end, каждый — " + strings.Join(ViewpointPoses, " или ") + "."
}
func textViewpointPoseVehicle(shot, entity string) string {
	return shot + ": у транспорта «" + entity + "» нет позы: pose задаётся только человеку."
}
func textViewpointMissingSubject(shot, entity string) string {
	return shot + ": герой точки съёмки «" + entity + "» отсутствует в кастинге."
}
func textViewpointSubjectUnknown(shot, entity string) string {
	return shot + ": герой точки съёмки «" + entity + "» не указан среди референсов плана."
}
func textViewpointSubjectRepeated(shot, entity string) string {
	return shot + ": герой «" + entity + "» стоит на схеме точки съёмки дважды."
}

// castLocations — ID сущностей кастинга с kind «location»; без кастинга — пусто.
func castLocations(castValue any) []string {
	entities, _ := dynvalue.AsArray(dynvalue.Get(castValue, "entities"))
	locations := []string{}
	for _, entity := range entities {
		id, ok := dynvalue.Get(entity, "id").(string)
		if ok && dynvalue.StrictEqual(dynvalue.Get(entity, "kind"), "location") {
			locations = append(locations, id)
		}
	}
	return locations
}

// castVehicles — ID сущностей кастинга с kind «vehicle»: у них нет позы. Без кастинга — пусто.
func castVehicles(castValue any) []string {
	entities, _ := dynvalue.AsArray(dynvalue.Get(castValue, "entities"))
	vehicles := []string{}
	for _, entity := range entities {
		id, ok := dynvalue.Get(entity, "id").(string)
		if ok && dynvalue.StrictEqual(dynvalue.Get(entity, "kind"), cast.VehicleKind) {
			vehicles = append(vehicles, id)
		}
	}
	return vehicles
}

// CastViewpointKind различает нарушения, которые может добавить замена кастинга
// при неизменной точке съёмки. Остальные замечания относятся к самой постановке.
type CastViewpointKind uint8

const (
	ViewpointLocation CastViewpointKind = iota + 1
	ViewpointMissingSubject
	ViewpointVehiclePose
)

// CastViewpointProblem связывает причину с планом и кодом из точки съёмки.
// Сравнение до и после правки не зависит от формулировки сообщения.
type CastViewpointProblem struct {
	Kind         CastViewpointKind
	Shot, Entity string
}

// Message использует общие с проверкой сценария объяснения ошибок точки.
func (p CastViewpointProblem) Message() string {
	switch p.Kind {
	case ViewpointLocation:
		return textViewpointLocation(p.Shot, p.Entity)
	case ViewpointVehiclePose:
		return textViewpointPoseVehicle(p.Shot, p.Entity)
	case ViewpointMissingSubject:
		return textViewpointMissingSubject(p.Shot, p.Entity)
	}
	return ""
}

// NewCastViewpointProblems называет только нарушения точек, появившиеся при замене кастинга.
// Проверка использует те же правила точки, что ValidateScenes; референсы плана дополнительно
// сверяются с сущностями кастинга, чтобы смена их кода не оставляла на схеме исчезнувшего героя.
// Прежние ошибки точки не мешают исправлять кастинг, постановка и оба документа не меняются.
func NewCastViewpointProblems(data, previousCast, nextCast any) []CastViewpointProblem {
	problemsAt := func(scene, castValue any) []CastViewpointProblem {
		entities, _ := dynvalue.AsArray(dynvalue.Get(castValue, "entities"))
		shot := dynvalue.ToString(dynvalue.Get(scene, "id"))
		var problems []CastViewpointProblem
		checkViewpoint(shot, dynvalue.Get(scene, "viewpoint"),
			castLocations(castValue), castVehicles(castValue), shotReferences(scene),
			func(p CastViewpointProblem) { problems = append(problems, p) })
		subjects, _ := dynvalue.AsArray(dynvalue.GetPath(scene, "viewpoint", "subjects"))
		for _, subject := range subjects {
			id, ok := dynvalue.Get(subject, "entity").(string)
			if ok && !slices.ContainsFunc(entities, func(entity any) bool {
				return dynvalue.StrictEqual(dynvalue.Get(entity, "id"), id)
			}) {
				problems = append(problems, CastViewpointProblem{ViewpointMissingSubject, shot, id})
			}
		}
		return problems
	}
	var problems []CastViewpointProblem
	scenes, _ := dynvalue.AsArray(dynvalue.Get(data, "scenes"))
	for _, scene := range scenes {
		previous := problemsAt(scene, previousCast)
		for _, problem := range problemsAt(scene, nextCast) {
			if !slices.Contains(previous, problem) {
				problems = append(problems, problem)
			}
		}
	}
	return problems
}

// isPose — объект {start, end?} с позами ViewpointPoses.
func isPose(value any) bool {
	record, ok := dynvalue.AsObject(value)
	isName := func(value any) bool {
		name, ok := value.(string)
		return ok && slices.Contains(ViewpointPoses, name)
	}
	if !ok || slices.ContainsFunc(record.Keys(), func(key string) bool { return !slices.Contains(phaseKeys, key) }) || !isName(record.Value("start")) {
		return false
	}
	end := record.Value("end")
	return end == dynvalue.Undefined || isName(end)
}

// finite — конечное число JSON.
func finite(value any) bool {
	number, ok := value.(float64)
	return ok && !math.IsNaN(number) && !math.IsInf(number, 0)
}

// isPoint — два конечных числа [x, y].
func isPoint(value any) bool {
	point, ok := dynvalue.AsArray(value)
	return ok && len(point) == 2 && finite(point[0]) && finite(point[1])
}

// isAngle — конечное число градусов в [0, 360).
func isAngle(value any) bool {
	return finite(value) && value.(float64) >= 0 && value.(float64) < 360
}

// isHeading — объект {start, end?} с углами.
func isHeading(value any) bool {
	record, ok := dynvalue.AsObject(value)
	if !ok || slices.ContainsFunc(record.Keys(), func(key string) bool { return !slices.Contains(phaseKeys, key) }) || !isAngle(record.Value("start")) {
		return false
	}
	end := record.Value("end")
	return end == dynvalue.Undefined || isAngle(end)
}

// MaxCameraHeight — верхняя граница высоты камеры, м: с запасом выше съёмки с дрона.
const MaxCameraHeight = 500.0

// isHeight — конечное число метров в (0, MaxCameraHeight].
func isHeight(value any) bool {
	return finite(value) && value.(float64) > 0 && value.(float64) <= MaxCameraHeight
}

// isCameraHeight — объект {start, end?} с высотами камеры.
func isCameraHeight(value any) bool {
	record, ok := dynvalue.AsObject(value)
	if !ok || slices.ContainsFunc(record.Keys(), func(key string) bool { return !slices.Contains(phaseKeys, key) }) || !isHeight(record.Value("start")) {
		return false
	}
	end := record.Value("end")
	return end == dynvalue.Undefined || isHeight(end)
}

// MaxTilt — предел наклона камеры, градусы: отвесно вниз или вверх.
const MaxTilt = 90.0

// isTiltAngle — конечное число градусов в [-MaxTilt, MaxTilt].
func isTiltAngle(value any) bool {
	return finite(value) && math.Abs(value.(float64)) <= MaxTilt
}

// isTilt — объект {start, end?} с наклонами камеры.
func isTilt(value any) bool {
	record, ok := dynvalue.AsObject(value)
	if !ok || slices.ContainsFunc(record.Keys(), func(key string) bool { return !slices.Contains(phaseKeys, key) }) || !isTiltAngle(record.Value("start")) {
		return false
	}
	end := record.Value("end")
	return end == dynvalue.Undefined || isTiltAngle(end)
}

// isPath — объект {start, end?} с точками; keys — все допустимые ключи объекта.
func isPath(value any, keys []string) (*dynvalue.Object, bool) {
	record, ok := dynvalue.AsObject(value)
	if !ok || slices.ContainsFunc(record.Keys(), func(key string) bool { return !slices.Contains(keys, key) }) || !isPoint(record.Value("start")) {
		return nil, false
	}
	if end := record.Value("end"); end != dynvalue.Undefined && !isPoint(end) {
		return nil, false
	}
	return record, true
}

// viewpointProblems — нарушения точки съёмки плана shot. Отсутствующее поле — план без точки, проблем нет.
// references — референсы плана: герои на схеме берутся только из них; vehicles — машины кастинга: поза у них —
// ошибка, а не молча пропущенное поле. Наличие схемы у локации здесь не проверяется: удалённая позже схема не
// делает сценарий неверным — факты кадра сообщают, что схемы нет.
func viewpointProblems(shot string, value any, locations, vehicles, references []string) []string {
	return checkViewpoint(shot, value, locations, vehicles, references, nil)
}

// checkViewpoint проверяет форму и связи в одном порядке. Для сравнения кастингов
// отдаёт зависимые от них причины отдельно, а для редактора оставляет их в общем списке.
func checkViewpoint(shot string, value any, locations, vehicles, references []string, reportCast func(CastViewpointProblem)) []string {
	if value == dynvalue.Undefined {
		return nil
	}
	record, ok := dynvalue.AsObject(value)
	if !ok || slices.ContainsFunc(record.Keys(), func(key string) bool { return !slices.Contains(viewpointKeys, key) }) {
		return []string{textViewpointShape(shot)}
	}
	location, locationOK := record.Value("location").(string)
	side, sideOK := record.Value("side").(string)
	size, sizeOK := record.Value("size").(string)
	if !locationOK || !sideOK || !sizeOK {
		return []string{textViewpointShape(shot)}
	}
	problems := []string{}
	if reportCast == nil {
		reportCast = func(p CastViewpointProblem) { problems = append(problems, p.Message()) }
	}
	if !slices.Contains(locations, location) {
		reportCast(CastViewpointProblem{ViewpointLocation, shot, location})
	}
	if !slices.Contains(ViewpointSides, side) {
		problems = append(problems, textViewpointSide(shot, side))
	}
	if !slices.Contains(ViewpointSizes, size) {
		problems = append(problems, textViewpointSize(shot, size))
	}
	if fov := record.Value("fov"); fov != dynvalue.Undefined {
		if !finite(fov) || fov.(float64) <= 0 || fov.(float64) >= 180 {
			problems = append(problems, textViewpointFov(shot))
		}
	}
	if camera := record.Value("camera"); camera != dynvalue.Undefined {
		if _, ok := isPath(camera, pathKeys); !ok {
			problems = append(problems, textViewpointCamera(shot))
		}
	}
	if heading := record.Value("heading"); heading != dynvalue.Undefined && !isHeading(heading) {
		problems = append(problems, textViewpointHeading(shot))
	}
	if height := record.Value("camera_height"); height != dynvalue.Undefined && !isCameraHeight(height) {
		problems = append(problems, textViewpointCameraHeight(shot))
	}
	if tilt := record.Value("tilt"); tilt != dynvalue.Undefined && !isTilt(tilt) {
		problems = append(problems, textViewpointTilt(shot))
	}
	if subjects := record.Value("subjects"); subjects != dynvalue.Undefined {
		list, ok := dynvalue.AsArray(subjects)
		if !ok {
			return append(problems, textViewpointSubjects(shot))
		}
		seen := []string{}
		for _, item := range list {
			subject, ok := isPath(item, subjectKeys)
			entity, entityOK := "", false
			if ok {
				entity, entityOK = subject.Value("entity").(string)
				if facing := subject.Value("facing"); facing != dynvalue.Undefined && !isAngle(facing) {
					entityOK = false
				}
			}
			if !entityOK {
				problems = append(problems, textViewpointSubjects(shot))
				continue
			}
			if pose := subject.Value("pose"); pose != dynvalue.Undefined {
				switch {
				case !isPose(pose):
					problems = append(problems, textViewpointPose(shot, entity))
				case slices.Contains(vehicles, entity):
					reportCast(CastViewpointProblem{ViewpointVehiclePose, shot, entity})
				}
			}
			if !slices.Contains(references, entity) {
				problems = append(problems, textViewpointSubjectUnknown(shot, entity))
			}
			if slices.Contains(seen, entity) {
				problems = append(problems, textViewpointSubjectRepeated(shot, entity))
			}
			seen = append(seen, entity)
		}
	}
	return problems
}

// shotReferences — строковые референсы плана без заглушки «—».
func shotReferences(scene any) []string {
	list, _ := dynvalue.AsArray(dynvalue.Get(scene, "references"))
	references := []string{}
	for _, item := range list {
		if id, ok := item.(string); ok && id != "—" {
			references = append(references, id)
		}
	}
	return references
}
