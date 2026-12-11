package scenario

import (
	"fmt"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
)

// TestTreatmentFrameWindows проверяет утверждение на сетке каркаса на одной синтетической основе.
// Секундный допуск не должен пропускать ненулевой первый кадр или пустое кадровое окно.
func TestTreatmentFrameWindows(t *testing.T) {
	for _, fps := range []float64{24, 25, 30} {
		for _, tc := range []struct {
			name         string
			starts, ends []float64
			duration     float64
			field        string
		}{
			{"обычные", []float64{0, 1}, []float64{1, 2}, 2, ""},
			{"первый кадр", []float64{1 / fps}, []float64{2}, 2, "Начало, с"},
			{"узкая часть", []float64{0, 1, 1 + 0.1/fps}, []float64{1, 1 + 0.1/fps, 2}, 2, "Конец, с"},
			{"последнее окно", []float64{0, 1}, []float64{1, 1 + 0.2/fps}, 1 + 0.2/fps, "Конец, с"},
			{"стык по следующему началу", []float64{0, 0.1 / fps}, []float64{0.9 / fps, 2}, 2, "Конец, с"},
			{"дробный конец песни", []float64{0}, []float64{2}, 2 + 0.4/fps, ""},
		} {
			t.Run(fmt.Sprintf("%g/%s", fps, tc.name), func(t *testing.T) {
				parts := []any{}
				for i, start := range tc.starts {
					parts = append(parts, frameObject("id", fmt.Sprintf("part%d", i), "title", "Часть", "direction", "Действие", "start", start, "end", tc.ends[i], "entities", &dynvalue.Array{Items: []any{}}))
				}
				treatment := frameObject("schema_version", 1.0, "logline", "Синтетика", "sequences", &dynvalue.Array{Items: parts})
				before := dynvalue.Stringify(treatment)
				_, err := NormalizeTreatment(treatment, tc.duration, fps)
				if tc.field == "" && err != nil {
					t.Fatal(err)
				}
				if tc.field != "" && (err == nil || !strings.Contains(err.Error(), tc.field)) {
					t.Fatalf("ожидалась ошибка поля %s: %v", tc.field, err)
				}
				if dynvalue.Stringify(treatment) != before {
					t.Fatal("проверка изменила границы")
				}
			})
		}
	}
}

// frameObject сохраняет порядок полей синтетического документа без файлов и исполнителей.
func frameObject(pairs ...any) *dynvalue.Object {
	result := dynvalue.NewObject()
	for i := 0; i < len(pairs); i += 2 {
		result.Set(pairs[i].(string), pairs[i+1])
	}
	return result
}
