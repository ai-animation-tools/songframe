package shotstatus

// WaitReasons — причины ожидания при доработке пакета (ключи waitLabels) в фиксированном порядке.
// Порядок виден пользователю: shot_workflow перечисляет причины в тексте ошибки через «, », а
// разбор аргументов (toolrt.ArgParser) — в choices (по алфавиту).
var WaitReasons = []string{"user_saved", "insufficient_balance", "cost_or_balance_unknown"}

// StageLabel — подпись этапа workflow.json для таблиц shot_workflow
// и shot_status; false — этап без подписи.
func StageLabel(stage string) (string, bool) {
	label, ok := stageLabels[stage]
	return label, ok
}

// WaitLabel — подпись причины ожидания при доработке пакета.
func WaitLabel(reason string) (string, bool) {
	label, ok := waitLabels[reason]
	return label, ok
}

// RequestQuestion задаёт одну подпись для нового и сохранённого вопроса об отправке.
func RequestQuestion(stage string) string {
	switch stage {
	case "request_choice", "ready":
		return "Отправить запрос?"
	case "image_request_choice":
		return "Отправить запрос изображения?"
	}
	return ""
}
