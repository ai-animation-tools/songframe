package buildanimatic

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/animaticfresh"
	"songframe/internal/dynvalue"
	"songframe/internal/exportbundle"
	"songframe/internal/golden"
	"songframe/internal/sceneviews"
)

// earlyProject готовит три плана с одинаковой камерой. В последнем
// состояние героя меняется за кадром. Изображения выбираются независимо.
func earlyProject(t *testing.T, root, name string, portrait, luggage bool) {
	t.Helper()
	person := map[string]any{"id": "lev", "kind": "hero", "name": name, "initial_state": map[string]string{"position": "в коридоре"}}
	bag := map[string]any{"id": "bag", "kind": "prop", "name": "Чемодан", "initial_state": map[string]string{}}
	references := map[string]any{}
	for _, entry := range []struct {
		selected bool
		entity   map[string]any
		file     string
	}{
		{portrait, person, "heroes/lev.png"},
		{luggage, bag, "props/bag.png"},
	} {
		if entry.selected {
			entry.entity["images"] = []string{entry.file}
			references[entry.entity["id"].(string)] = map[string]any{"name": entry.entity["name"], "path": "source/" + entry.file}
		}
	}
	materialJSON(t, filepath.Join(root, "plan/cast.json"), map[string]any{"schema_version": 1, "properties": map[string]any{}, "entities": []any{person, bag}})
	scenes := []any{}
	for index, id := range []string{"lev", "bag", ""} {
		visible := []string{}
		changes := map[string]any{}
		if id != "" {
			visible = append(visible, id)
		} else {
			changes["after"] = map[string]any{"lev": map[string]string{"position": "за дверью"}}
		}
		title := []string{"У двери", "Багаж", "Пустой коридор"}[index]
		scenes = append(scenes, map[string]any{
			"id": []string{"M01", "M02", "M03"}[index], "title": title, "original": title, "sequence": "intro",
			"start_frame": []int{0, 12, 18}[index], "end_frame_exclusive": []int{12, 18, 24}[index],
			"camera": "Общий план", "action": []string{"Человек останавливается.", "Чемодан стоит у двери.", "В пустом коридоре слышен голос за дверью."}[index],
			"continuity": "Свет не меняется.", "references": visible, "card": map[string]string{"primary_reference": id}, "state_from": nil, "state_changes": changes,
		})
	}
	materialJSON(t, filepath.Join(root, "plan/scenes.json"), map[string]any{
		"schema_version": 1, "fps": 30, "audio": map[string]string{"path": "source/track.mp3", "end_seconds": "0.8"},
		"visual_direction": "Мягкий свет.", "references": references, "sequences": []any{map[string]string{"id": "intro", "title": "Вступление", "direction": ""}}, "scenes": scenes,
	})
}

// TestEarlyCards проверяет реальные карточки и сборку при частичном наборе
// изображений. Удаление выбранного файла не превращает план в текстовый.
func TestEarlyCards(t *testing.T) {
	publicationState(t)
	root := baseProject(t)
	if err := os.Rename(filepath.Join(root, "assets/shots/M01"), filepath.Join(root, "stored")); err != nil {
		t.Fatal(err)
	}
	path := func(rel string) string { return filepath.Join(root, rel) }
	update := func(name string, portrait, bag bool) [3][]byte {
		t.Helper()
		earlyProject(t, root, name, portrait, bag)
		if _, err := sceneviews.Update(root, false); err != nil {
			t.Fatal(err)
		}
		var cards [3][]byte
		for i, id := range []string{"M01", "M02", "M03"} {
			cards[i] = readFile(t, path("plan/animatic/cards/"+id+".png"))
		}
		return cards
	}
	empty := update("Лев", false, false)
	renamed := update("Лев Николаевич", false, false)
	bag := path("source/props/bag.png")
	writeFile(t, bag, string(readFile(t, path("source/pier.png"))))
	partial := update("Лев Николаевич", false, true)
	checkChange := func(before, after [3][]byte, shot int) {
		t.Helper()
		for i := range before {
			if changed := !bytes.Equal(before[i], after[i]); changed != (i+1 == shot) {
				t.Fatalf("ожидали изменение только M%02d, для M%02d изменение %t", shot, i+1, changed)
			}
		}
	}
	checkChange(empty, renamed, 1)
	checkChange(renamed, partial, 2)
	build := func() {
		t.Helper()
		if result := Run(t.Context(), root, nil); result.Code != 0 {
			t.Fatal(result)
		}
	}
	fresh := func(want bool) {
		t.Helper()
		manifest, ok := dynvalue.ReadJSONFile(path("plan/animatic/latest/manifest.json"))
		if !ok {
			t.Fatal("нет манифеста сборки")
		}
		if got, err := animaticfresh.Fresh(root, manifest.(*dynvalue.Object)); err != nil || got != want {
			t.Fatalf("актуальность %t вместо %t: %v", got, want, err)
		}
	}
	build()
	fresh(true)
	export := func(want bool) {
		t.Helper()
		target := t.TempDir()
		result := exportbundle.Run(t.Context(), root, []string{"--out", target, "--copy"})
		if (result.Code == 0) != want {
			t.Fatalf("экспорт: %v", result)
		}
		if !want {
			if files, err := os.ReadDir(target); err != nil || len(files) != 0 {
				t.Fatal("после отказа остались файлы", files, err)
			}
			return
		}
		for _, rel := range []string{"source/props/bag.png", "plan/animatic/cards/M01.png", "plan/animatic/cards/M02.png", "plan/animatic/cards/M03.png"} {
			if !bytes.Equal(readFile(t, path(rel)), readFile(t, filepath.Join(target, "media", rel))) {
				t.Fatalf("ошибка экспорта %s", rel)
			}
		}
	}
	export(true)
	portrait := path("source/heroes/lev.png")
	writeFile(t, portrait, string(golden.ReadFile(t, "animatic-cards", "project/source/tall.png")))
	full := update("Лев Николаевич", true, true)
	fresh(false)
	checkChange(partial, full, 1)
	writeFile(t, bag, string(golden.ReadFile(t, "animatic-cards", "project/source/wide.png")))
	replaced := update("Лев Николаевич", true, true)
	checkChange(full, replaced, 2)
	build()
	fresh(true)
	if err := os.Remove(bag); err != nil {
		t.Fatal(err)
	}
	golden.ExpectUnchanged(t, root)
	fresh(false)
	export(false)
	if _, err := sceneviews.Update(root, false); err == nil {
		t.Fatal("потерян выбранный файл")
	}
	if result := Run(t.Context(), root, nil); result.Code == 0 {
		t.Fatal("сборка без выбранного файла прошла")
	}
}
