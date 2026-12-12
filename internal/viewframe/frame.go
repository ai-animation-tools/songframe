package viewframe

import (
	"math"
	"slices"

	"songframe/internal/schemes"
)

// Frame — факты кадра точки съёмки. Camera повторяет ввод человека, Start и End — первый и последний кадр;
// End есть, только если кадр меняется за план. Без схемы, без камеры на схеме и у камеры сверху фактов нет,
// Note объясняет почему.
type Frame struct {
	Camera CameraFacts `json:"camera"`
	Note   string      `json:"note,omitempty"`
	Start  *PhaseFacts `json:"start"`
	End    *PhaseFacts `json:"end"`
}

// CameraFacts — сторона, крупность и угол обзора по горизонтали в градусах.
type CameraFacts struct {
	Side string  `json:"side"`
	Size string  `json:"size"`
	Fov  float64 `json:"fov"`
}

// PhaseFacts — факты одного кадра: куда смотрит камера, на какой высоте, герои и объекты схемы.
type PhaseFacts struct {
	Looks        string         `json:"looks"`
	CameraHeight float64        `json:"camera_height"`
	Subjects     []SubjectFacts `json:"subjects"`
	Objects      []ObjectFacts  `json:"objects"`
}

// SubjectFacts — герой на кадре. X — место по горизонтали от −1 (левый край) до +1 (правый), только в кадре.
// Фигура целиком выше или ниже кадра в кадр не входит: место — над верхним или под нижним краем.
// FrameHeight — доля высоты кадра, которую занимает фигура; Whole — видна ли она целиком, от ног до макушки.
// Height — рост из кастинга, если задан; без него фигура считается условной (FigureHeight). Pose — «сидит» у
// сидящего на этом кадре героя: его фигура — SittingShare роста, у стоящего поля нет. HiddenBy — герои и объекты,
// которые закрывают от камеры середину фигуры.
type SubjectFacts struct {
	Entity      string   `json:"entity"`
	Lead        bool     `json:"lead,omitempty"`
	InFrame     bool     `json:"in_frame"`
	X           *float64 `json:"x,omitempty"`
	Place       string   `json:"place"`
	Distance    float64  `json:"distance"`
	Height      *float64 `json:"height,omitempty"`
	Pose        string   `json:"pose,omitempty"`
	FrameHeight *float64 `json:"frame_height,omitempty"`
	Whole       *bool    `json:"whole,omitempty"`
	HiddenBy    []string `json:"hidden_by"`
}

// ObjectFacts — объект схемы на кадре. X — видимая часть по горизонтали [левый край, правый край] от −1 до +1,
// только в кадре. Distance — до ближайшего края, м; у плоской поверхности в кадре — до ближайшей видимой точки.
// Height — верх над землёй, у плоской поверхности нет. HiddenBy — объекты схемы ближе к камере, которые закрывают
// его часть (objectHiders); закрытый целиком объект не в кадре, его место — «закрыто:» с ними же. У открытого
// объекта поля нет.
type ObjectFacts struct {
	Name     string      `json:"name"`
	Entity   string      `json:"entity,omitempty"`
	InFrame  bool        `json:"in_frame"`
	X        *[2]float64 `json:"x,omitempty"`
	Place    string      `json:"place"`
	Distance float64     `json:"distance"`
	Height   *float64    `json:"height,omitempty"`
	HiddenBy []string    `json:"hidden_by,omitempty"`
}

// Compute считает факты кадра точки съёмки viewpoint по схеме локации scheme (nil — схемы нет) и фигурам героев
// cast из кастинга (рост, машины). При непригодной геометрии возвращает причину без фаз. Ничего не читает и не пишет.
func Compute(viewpoint Viewpoint, scheme *schemes.Scheme, cast Cast) Frame {
	frame := Frame{Camera: CameraFacts{Side: viewpoint.Side, Size: viewpoint.Size, Fov: round(viewpoint.FieldOfView(), 1)}}
	if scheme != nil {
		if problem := schemes.GeometryProblem(*scheme); problem != "" {
			frame.Note = noteSchemesDamaged + " " + problem
			return frame
		}
	}
	switch {
	case viewpoint.Side == "top":
		frame.Note = noteTop
	case scheme == nil:
		frame.Note = noteNoScheme
	case viewpoint.Camera == nil:
		frame.Note = noteNoCamera
	default:
		frame.Start = computePhase(viewpoint, scheme, cast, PhaseStart)
		if viewpoint.Changes() {
			frame.End = computePhase(viewpoint, scheme, cast, PhaseEnd)
		}
	}
	return frame
}

// view — камера одного кадра: место, высота глаз, направление и наклон взгляда, углы обзора.
type view struct {
	eye     Point
	height  float64
	heading float64
	pitch   float64
	fov     float64
	vfov    float64
}

func computePhase(viewpoint Viewpoint, scheme *schemes.Scheme, cast Cast, phase string) *PhaseFacts {
	eye, _ := pathPoint(viewpoint.Camera, phase)
	heading, _ := viewpoint.LookHeading(phase)
	fov := viewpoint.FieldOfView()
	camera := view{
		eye:     eye,
		height:  viewpoint.EyeHeight(phase),
		heading: heading,
		fov:     fov,
		vfov:    2 * math.Atan(math.Tan(fov/2*math.Pi/180)/FrameAspect) * 180 / math.Pi,
	}
	camera.pitch = viewpoint.Pitch(phase, cast)
	facts := &PhaseFacts{Looks: compass(heading), CameraHeight: round(camera.height, 2), Subjects: []SubjectFacts{}, Objects: []ObjectFacts{}}
	figures := subjectFigures(viewpoint, cast, phase)
	for index, subject := range viewpoint.Subjects {
		facts.Subjects = append(facts.Subjects, subjectFacts(camera, viewpoint, scheme, cast, figures, index, subject.Entity, phase))
	}
	for _, object := range scheme.Objects {
		facts.Objects = append(facts.Objects, objectFacts(camera, scheme, object))
	}
	return facts
}

// screenX — место по горизонтали направления под углом angle от взгляда (положительный — влево): −1 у левого края
// кадра, +1 у правого. Перспектива плоская, как у объектива: равные метры у края кадра шире равных градусов.
func (camera view) screenX(angle float64) float64 {
	return -math.Tan(angle*math.Pi/180) / math.Tan(camera.fov/2*math.Pi/180)
}

// screenY — высота точки (x, y, z) в кадре с учётом наклона камеры: −1 у нижнего края, +1 у верхнего. Точка за
// плоскостью объектива — false.
func (camera view) screenY(at Point, z float64) (float64, bool) {
	theta, phi := camera.heading*math.Pi/180, camera.pitch*math.Pi/180
	dx, dy, dz := at[0]-camera.eye[0], at[1]-camera.eye[1], z-camera.height
	depth := dx*math.Cos(theta)*math.Cos(phi) + dy*math.Sin(theta)*math.Cos(phi) + dz*math.Sin(phi)
	if depth <= epsilon {
		return 0, false
	}
	up := -dx*math.Cos(theta)*math.Sin(phi) - dy*math.Sin(theta)*math.Sin(phi) + dz*math.Cos(phi)
	return up / depth / math.Tan(camera.vfov/2*math.Pi/180), true
}

// figure — фигура героя на кадре: место, высота и, у машины, след на земле; у человека следа нет — он круг
// радиусом FigureRadius.
type figure struct {
	at      Point
	height  float64
	vehicle *part
}

// subjectFigures — фигуры героев точки съёмки на кадре phase в порядке списка.
func subjectFigures(viewpoint Viewpoint, cast Cast, phase string) []figure {
	points := viewpoint.subjectPoints(phase)
	figures := make([]figure, len(points))
	for index, subject := range viewpoint.Subjects {
		figures[index] = figure{at: points[index], height: viewpoint.subjectHeight(index, phase, cast)}
		if cast.Vehicles[subject.Entity] {
			footprint := vehicleFootprint(points[index], viewpoint.Facing(index, phase), cast.VehicleSize(subject.Entity))
			figures[index].vehicle = &footprint
		}
	}
	return figures
}

// spans — участки отрезка from→to (t от 0 до 1) внутри фигуры: следа машины или круга человека.
func (f figure) spans(from, to Point) [][2]float64 {
	if f.vehicle != nil {
		return pieceSpans(from, to, *f.vehicle)
	}
	if span, ok := circleSpan(from, to, f.at, FigureRadius); ok {
		return [][2]float64{span}
	}
	return nil
}

func subjectFacts(camera view, viewpoint Viewpoint, scheme *schemes.Scheme, cast Cast, figures []figure, index int, entity, phase string) SubjectFacts {
	at := figures[index].at
	facts := SubjectFacts{Entity: entity, Lead: index == 0, Distance: round(distance(camera.eye, at), 1), HiddenBy: []string{}}
	if height, ok := cast.Heights[entity]; ok && height > 0 {
		facts.Height = ptr(round(height, 2))
	}
	if !cast.Vehicles[entity] && viewpoint.Sitting(index, phase) {
		facts.Pose = poseSitting
	}
	angle, ok := headingBetween(camera.eye, at)
	if !ok {
		facts.InFrame, facts.Place = true, placeAtCamera
		return facts
	}
	relative := angleFrom(camera.heading, angle)
	facts.InFrame = math.Abs(relative) <= camera.fov/2+epsilon
	if !facts.InFrame {
		facts.Place = outsidePlace(relative)
		return facts
	}
	x := camera.screenX(relative)
	facts.X, facts.Place = ptr(round(x, 2)), thirdName(x)
	height := figures[index].height
	bottom, okBottom := camera.screenY(at, 0)
	top, okTop := camera.screenY(at, height)
	if okBottom && okTop {
		// Своим наклоном камеру можно увести от героя: фигура целиком выше или ниже кадра в него не входит.
		if bottom > 1+epsilon || top < -1-epsilon {
			facts.X, facts.InFrame, facts.Place = nil, false, placeBelow
			if bottom > 1+epsilon {
				facts.Place = placeAbove
			}
			return facts
		}
		visible := (clamp(top) - clamp(bottom)) / 2
		facts.FrameHeight = ptr(round(math.Max(visible, 0), 2))
		facts.Whole = ptr(bottom >= -1-epsilon && top <= 1+epsilon)
	}
	facts.HiddenBy = hiddenBy(camera, viewpoint, scheme, figures, index)
	return facts
}

// hiddenBy — кто и что закрывает от камеры середину фигуры героя index: линия взгляда от глаз камеры к середине его
// роста проходит сквозь другого героя (круг человека или след машины) или объём объекта схемы ниже его верха и выше
// низа. Объект, связанный с самим героем, его не заслоняет; плоские поверхности не заслоняют ничего.
func hiddenBy(camera view, viewpoint Viewpoint, scheme *schemes.Scheme, figures []figure, index int) []string {
	target, height := figures[index].at, figures[index].height
	length := distance(camera.eye, target)
	result := []string{}
	if length < epsilon {
		return result
	}
	// Перекрытие ищется до фигуры самого героя: то, что стоит вплотную за ним, его не закрывает. У машины граница —
	// место, где взгляд входит в её след.
	limit := math.Max(0, 1-FigureRadius/length)
	if figures[index].vehicle != nil {
		limit = 1
		for _, span := range pieceSpans(camera.eye, target, *figures[index].vehicle) {
			limit = math.Min(limit, span[0])
		}
	}
	blocks := func(spans [][2]float64, low, high float64) bool {
		return sightBlocked(spans, limit, camera.height, height/2, low, high)
	}
	for other, subject := range viewpoint.Subjects {
		if other == index {
			continue
		}
		if blocks(figures[other].spans(camera.eye, target), 0, figures[other].height) {
			result = append(result, subject.Entity)
		}
	}
	entity := viewpoint.Subjects[index].Entity
	for _, object := range scheme.Objects {
		low, high := verticalRange(object)
		if high-low < epsilon || object.Entity == entity {
			continue
		}
		var spans [][2]float64
		for _, piece := range footprint(object.Shape) {
			spans = append(spans, pieceSpans(camera.eye, target, piece)...)
		}
		if blocks(spans, low, high) && !slices.Contains(result, object.Name) {
			result = append(result, object.Name)
		}
	}
	return result
}

// sightBlocked — заслоняют ли участки spans (t от 0 до 1 вдоль линии взгляда) объём от низа low до верха high:
// линия взгляда идёт от высоты from у глаз камеры (t = 0) к высоте to у цели (t = 1) и до границы limit хоть
// где-то проходит внутри участка на высоте объёма. Стена-ломаная даёт участки нулевой длины — точки пересечения.
func sightBlocked(spans [][2]float64, limit, from, to, low, high float64) bool {
	sight := func(t float64) float64 { return from + (to-from)*t }
	for _, span := range spans {
		start, end := math.Max(span[0], 0), math.Min(span[1], limit)
		if start > end {
			continue
		}
		a, b := sight(start), sight(end)
		if math.Max(a, b) >= low-epsilon && math.Min(a, b) <= high+epsilon {
			return true
		}
	}
	return false
}

// circleSpan — участок [t0, t1] отрезка from→to (t от 0 до 1), лежащий внутри круга center радиусом radius.
func circleSpan(from, to, center Point, radius float64) ([2]float64, bool) {
	dx, dy := to[0]-from[0], to[1]-from[1]
	fx, fy := from[0]-center[0], from[1]-center[1]
	a := dx*dx + dy*dy
	b := 2 * (fx*dx + fy*dy)
	c := fx*fx + fy*fy - radius*radius
	discriminant := b*b - 4*a*c
	if a < epsilon || discriminant < 0 {
		return [2]float64{}, false
	}
	root := math.Sqrt(discriminant)
	t0, t1 := (-b-root)/(2*a), (-b+root)/(2*a)
	if t1 < 0 || t0 > 1 {
		return [2]float64{}, false
	}
	return [2]float64{math.Max(t0, 0), math.Min(t1, 1)}, true
}

// pieceSpans — участки отрезка from→to внутри замкнутого куска или точки пересечения со стеной-ломаной.
func pieceSpans(from, to Point, piece part) [][2]float64 {
	crossings := rayCrossings(from, to, piece)
	if !piece.closed || len(piece.points) < 3 {
		spans := make([][2]float64, 0, len(crossings))
		for _, t := range crossings {
			spans = append(spans, [2]float64{t, t})
		}
		return spans
	}
	slices.Sort(crossings)
	if insideOutline(from, piece.points) {
		crossings = append([]float64{0}, crossings...)
	}
	if len(crossings)%2 == 1 {
		crossings = append(crossings, 1)
	}
	spans := make([][2]float64, 0, len(crossings)/2)
	for index := 0; index+1 < len(crossings); index += 2 {
		spans = append(spans, [2]float64{crossings[index], crossings[index+1]})
	}
	return spans
}

func objectFacts(camera view, scheme *schemes.Scheme, object schemes.Object) ObjectFacts {
	parts := footprint(object.Shape)
	facts := ObjectFacts{Name: object.Name, Entity: object.Entity, Distance: round(nearest(camera.eye, parts), 1)}
	if _, high := verticalRange(object); high > epsilon {
		facts.Height = ptr(round(high, 2))
	}
	// Угловой разброс контура от камеры — смещениями от угла на первую точку: так он не рвётся на переходе через 0°.
	around := false
	var reference *float64
	low, high := 0.0, 0.0
	for _, piece := range parts {
		if piece.closed && len(piece.points) > 2 && insideOutline(camera.eye, piece.points) {
			around = true
		}
		for _, point := range piece.points {
			angle, ok := headingBetween(camera.eye, point)
			if !ok {
				around = true
				continue
			}
			if reference == nil {
				reference = ptr(angle)
			}
			offset := angleFrom(*reference, angle)
			low, high = math.Min(low, offset), math.Max(high, offset)
		}
	}
	bottom, top := verticalRange(object)
	flat := top <= epsilon
	if around {
		facts.Distance, facts.InFrame, facts.Place = 0, true, placeAround
		facts.X = &[2]float64{-1, 1}
	} else {
		if reference == nil {
			facts.Place = placeAround
			return facts
		}
		center := angleFrom(camera.heading, *reference+(low+high)/2)
		spread := (high - low) / 2
		half := camera.fov / 2
		// Дуга разброса может уходить за спину камеры: сравниваем её и её сдвиги на полный оборот с углом обзора.
		left, right := math.Inf(-1), math.Inf(1)
		for _, shift := range []float64{-360, 0, 360} {
			from, to := math.Max(center+shift-spread, -half), math.Min(center+shift+spread, half)
			if from <= to+epsilon {
				right, left = math.Min(right, from), math.Max(left, to)
			}
		}
		facts.InFrame = !math.IsInf(left, -1)
		if !facts.InFrame {
			facts.Place = outsidePlace(center)
			return facts
		}
		xLeft, xRight := camera.screenX(left), camera.screenX(right)
		facts.X = &[2]float64{round(xLeft, 2), round(xRight, 2)}
		facts.Place = rangePlace(xLeft, xRight, left >= half-epsilon, right <= -half+epsilon)
	}
	// Положение камеры внутри следа задаёт начальный сектор, но видимую часть всё равно могут заслонить.
	var visible []part
	if flat {
		visible = groundFacts(camera, parts, &facts)
	} else {
		visible = volumeFacts(camera, parts, bottom, top, &facts)
	}
	if facts.InFrame {
		hiders, whole := objectHiders(camera, scheme, object, parts, visible, bottom, top)
		// У плоской поверхности почти всегда что-то стоит перед камерой, поэтому перечень частичных заслонов был бы
		// шумом: плоская поверхность называет заслоняющих, только если закрыта целиком.
		if len(hiders) > 0 && (whole || !flat) {
			facts.HiddenBy = hiders
		}
		if whole {
			facts.InFrame, facts.X, facts.Place = false, nil, hiddenPlace(hiders)
		}
	}
	return facts
}

// surrounds — стоит ли камера eye внутри замкнутого следа pieces: тот же признак, что место «вокруг камеры» у объекта.
func surrounds(pieces []part, eye Point) bool {
	for _, piece := range pieces {
		if piece.closed && len(piece.points) > 2 && insideOutline(eye, piece.points) {
			return true
		}
	}
	return false
}

// objectSampleStep — шаг точек на краях видимой части объекта, по которым проверяется перекрытие, м.
const objectSampleStep = 0.1

// objectHiders — объекты схемы, которые закрывают от камеры видимую часть объекта object (visible — его след в
// секторе обзора, у плоской поверхности — на видимой земле), и закрыт ли он целиком.
//
// Геометрия нарочно простая и предсказуемая, по образцу героев (hiddenBy). Края видимой части обходятся с шагом
// objectSampleStep; у каждой точки края — столб объекта от его низа low до верха high (у плоской поверхности —
// точка на земле). Столб закрыт, если линии взгляда от глаз камеры и к его верху, и к его низу проходят сквозь
// объём других объектов схемы раньше точки; заслоняющими считаются те, что перекрывают линию к верху. Закрыты все
// столбы — объект закрыт целиком и не в кадре, закрыта часть — он в кадре с перечнем заслоняющих. Точки
// обходятся по краю, а не по площади: и ближний, и дальний край видимой части проверяются, поэтому верх, который
// видно сверху поверх заслона, открывает объект. Не заслоняют: плоские поверхности, точки, сам объект, объекты той
// же сущности кастинга, объект вокруг камеры (навес, беседка: камера внутри его замкнутого следа смотрит изнутри, а не
// сквозь стену), а у объёма — объекты, чей след пересекается с его следом (дверь в стене, ящик на столе —
// одна конструкция, лицевую сторону схема не задаёт). Плоскую поверхность заслоняет и то, что стоит на ней. Герои предметы не заслоняют: их условные цилиндры стоят там, где
// решает план, а фон за ними агенту нужен целиком.
func objectHiders(camera view, scheme *schemes.Scheme, object schemes.Object, parts, visible []part, low, high float64) ([]string, bool) {
	type hider struct {
		name   string
		pieces []part
		low    float64
		high   float64
	}
	var hiders []hider
	for _, other := range scheme.Objects {
		otherLow, otherHigh := verticalRange(other)
		if other.ID == object.ID || otherHigh-otherLow < epsilon || (object.Entity != "" && other.Entity == object.Entity) {
			continue
		}
		pieces := footprint(other.Shape)
		if high > epsilon && overlaps(parts, pieces) || surrounds(pieces, camera.eye) {
			continue
		}
		hiders = append(hiders, hider{other.Name, pieces, otherLow, otherHigh})
	}
	samples := edgeSamples(visible)
	if len(hiders) == 0 || len(samples) == 0 {
		return nil, false
	}
	// Граница поиска — чуть раньше самой точки: заслон должен стоять между камерой и объектом.
	const limit = 1 - 1e-6
	blockers := func(point Point, z float64) []string {
		var names []string
		for _, item := range hiders {
			var spans [][2]float64
			for _, piece := range item.pieces {
				spans = append(spans, pieceSpans(camera.eye, point, piece)...)
			}
			if sightBlocked(spans, limit, camera.height, z, item.low, item.high) {
				names = append(names, item.name)
			}
		}
		return names
	}
	names := []string{}
	whole := true
	for _, point := range samples {
		top := blockers(point, high)
		if len(top) == 0 || len(blockers(point, low)) == 0 {
			whole = false
			continue
		}
		for _, name := range top {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	// Порядок заслоняющих — как в схеме, чтобы перечень не зависел от обхода краёв.
	ordered := []string{}
	for _, item := range hiders {
		if slices.Contains(names, item.name) && !slices.Contains(ordered, item.name) {
			ordered = append(ordered, item.name)
		}
	}
	return ordered, whole && len(ordered) > 0
}

// edgeSamples — точки на краях кусков следа с шагом не больше objectSampleStep, включая вершины.
func edgeSamples(parts []part) []Point {
	var points []Point
	for _, piece := range parts {
		edges := piece.edges()
		if len(edges) == 0 {
			points = append(points, piece.points...)
			continue
		}
		for _, edge := range edges {
			steps := max(1, min(1000, int(math.Ceil(distance(edge[0], edge[1])/objectSampleStep))))
			for step := range steps {
				t := float64(step) / float64(steps)
				points = append(points, Point{edge[0][0] + (edge[1][0]-edge[0][0])*t, edge[0][1] + (edge[1][1]-edge[0][1])*t})
			}
			if !piece.closed {
				points = append(points, edge[1])
			}
		}
	}
	return points
}

// overlaps — пересекаются ли следы a и b: стороны пересекаются или точка одного лежит внутри замкнутого куска
// другого.
func overlaps(a, b []part) bool {
	inside := func(point Point, parts []part) bool {
		for _, piece := range parts {
			if piece.closed && len(piece.points) > 2 && insideOutline(point, piece.points) {
				return true
			}
		}
		return false
	}
	for _, first := range a {
		for _, second := range b {
			for _, edge := range first.edges() {
				if len(rayCrossings(edge[0], edge[1], second)) > 0 {
					return true
				}
			}
		}
		for _, point := range first.points {
			if inside(point, b) {
				return true
			}
		}
	}
	for _, second := range b {
		for _, point := range second.points {
			if inside(point, a) {
				return true
			}
		}
	}
	return false
}

// volumeFacts проверяет по вертикали объём, который попал в сектор обзора: его часть перед камерой занимает
// глубины вдоль взгляда от ближней до дальней, а по высоте — от низа low до верха high. Угол места над горизонтом
// у точки на фиксированной высоте меняется с глубиной монотонно, поэтому весь разброс углов объёма — от меньшего
// из углов низа на ближней и дальней глубине до большего из углов верха. Не задевает полосу кадра между нижним и
// верхним краями — объём под нижним или над верхним краем кадра; место по горизонтали тогда не нужно. Возвращает
// след объёма в секторе обзора — по нему проверяется перекрытие.
func volumeFacts(camera view, parts []part, low, high float64, facts *ObjectFacts) []part {
	front := camera.trapezoid(0, groundFar).clip(parts)
	if len(front) == 0 {
		return nil
	}
	theta := camera.heading * math.Pi / 180
	near, far := math.Inf(1), math.Inf(-1)
	for _, piece := range front {
		for _, point := range piece.points {
			depth := (point[0]-camera.eye[0])*math.Cos(theta) + (point[1]-camera.eye[1])*math.Sin(theta)
			near, far = math.Min(near, depth), math.Max(far, depth)
		}
	}
	elevation := func(z, depth float64) float64 { return math.Atan2(z-camera.height, depth) * 180 / math.Pi }
	lowest := math.Min(elevation(low, near), elevation(low, far))
	highest := math.Max(elevation(high, near), elevation(high, far))
	switch {
	case highest < camera.pitch-camera.vfov/2-epsilon:
		facts.InFrame, facts.X, facts.Place = false, nil, placeBelow
	case lowest > camera.pitch+camera.vfov/2+epsilon:
		facts.InFrame, facts.X, facts.Place = false, nil, placeAbove
	}
	return front
}

// groundFacts уточняет факты плоской поверхности, которая попала в сектор обзора: в кадре только её часть на
// видимой земле (groundView). Ничего не осталось — поверхность под нижним краем кадра (ближе, чем нижний край
// касается земли, или камера смотрит выше горизонта) либо над верхним краем (дальше, чем верхний). Иначе место
// и доля ширины — по видимой части, расстояние — до её ближайшей точки. Возвращает видимую часть — по ней
// проверяется перекрытие.
func groundFacts(camera view, parts []part, facts *ObjectFacts) []part {
	ground, ok := camera.ground()
	var visible []part
	if ok {
		visible = ground.clip(parts)
	}
	if len(visible) == 0 {
		facts.InFrame, facts.X, facts.Place = false, nil, placeBelow
		if ok && len(camera.trapezoid(0, ground.near).clip(parts)) == 0 {
			facts.Place = placeAbove
		}
		return nil
	}
	half := camera.fov / 2
	left, right := math.Inf(-1), math.Inf(1)
	for _, piece := range visible {
		for _, point := range piece.points {
			angle, known := headingBetween(camera.eye, point)
			if !known {
				continue
			}
			offset := math.Max(-half, math.Min(half, angleFrom(camera.heading, angle)))
			left, right = math.Max(left, offset), math.Min(right, offset)
		}
	}
	xLeft, xRight := camera.screenX(left), camera.screenX(right)
	facts.X = &[2]float64{round(xLeft, 2), round(xRight, 2)}
	facts.Place = rangePlace(xLeft, xRight, left >= half-epsilon, right <= -half+epsilon)
	facts.Distance = round(nearest(camera.eye, visible), 1)
	return visible
}

func clamp(value float64) float64 {
	return math.Max(-1, math.Min(1, value))
}

func round(value float64, digits int) float64 {
	scale := math.Pow(10, float64(digits))
	result := math.Round(value*scale) / scale
	if result == 0 {
		return 0
	}
	return result
}

func ptr[T any](value T) *T {
	return &value
}
