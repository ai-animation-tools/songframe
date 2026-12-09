package providers

import (
	"encoding/json"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediaproviders"
)

// FixedParameter — параметр запроса, который пользователь не выбирает: его задают промпт и
// модель, проект (разрешение, пропорции, у видео — длительность по плану), число результатов,
// серия изображений (приложение её выключает) или обязательное значение провайдера. Имена
// сравниваются без подчёркиваний и регистра, синонимы провайдера — по правилам rules.
func FixedParameter(rules mediaapi.RequestRules, kind, name string) bool {
	names := append([]string{"prompt", "model", "resolution", "aspect_ratio"}, rules.OutputCount...)
	if kind == mediaproviders.Video {
		names = append(names, "duration")
	}
	if kind == mediaproviders.Image && rules.Image.Series != nil {
		names = append(names, rules.Image.Series.Names...)
	}
	for _, alias := range rules.Aliases[kind] {
		names = append(names, alias.Names...)
	}
	for _, rule := range rules.Enforced {
		names = append(names, rule.Name)
	}
	plain := PlainParameterName(name)
	for _, entry := range names {
		if PlainParameterName(entry) == plain {
			return true
		}
	}
	return false
}

// PlainParameterName — имя параметра без подчёркиваний и регистра: snake_case и camelCase одного
// параметра совпадают (как ArgumentName).
func PlainParameterName(name string) string {
	return strings.ToLower(strings.ReplaceAll(name, "_", ""))
}

// Choices — выбираемые пользователем параметры модели по её объявлениям arguments: параметры с
// непустым перечнем допустимых значений, кроме FixedParameter, в порядке объявления. Их
// показывают настройки изображений проекта и окно изменения запроса видео; повреждённое
// объявление — выбирать нечего.
func Choices(rules mediaapi.RequestRules, kind string, arguments json.RawMessage) []mediaapi.Choice {
	result := []mediaapi.Choice{}
	parsed, err := dynvalue.Parse(arguments)
	object, ok := parsed.(*dynvalue.Object)
	if err != nil || !ok {
		return result
	}
	for _, name := range object.Keys() {
		declaration := object.Value(name)
		allowed, ok := dynvalue.AsArray(dynvalue.Get(declaration, "allowed"))
		if !ok || len(allowed) == 0 || FixedParameter(rules, kind, name) {
			continue
		}
		values := make([]any, len(allowed))
		for index, entry := range allowed {
			values[index] = TypedValue(entry)
		}
		choice := mediaapi.Choice{Name: name, Values: values}
		if value := dynvalue.Get(declaration, "default"); !dynvalue.IsNullish(value) {
			choice.Default = TypedValue(value)
		}
		result = append(result, choice)
	}
	return result
}

// TypedValue — значение объявления как JSON-значение: "true" → true, "5" → 5, иначе строка.
// Так значение совпадает с тем, что пишется в запрос.
func TypedValue(entry any) any {
	text := dynvalue.ToString(entry)
	var value any
	if err := json.Unmarshal([]byte(text), &value); err == nil {
		switch value.(type) {
		case bool, float64:
			return value
		}
	}
	return text
}
