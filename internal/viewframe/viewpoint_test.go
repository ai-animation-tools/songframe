package viewframe

import (
	"encoding/json"
	"songframe/internal/schemes"
	"testing"

	"songframe/internal/dynvalue"
)

// TestCameraMoves — камера «движется», если последний кадр снят с другого места, высоты, направления или наклона,
// в том числе когда без своего направления она следит за идущим героем; движение одного героя при камере со своим
// направлением — нет. Неподвижна (CameraStill) только камера с местом и не сверху, которая не движется.
func TestCameraMoves(t *testing.T) {
	end := func(x, y float64) *Point { return &Point{x, y} }
	value := func(v float64) *float64 { return &v }
	hero := Subject{Entity: "hero", Path: Path{Start: Point{5, 0}}}
	walking := Subject{Entity: "hero", Path: Path{Start: Point{5, -2}, End: end(5, 2)}}
	still := Path{Start: Point{0, 0}}
	cases := []struct {
		name      string
		viewpoint Viewpoint
		want      bool
		still     bool
	}{
		{"неподвижная", Viewpoint{Side: "south", Camera: &still, Subjects: []Subject{hero}}, false, true},
		{"наезд", Viewpoint{Side: "south", Camera: &Path{Start: Point{0, 0}, End: end(2, 0)}, Subjects: []Subject{hero}}, true, false},
		{"ниже", Viewpoint{Side: "south", Camera: &still, CameraHeight: &Pair{Start: 1.6, End: value(1.2)}, Heading: &Pair{Start: 0}}, true, false},
		{"поворот", Viewpoint{Side: "south", Camera: &still, Heading: &Pair{Start: 0, End: value(20)}}, true, false},
		{"наклон", Viewpoint{Side: "south", Camera: &still, Heading: &Pair{Start: 0}, Tilt: &Pair{Start: 0, End: value(-3)}}, true, false},
		{"слежение за героем", Viewpoint{Side: "south", Camera: &still, Subjects: []Subject{walking}}, true, false},
		{"герой идёт мимо неподвижной камеры", Viewpoint{Side: "south", Camera: &still, Heading: &Pair{Start: 0}, Subjects: []Subject{walking}}, false, true},
		{"без места камеры", Viewpoint{Side: "south", Subjects: []Subject{walking}}, false, false},
		{"сверху", Viewpoint{Side: "top", Camera: &Path{Start: Point{0, 0}, End: end(2, 0)}}, false, false},
	}
	for _, item := range cases {
		if got := item.viewpoint.CameraMoves(Cast{}); got != item.want {
			t.Errorf("%s: CameraMoves = %v, want %v", item.name, got, item.want)
		}
		if got := item.viewpoint.CameraStill(Cast{}); got != item.still {
			t.Errorf("%s: CameraStill = %v, want %v", item.name, got, item.still)
		}
	}
}

// TestReadCastVehicleSize — длина и ширина машины из кастинга: незаданная сторона типовая, без размеров — типовые
// обе, у не-транспорта размеры не читаются.
func TestReadCastVehicleSize(t *testing.T) {
	value, err := dynvalue.Parse([]byte(`{"entities":[
		{"id":"truck","kind":"vehicle","length":7},
		{"id":"bus","kind":"vehicle","length":12,"width":2.5},
		{"id":"car","kind":"vehicle"},
		{"id":"box","kind":"prop","length":3}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	figures := ReadCast(value)
	for entity, want := range map[string]Point{"truck": {7, VehicleWidth}, "bus": {12, 2.5}, "car": {VehicleLength, VehicleWidth}} {
		if got := figures.VehicleSize(entity); got != want {
			t.Fatalf("%s: %v, ожидалось %v", entity, got, want)
		}
	}
	if _, ok := figures.Sizes["box"]; ok || figures.Vehicles["box"] {
		t.Fatal("предмет прочитан как машина")
	}
}

// TestObjectAroundCameraHidesNothing — объём, внутри замкнутого следа которого стоит камера (навес, беседка), не
// заслоняет предметы снаружи: камера смотрит из него, а не сквозь его стену. Плоская поверхность, частично закрытая
// предметом, перечня заслонов не получает.
func TestObjectAroundCameraHidesNothing(t *testing.T) {
	viewpoint, err := ParseViewpoint([]byte(`{"location": "garden", "side": "south", "size": "wide",
		"camera": {"start": [0, 0]}, "subjects": [{"entity": "hero", "start": [0, 4]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var scheme schemes.Scheme
	if err := json.Unmarshal([]byte(`{"id": "s1", "location": "garden", "title": "Сад", "objects": [
		{"id": "o1", "name": "Беседка", "shape": {"type": "rect", "center": [0, 0], "size": [4, 4]}, "height": 3},
		{"id": "o2", "name": "Стол", "shape": {"type": "rect", "center": [0, 6], "size": [1.5, 0.8]}, "height": 0.8},
		{"id": "o3", "name": "Газон", "shape": {"type": "rect", "center": [0, 10], "size": [20, 16]}}
	]}`), &scheme); err != nil {
		t.Fatal(err)
	}
	frame := Compute(viewpoint, &scheme, Cast{Heights: map[string]float64{}, Vehicles: map[string]bool{}})
	for _, object := range frame.Start.Objects {
		switch object.Name {
		case "Стол":
			if !object.InFrame || len(object.HiddenBy) > 0 {
				t.Errorf("Стол: в кадре %v, заслоняют %v; ожидается в кадре без заслонов", object.InFrame, object.HiddenBy)
			}
		case "Газон":
			if !object.InFrame || len(object.HiddenBy) > 0 {
				t.Errorf("Газон: в кадре %v, заслоняют %v; ожидается в кадре без перечня", object.InFrame, object.HiddenBy)
			}
		}
	}
}
