package animatic

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"songframe/internal/buildanimatic"
	"songframe/internal/dynvalue"
	"songframe/internal/jobs"
	"songframe/internal/tools"
)

// Тексты задания сборки и уведомления о проверке аниматика.
const (
	textUpdateViewsStep = "карточки и представления"
	textCheckInputsStep = "проверка входов"
	textBuildStep       = "сборка аниматика"
	textBuildTitle      = "Сборка аниматика"
	textCheckTitle      = "Проверка входов аниматика"
	textJobNotCreated   = "Менеджер заданий не подключён: задание не создано."
	textFragmentStep    = "сборка фрагмента"
	textShotInvalid     = "Неверный номер плана фрагмента."
)

// Обе причины различимы через errors.Is даже при одинаковых пояснениях на странице.
var (
	// ErrScenarioRequired означает, что на месте реестра нет обычного файла.
	ErrScenarioRequired = errors.New(scenarioRequired)
	// ErrManagerRequired означает, что сервису некуда передать задание.
	ErrManagerRequired = errors.New(textJobNotCreated)
)

// textFragmentTitle — заголовок задания фрагмента: один план или диапазон.
func textFragmentTitle(from, to string) string {
	if from == to {
		return "Фрагмент аниматика " + from
	}
	return "Фрагмент аниматика " + from + "–" + to
}

// shotID — номер плана реестра; иное значение не передаётся инструменту, чтобы не стать его опцией.
var shotID = regexp.MustCompile(`^M\d{2}(?:\.\d+)?$`)

// Runner — запуск инструмента комплекса по имени (tools.RunContext); тесты подменяют его.
type Runner func(ctx context.Context, project, name string, args []string) (tools.Result, error)

// Service — сборка аниматика заданием менеджера. Сам ничего не пишет
// в проект; файлы меняют инструменты шагов (update_scene_views, build_animatic).
type Service struct {
	// start — Manager.Start; nil — менеджер не подключён. Тесты эталона подменяют его записью
	// аргументов задания.
	start func(jobs.Spec) (jobs.Info, error)
	run   Runner
}

// NewService создаёт сервис сборки. run == nil — tools.RunContext.
func NewService(manager *jobs.Manager, run Runner) *Service {
	if run == nil {
		run = tools.RunContext
	}
	service := &Service{run: run}
	if manager != nil {
		service.start = manager.Start
	}
	return service
}

// Build — задание из двух шагов: обновить карточки и представления (иначе build_animatic
// остановится на устаревших карточках), затем собрать latest или при planOnly только проверить
// входы (--plan-only). Без plan/scenes.json задание не создаётся: у нового проекта ещё нет сценария.
func (s *Service) Build(project string, planOnly bool) (jobs.Info, error) {
	if info, err := os.Stat(filepath.Join(project, "plan", "scenes.json")); err != nil || !info.Mode().IsRegular() {
		return jobs.Info{}, ErrScenarioRequired
	}
	if s.start == nil {
		return jobs.Info{}, ErrManagerRequired
	}
	args, label, title := []string{}, textBuildStep, textBuildTitle
	if planOnly {
		args, label, title = []string{"--plan-only"}, textCheckInputsStep, textCheckTitle
	}
	steps := []jobs.Step{
		s.toolStep(project, "update_scene_views", []string{}, textUpdateViewsStep),
		s.toolStep(project, "build_animatic", args, label),
	}
	return s.start(jobs.Spec{Kind: jobs.KindAnimatic, Title: title, Project: project, Steps: steps})
}

// Fragment — задание просмотра и принадлежащий ему будущий файл с выбранным диапазоном.
// Сведения доступны до окончания сборки, поэтому UI не разбирает журнал для поиска результата.
type Fragment struct {
	Job   jobs.Info `json:"job"`
	Video string    `json:"video"`
	From  string    `json:"from"`
	To    string    `json:"to"`
}

// Fragment создаёт задание выбранного диапазона с собственным идентификатором результата.
// Сборщик занимает его папку только один раз; другие задания не перезаписывают выданный путь.
func (s *Service) Fragment(project, from, to string) (Fragment, error) {
	if info, err := os.Stat(filepath.Join(project, "plan", "scenes.json")); err != nil || !info.Mode().IsRegular() {
		return Fragment{}, ErrScenarioRequired
	}
	if !shotID.MatchString(from) || !shotID.MatchString(to) {
		return Fragment{}, errors.New(textShotInvalid)
	}
	if s.start == nil {
		return Fragment{}, ErrManagerRequired
	}
	inputs, err := buildanimatic.FragmentInputs(project)
	if err != nil {
		return Fragment{}, err
	}
	id := rand.Text()
	video, err := buildanimatic.FragmentPath(id)
	if err != nil {
		return Fragment{}, err
	}
	steps := []jobs.Step{
		s.toolStep(project, "update_scene_views", []string{}, textUpdateViewsStep),
		s.toolStep(project, "build_animatic", []string{"--from", from, "--to", to, "--fragment-id", id, "--fragment-inputs", inputs}, textFragmentStep),
	}
	job, err := s.start(jobs.Spec{Kind: jobs.KindTool, Title: textFragmentTitle(from, to), Project: project, Steps: steps})
	if err != nil {
		return Fragment{}, err
	}
	return Fragment{Job: job, Video: video, From: from, To: to}, nil
}

// toolStep — шаг, запускающий инструмент: вывод уходит в журнал задания, ненулевой код — сбой с
// причиной из stderr (иначе stdout), как у остальных шагов-инструментов; отмена — StoppedMessage.
func (s *Service) toolStep(project, tool string, args []string, label string) jobs.Step {
	return jobs.Step{
		Tool: tool, Label: label, Args: args,
		Run: func(ctx context.Context, step *jobs.StepContext) error {
			result, err := s.run(ctx, project, tool, args)
			if err != nil {
				return err
			}
			step.Log(result.Stdout)
			step.Log(result.Stderr)
			if ctx.Err() != nil || result.Code == nil {
				return &jobs.StepError{Code: -1, Message: jobs.StoppedMessage, Err: ctx.Err()}
			}
			if *result.Code == 0 {
				return nil
			}
			message := dynvalue.Trim(result.Stderr)
			if message == "" {
				message = dynvalue.Trim(result.Stdout)
			}
			return &jobs.StepError{Code: *result.Code, Message: message}
		},
	}
}
