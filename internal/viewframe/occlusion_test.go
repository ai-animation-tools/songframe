package viewframe

import (
	"slices"
	"testing"

	"songframe/internal/schemes"
)

// TestSurroundingFloorOcclusion проверяет видимую часть пола при камере внутри его следа.
// Сплошная стена прячет весь пол, у короткой стены остаётся видимая часть без списка заслонов.
func TestSurroundingFloorOcclusion(t *testing.T) {
	viewpoint := Viewpoint{Camera: &Path{}, Side: "west", Size: "wide"}
	floor := schemes.Object{ID: "floor", Name: "Пол", Shape: schemes.Shape{Type: schemes.ShapeRect, Center: &Point{}, Size: &Point{20, 20}}}
	for _, test := range []struct {
		name           string
		wall           []Point
		containsCamera bool
		wantVisible    bool
	}{
		{name: "сплошная стена", wall: []Point{{2, -10}, {2, 10}}},
		{name: "короткая стена", wall: []Point{{2, -.5}, {2, .5}}, wantVisible: true},
		{name: "стена вокруг камеры", wall: []Point{{2, -10}, {2, 10}, {-2, 10}, {-2, -10}}, containsCamera: true, wantVisible: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			wall := schemes.Object{ID: "wall", Name: "Стена", Height: ptr(3.0),
				Shape: schemes.Shape{Type: schemes.ShapeLine, Points: test.wall, Closed: test.containsCamera}}
			scheme := schemes.Scheme{Objects: []schemes.Object{floor, wall}}
			got := Compute(viewpoint, &scheme, Cast{}).Start.Objects[0]
			if got.InFrame != test.wantVisible {
				t.Fatalf("видимость пола: %+v, ожидалось %t", got, test.wantVisible)
			}
			if test.wantVisible {
				if got.X == nil || len(got.HiddenBy) != 0 {
					t.Fatalf("видимая часть пола без перечня частичных заслонов: %+v", got)
				}
			} else if got.X != nil || !slices.Equal(got.HiddenBy, []string{"Стена"}) || got.Place != hiddenPlace([]string{"Стена"}) {
				t.Fatalf("пол должен числиться закрытым стеной: %+v", got)
			}
		})
	}
}
