package productionworkflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
)

// TestReadContextExplainsUnusableScheme проверяет подготовку контекста плана без агента и медиа.
// Неполная схема даёт пояснение вместо фаз и не становится входом снимка композиции.
func TestReadContextExplainsUnusableScheme(t *testing.T) {
	project := t.TempDir()
	files := map[string]string{
		"plan/project.json": `{"schema_version":1,"name":"Зал","fps":30,"generation":{}}`,
		"plan/scenes.json": `{"fps":30,"scenes":[{"id":"M01","start_frame":0,"end_frame_exclusive":30,
			"viewpoint":{"location":"hall","side":"west","size":"wide","camera":{"start":[0,0]}}}]}`,
		"plan/schemes.json": `{"schema_version":1,"schemes":[{"id":"hall","location":"hall","title":"Зал","objects":[
			{"id":"table","name":"Стол","shape":{"type":"rect","size":[2,1]}}
		]}]}`,
		"source/manifest.json": `{}`,
	}
	for relative, data := range files {
		path := filepath.Join(project, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	context, err := ReadContext(project, "M01", "")
	if err != nil {
		t.Fatal(err)
	}
	note := dynvalue.ToString(dynvalue.Get(context.Frame, "note"))
	if !strings.Contains(note, "объект table: нужен центр") || dynvalue.Get(context.Frame, "start") != nil || dynvalue.Get(context.Frame, "end") != nil ||
		context.LocationScheme != nil || context.Scheme != nil {
		t.Fatalf("ожидалась только диагностика геометрии, получен кадр %s и схема %v",
			dynvalue.Stringify(context.Frame), context.LocationScheme)
	}
}
