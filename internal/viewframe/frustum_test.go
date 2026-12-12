package viewframe

import (
	"testing"

	"songframe/internal/schemes"
)

// TestPerspectiveSubjectClipping проверяет отрезок фигуры, у которого ноги за объективом.
func TestPerspectiveSubjectClipping(t *testing.T) {
	tests := []struct {
		name      string
		at        Point
		pitch     float64
		height    float64
		wantPlace string
		wantSlice float64
	}{
		// В проекции макушка на Y = −4,28; весь отрезок, включая часть перед объективом, ниже кадра.
		{"целиком ниже кадра", Point{1, 0}, 60, 1.7, placeBelow, 0},
		// Макушка на Y = 0,618. Видимый отрезок от −1 занимает примерно 81% высоты.
		{"видна верхняя часть", Point{0.8, 0}, 40, 2.6, thirdName(0), 0.81},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vp := perspectiveView(tt.pitch)
			vp.Subjects = []Subject{{Entity: "person", Path: Path{Start: tt.at}}}
			subject := Compute(vp, &schemes.Scheme{}, Cast{Heights: map[string]float64{"person": tt.height}}).Start.Subjects[0]
			if subject.Place != tt.wantPlace || subject.InFrame != (tt.wantSlice > 0) {
				t.Fatalf("видимость фигуры: %+v", subject)
			}
			if !subject.InFrame {
				if subject.X != nil || subject.Whole != nil || subject.FrameHeight != nil {
					t.Fatalf("у исключённой фигуры остались координаты: %+v", subject)
				}
				return
			}
			assertSubjectBounds(t, subject, 0, tt.wantSlice, false)
		})
	}
}

// TestPerspectiveGroundClipping проверяет плитку вне азимутального сектора, пол и оси кадра в надире.
func TestPerspectiveGroundClipping(t *testing.T) {
	tests := []struct {
		name         string
		pitch        float64
		center, size Point
		wantX        [2]float64
		wantDistance float64
	}{
		// При −80° четыре вершины дают X от −0,2453 до −0,18975 в перспективной проекции.
		{"плитка сбоку", -80, Point{0.1, 0.2}, Point{0.05, 0.05}, [2]float64{-0.25, -0.19}, 0.2},
		// В надире X направлен на восток, Y — на север. Направление 0° мини-карты не исключает западную плитку.
		{"плитка позади горизонтального сектора", -90, Point{-0.6, -0.3}, Point{0.2, 0.2}, [2]float64{-0.76, -0.54}, 0.5},
		{"пол заполняет надир", -90, Point{0, 0}, Point{10, 10}, [2]float64{-1, 1}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fact := Compute(perspectiveView(tt.pitch), perspectiveGround(tt.center, tt.size), Cast{}).Start.Objects[0]
			if !fact.InFrame || fact.X == nil || *fact.X != tt.wantX || fact.Distance != tt.wantDistance {
				t.Fatalf("видимый участок поверхности: %+v, нужен диапазон %v и расстояние %.1f", fact, tt.wantX, tt.wantDistance)
			}
		})
	}
}

// TestPerspectiveVehicleClipping проверяет грани коробки, проекцию видимой части и признак целой фигуры.
func TestPerspectiveVehicleClipping(t *testing.T) {
	tests := []struct {
		name          string
		at, size      Point
		height, eye   float64
		x, frameShare float64
		whole         bool
	}{
		// На дальнем углу x = −2,75 / (11 tan 30°) = −0,433; ближняя грань пересекает обе вертикальные границы.
		{"центр за левым краем", Point{5, 4}, Point{12, 2.5}, 3.2, 1.6, -0.72, 1, false},
		{"коробка целиком", Point{10, 0}, Point{2, 2}, 2, 1.6, 0, 0.34, true},
		// Ни одного угла в кадре, но передняя грань полностью пересекает кадр.
		{"все углы вне кадра", Point{4, 0}, Point{2, 40}, 20, 10, 0, 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vp := perspectiveView(0)
			vp.CameraHeight = &Pair{Start: tt.eye}
			facing := 0.0
			vp.Subjects = []Subject{{Entity: "vehicle", Facing: &facing, Path: Path{Start: tt.at}}}
			cast := Cast{
				Vehicles: map[string]bool{"vehicle": true},
				Heights:  map[string]float64{"vehicle": tt.height},
				Sizes:    map[string]Point{"vehicle": tt.size},
			}
			subject := Compute(vp, &schemes.Scheme{}, cast).Start.Subjects[0]
			assertSubjectBounds(t, subject, tt.x, tt.frameShare, tt.whole)
			if subject.Place != thirdName(tt.x) {
				t.Fatalf("место транспорта = %q, нужно %q", subject.Place, thirdName(tt.x))
			}
		})
	}
}

// TestPerspectiveGroundHorizon отличает видимость у горизонта от действительного отсечения верхней плоскостью.
func TestPerspectiveGroundHorizon(t *testing.T) {
	floor := perspectiveGround(Point{20000, 0}, Point{100, 100})
	vp := perspectiveView(0)
	down := -20.0
	vp.Tilt.End = &down
	frame := Compute(vp, floor, Cast{})
	start, end := frame.Start.Objects[0], frame.End.Objects[0]
	// Уровень горизонта с этой высоты даёт X примерно ±0,00434; ближняя грань площадки в 19 950 м.
	if !start.InFrame || start.X == nil || *start.X != [2]float64{0, 0} || start.Distance != 19950 {
		t.Fatalf("площадка у горизонта: %+v", start)
	}
	if end.InFrame || end.X != nil || end.Place != placeAbove {
		t.Fatalf("после наклона площадка над верхом кадра: %+v", end)
	}
}

// perspectiveView — неподвижная камера в начале координат с направлением на восток и явным наклоном.
func perspectiveView(pitch float64) Viewpoint {
	return Viewpoint{Camera: &Path{}, Side: "west", Size: "wide", Heading: &Pair{}, Tilt: &Pair{Start: pitch}}
}

// perspectiveGround — одиночная прямоугольная поверхность без высоты и заслонов.
func perspectiveGround(center, size Point) *schemes.Scheme {
	return &schemes.Scheme{Objects: []schemes.Object{{
		ID: "surface", Name: "Площадка", Shape: schemes.Shape{Type: schemes.ShapeRect, Center: &center, Size: &size},
	}}}
}

// assertSubjectBounds сверяет поля видимой фигуры с числами независимой проекции.
func assertSubjectBounds(t *testing.T, subject SubjectFacts, x, frameShare float64, whole bool) {
	t.Helper()
	if !subject.InFrame || subject.X == nil || *subject.X != x ||
		subject.FrameHeight == nil || *subject.FrameHeight != frameShare || subject.Whole == nil || *subject.Whole != whole {
		t.Fatalf("фигура: %+v, нужны x=%g, frame_height=%g, whole=%t", subject, x, frameShare, whole)
	}
}
