package viewframe

import "math"

// vertex — точка или направление в осях схемы: восток, север, вверх.
type vertex [3]float64

func (a vertex) dot(b vertex) float64 {
	return a[0]*b[0] + a[1]*b[1] + a[2]*b[2]
}

func (a vertex) cross(b vertex) vertex {
	return vertex{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

func (a vertex) scale(k float64) vertex {
	return vertex{a[0] * k, a[1] * k, a[2] * k}
}

func (a vertex) add(b vertex) vertex {
	return vertex{a[0] + b[0], a[1] + b[1], a[2] + b[2]}
}

// frustum — оси камеры. Правая и верхняя оси масштабированы так, чтобы деление на глубину давало координаты кадра.
type frustum struct {
	depth, right, up vertex
}

// perspective строит те же оси, что lookAt в frontend/src/shared/camera3d.ts. При почти вертикальном взгляде
// верх кадра задаёт север: его проекция на плоскость кадра остаётся устойчивой у надира.
func perspective(heading, pitch, fov float64) frustum {
	theta, phi := heading*math.Pi/180, pitch*math.Pi/180
	forward := vertex{math.Cos(theta) * math.Cos(phi), math.Sin(theta) * math.Cos(phi), math.Sin(phi)}
	zenith := vertex{0, 0, 1}
	if math.Abs(forward[2]) > 0.999 {
		zenith = vertex{0, 1, 0}
	}
	right := forward.cross(zenith)
	right = right.scale(1 / math.Sqrt(right.dot(right)))
	spread := math.Tan(fov * math.Pi / 360)
	return frustum{forward, right.scale(1 / spread), right.cross(forward).scale(FrameAspect / spread)}
}

// clipPlane оставляет точки перед плоскостью: скалярное произведение с нормалью не меньше limit.
type clipPlane struct {
	normal vertex
	limit  float64
	place  string
}

// planes — ближняя и четыре боковые плоскости перспективы. Ближняя в 5 см, как в camera3d.ts;
// дальность видимого объекта ограничивают его геометрия и углы кадра.
func (f frustum) planes() [5]clipPlane {
	return [5]clipPlane{
		{f.depth, 0.05, placeBehind},
		{f.depth.add(f.right), 0, placeOffLeft},
		{f.depth.add(f.right.scale(-1)), 0, placeOffRight},
		{f.depth.add(f.up), 0, placeBelow},
		{f.depth.add(f.up.scale(-1)), 0, placeAbove},
	}
}

func (p clipPlane) distance(at vertex) float64 {
	return p.normal.dot(at) - p.limit
}

// clipGeometry отсекает точки, отрезки и многоугольники до деления на глубину. Причину исключения задаёт
// первая граница, после которой не осталось ни одной части.
func clipGeometry(pieces [][]vertex, planes []clipPlane) ([][]vertex, string) {
	for _, plane := range planes {
		var visible [][]vertex
		for _, outline := range pieces {
			if clipped := clipOutline(outline, plane); len(clipped) != 0 {
				visible = append(visible, clipped)
			}
		}
		if len(visible) == 0 {
			return nil, plane.place
		}
		pieces = visible
	}
	return pieces, ""
}

// clipOutline отсекает одну часть по Сазерленду — Ходжману. Многоугольник замкнут, а у отрезка
// переход с последней вершины на первую пропускается, чтобы не пересекать одну грань дважды.
func clipOutline(outline []vertex, plane clipPlane) []vertex {
	previous := outline[len(outline)-1]
	if len(outline) == 2 {
		previous = outline[0]
	}
	from := plane.distance(previous)
	var result []vertex
	for _, current := range outline {
		to := plane.distance(current)
		if (from >= -epsilon) != (to >= -epsilon) {
			t := (from + epsilon) / (from - to)
			result = append(result, previous.scale(1-t).add(current.scale(t)))
		}
		if to >= -epsilon {
			result = append(result, current)
		}
		previous, from = current, to
	}
	return result
}

// bounds проецирует отсечённую геометрию: экстремумы перспективного отношения лежат в её вершинах.
func (f frustum) bounds(visible [][]vertex) (left, right, bottom, top float64) {
	left, right, bottom, top = 1, -1, 1, -1
	for _, outline := range visible {
		for _, point := range outline {
			depth := f.depth.dot(point)
			x, y := clamp(f.right.dot(point)/depth), clamp(f.up.dot(point)/depth)
			left, right = math.Min(left, x), math.Max(right, x)
			bottom, top = math.Min(bottom, y), math.Max(top, y)
		}
	}
	return
}

// relative переносит точку мира в систему с началом в объективе, без поворота осей схемы.
func (camera view) relative(at Point, height float64) vertex {
	return vertex{at[0] - camera.eye[0], at[1] - camera.eye[1], height - camera.height}
}
