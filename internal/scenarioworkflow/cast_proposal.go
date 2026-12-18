package scenarioworkflow

import (
	"errors"
	"fmt"
	"slices"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
)

// proposalScaffold берёт материалы на момент отправки даже для устаревшего
// ответа. Просмотр не должен подставить в карточку новые файлы из описи.
func proposalScaffold(stored *dynvalue.Object, pass string) any {
	if pass == "cast" {
		return stored.Value("castReferences")
	}
	return nullable(stored.Value("scaffold"))
}

// castLinks отличает участвующие в сюжете сущности от всего архива карточек.
func castLinks(scenes any) (map[string]bool, error) {
	links, ok := dynvalue.AsObject(dynvalue.GetPath(scenes, "story", "bindings"))
	if !ok {
		return nil, errors.New("Укажите соответствия требований сюжета и карточек.")
	}
	needs := map[string]bool{}
	for _, ep := range arrayItems(dynvalue.GetPath(scenes, "story", "outline", "episodes")) {
		for _, need := range stringItems(dynvalue.Get(ep, "needs")) {
			needs[need] = true
		}
	}
	ids := map[string]bool{}
	for _, need := range links.Keys() {
		if !needs[need] {
			return nil, fmt.Errorf("В сюжете нет требования «%s».", need)
		}
		ids[optionalString(links.Value(need))] = true
	}
	return ids, nil
}

// castProposal не принимает документ целиком. Включение референса по ID
// сохраняет его имя, описание и набор видов из описи текущего проекта.
func castProposal(reply *dynvalue.Object, before Documents, refs any) (Documents, error) {
	invalid := errors.New(textProposalInvalidDocument)
	for _, key := range reply.Keys() {
		if !slices.Contains([]string{"pass", "bindings", "cards", "problems", "explanation"}, key) {
			return Documents{}, fmt.Errorf("Кастинг не может менять поле %q", key)
		}
	}
	if !dynvalue.IsArray(reply.Value("cards")) || !dynvalue.IsStringArray(reply.Value("problems")) || !isString(reply.Value("explanation")) {
		return Documents{}, invalid
	}
	links := reply.Value("bindings")
	scenes, err := scenario.WithBindings(before.Scenes, links)
	if err != nil {
		return Documents{}, err
	}
	used, err := castLinks(scenes)
	if err != nil {
		return Documents{}, err
	}
	selected := &dynvalue.Array{}
	linked := map[string]bool{}
	for _, ref := range arrayItems(refs) {
		id := optionalString(dynvalue.Get(ref, "id"))
		linked[id] = true
		if used[id] {
			selected.Items = append(selected.Items, ref)
		}
	}
	cards, err := castSeed(before.Cast, selected)
	if err != nil {
		return Documents{}, err
	}
	entities := castEntities(cards)
	list := cards.Value("entities").(*dynvalue.Array)
	seen := map[string]bool{}
	for _, item := range arrayItems(reply.Value("cards")) {
		patch, ok := dynvalue.AsObject(item)
		id := optionalString(dynvalue.Get(item, "id"))
		if !ok || id == "" || seen[id] || id != dynvalue.Trim(id) {
			return Documents{}, invalid
		}
		seen[id] = true
		card := entities[id]
		if !used[id] && (card == nil || card.Value("kind") != cast.WorldID) {
			return Documents{}, fmt.Errorf("Карточка «%s» не связана с эпизодом.", id)
		}
		if card == nil {
			card = dynvalue.NewObject()
			card.Set("id", id)
			card.Set("name", patch.Value("name"))
			card.Set("short_name", patch.Value("name"))
			card.Set("kind", patch.Value("kind"))
			card.Set("role", "")
			card.Set("appearance", "")
			card.Set("images", stringArray(nil))
			card.Set("initial_state", dynvalue.NewObject())
			list.Items = append(list.Items, card)
			entities[id] = card
		}
		if err := fillCard(card, patch, linked[id]); err != nil {
			return Documents{}, err
		}
	}
	cards, err = cast.Normalize(cards, cast.LoadDefaults())
	if err != nil {
		return Documents{}, err
	}
	for id := range used {
		if entities[id] == nil {
			return Documents{}, fmt.Errorf("Не найдена карточка «%s».", id)
		}
	}
	for _, item := range arrayItems(reply.Value("cards")) {
		id := optionalString(dynvalue.Get(item, "id"))
		if err := checkStateKeys(cards, entities[id], dynvalue.Get(item, "initial_state")); err != nil {
			return Documents{}, err
		}
	}
	return Documents{Cast: cards, Scenes: scenes, Treatment: before.Treatment}, nil
}

// fillCard разрешает повторить известное значение, но запрещает подмену
// даже одного свойства. Новые поля исходного документа остаются у автора.
func fillCard(card, patch *dynvalue.Object, linked bool) error {
	conflict := func(key string) error {
		return fmt.Errorf("Карточка «%s». Нельзя заменить %s.", card.Value("id"), key)
	}
	for _, key := range patch.Keys() {
		value := patch.Value(key)
		switch key {
		case "id", "kind", "name":
			if !isString(value) || card.Value(key) != value {
				return conflict(key)
			}
		case "role", "appearance":
			if !isString(value) {
				return conflict(key)
			}
			if card.Value(key) != value && (card.Value(key) != "" || key == "appearance" && linked) {
				return conflict(key)
			}
			card.Set(key, value)
		case "initial_state":
			state, ok := dynvalue.AsObject(value)
			if !ok {
				return conflict(key)
			}
			current, _ := dynvalue.AsObject(card.Value(key))
			for _, name := range state.Keys() {
				if !isString(state.Value(name)) || current.Has(name) && current.Value(name) != state.Value(name) {
					return conflict(name)
				}
				current.Set(name, state.Value(name))
			}
		default:
			return conflict(key)
		}
	}
	return nil
}

// checkStateKeys проверяет дополнения по словарю типа, включая пользовательские свойства.
func checkStateKeys(cards, card, state any) error {
	values, ok := dynvalue.AsObject(state)
	if !ok {
		return nil
	}
	props := arrayItems(dynvalue.GetPath(cards, "properties", optionalString(dynvalue.Get(card, "kind"))))
	for _, key := range values.Keys() {
		if !slices.ContainsFunc(props, func(prop any) bool { return dynvalue.Get(prop, "key") == key }) {
			return fmt.Errorf("Карточка «%s». В словаре нет свойства «%s».", dynvalue.Get(card, "id"), key)
		}
	}
	return nil
}
