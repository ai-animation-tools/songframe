package productionworkflow

import (
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
)

// TestReferenceEntities — каждое изображение сущности кастинга плана подписывается её ID, именем
// и видом по пути от проекта; сущность без ID и не-строковые пути пропускаются.
func TestReferenceEntities(t *testing.T) {
	value, err := dynvalue.Parse([]byte(`[
	  {"id":"world","kind":"world","name":"Мир"},
	  {"id":"pekarnya","kind":"location","name":"Пекарня","images":["locations/pekarnya.png"]},
	  {"id":"fedor","kind":"character","name":"Фёдор","images":["heroes/fedor.png","heroes/fedor-2.png",7]},
	  {"kind":"prop","name":"Без ID","images":["props/x.png"]}]`))
	if err != nil {
		t.Fatal(err)
	}
	got := referenceEntities(value.(*dynvalue.Array))
	want := map[string]mediaapi.ReferenceEntity{
		"source/locations/pekarnya.png": {ID: "pekarnya", Name: "Пекарня", Kind: "location"},
		"source/heroes/fedor.png":          {ID: "fedor", Name: "Фёдор", Kind: "character"},
		"source/heroes/fedor-2.png":        {ID: "fedor", Name: "Фёдор", Kind: "character"},
	}
	if len(got) != len(want) {
		t.Fatalf("подписи %v", got)
	}
	for path, entity := range want {
		if got[path] != entity {
			t.Fatalf("%s: %+v, ожидалось %+v", path, got[path], entity)
		}
	}
	if len(referenceEntities(nil)) != 0 {
		t.Fatal("без кастинга подписей нет")
	}
}
