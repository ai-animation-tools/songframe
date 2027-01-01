package productionworkflow

import (
	"encoding/json"
	"errors"
	"slices"

	"songframe/internal/dynvalue"
	"songframe/internal/production"
)

// RetryInput хранит исходный выбор последнего текстового запуска рядом с предложением.
// Контекст проекта, плана и пакета берётся из открытой панели; отсутствие параметра сохраняет
// обычные правила Start. Указатель Looks различает отсутствие выбора и явно пустой список.
type RetryInput struct {
	Sheet         *production.Sheet `json:"sheet,omitempty"`
	Action        string            `json:"action"`
	Note          *string           `json:"note,omitempty"`
	Stage         *string           `json:"stage,omitempty"`
	Keyframes     *int              `json:"keyframes,omitempty"`
	Looks         *[]string         `json:"looks,omitempty"`
	Method        string            `json:"method,omitempty"`
	ShootingModel string            `json:"shootingModel,omitempty"`
}

// cloneStartInput отделяет параметры запуска от указателей и списка вызывающей стороны до
// первого ожидания. Подготовка и сохранённый повтор используют один и тот же исходный выбор.
func cloneStartInput(input StartInput) StartInput {
	if input.Note != nil {
		value := *input.Note
		input.Note = &value
	}
	if input.Stage != nil {
		value := *input.Stage
		input.Stage = &value
	}
	if input.Keyframes != nil {
		value := *input.Keyframes
		input.Keyframes = &value
	}
	input.Looks = slices.Clone(input.Looks)
	return input
}

// retryTree сохраняет только исходные параметры StartInput, без вычисленного этапа,
// наследованного числа опор и путей проекта. Необязательные значения не дополняются по умолчанию.
func retryTree(input StartInput) *dynvalue.Object {
	tree := dynvalue.NewObject()
	tree.Set("action", input.Action)
	if input.Note != nil {
		tree.Set("note", *input.Note)
	}
	if input.Stage != nil {
		tree.Set("stage", *input.Stage)
	}
	if input.Keyframes != nil {
		tree.Set("keyframes", float64(*input.Keyframes))
	}
	if input.Looks != nil {
		looks := make([]any, len(input.Looks))
		for index, look := range input.Looks {
			looks[index] = look
		}
		tree.Set("looks", &dynvalue.Array{Items: looks})
	}
	if input.Method != "" {
		tree.Set("method", input.Method)
	}
	if model := dynvalue.Trim(input.ShootingModel); model != "" {
		tree.Set("shootingModel", model)
	}
	return tree
}

// Retry читает необязательные параметры без изменения исходного дерева: неизвестные поля
// записи переживают обновление статуса. Отсутствие поля означает старую запись; повреждённое
// присутствующее поле возвращает ошибку, чтобы интерфейс не запустил повтор с другим выбором.
func (s *Stored) Retry() (*RetryInput, error) {
	raw := s.Tree.Value("retry")
	if raw == dynvalue.Undefined {
		return nil, nil
	}
	value, ok := raw.(*dynvalue.Object)
	if !ok {
		return nil, errors.New(textRetryParametersInvalid)
	}
	// null не равен отсутствующему ключу. encoding/json принимает null для строковых указателей
	// и элементов []string, поэтому проверяем эту границу до декодирования DTO.
	for _, key := range []string{"note", "stage", "method"} {
		if field := value.Value(key); field != dynvalue.Undefined {
			if _, ok := field.(string); !ok {
				return nil, errors.New(textRetryParametersInvalid)
			}
		}
	}
	if value := value.Value("shootingModel"); value != dynvalue.Undefined && !isText(value) {
		return nil, errors.New(textRetryParametersInvalid)
	}
	if field := value.Value("keyframes"); field != dynvalue.Undefined && !dynvalue.IsInteger(field) {
		return nil, errors.New(textRetryParametersInvalid)
	}
	if field := value.Value("looks"); field != dynvalue.Undefined {
		looks, ok := dynvalue.AsArray(field)
		if !ok {
			return nil, errors.New(textRetryParametersInvalid)
		}
		for _, look := range looks {
			if _, ok := look.(string); !ok {
				return nil, errors.New(textRetryParametersInvalid)
			}
		}
	}
	if method := value.Value("method"); method != dynvalue.Undefined && method != "keyframes" && method != "references" && method != methodSheet {
		return nil, errors.New(textRetryParametersInvalid)
	}
	var retry RetryInput
	if err := json.Unmarshal(dynvalue.Raw(value), &retry); err != nil ||
		!slices.Contains([]string{"prepare", "continue", "revise"}, retry.Action) ||
		(retry.Stage != nil && !slices.Contains([]string{"description", "prompt"}, *retry.Stage)) {
		return nil, errors.New(textRetryParametersInvalid)
	}
	return &retry, nil
}
