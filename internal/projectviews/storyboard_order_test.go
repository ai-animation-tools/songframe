package projectviews

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"songframe/internal/sceneregistry"
	"songframe/internal/toolrt"
)

// TestStoryboardFrameOrder проверяет документы на синтетической кадровой шкале:
// смена части не переставляет планы, а возврат повторяет её заголовок и постановку.
// Вход проходит через Shots; проект, карточки и внешние исполнители не используются.
func TestStoryboardFrameOrder(t *testing.T) {
	const intro = "## Вступление. Начало"
	const verse = "## Сцена verse. Продолжение"
	const introDirection = "Направление вступления."
	const verseDirection = "Направление продолжения."
	cases := []struct {
		name      string
		parts     []string
		sequences string
		want      []string
	}{
		{
			name:  "обычный порядок",
			parts: []string{"intro", "intro", "verse", "verse"},
			want:  []string{intro, introDirection, "M01", "M02", verse, verseDirection, "M03", "M04"},
		},
		{
			name:  "первый план перенесён в последующую часть",
			parts: []string{"verse", "intro", "verse", "verse"},
			want:  []string{verse, verseDirection, "M01", intro, introDirection, "M02", verse, verseDirection, "M03", "M04"},
		},
		{
			name:  "возврат к предыдущей части",
			parts: []string{"intro", "verse", "intro", "verse"},
			want:  []string{intro, introDirection, "M01", verse, verseDirection, "M02", intro, introDirection, "M03", verse, verseDirection, "M04"},
		},
		{
			name:      "пустая часть между используемыми",
			parts:     []string{"intro", "intro", "verse", "verse"},
			sequences: `{"id":"empty","title":"Пустая часть","direction":"Направление пустой части."},`,
			want:      []string{intro, introDirection, "M01", "M02", verse, verseDirection, "M03", "M04"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Каждый план занимает секунду; идентификаторы и кадровые границы не меняются
			// между случаями, поэтому единственная переменная — принадлежность части.
			scenes := make([]string, len(tc.parts))
			for index, part := range tc.parts {
				scenes[index] = fmt.Sprintf(`{"id":"M%02d","title":"План %d","original":"Синтетический источник","sequence":%q,"start_frame":%d,"end_frame_exclusive":%d,"camera":"Неподвижная камера","action":"Свет загорается.","continuity":"Положение сохранено.","references":[],"state_from":null,"state_changes":{},"notes":""}`, index+1, index+1, part, index*30, (index+1)*30)
			}
			raw, err := toolrt.LoadsJSON(`{"schema_version":1,"fps":30,"audio":{"end_seconds":4},"references":{},"sequences":[{"id":"intro","title":"Начало","direction":"Направление вступления."},` + tc.sequences + `{"id":"verse","title":"Продолжение","direction":"Направление продолжения."}],"scenes":[` + strings.Join(scenes, ",") + `]}`)
			if err != nil {
				t.Fatal(err)
			}
			shots, err := sceneregistry.Shots(raw, sceneregistry.CastContext{})
			if err != nil {
				t.Fatal(err)
			}
			prepared := &Prepared{Data: raw.(*toolrt.Dict), Items: shots}
			story, err := storyboard(prepared, "Синтетический проект")
			if err != nil {
				t.Fatal(err)
			}
			edit, err := editList(prepared, "Синтетический проект")
			if err != nil {
				t.Fatal(err)
			}

			// Последовательность видимых заголовков, направлений и планов проверяется целиком:
			// она обнаруживает лишний заголовок, пропущенный возврат и неверную часть плана.
			var events, storyIDs, editIDs []string
			for _, line := range strings.Split(story, "\n") {
				switch {
				case strings.HasPrefix(line, "## "), strings.HasPrefix(line, "Направление "):
					events = append(events, line)
				case strings.HasPrefix(line, "### "):
					id, _, _ := strings.Cut(strings.TrimPrefix(line, "### "), ". ")
					events = append(events, id)
					storyIDs = append(storyIDs, id)
				}
			}
			for _, line := range strings.Split(edit, "\n") {
				if strings.HasPrefix(line, "| M") {
					id, _, _ := strings.Cut(strings.TrimPrefix(line, "| "), " | ")
					editIDs = append(editIDs, id)
				}
			}
			if !slices.Equal(events, tc.want) {
				t.Fatalf("заголовки, направления или планы переставлены:\nполучено: %q\nожидалось: %q", events, tc.want)
			}
			wantIDs := []string{"M01", "M02", "M03", "M04"}
			if !slices.Equal(storyIDs, wantIDs) || !slices.Equal(editIDs, wantIDs) {
				t.Fatalf("каждый план должен появиться один раз в кадровом порядке: раскадровка=%q, монтажный список=%q", storyIDs, editIDs)
			}
			if !slices.Equal(storyIDs, editIDs) {
				t.Fatalf("расходится порядок документов: раскадровка=%q, монтажный список=%q", storyIDs, editIDs)
			}
		})
	}
}
