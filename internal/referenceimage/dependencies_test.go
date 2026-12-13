package referenceimage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/assetpackage"
	"songframe/internal/sourceedit"
	"songframe/internal/toolrt"
)

// requireRetainedImage различает производственную зависимость и запреты самой формы
// или кастинга. Пользователю нужен точный адрес исходника даже при смене кода в форме.
func requireRetainedImage(t *testing.T, saver SourceSaver, root string, input sourceedit.Input) {
	t.Helper()
	err := refusedSourceSave(t, saver, root, input, nil)
	var used *retainedImageError
	if !errors.As(err, &used) || used.id != "mira" || used.path != "heroes/mira.png" {
		t.Fatalf("ожидалась зависимость от прежнего кода и файла: %v", err)
	}
	if err.Error() != used.Error() || !strings.Contains(err.Error(), "source/"+used.path) {
		t.Fatalf("в отказе потерян адрес изображения: %v", err)
	}
}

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
	clearSelection := func() {
		cast := readJSON(t, castPath)
		for _, item := range cast["entities"].([]any) {
			if item.(map[string]any)["id"] == "mira" {
				item.(map[string]any)["images"] = []any{}
			}
		}
		dependencyJSON(t, castPath, cast)
	}
	clearSelection()
	old := filepath.Join(root, "source", "heroes", "mira.png")
	original, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	saver := testSourceSaver(t)
	input := sourceedit.Input{References: []sourceedit.ReferenceInput{}}
	// Зависимость имеет приоритет и при других препятствиях: выбранных изображениях
	// соседей, пустом списке видов или недопустимом коде.
	requireRetainedImage(t, saver, root, input)
	if _, err := assetpackage.ValidatePackage(manifest, "M01", root); err != nil {
		t.Fatalf("комплект после отказа: %v", err)
	}
	input.References = dependencyReferences(t, root)
	input.References[0].Files = nil
	requireRetainedImage(t, saver, root, input)
	input.References = dependencyReferences(t, root)
	input.References[0].ID = "other-reference"
	requireRetainedImage(t, saver, root, input)

	// Новый файл намеренно отличается: сравнение проверяет байты, а не только наличие пути.
	incoming := filepath.Join(t.TempDir(), "new.png")
	added := append(bytes.Clone(original), 1)
	if err := os.WriteFile(incoming, added, 0600); err != nil {
		t.Fatal(err)
	}
	input.References = dependencyReferences(t, root)
	input.References[0].Files = append(input.References[0].Files, sourceedit.FileInput{SourcePath: &incoming})
	if result, err := saver.SaveSources(context.Background(), root, input, ""); err != nil || len(result) == 0 || saver.Journal.Pending(root) {
		t.Fatalf("добавление вида не завершено: %v", err)
	}
	if data, err := os.ReadFile(old); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("оригинал затёрт: %v", err)
	}
	if _, err := assetpackage.ValidatePackage(manifest, "M01", root); err != nil {
		t.Fatalf("комплект после повторного имени: %v", err)
	}
	refs := dependencyReferences(t, root)
	if len(refs) == 0 || refs[0].ID != "mira" || len(refs[0].Files) != 2 || *refs[0].Files[0].ExistingPath != "heroes/mira.png" {
		t.Fatal("в описи не сохранился исходный вид")
	}
	next := *refs[0].Files[1].ExistingPath
	if data, err := os.ReadFile(filepath.Join(root, "source", filepath.FromSlash(next))); err != nil || !bytes.Equal(data, added) {
		t.Fatalf("новый вид не записан отдельно: %v", err)
	}

	// Снимаем и новый выбор, чтобы удаление строки не блокировал кастинг.
	// Во всех трёх случаях сама форма корректна, остальные референсы остаются.
	if images := entityImages(readJSON(t, castPath))["mira"]; !reflect.DeepEqual(images, []any{next}) {
		t.Fatalf("выбор после добавления вида: %v", images)
	}
	clearSelection()
	withoutOriginal, renamed := refs[0], refs[0]
	withoutOriginal.Files = withoutOriginal.Files[1:]
	renamed.ID = "other_reference"
	for _, test := range []struct {
		name string
		refs []sourceedit.ReferenceInput
	}{
		{"удалить строку", refs[1:]},
		{"удалить вид", append([]sourceedit.ReferenceInput{withoutOriginal}, refs[1:]...)},
		{"сменить код", append([]sourceedit.ReferenceInput{renamed}, refs[1:]...)},
	} {
		t.Run(test.name, func(t *testing.T) {
			form := sourceedit.Input{References: test.refs}
			if problems, err := sourceedit.Validate(root, form); err != nil || len(problems) != 0 {
				t.Fatalf("недопустимая форма: %v, %v", problems, err)
			}
			requireRetainedImage(t, saver, root, form)
		})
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
			image := filepath.Join(root, "source", "heroes", "mira.png")
			original, err := os.ReadFile(image)
			if err != nil {
				t.Fatal(err)
			}
			saver := testSourceSaver(t)
			requireRetainedImage(t, saver, root, input)
			if data, err := os.ReadFile(image); err != nil || !bytes.Equal(data, original) {
				t.Fatalf("вход попытки утрачен: %v", err)
			}
			if err := os.WriteFile(owned, []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
			err = refusedSourceSave(t, saver, root, input, nil)
			relative, pathErr := filepath.Rel(root, owned)
			if pathErr != nil || !toolrt.Is(err, toolrt.JSONDecodeError) || !strings.Contains(err.Error(), filepath.ToSlash(relative)) {
				t.Fatalf("ожидалась ошибка разбора документа владельца: %v", err)
			}
			// Без владельца та же форма должна удалить файл и строку описи.
			if err := os.Remove(owned); err != nil {
				t.Fatal(err)
			}
			if _, err := saver.SaveSources(context.Background(), root, input, ""); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(image); !errors.Is(err, os.ErrNotExist) ||
				len(dependencyReferences(t, root)) != 0 || saver.Journal.Pending(root) {
				t.Fatal("после снятия зависимости удаление не завершилось")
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
