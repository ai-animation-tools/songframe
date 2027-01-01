package productionworkflow

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"songframe/internal/agents"
	"songframe/internal/dynvalue"
)

// ShootingAdvice — состояние отдельной консультации. В интерфейс рекомендации
// передаём только проверенный ответ, а не произвольный вывод процесса.
type ShootingAdvice struct {
	JobID   string          `json:"jobId"`
	Status  string          `json:"status"`
	Message string          `json:"message"`
	Report  *ShootingReport `json:"report"`
}

// ShootingReport содержит ссылки на предложенные программой пары способа и модели.
// Отсутствие рекомендации допустимо, например когда для стыка не хватает материала.
type ShootingReport struct {
	OptionID    *string              `json:"optionId"`
	Keyframes   *int                 `json:"keyframes"`
	Reason      string               `json:"reason"`
	Warning     *string              `json:"warning"`
	Alternative *ShootingAlternative `json:"alternative"`
}

// ShootingAlternative — один другой способ или модель и причина его рассмотреть.
type ShootingAlternative struct {
	OptionID string `json:"optionId"`
	Reason   string `json:"reason"`
}

const shootingAdviceTask = "ai-clip-shooting-advice:"

const shootingAdvicePrompt = `Ты консультируешь режиссёра перед съёмкой одного плана. Не изменяй файлы и не запускай генерацию.
Выбери один вариант из options. Сопоставь действие, движение камеры, стыки до и после плана, музыкальные акценты, героев и доступные материалы с условиями вариантов. keyframes — опоры, sheet — лист, references — отдельные референсы, replace — замена героя с сохранением сцены ролика, motion — перенос движения на героя с картинки. Не считай внешний ролик или готовый лист имеющимся без подтверждения. Не придумывай модель, цену или параметры.
Верни только один JSON без Markdown и дополнительных полей:
{"schemaVersion":1,"optionId":"ID варианта","keyframes":null,"reason":"почему он подходит постановке","warning":null,"alternative":null}
Для основного варианта с method=keyframes укажи в keyframes целое число из его keyframeCounts. Обоснуй именно это число опор. Для остальных способов и при отсутствии выбора укажи null.
Пиши по-русски кратко, каждое пояснение до 600 знаков. warning — один существенный риск или null. alternative — null либо один другой вариант {"optionId":"другой ID","reason":"когда его предпочесть"}. Если рекомендовать нечего, поставь optionId и alternative в null и укажи причину в reason.`

const invalidShootingAdvice = "Агент не вернул рекомендацию в нужном формате. Можно выбрать способ вручную или спросить ещё раз."

// shootingContext собирает тот же материал для запуска и сверки завершённого
// ответа. Проверка не требует отдельной записи консультации в проекте.
func (w *Workflow) shootingContext(ctx context.Context, c *Context) (string, []ShootingOption, error) {
	choices, err := w.shootingChoices(ctx, c)
	if err != nil {
		return "", nil, err
	}
	options := slices.DeleteFunc(choices.Options, func(o ShootingOption) bool { return o.Unavailable != "" || o.Model == "" })
	if len(options) == 0 {
		if choices.Reason != "" {
			return "", nil, errors.New(choices.Reason)
		}
		return "", nil, errors.New("Для консультации нет доступных вариантов съёмки.")
	}
	briefs, err := w.continuityBriefs(ctx, c)
	if err != nil {
		return "", nil, err
	}
	data, err := json.Marshal(map[string]any{
		"scene": c.Scene, "cast": c.Cast, "references": c.References,
		"materials": c.AllowedPaths, "windowSeconds": c.Window, "brief": briefs, "options": options,
	})
	return string(data), options, err
}

// StartShootingAdvice запускает консультацию только по явной команде.
// Выбор варианта остаётся у режиссёра, попытка здесь не создаётся.
func (w *Workflow) StartShootingAdvice(ctx context.Context, project, shot string) (ShootingAdvice, error) {
	c, err := ReadContext(project, shot, "")
	if err != nil {
		return ShootingAdvice{}, err
	}
	data, _, err := w.shootingContext(ctx, c)
	if err != nil {
		return ShootingAdvice{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.busy[key(c.Project, shot)] || slices.ContainsFunc(w.options.Agents.List(c.Project), func(j agents.Job) bool { return j.Status == "running" }) {
		return ShootingAdvice{}, errors.New(textOperationBusy)
	}
	job, err := w.options.Agents.Start(agents.StartInput{
		Project: c.Project, Task: shootingAdviceTask + shot, Prompt: shootingAdvicePrompt, Context: data,
		Images: []string{}, Place: &agents.Place{Page: "production", Shot: shot},
	})
	if err != nil {
		return ShootingAdvice{}, err
	}
	return ShootingAdvice{JobID: job.ID, Status: job.Status}, nil
}

// ShootingAdvice читает состояние через общий менеджер. Пока агент работает,
// не запрашиваем каталог и сводки стыков повторно.
func (w *Workflow) ShootingAdvice(ctx context.Context, project, shot, id string) (ShootingAdvice, error) {
	result := ShootingAdvice{JobID: id}
	root, err := dynvalue.Realpath(project)
	if err != nil {
		return result, err
	}
	job, ok := w.options.Agents.Get(id)
	switch {
	case !ok || job.Project != root || job.Task != shootingAdviceTask+shot || job.Status == "interrupted":
		result.Status, result.Message = "interrupted", "Консультация прервана. Можно спросить агента ещё раз."
	case job.Status == "running" || job.Status == "cancelled":
		result.Status = job.Status
	case job.Status != "completed" || job.ExitCode == nil || *job.ExitCode != 0:
		result.Status, result.Message = "failed", "Не удалось получить совет агента. Можно продолжить вручную."
	default:
		c, err := ReadContext(root, shot, "")
		if err != nil {
			return result, err
		}
		data, options, err := w.shootingContext(ctx, c)
		if err != nil {
			return result, err
		}
		if digestHex([]byte(data)) != job.InputHashes.Context {
			result.Status, result.Message = "invalid", "Условия съёмки изменились. Выберите вариант заново или повторите консультацию."
		} else if report := parseShootingAdvice(job.Result, options); report != nil {
			result.Status, result.Report = "ready", report
		} else {
			result.Status, result.Message = "invalid", invalidShootingAdvice
		}
	}
	return result, nil
}

// parseShootingAdvice отвергает неполные карточки, лишние поля и варианты,
// которых не было в задании. Длину считаем в символах, включая кириллицу.
func parseShootingAdvice(raw string, options []ShootingOption) *ShootingReport {
	v, err := dynvalue.Parse([]byte(strings.TrimSpace(raw)))
	obj, ok := dynvalue.AsObject(v)
	if err != nil || !ok || obj.Len() != 6 || keys(obj, "schemaVersion", "optionId", "keyframes", "reason", "warning", "alternative") != nil || obj.Value("schemaVersion") != 1.0 {
		return nil
	}
	text := func(v any) bool { s, ok := v.(string); return ok && isText(s) && utf8.RuneCountInString(s) <= 600 }
	find := func(id any) int {
		return slices.IndexFunc(options, func(o ShootingOption) bool { return o.ID == id && o.Unavailable == "" })
	}
	id, warning := obj.Value("optionId"), obj.Value("warning")
	index := find(id)
	if (id != nil && index < 0) || !text(obj.Value("reason")) || (warning != nil && !text(warning)) {
		return nil
	}
	report := &ShootingReport{Reason: obj.Value("reason").(string)}
	if index >= 0 {
		report.OptionID = &options[index].ID
	}
	// Сверяем с точным набором из прогноза, а не только с общим пределом провайдера.
	count := obj.Value("keyframes")
	if index >= 0 && options[index].Method == shootingKeyframes {
		allowed := options[index].KeyframeCounts
		n := slices.IndexFunc(allowed, func(value int) bool { return float64(value) == count })
		if n < 0 {
			return nil
		}
		report.Keyframes = &allowed[n]
	} else if count != nil {
		return nil
	}
	if risk, ok := warning.(string); ok {
		report.Warning = &risk
	}
	if a := obj.Value("alternative"); a != nil {
		alt, ok := dynvalue.AsObject(a)
		if !ok || id == nil || alt.Len() != 2 || find(alt.Value("optionId")) < 0 || alt.Value("optionId") == id || !text(alt.Value("reason")) {
			return nil
		}
		report.Alternative = &ShootingAlternative{OptionID: alt.Value("optionId").(string), Reason: alt.Value("reason").(string)}
	}
	return report
}
