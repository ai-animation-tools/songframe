package scenescaffold

import (
	"strings"
	"testing"

	"songframe/internal/toolrt"
)

// TestScaffoldFrameWindows отказывает по полю части до построения непригодного реестра.
// Для обычной основы весь каркас строится без файлов, медиа и внешних процессов.
func TestScaffoldFrameWindows(t *testing.T) {
	for _, tc := range []struct {
		name, parts string
		bad         bool
	}{
		{"обычные", `[{"id":"a","title":"Часть","start":0,"end":2}]`, false},
		{"первый кадр", `[{"id":"a","title":"Часть","start":0.04,"end":2}]`, true},
		{"пустое окно", `[{"id":"a","title":"Часть","start":0,"end":1},{"id":"b","title":"Часть","start":1,"end":1.001},{"id":"c","title":"Часть","start":1.001,"end":2}]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := toolrt.LoadsJSON(`{"schema_version":1,"logline":"Синтетика","sequences":` + tc.parts + `}`)
			if err != nil {
				t.Fatal(err)
			}
			cast, parseErr := toolrt.LoadsJSON(`{"entities":[{"id":"world","name":"Мир","images":["test.png"]}]}`)
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			_, err = BuildScenes(doc, toolrt.NewDict(), nil, cast.(*toolrt.Dict), 2, nil, 25)
			if tc.bad {
				if err == nil || !strings.Contains(err.Error(), "исправьте пол") {
					t.Fatalf("нет адресной ошибки: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}
