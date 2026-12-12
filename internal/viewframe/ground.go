package viewframe

// groundFacts находит часть плоской поверхности в перспективном кадре. По ней считаются место, расстояние и
// перекрытие другими объектами, в том числе когда в плане камера стоит на самом полу.
func groundFacts(camera view, parts []part, facts *ObjectFacts) []part {
	planes := camera.frustum.planes()
	visible, outside := clipGeometry(camera.footprintGeometry(parts), planes[:])
	if len(visible) == 0 {
		facts.Place = outside
		return nil
	}
	left, right, _, _ := camera.frustum.bounds(visible)
	facts.InFrame = true
	facts.X = &[2]float64{round(left, 2), round(right, 2)}
	facts.Place = rangePlace(left, right, left <= -1+epsilon, right >= 1-epsilon)
	ground := camera.groundParts(visible)
	facts.Distance = round(nearest(camera.eye, ground), 1)
	return ground
}

// footprintGeometry переносит фигуры схемы в плоскость земли относительно объектива. Ломаная проходит
// отсечение по отдельным звеньям, замкнутый контур поверхности — как многоугольник.
func (camera view) footprintGeometry(parts []part) [][]vertex {
	var result [][]vertex
	for _, piece := range parts {
		if piece.closed && len(piece.points) > 2 || len(piece.points) == 1 {
			outline := make([]vertex, len(piece.points))
			for i, point := range piece.points {
				outline[i] = camera.relative(point, 0)
			}
			result = append(result, outline)
			continue
		}
		for _, edge := range piece.edges() {
			result = append(result, []vertex{camera.relative(edge[0], 0), camera.relative(edge[1], 0)})
		}
	}
	return result
}

// groundParts возвращает отсечённые части в координаты схемы для расстояний и проверки перекрытий.
func (camera view) groundParts(geometry [][]vertex) []part {
	parts := make([]part, 0, len(geometry))
	for _, outline := range geometry {
		points := make([]Point, len(outline))
		for i, point := range outline {
			points[i] = Point{point[0] + camera.eye[0], point[1] + camera.eye[1]}
		}
		parts = append(parts, part{points: points, closed: len(points) > 2})
	}
	return parts
}
