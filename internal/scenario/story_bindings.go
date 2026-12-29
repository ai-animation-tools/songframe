package scenario

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"songframe/internal/dynvalue"
)

// NeedRename — решение автора перенести назначения удалённой строки
// на новую строку этого же эпизода. В самом сюжете хранится только итог.
type NeedRename struct {
	EpisodeID string `json:"episodeId"`
	From      string `json:"from"`
	To        string `json:"to"`
}

// BindingSets проверяет адреса по сюжету и возвращает независимую копию
// с устойчивым порядком кодов для сравнения и записи. Пустой выбор допустим
// до утверждения. Существование карточек проверяет владелец кастинга.
func BindingSets(story any) (*dynvalue.Object, error) {
	links, ok := dynvalue.AsObject(dynvalue.Get(story, "bindings"))
	if !ok {
		return nil, errors.New("story.bindings: укажите связи требований с карточками по эпизодам")
	}
	episodes := storyItemsByID(dynvalue.GetPath(story, "outline", "episodes"))
	result := dynvalue.NewObject()
	for _, ep := range links.Keys() {
		rows, ok := dynvalue.AsObject(links.Value(ep))
		if !ok || episodes[ep] == nil {
			return nil, fmt.Errorf("story.bindings: проверьте эпизод «%s» и его требования", ep)
		}
		needs, _ := dynvalue.AsArray(dynvalue.Get(episodes[ep], "needs"))
		selection := dynvalue.NewObject()
		for _, need := range rows.Keys() {
			if !slices.Contains(needs, any(need)) || dynvalue.Trim(need) == "" {
				return nil, fmt.Errorf("В эпизоде «%s» нет требования «%s».", ep, need)
			}
			ids, ok := dynvalue.AsArray(rows.Value(need))
			if !ok || slices.ContainsFunc(ids, func(v any) bool {
				id, ok := v.(string)
				return !ok || dynvalue.Trim(id) == ""
			}) {
				return nil, fmt.Errorf("Эпизод «%s», требование «%s». Нужен список кодов карточек.", ep, need)
			}
			sorted := slices.Clone(ids)
			slices.SortFunc(sorted, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
			selection.Set(need, &dynvalue.Array{Items: slices.Compact(sorted)})
		}
		result.Set(ep, selection)
	}
	return result, nil
}

// carryBindings не угадывает смысл замен по позиции строки. Проверка
// выбранных переносов исключает перезапись существующего назначения.
func carryBindings(before any, next *dynvalue.Object, renames []NeedRename) error {
	old, ok := dynvalue.AsObject(dynvalue.Get(before, "bindings"))
	if !ok {
		if len(renames) != 0 {
			return errors.New("В сюжете нет назначений для переноса.")
		}
		return nil
	}
	episodes := storyItemsByID(dynvalue.GetPath(next, "outline", "episodes"))
	links := dynvalue.NewObject()
	for _, ep := range old.Keys() {
		if episodes[ep] == nil {
			continue
		}
		rows, _ := dynvalue.AsObject(old.Value(ep))
		needs, _ := dynvalue.AsArray(dynvalue.Get(episodes[ep], "needs"))
		kept := dynvalue.NewObject()
		for _, need := range rows.Keys() {
			if slices.Contains(needs, any(need)) {
				kept.Set(need, rows.Value(need))
			}
		}
		links.Set(ep, kept)
	}
	if len(renames) > 0 {
		previous := storyItemsByID(dynvalue.GetPath(before, "outline", "episodes"))
		for i, rename := range renames {
			ep := rename.EpisodeID
			rows, ok := dynvalue.AsObject(links.Value(ep))
			from := dynvalue.GetPath(old, ep, rename.From)
			needs, _ := dynvalue.AsArray(dynvalue.Get(previous[ep], "needs"))
			reused := slices.ContainsFunc(renames[:i], func(r NeedRename) bool { return r.EpisodeID == ep && r.From == rename.From })
			if !ok || from == dynvalue.Undefined || rows.Has(rename.From) || rows.Has(rename.To) || slices.Contains(needs, any(rename.To)) || reused {
				return fmt.Errorf("Эпизод «%s». Проверьте перенос назначений с «%s» на «%s».", ep, rename.From, rename.To)
			}
			rows.Set(rename.To, from)
		}
	}
	next.Set("bindings", links)
	_, err := BindingSets(next)
	return err
}
