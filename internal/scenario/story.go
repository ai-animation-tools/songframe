package scenario

import (
	"errors"
	"fmt"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfile"
)

// StoryOf проверяет только структуру сюжета. Его отсутствие допустимо в старых
// проектах. Ошибка этого раздела не меняет готовность уже снятых планов.
func StoryOf(scenes any) (*dynvalue.Object, error) {
	value := dynvalue.Get(scenes, "story")
	if value == dynvalue.Undefined {
		return nil, nil
	}
	story, ok := dynvalue.AsObject(value)
	if !ok {
		return nil, errors.New("story: ожидается объект")
	}
	if story.Has("logline") {
		return nil, errors.New("story.logline: логлайн хранится в корне сценария")
	}
	if story.Has("previousParts") {
		if err := checkStoryList(story.Value("previousParts"), "story.previousParts"); err != nil {
			return nil, err
		}
	}
	if story.Has("outline") {
		outline, ok := dynvalue.AsObject(story.Value("outline"))
		if !ok || outline.Has("logline") {
			return nil, errors.New("story.outline: ожидается сюжет без отдельного логлайна")
		}
		if _, ok := outline.Value("summary").(string); !ok || !dynvalue.IsStringArray(outline.Value("questions")) {
			return nil, errors.New("story.outline: ожидаются текст summary и список вопросов questions")
		}
		if err := checkStoryList(outline.Value("episodes"), "story.outline.episodes"); err != nil {
			return nil, err
		}
	}
	if story.Has("bindings") {
		if _, err := BindingSets(story); err != nil {
			return nil, err
		}
	}
	return story, nil
}

// checkStoryList проверяет устойчивые адреса в пределах одного списка.
// Порядок источников и эпизодов задаёт автор, повтор названия части допустим.
func checkStoryList(value any, path string) error {
	items, ok := dynvalue.AsArray(value)
	if !ok {
		return fmt.Errorf("%s: ожидается список", path)
	}
	seen := map[string]bool{}
	for index, item := range items {
		id, _ := dynvalue.Get(item, "id").(string)
		if dynvalue.Trim(id) == "" || seen[id] {
			return fmt.Errorf("%s[%d].id: нужен непустой уникальный код", path, index)
		}
		seen[id] = true
		if path == "story.outline.episodes" {
			_, music := dynvalue.Get(item, "music").(string)
			_, action := dynvalue.Get(item, "action").(string)
			if !music || !action || !dynvalue.IsStringArray(dynvalue.Get(item, "needs")) {
				return fmt.Errorf("%s[%d]: нужны тексты music, action и список требований needs", path, index)
			}
		} else {
			_, title := dynvalue.Get(item, "title").(string)
			snapshot := dynvalue.Get(item, "snapshot")
			_, text := snapshot.(string)
			if !title || (snapshot != dynvalue.Undefined && !text) {
				return fmt.Errorf("%s[%d]: ожидаются название title и необязательный код снимка snapshot", path, index)
			}
		}
	}
	return nil
}

// storyItemsByID переносит расширения за ключом, а не за позицией в списке.
func storyItemsByID(value any) map[string]any {
	old := map[string]any{}
	previous, _ := dynvalue.AsArray(value)
	for _, item := range previous {
		if id, ok := dynvalue.Get(item, "id").(string); ok {
			old[id] = item
		}
	}
	return old
}

// WithPreviousParts заменяет только упорядоченные ссылки. Пути выбранных
// папок остаются у вызывающего кода и не входят в переносимый документ.
func WithPreviousParts(scenes any, parts []PreviousPart, fps float64) (*dynvalue.Object, error) {
	old := storyItemsByID(dynvalue.GetPath(scenes, "story", "previousParts"))
	items := &dynvalue.Array{Items: make([]any, 0, len(parts))}
	for _, part := range parts {
		item := dynvalue.Spread(old[part.ID])
		item.Set("id", part.ID)
		item.Set("title", part.Title)
		if part.Snapshot != "" {
			item.Set("snapshot", part.Snapshot)
		} else {
			item.Delete("snapshot")
		}
		items.Items = append(items.Items, item)
	}
	return withStoryField(scenes, "previousParts", items, fps)
}

// PreviousPart хранит локальный для истории ключ источника и происхождение
// прочитанных материалов. До первого чтения снимка ещё нет.
type PreviousPart struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Snapshot string `json:"snapshot,omitempty"`
}

// WithOutline обновляет логлайн и сюжет. Назначения переносятся только
// внутри прежнего эпизода и только за совпавшей или явно переименованной строкой.
func WithOutline(scenes any, logline string, outline any, fps float64, renames ...NeedRename) (*dynvalue.Object, error) {
	result, err := withStoryField(scenes, "outline", outline, fps)
	if err != nil {
		return nil, err
	}
	result.Set("logline", logline)
	// В новой редакции агент возвращает известные поля. Расширения автора
	// сохраняются и у самого сюжета, и у оставшихся эпизодов.
	previous := dynvalue.GetPath(scenes, "story", "outline")
	if previous != dynvalue.Undefined {
		merged := mergeStoryObject(previous, outline)
		old := storyItemsByID(dynvalue.Get(previous, "episodes"))
		episodes, _ := dynvalue.AsArray(merged.Value("episodes"))
		items := &dynvalue.Array{Items: make([]any, len(episodes))}
		for i, episode := range episodes {
			id := dynvalue.Get(episode, "id").(string)
			items.Items[i] = mergeStoryObject(old[id], episode)
		}
		merged.Set("episodes", items)
		result.Value("story").(*dynvalue.Object).Set("outline", merged)
	}
	if err := carryBindings(dynvalue.Get(scenes, "story"), result.Value("story").(*dynvalue.Object), renames); err != nil {
		return nil, err
	}
	return result, nil
}

// mergeStoryObject сохраняет порядок и дополнительные поля проверенного объекта.
func mergeStoryObject(before, after any) *dynvalue.Object {
	result := dynvalue.Spread(before)
	for _, key := range after.(*dynvalue.Object).Keys() {
		result.Set(key, dynvalue.Get(after, key))
	}
	return result
}

// WithBindings связывает требования эпизодов с сущностями текущего кастинга.
func WithBindings(scenes any, bindings any) (*dynvalue.Object, error) {
	if dynvalue.GetPath(scenes, "story", "outline") == dynvalue.Undefined {
		return nil, errors.New("Для привязки кастинга нужен сюжет")
	}
	return withStoryField(scenes, "bindings", bindings, 0)
}

// withStoryField копирует лишь изменяемые уровни документа. Полная
// нормализация затронула бы ручные границы и тексты соседних частей.
func withStoryField(scenes any, key string, value any, fps float64) (*dynvalue.Object, error) {
	if value == dynvalue.Undefined {
		return nil, fmt.Errorf("story.%s: нет значения", key)
	}
	if scenes == nil {
		if !dynvalue.IsInteger(fps) || !projectfile.ValidFrameRate(int(fps)) {
			return nil, errors.New(projectfile.FrameRateInvalid)
		}
		empty := dynvalue.NewObject()
		empty.Set("logline", "")
		empty.Set("sequences", &dynvalue.Array{Items: []any{}})
		scenes = WithTreatment(nil, empty, fps)
	}
	story, err := StoryOf(scenes)
	if err != nil {
		return nil, err
	}
	next := dynvalue.NewObject()
	if story != nil {
		next = story.Clone()
	}
	next.Set(key, value)
	result := dynvalue.Spread(scenes)
	result.Set("story", next)
	// Новый перечень требований сначала проверяем отдельно от прежних
	// назначений. Их переносит WithOutline после слияния полей эпизодов.
	if key == "outline" {
		next.Delete("bindings")
	}
	if key == "bindings" {
		sets, err := BindingSets(next)
		if err != nil {
			return nil, err
		}
		next.Set(key, sets)
	} else if _, err := StoryOf(result); err != nil {
		return nil, err
	}
	return result, nil
}

// AwaitingDistribution отличает список предыдущих клипов и сюжет до первого предложения планов от
// неполного реестра. В этом состоянии числовые части ещё не требуются.
func AwaitingDistribution(scenes any) bool {
	parts, ok := dynvalue.AsArray(dynvalue.Get(scenes, "sequences"))
	shots, valid := dynvalue.AsArray(dynvalue.Get(scenes, "scenes"))
	if !ok || !valid || len(parts) != 0 || len(shots) != 0 {
		return false
	}
	fps, number := dynvalue.Get(scenes, "fps").(float64)
	_, line := dynvalue.Get(scenes, "logline").(string)
	if !line || !dynvalue.StrictEqual(dynvalue.Get(scenes, "schema_version"), 1.0) ||
		!number || !dynvalue.IsInteger(fps) || !projectfile.ValidFrameRate(int(fps)) {
		return false
	}
	story, err := StoryOf(scenes)
	return err == nil && story != nil && (story.Has("outline") || story.Has("previousParts"))
}
