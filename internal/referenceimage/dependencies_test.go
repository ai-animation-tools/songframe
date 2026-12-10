package referenceimage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/assetpackage"
	"songframe/internal/sourceedit"
)

// TestSourceRemovalKeepsProducedInput проверяет весь комплект root:source до и после
// отказа удаления. Дополнение тем же кодом получает другое имя и не портит оригинал.
func TestSourceRemovalKeepsProducedInput(t *testing.T) {
	root := caseByName(t, "check-assets", "source-image").BuildProject(t)
	manifest := filepath.Join(root, "assets", "shots", "M01", "manifest.json")
	if _, err := assetpackage.ValidatePackage(manifest, "M01", root); err != nil {
		t.Fatal(err)
	}
	// Снимаем выбор, как на «Кастинге», чтобы проверять файловую зависимость комплекта.
	castPath := filepath.Join(root, "plan", "cast.json")
	if _, err := os.Stat(castPath); err == nil {
		cast := readJSON(t, castPath)
		for _, item := range cast["entities"].([]any) {
			if item.(map[string]any)["id"] == "mira" {
				item.(map[string]any)["images"] = []any{}
			}
		}
		dependencyJSON(t, castPath, cast)
	}
	old := filepath.Join(root, "source", "heroes", "mira.png")
	original, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	saver := testSourceSaver(t)
	input := sourceedit.Input{References: []sourceedit.ReferenceInput{}}
	before := digest(t, root)
	if _, err := saver.SaveSources(context.Background(), root, input, ""); err == nil || !strings.Contains(err.Error(), "Нельзя удалить source/heroes/mira.png") {
		t.Fatalf("удаление используемого референса: %v", err)
	}
	if !reflect.DeepEqual(before, digest(t, root)) {
		t.Fatal("отказ изменил дерево")
	}
	if _, err := assetpackage.ValidatePackage(manifest, "M01", root); err != nil {
		t.Fatalf("комплект после удаления: %v", err)
	}
	// Отдельный вид защищён так же, даже если строка самого референса остаётся.
	input.References = dependencyReferences(t, root)
	input.References[0].Files = nil
	if _, err := saver.SaveSources(context.Background(), root, input, ""); err == nil || !strings.Contains(err.Error(), "Нельзя удалить") {
		t.Fatalf("удаление отдельного вида: %v", err)
	}
	if !reflect.DeepEqual(before, digest(t, root)) {
		t.Fatal("отказ отдельного вида изменил дерево")
	}
	// Передача того же адреса другой строке не разрешает удалить код используемого референса.
	input.References = dependencyReferences(t, root)
	input.References[0].ID = "other-reference"
	if _, err := saver.SaveSources(context.Background(), root, input, ""); err == nil || !strings.Contains(err.Error(), "Нельзя удалить") {
		t.Fatalf("удаление кода при сохранённом адресе: %v", err)
	}
	// Новый файл намеренно отличается: сравнение проверяет байты, а не только наличие пути.
	incoming := filepath.Join(t.TempDir(), "new.png")
	if err := os.WriteFile(incoming, append(append([]byte{}, original...), 1), 0600); err != nil {
		t.Fatal(err)
	}
	input.References = dependencyReferences(t, root)
	input.References[0].Files = append(input.References[0].Files, sourceedit.FileInput{SourcePath: &incoming})
	if _, err := saver.SaveSources(context.Background(), root, input, ""); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(old); err != nil || string(data) != string(original) {
		t.Fatalf("оригинал затёрт: %v", err)
	}
	if _, err := assetpackage.ValidatePackage(manifest, "M01", root); err != nil {
		t.Fatalf("комплект после повторного имени: %v", err)
	}
	refs := readJSON(t, filepath.Join(root, "source", "manifest.json"))["references"].([]any)
	file := refs[0].(map[string]any)["files"].([]any)[1].(map[string]any)
	if file["path"] == "heroes/mira.png" {
		t.Fatal("закреплённое имя выдано новому файлу")
	}
}

// TestSourceRemovalKeepsAttemptInputs проверяет рабочую и отложенную попытки независимо
// от текущих references сценария, а также отказ публикации при нечитаемом владельце.
func TestSourceRemovalKeepsAttemptInputs(t *testing.T) {
	for _, area := range []string{"plan/batches", "plan/awaiting", "assets/replaced", "keyframe-batches", "keyframe-awaiting"} {
		t.Run(area, func(t *testing.T) {
			item := caseByName(t, "sources-save-cast", "unchanged")
			root := item.CopyProject(t)
			input, _ := readInput(t, item)
			// Кастинг уже не использует удаляемое изображение.
			castPath := filepath.Join(root, "plan", "cast.json")
			document := readJSON(t, castPath)
			for _, entity := range document["entities"].([]any) {
				entity.(map[string]any)["images"] = []any{}
			}
			dependencyJSON(t, castPath, document)
			input.References = []sourceedit.ReferenceInput{}
			base := area
			keyframes := strings.HasPrefix(area, "keyframe-")
			if keyframes {
				base = "plan/" + strings.TrimPrefix(area, "keyframe-")
			}
			owned := filepath.Join(root, filepath.FromSlash(base), "M07-old", "workflow.json")
			if area == "assets/replaced" {
				owned = filepath.Join(filepath.Dir(owned), "manifest.json")
			}
			if keyframes {
				owned = filepath.Join(filepath.Dir(owned), "keyframe-prompts.json")
				dependencyJSON(t, owned, []any{map[string]any{"id": "K01", "referencePaths": []any{"source/heroes/mira.png"}}})
			} else {
				dependencyJSON(t, owned, map[string]any{"inputs": []any{map[string]any{"root": "source", "path": "heroes/mira.png", "sha256": strings.Repeat("a", 64)}}})
			}
			original, err := os.ReadFile(filepath.Join(root, "source", "heroes", "mira.png"))
			if err != nil {
				t.Fatal(err)
			}
			beforeRemoval := digest(t, root)
			if _, err := testSourceSaver(t).SaveSources(context.Background(), root, input, ""); err == nil || !strings.Contains(err.Error(), "Нельзя удалить") {
				t.Fatalf("удаление входа попытки: %v", err)
			}
			if !reflect.DeepEqual(beforeRemoval, digest(t, root)) {
				t.Fatal("отказ удаления изменил дерево")
			}
			if data, err := os.ReadFile(filepath.Join(root, "source", "heroes", "mira.png")); err != nil || string(data) != string(original) {
				t.Fatalf("вход попытки удалён: %v", err)
			}
			if err := os.WriteFile(owned, []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
			before := digest(t, root)
			if _, err := testSourceSaver(t).SaveSources(context.Background(), root, input, ""); err == nil {
				t.Fatal("повреждённые зависимости проигнорированы")
			}
			if !reflect.DeepEqual(before, digest(t, root)) {
				t.Fatal("отказ изменил дерево")
			}
		})
	}
}

// TestSourceDependencyAppearsDuringPreparation не даёт опубликовать очистку по старому графу.
func TestSourceDependencyAppearsDuringPreparation(t *testing.T) {
	item := caseByName(t, "sources-save-cast", "unchanged")
	root := item.CopyProject(t)
	input, _ := readInput(t, item)
	saved := beforeSourcePublish
	defer func() { beforeSourcePublish = saved }()
	beforeSourcePublish = func(string) error {
		dependencyJSON(t, filepath.Join(root, "plan", "awaiting", "M07", "request.json"), map[string]any{"inputs": []any{map[string]any{"root": "source", "path": "heroes/mira.png"}}})
		return nil
	}
	sourceBefore := digest(t, filepath.Join(root, "source"))
	if _, err := testSourceSaver(t).SaveSources(context.Background(), root, input, ""); err == nil {
		t.Fatal("поздняя зависимость не остановила публикацию")
	}
	if !reflect.DeepEqual(sourceBefore, digest(t, filepath.Join(root, "source"))) {
		t.Fatal("отказ изменил исходники")
	}
}

// dependencyJSON пишет синтетический документ владельца зависимости без внешних исполнителей.
func dependencyJSON(t *testing.T, name string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
}

// dependencyReferences строит заполненную форму по синтетической описи, оставляя выбранные файлы.
func dependencyReferences(t *testing.T, root string) []sourceedit.ReferenceInput {
	t.Helper()
	manifest := readJSON(t, filepath.Join(root, "source", "manifest.json"))
	result := []sourceedit.ReferenceInput{}
	for _, item := range manifest["references"].([]any) {
		ref := item.(map[string]any)
		row := sourceedit.ReferenceInput{ID: ref["id"].(string), Kind: ref["kind"].(string), Name: ref["name"].(string)}
		for _, value := range ref["files"].([]any) {
			name := value.(map[string]any)["path"].(string)
			row.Files = append(row.Files, sourceedit.FileInput{ExistingPath: &name})
		}
		result = append(result, row)
	}
	return result
}
