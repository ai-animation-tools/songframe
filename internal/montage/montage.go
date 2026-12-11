// Package montage ведёт ручной монтаж соседних сцен: каталог монтажа (ViewProject), черновики
// plan/montage/<uuid>.json (Load/Save), экспорт
// пробы заданием build_review (Export), применение к сценам заданием apply_montage (Apply), путь и
// копия готовой пробы (VideoPath/CopyVideo) и восстановление прерванной публикации журнала
// plan/montage-history без инструмента (RecoverApplications/RecoverProjects).
//
// Черновик хранится деревом dynvalue: неизвестные поля, порядок ключей и форма чисел сохраняются,
// а записанный JSON совпадает с эталоном testdata/golden/montage байт в байт.
// Применение черновика к файлам сцен выполняет internal/applymontage.
package montage

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"songframe/internal/dynvalue"
	"songframe/internal/jobs"
	"songframe/internal/projectfs"
	"songframe/internal/tools"
)

// Starter — запуск задания общим менеджером (jobs.Manager.Start); тесты подменяют его записью
// параметров.
type Starter interface {
	Start(spec jobs.Spec) (jobs.Info, error)
}

// Service — операции монтажа, которым нужен менеджер заданий (экспорт и применение).
// Последний экспорт каждого проекта хранится только до завершения сеанса приложения.
type Service struct {
	jobs Starter
	run  Runner
	mu   sync.Mutex
	// exports связывает путь результата с заданием: переход страницы не теряет наблюдение,
	// а файлы проекта и журнал заданий не получают нового сохраняемого состояния.
	exports map[string]Export
}

// Runner подменяет исполнение инструмента целиком; проверки монтажа не требуют кодеков.
type Runner func(context.Context, string, string, []string) (tools.Result, error)

// New связывает монтаж с менеджером заданий.
func New(starter Starter) *Service { return NewWithRunner(starter, nil) }

// NewWithRunner задаёт исполнитель инструмента; nil сохраняет штатный tools.RunContext.
func NewWithRunner(starter Starter, run Runner) *Service {
	if run == nil {
		run = tools.RunContext
	}
	return &Service{jobs: starter, run: run, exports: map[string]Export{}}
}

// Export — результат экспорта: задание сборки и путь будущего MP4 от корня проекта.
type Export struct {
	Job   jobs.Info `json:"job"`
	Video string    `json:"video"`
}

// projectKey объединяет повторные открытия одного каталога, включая путь через ссылку.
// Нормализация нужна только для памяти сеанса и не изменяет сохраняемые пути проекта.
func projectKey(project string) string {
	root, err := filepath.Abs(project)
	if err != nil {
		root = filepath.Clean(project)
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	return root
}

// ViewProject дополняет каталог последним экспортом этого проекта, не записывая файлы.
// Статус берётся заново у менеджера, поэтому завершение до первого чтения тоже видно.
func (s *Service) ViewProject(project string) (*View, error) {
	view, err := ViewProject(project)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	last, found := s.exports[projectKey(project)]
	s.mu.Unlock()
	if found {
		if reader, ok := s.jobs.(interface {
			Get(string) (jobs.Info, bool)
		}); ok {
			if current, exists := reader.Get(last.Job.ID); exists {
				last.Job = current
			}
		}
		view.LastExport = &last
	}
	return view, nil
}

// draftPath — путь черновика plan/montage/<uuid>.json; id не в форме UUID — ошибка.
func draftPath(project, id string) (string, error) {
	if !uuidPattern.MatchString(id) {
		return "", errors.New(textInvalidDraftID)
	}
	return filepath.Join(project, "plan", "montage", id+".json"), nil
}

// ParseDraft разбирает черновик из JSON renderer с порядком ключей и неизвестными полями.
func ParseDraft(data json.RawMessage) (any, error) {
	if len(data) == 0 {
		return dynvalue.Undefined, nil
	}
	return dynvalue.Parse(data)
}

// Load проверяет структуру сохранённого черновика без подстановки текущих материалов.
// Исчезнувший или заменённый файл не мешает открыть запись для исправления.
func Load(project, id string) (any, error) {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	return loadDraftLocked(project, id)
}

// loadDraftLocked читает запись внутри уже удерживаемой общей границы каталога/экспорта.
// Согласованное чтение доступно и при запрете записи в проект.
func loadDraftLocked(project, id string) (any, error) {
	path, err := draftPath(project, id)
	if err != nil {
		return nil, err
	}
	value, err := readObject(path, labelDraft)
	if err != nil {
		return nil, err
	}
	if _, err := validate(project, value, false, nil, false); err != nil {
		return nil, err
	}
	return value, nil
}

// writeDraft атомарно записывает JSON черновика (encode) по пути rel через шлюз записи проекта: при
// незавершённой многофайловой публикации черновик не пишется поверх смешанных версий файлов.
func writeDraft(project, rel string, value any) error {
	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	return projectfs.WriteFile(filepath.Join(project, filepath.FromSlash(rel)), encode(value), 0)
}

// Save сохраняет черновик; незавершённый допустим (длины сверяются перед экспортом и
// применением). Перезаписываемый файл проверяется только структурно: устаревшие пути в прежней
// записи черновика не мешают сохранить исправленный. id nil — новый UUID.
func Save(project string, draft any, id *string) (Saved, error) {
	name := RandomUUID()
	if id != nil {
		name = *id
	}
	path, err := draftPath(project, name)
	if err != nil {
		return Saved{}, err
	}
	if _, err := validate(project, draft, false, nil, false); err != nil {
		return Saved{}, err
	}
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(project); err != nil {
		return Saved{}, err
	}
	if dynvalue.Exists(path) {
		previous, err := readObject(path, labelDraft)
		if err != nil {
			return Saved{}, err
		}
		if _, err := validate(project, previous, false, nil, false); err != nil {
			return Saved{}, err
		}
	}
	if err := writeDraft(project, "plan/montage/"+name+".json", draft); err != nil {
		return Saved{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return Saved{}, dynvalue.FsError("stat", path, err)
	}
	lock.Changed()
	return Saved{ID: name, Name: dynvalue.Get(draft, "name").(string), UpdatedAt: isoTime(info)}, nil
}

// RemoveDraft удаляет сохранённый черновик plan/montage/<id>.json. Применённые сцены от файла не
// зависят, история применения хранит
// собственную копию draft.json, поэтому удаление не меняет ни сцены, ни возможность восстановления.
// Уже отсутствующий файл — не ошибка: цель действия достигнута.
func RemoveDraft(project, id string) error {
	path, err := draftPath(project, id)
	if err != nil {
		return err
	}
	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return dynvalue.FsError("unlink", path, err)
	}
	return nil
}

// Apply — применение монтажа: полный черновик со снимком текущих реестра и манифестов
// выбранных сцен записывается в plan/batches/apply-manual-<uuid>/montage.json, и запускается
// задание tool с шагом apply_montage --spec <относительный путь>. Устаревший снимок — ошибка до
// записи. Проверку сценария (reviewProblem) выполняет сервис приложения.
func (s *Service) Apply(project string, draft any) (jobs.Info, error) {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(project); err != nil {
		return jobs.Info{}, err
	}
	view, err := viewProjectLocked(project)
	if err != nil {
		return jobs.Info{}, err
	}
	checked, err := validate(project, draft, true, view, true)
	if err != nil {
		return jobs.Info{}, err
	}
	if _, err := draftSources(project, checked); err != nil {
		return jobs.Info{}, err
	}
	if !dynvalue.StrictEqual(checked.object.Value("base_scenes_sha256"), view.ScenesSha256) {
		return jobs.Info{}, errors.New(textRegistryChanged)
	}
	snapshot, _ := dynvalue.AsObject(checked.object.Value("base_manifest_sha256"))
	for _, clip := range checked.clips {
		scene := clip.Value("scene").(string)
		current, ok := view.manifests[scene]
		if !ok || current == "" || !dynvalue.StrictEqual(snapshot.Value(scene), current) {
			return jobs.Info{}, errors.New(textManifestsChanged)
		}
	}
	spec := "plan/batches/apply-manual-" + RandomUUID() + "/montage.json"
	if err := writeDraft(project, spec, draft); err != nil {
		return jobs.Info{}, err
	}
	return s.jobs.Start(jobs.Spec{
		Kind: jobs.KindTool, Title: textApplyTitle(checked.name), Project: project,
		Steps: []jobs.Step{toolStep(project, "apply_montage", textApplyStep, []string{"--spec", spec}, s.run)},
	})
}

// ToolStep — шаг задания с инструментом, выполняемым в процессе (tools.RunContext): потоки — в
// журнал, ненулевой код — сбой шага с текстом stderr (или stdout), отмена — остановка.
func ToolStep(project, tool, label string, args []string) jobs.Step {
	return toolStep(project, tool, label, args, tools.RunContext)
}

// toolStep сохраняет общий контракт журнала и ошибок при подстановке исполнителя сервиса.
func toolStep(project, tool, label string, args []string, run Runner) jobs.Step {
	return jobs.Step{
		Tool: tool, Label: label, Args: args,
		Run: func(ctx context.Context, journal *jobs.StepContext) error {
			result, err := run(ctx, project, tool, args)
			if err != nil {
				return err
			}
			journal.Log(result.Stdout)
			journal.Log(result.Stderr)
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
