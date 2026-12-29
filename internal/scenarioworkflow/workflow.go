// Package scenarioworkflow проверяет готовность сюжета, кастинга и подробных планов
// (story_inputs.go, cast_inputs.go, scenes_inputs.go), сохраняет действующие решения
// при смене видов (view_approvals.go),
// читает документы и выбранные изображения предыдущих клипов без записи (previous.go),
// отбирает сведения для задания (task_history.go) и вложения текущего клипа (task_images.go),
// сохраняет список прошлых частей в текущем проекте (previous_save.go), сверяет основу
// предложения (proposal_basis.go), хранит редакции и попытки доработки
// (revisions.go), публикует сюжет и кастинг отдельно от постановки
// (story_editor.go, cast_proposal.go, cast_editor.go) и ведёт задания агента
// по сценарию (plan_task.go, plan_proposal.go): сценарный проход (предложение
// кастинга и частей, планов или доработки выбранных планов, его разбор и проверка, утверждения
// пары и сцен и применение одной транзакцией), проверку сценария с отчётом в
// plan/scenario-check.json и исправлением её проблем (check.go, check_fixes.go), рекомендации по
// референсам (advice.go) и таблицу «Сущности по планам» страницы «Кастинг» (entity_shots.go).
// Ожидающее предложение прохода хранится вне Git (plan/batches/proposals/scenario.json),
// утверждения — в plan/scenario-workflow.json.
//
// Владение: запись прохода (state.go) и множество «готовится» принадлежат Workflow; задания
// агента — менеджеру агентов (интерфейс Agents); файлы проекта меняются только публикацией
// через журнал scenarioapply.Store. Отказ агента, недопустимый ответ или отмена
// не меняют отслеживаемых файлов проекта: меняется только запись предложения вне Git.
package scenarioworkflow

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"songframe/internal/acceptance"
	"songframe/internal/agents"
	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/projectfile"
	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/schemes"
	"songframe/resources"
)

// StartInput — ScenarioWorkflowStart: проход и, для revise, замечание и выбранные планы.
type StartInput struct {
	Project      string   `json:"project"`
	Pass         string   `json:"pass"`
	RevisionID   string   `json:"revisionId,omitempty"`
	FromScenario bool     `json:"fromScenario,omitempty"`
	Note         *string  `json:"note,omitempty"`
	SelectedIDs  []string `json:"selectedIds,omitempty"`
	// Номер проблемы имеет смысл только в отчёте, из которого открыли доработку.
	CheckReportID string `json:"checkReportId,omitempty"`
	CheckIssue    *int   `json:"checkIssue,omitempty"`
}

// Proposal — ScenarioProposal для renderer. Before и After — документы { cast, treatment, scenes }
// как JSON (порядок ключей и числа документов сохраняются).
type Proposal struct {
	ID          string   `json:"id"`
	JobID       string   `json:"jobId"`
	Pass        string   `json:"pass"`
	SelectedIDs []string `json:"selectedIds"`
	// Status — running, ready, invalid, failed, cancelled, interrupted или applied.
	Status      string          `json:"status"`
	Message     string          `json:"message,omitempty"`
	Warnings    []string        `json:"warnings"`
	Stale       bool            `json:"stale"`
	Before      json.RawMessage `json:"before"`
	After       json.RawMessage `json:"after"`
	ChangedIDs  []string        `json:"changedIds"`
	Explanation string          `json:"explanation,omitempty"`
	Plans       *PlanHistory    `json:"plans,omitempty"`
	History     *StoryHistory   `json:"history,omitempty"`
}

// View — ScenarioWorkflowView: состояние прохода и доступность действий страницы «Сценарий».
type View struct {
	TimingProblem     string     `json:"timingProblem,omitempty"`
	CastStage         *CastStage `json:"castStage,omitempty"`
	Project           string     `json:"project"`
	Busy              bool       `json:"busy"`
	CanStartTreatment bool       `json:"canStartTreatment"`
	CanStartScenes    bool       `json:"canStartScenes"`
	CanRevise         bool       `json:"canRevise"`
	CanStartBounds    bool       `json:"canStartBounds"`
	CanApproveCurrent bool       `json:"canApproveCurrent"`
	CanApproveScenes  bool       `json:"canApproveScenes"`
	TreatmentApproved bool       `json:"treatmentApproved"`
	ScenesNeedReview  bool       `json:"scenesNeedReview"`
	// ChangedInputs — что изменилось после утверждения, из-за чего сценарий требует пересмотра:
	// "sources", "timing", "cast", "treatment" в этом порядке. Пусто, если сравнить не с чем:
	// пара до появления сценария не утверждалась.
	ChangedInputs []string `json:"changedInputs"`
	// AcceptedShots — принятые в производстве планы, чья постановка совпадает с принятой (completed):
	// их правка на странице заблокирована, а новые части, планы или доработка этих планов
	// спрашивают подтверждения. Планы «Постановка изменена» сюда не входят: им и так нужно новое
	// производство. Порядок — порядок реестра.
	AcceptedShots []string  `json:"acceptedShots"`
	Problems      []string  `json:"problems"`
	Proposal      *Proposal `json:"proposal"`
	Job           *AgentJob `json:"job"`
}

// Options — зависимости Workflow.
type Options struct {
	// LocalDir — каталог состояния приложения: журнал применения предложения на время записи.
	LocalDir string
	// Agents — менеджер внешних агентов; обязателен: без него сценарный проход не создаётся.
	Agents Agents
	// RequireAgentAccess — проверка доступа к агенту перед запуском прохода: сохранённый агент,
	// найденная программа и вход. nil — проверка у менеджера агентов.
	RequireAgentAccess func(project string) error
	// Basis — факты утверждённых частей без нарезки; подмена в изолированных проверках.
	Basis func(project string) (any, error)
	// Publish — публикация предложения; nil — штатная публикация (publish) через журнал LocalDir.
	Publish func(Publication) error
	// CheckImageBudget — бюджет вложений выбранного агента для проверки сценария, байт; nil —
	// DefaultCheckImageBudget.
	CheckImageBudget func() int
	// AdviceLooks — способ передачи облика у модели видео проекта для рекомендаций по
	// референсам; nil или Limit 0 — модель сохранённые образы не принимает, совет о них не просят.
	AdviceLooks func(project string) (AdviceLooks, error)
	// LocalAdviceLooks — последние известные модель, привязки и статусы без сети и записи.
	// Ошибка означает неизвестную актуальность; опрос не подменяет её прежним снимком совета.
	LocalAdviceLooks func(project string) (AdviceLooks, error)
}

// AdviceLooks — модель видео проекта, держащая облик сущности по сохранённому образу: сколько
// образов она примет в одном запросе (Limit) и каких видов сущностей (Kinds). Statuses — статусы
// образов сущностей в аккаунте провайдера (ID сущности → ready, stale, missing, none; сущности
// нет в карте — none), как на «Исходниках»; nil — статусы неизвестны. IDs хранит
// ID привязанных образов: замена образа с прежним статусом тоже меняет вход совета.
type AdviceLooks struct {
	Model    string
	Limit    int
	Kinds    []string
	Statuses map[string]string
	IDs      map[string]string
}

// Workflow — сценарный проход проектов. Методы безопасны для конкурентного вызова из сервиса
// Wails: mu защищает записи прохода и множество preparing; подготовка основы и публикация идут
// без блокировки, а вид в это время сообщает busy.
type Workflow struct {
	options   Options
	mu        sync.Mutex
	preparing map[string]bool
}

// New создаёт сценарный проход с зависимостями по умолчанию для пустых необязательных полей.
// Отсутствие Agents — ошибка сборки зависимостей приложения, поэтому New паникует, а не
// подставляет заглушку.
func New(options Options) *Workflow {
	if options.Agents == nil {
		panic("scenarioworkflow: менеджер агентов не передан")
	}
	if options.Basis == nil {
		options.Basis = defaultBasis
	}
	if options.Publish == nil {
		store := scenarioapply.NewStore(options.LocalDir)
		options.Publish = publisher{store: store}.publish
	}
	return &Workflow{options: options, preparing: map[string]bool{}}
}

// defaultBasis читает основу в отдельный документ без вычисления состава планов.
func defaultBasis(project string) (any, error) {
	input, err := readInputs(project)
	if err != nil {
		return nil, err
	}
	if input.duration == nil {
		return nil, errors.New(textScenarioTimingRequired)
	}
	return sceneBasis(input.documents, *input.duration, scenario.ExpectedFPS(project, input.documents.Scenes))
}

// randomUUID — crypto.randomUUID: UUID версии 4 для ID предложения.
func randomUUID() string {
	value := make([]byte, 16)
	if _, err := rand.Read(value); err != nil {
		panic(err)
	}
	value[6] = value[6]&0x0f | 0x40
	value[8] = value[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", value[0:4], value[4:6], value[6:8], value[8:10], value[10:16])
}

// pendingProposal возвращает общую запись и выбранную редакцию либо nil.
func pendingProposal(state *dynvalue.Object) (*dynvalue.Object, *dynvalue.Object) {
	stored, ok := dynvalue.AsObject(state.Value("pending"))
	if !ok {
		return nil, nil
	}
	return stored, selectedProposal(stored)
}

// stringItems возвращает строки уже проверенного списка.
func stringItems(value any) []string {
	result := []string{}
	for _, item := range arrayItems(value) {
		result = append(result, dynvalue.ToString(item))
	}
	return result
}

// stringArray — массив строк как значение JSON.
func stringArray(items []string) *dynvalue.Array {
	values := make([]any, len(items))
	for index, item := range items {
		values[index] = item
	}
	return &dynvalue.Array{Items: values}
}

// refresh — устаревание предложения и итог задания агента. Запись обновляется,
// только когда работавшее задание завершилось (ready, invalid, failed, cancelled, interrupted).
func (w *Workflow) refresh(input *inputs, state *dynvalue.Object, basis *proposalBasis, basisErr error) (*AgentJob, error) {
	stored, proposal := pendingProposal(state)
	if proposal == nil {
		return nil, nil
	}
	request, _ := dynvalue.AsObject(stored.Value("request"))
	revising := request != nil && request.Value("status") == "running"
	jobID := proposal.Value("jobId")
	if revising {
		jobID = request.Value("jobId")
	}
	var job *AgentJob
	if found, known := w.options.Agents.Get(optionalString(jobID)); known {
		job = &found
	}
	if proposal.Value("status") == "applied" {
		proposal.Set("stale", false)
		return job, nil
	}
	var stale error
	if proposal.Value("pass") == "cast" {
		stale = basisErr
		if stale == nil {
			stale = basis.matchesPending(stored)
		}
	} else {
		stale = w.checkBasis(input.project, stored)
	}
	if stale != nil && !stored.Has("sources") && !errors.Is(stale, errProposalNotApplicable) {
		return nil, stale
	}
	finished := (revising || proposal.Value("status") == "running") && (job == nil || job.Project != input.project || job.Status != "running")
	if finished {
		target := proposal
		if revising {
			target = proposal.Clone()
			target.Set("id", randomUUID())
			target.Set("jobId", jobID)
			target.Delete("castRequired")
			target.Delete("explanation")
			target.Delete("message")
		}
		w.finishAttempt(input, stored, target, job)
		if revising {
			recordRevision(stored, proposal, target)
		}
		proposal = selectedProposal(stored)
	}
	proposal.Set("stale", stale != nil)
	if finished {
		if err := writePending(input.project, state); err != nil {
			return nil, err
		}
	}
	// Причину вычисляем заново при каждом открытии. Возврат к прежним
	// материалам восстанавливает актуальность без переписывания предложения.
	if stale != nil && stored.Has("sources") && proposal.Value("status") == "ready" {
		proposal.Set("message", stale.Error())
	}
	return job, nil
}

// finishAttempt переводит закончившееся задание в состояние предложения.
// Для доработки меняется только кандидат, пока ответ не прошёл проверку.
func (w *Workflow) finishAttempt(input *inputs, stored, proposal *dynvalue.Object, job *AgentJob) {
	switch {
	case job == nil || job.Project != input.project || job.ID != proposal.Value("jobId") || job.Status == "interrupted":
		proposal.Set("status", "interrupted")
		proposal.Set("message", textProposalInterrupted)
	// Остановка по кнопке — решение пользователя, а не сбой агента.
	case job.Status == "cancelled":
		proposal.Set("status", "cancelled")
		proposal.Set("message", textProposalCancelled)
	case job.Status != "completed" || job.ExitCode == nil || *job.ExitCode != 0:
		proposal.Set("status", "failed")
		message := job.Message
		if message == "" {
			message = textProposalAgentFailed
		}
		proposal.Set("message", message)
	default:
		if err := w.acceptResult(input, stored, proposal, job.Result); err != nil {
			proposal.Set("status", "invalid")
			proposal.Set("message", err.Error())
		}
	}
}

// acceptResult — ветка успешного задания в refresh: разбор ответа, проверка изображений
// кастинга, изменённые планы и предупреждение о сущностях без референса.
func (w *Workflow) acceptResult(input *inputs, stored, proposal *dynvalue.Object, result string) error {
	pass := dynvalue.ToString(proposal.Value("pass"))
	before := documentsFrom(dynvalue.GetPath(stored, "proposal", "before"))
	duration, _ := stored.Value("duration").(float64)
	after, err := proposalDocuments(result, pass, before, proposalScaffold(stored, pass), stringItems(proposal.Value("selectedIds")), duration, scenario.ExpectedFPS(input.project, before.Scenes))
	if err != nil {
		return err
	}
	if pass == "story" || pass == "cast" {
		if pass == "cast" {
			parsed, _ := dynvalue.Parse([]byte(agents.AnswerJSON(result)))
			proposal.Set("warnings", dynvalue.Get(parsed, "problems"))
			proposal.Set("explanation", dynvalue.Get(parsed, "explanation"))
		}
		proposal.Set("after", after.object())
		proposal.Set("status", "ready")
		return nil
	}
	expected := hashesFrom(stored.Value("expectedHashes"))
	base := filepath.Join(input.project, "source")
	// Планы по сюжету берут неизменяемый кастинг из основы.
	// Пропажа его файла делает ответ устаревшим при сверке входов,
	// но не мешает сравнить постановку с исходной.
	fromBasis := pass == "scenes" && stored.Has("sources")
	for _, entity := range arrayItems(dynvalue.Get(after.Cast, "entities")) {
		name := dynvalue.ToString(dynvalue.Get(entity, "name"))
		for _, item := range arrayItems(dynvalue.Get(entity, "images")) {
			image := dynvalue.ToString(item)
			full := dynvalue.Resolve(base, image)
			local := dynvalue.Relative(base, full)
			if dynvalue.IsAbs(image) || strings.HasPrefix(local, "..") || (!fromBasis && !dynvalue.Exists(full)) {
				return errors.New(textProposalImageMissing(name, image))
			}
			// Новое изображение тоже становится входом применения, даже если его не было в исходной паре.
			if _, ok := expected.get("source/" + strings.ReplaceAll(local, "\\", "/")); !ok {
				return errors.New(textProposalImageOutsideContext(name))
			}
		}
	}
	if pass == "bounds" {
		if err := checkBoundaryAlignment(input, before, after); err != nil {
			return err
		}
	}
	proposal.Set("after", after.object())
	parsed, _ := dynvalue.Parse([]byte(agents.AnswerJSON(result)))
	if explanation, ok := dynvalue.Get(parsed, "explanation").(string); ok {
		proposal.Set("explanation", dynvalue.Trim(explanation))
	}
	if pass == "scenes" && stored.Has("sources") {
		proposal.Set("questions", stringArray(stringItems(dynvalue.Get(parsed, "questions"))))
		if reason := dynvalue.Trim(optionalString(dynvalue.Get(parsed, "castRequired"))); reason != "" {
			proposal.Set("status", "ready")
			proposal.Set("warnings", proposal.Value("questions"))
			proposal.Set("castRequired", reason)
			proposal.Set("changedIds", stringArray(nil))
			return nil
		}
	}
	changed := []string{}
	if pass != "treatment" {
		if changed, err = changedSceneIds(before, after); err != nil {
			return err
		}
	}
	proposal.Set("changedIds", stringArray(changed))
	// Сущности без изображения допустимы (место действия, реквизит): одно предупреждение вместо списка одинаковых.
	without := []string{}
	for _, entity := range arrayItems(dynvalue.Get(after.Cast, "entities")) {
		if !dynvalue.StrictEqual(dynvalue.Get(entity, "kind"), "world") && len(arrayItems(dynvalue.Get(entity, "images"))) == 0 {
			without = append(without, dynvalue.ToString(dynvalue.Get(entity, "name")))
		}
	}
	warnings := stringItems(proposal.Value("questions"))
	if len(without) > 0 {
		warnings = append(warnings, textCastWithoutReferences(strings.Join(without, ", ")))
	}
	proposal.Set("warnings", stringArray(warnings))
	proposal.Set("status", "ready")
	return nil
}

// nullable — Undefined как nil.
func nullable(value any) any {
	if value == dynvalue.Undefined {
		return nil
	}
	return value
}

// busy — проект готовится или у него есть работающее задание агента.
func (w *Workflow) busy(project string) bool {
	if w.preparing[project] {
		return true
	}
	return slices.ContainsFunc(w.options.Agents.List(project), func(job AgentJob) bool { return job.Status == "running" })
}

// view — вид под блокировкой mu: входы, обновлённая запись и доступность действий.
func (w *Workflow) view(project string) (View, *inputs, error) {
	input, err := readInputs(project)
	if err != nil {
		return View{}, nil, err
	}
	state := readState(input.project)
	gateErr := projectfs.CheckWrite(input.project)
	// Доступность редактора и актуальность предложения используют один
	// снимок. В опросе не читаем изображения прошлых клипов дважды.
	var basis *proposalBasis
	var basisErr error
	_, pending := pendingProposal(state)
	showCast := dynvalue.GetPath(input.documents.Scenes, "story", "outline") != dynvalue.Undefined || pending != nil && pending.Value("pass") == "cast"
	if showCast {
		basis, basisErr = w.proposalSnapshot(input.project, "cast", false)
	}
	var job *AgentJob
	if gateErr == nil {
		job, err = w.refresh(input, state, basis, basisErr)
	} else {
		input.problems = append(input.problems, gateErr.Error())
	}
	if err != nil {
		return View{}, nil, err
	}
	busy := w.busy(input.project)
	approval, hasApproval := dynvalue.AsObject(state.Value("approval"))
	treatmentApproved := input.pairApproved(approval)
	scenesNeedReview := false
	changedInputs := []string{}
	if input.documents.Scenes != nil {
		review, _ := state.Value("needsScenesReview").(bool)
		scenes, hasScenes := dynvalue.AsObject(state.Value("scenesApproval"))
		scenesNeedReview = review || (hasApproval && !treatmentApproved) ||
			(hasScenes && !input.matchesApproval(scenes.Value("hashes")))
		if scenesNeedReview {
			// Причины, записанные при новом утверждении пары, плюс текущие отличия от обоих утверждений.
			snapshots := []*hashes{}
			if hasScenes {
				snapshots = append(snapshots, hashesFrom(scenes.Value("hashes")))
			}
			if hasApproval {
				snapshots = append(snapshots, hashesFrom(approval))
			}
			changedInputs = mergeCategories(stringItems(state.Value("reviewInputs")), changedCategories(input.approval, snapshots...))
		}
	}
	noProblems := len(input.problems) == 0
	view := View{
		TimingProblem:     input.timingProblem,
		Project:           input.project,
		Busy:              busy,
		CanStartTreatment: !busy && noProblems,
		CanStartScenes:    !busy && noProblems && treatmentApproved,
		CanRevise:         !busy && noProblems && treatmentApproved && input.scenesRevisable,
		CanStartBounds:    !busy && noProblems && treatmentApproved && len(arrayItems(dynvalue.Get(input.documents.Scenes, "scenes"))) > 0,
		CanApproveScenes:  !busy && noProblems && treatmentApproved && input.scenesReady && scenesNeedReview,
		CanApproveCurrent: !busy && noProblems && input.pairValid && !treatmentApproved,
		TreatmentApproved: treatmentApproved,
		ScenesNeedReview:  scenesNeedReview,
		ChangedInputs:     changedInputs,
		AcceptedShots:     acceptedShots(input.project, input.documents.Scenes),
		Problems:          append(append([]string{}, input.problems...), input.documentProblems...),
		Job:               job,
	}
	if stored, proposal := pendingProposal(state); proposal != nil {
		view.Proposal = proposalView(stored, proposal)
		if view.Proposal.Pass == "scenes" && stored.Has("sources") && view.Proposal.Status == "ready" {
			view.Proposal.Plans = planHistory(stored, proposal)
		}
		if view.Proposal.Pass == "story" && view.Proposal.Status == "ready" {
			view.Proposal.History = storyHistory(stored)
		}
	}
	if showCast {
		view.CastStage = castStage(input.project, state, basis, basisErr)
		if dynvalue.GetPath(input.documents.Scenes, "story", "outline") != dynvalue.Undefined {
			view.CanStartScenes = !busy && noProblems && view.CastStage.Approved
			// До первого запуска сверяем те же кадровые окна, что и при подготовке задания.
			if view.CanStartScenes {
				fps, err := projectfile.FrameRate(input.project)
				if err == nil {
					plans := scenesInputs{inputs: input, fps: fps}
					_, err = plans.planParts(basis.story.current.lyrics)
					if err != nil {
						view.TimingProblem = err.Error()
					}
				}
				if err != nil {
					view.CanStartScenes = false
					view.Problems = append(view.Problems, err.Error())
				}
			}
		}
	}
	return view, input, nil
}

// acceptedShots — ID планов реестра со статусом приёмки completed. Непригодный реестр или ошибка
// сравнения отпечатков дают пустой список: о проблеме реестра страница узнаёт из problems.
func acceptedShots(project string, scenes any) []string {
	result := []string{}
	if scenes == nil {
		return result
	}
	accepted, err := acceptance.Compute(project, scenes)
	if err != nil {
		return result
	}
	list, err := dynvalue.Iterate(dynvalue.Get(scenes, "scenes"))
	if err != nil {
		return result
	}
	for _, scene := range list {
		if id, ok := dynvalue.Get(scene, "id").(string); ok && accepted.Accepted[id] == acceptance.Completed {
			result = append(result, id)
		}
	}
	return result
}

// proposalView — DTO предложения из записи прохода.
func proposalView(stored, proposal *dynvalue.Object) *Proposal {
	message, _ := proposal.Value("message").(string)
	stale, _ := proposal.Value("stale").(bool)
	return &Proposal{
		ID:          dynvalue.ToString(proposal.Value("id")),
		JobID:       dynvalue.ToString(proposal.Value("jobId")),
		Pass:        dynvalue.ToString(proposal.Value("pass")),
		SelectedIDs: stringItems(proposal.Value("selectedIds")),
		Status:      dynvalue.ToString(proposal.Value("status")),
		Message:     message,
		Explanation: optionalString(proposal.Value("explanation")),
		Warnings:    stringItems(proposal.Value("warnings")),
		Stale:       stale,
		Before:      dynvalue.Raw(dynvalue.GetPath(stored, "proposal", "before")),
		After:       dynvalue.Raw(proposal.Value("after")),
		ChangedIDs:  stringItems(proposal.Value("changedIds")),
	}
}

// View — scenarioWorkflow.view.
func (w *Workflow) View(project string) (View, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	view, _, err := w.view(project)
	return view, err
}

// blocked — отказ действия: проблемы вида через пробел или запасной текст.
func blocked(view View, fallback string) error {
	if text := strings.Join(view.Problems, " "); text != "" {
		return errors.New(text)
	}
	return errors.New(fallback)
}

// Start — scenarioWorkflow.start: подготовка контекста и промпта, запуск задания агента и запись
// ожидающего предложения. Проект не меняется.
func (w *Workflow) Start(input StartInput) (View, error) {
	return w.StartWithImages(input, nil)
}

// StartWithImages применяет выбор видов только к одной отправке, в том числе
// к доработке выбранной редакции. В документы кастинга он не записывается.
func (w *Workflow) StartWithImages(input StartInput, paths []string) (View, error) {
	// Доступ к агенту проверяется до разбора параметров прохода: порядок отказов зафиксирован эталонами.
	if w.options.RequireAgentAccess != nil {
		if err := w.options.RequireAgentAccess(input.Project); err != nil {
			return View{}, err
		}
	}
	if input.Pass == "story" || input.Pass == "cast" || input.Pass == "scenes" && input.RevisionID != "" {
		return w.startWithStory(input, paths)
	}
	if !slices.Contains(timedPasses, input.Pass) {
		return View{}, errors.New(textWorkflowInvalidStart)
	}
	project, err := w.start(input, paths)
	if err != nil {
		return View{}, err
	}
	return w.View(project)
}

// start — запуск прохода до финального view; preparing снимается до возврата.
func (w *Workflow) start(input StartInput, paths []string) (string, error) {
	w.mu.Lock()
	// Доступность действия и данные для задания должны относиться к одному чтению.
	view, initial, err := w.view(input.Project)
	if err != nil {
		w.mu.Unlock()
		return "", err
	}
	// Для оформленного сюжета готовность сверяется по снимку шага.
	if input.Pass == "scenes" && dynvalue.GetPath(initial.documents.Scenes, "story", "outline") != dynvalue.Undefined {
		w.mu.Unlock()
		return initial.project, w.firstWithStory(initial.project, "scenes", false, paths)
	}
	allowed := map[string]bool{"treatment": view.CanStartTreatment, "scenes": view.CanStartScenes, "revise": view.CanRevise, "bounds": view.CanStartBounds}[input.Pass]
	if !allowed {
		w.mu.Unlock()
		return "", blocked(view, textWorkflowStartBlocked)
	}
	selected := []string{}
	for _, id := range input.SelectedIDs {
		if !slices.Contains(selected, id) {
			selected = append(selected, id)
		}
	}
	note := ""
	if input.Note != nil {
		note = dynvalue.Trim(*input.Note)
	}
	if input.Pass == "revise" {
		known := func(id string) bool {
			return slices.ContainsFunc(arrayItems(dynvalue.Get(initial.documents.Scenes, "scenes")), func(scene any) bool {
				return dynvalue.StrictEqual(dynvalue.Get(scene, "id"), id)
			})
		}
		if note == "" || len(selected) == 0 || slices.ContainsFunc(selected, func(id string) bool { return !known(id) }) {
			w.mu.Unlock()
			return "", errors.New(textWorkflowReviseSelection)
		}
	}
	w.preparing[initial.project] = true
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.preparing, initial.project)
		w.mu.Unlock()
	}()

	skill, err := resources.Skill(resources.SkillScenario)
	if err != nil {
		return "", err
	}
	// Основа несёт факты утверждённых частей, но не навязывает агенту число окон.
	var scaffold any
	if input.Pass == "scenes" {
		scaffold, err = w.options.Basis(initial.project)
		if err != nil {
			return "", err
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	current, err := readInputs(initial.project)
	if err != nil {
		return "", err
	}
	if !initial.hashes.matches(current.hashes) {
		return "", errors.New(textInputsChanged)
	}
	context, err := proposalContext(initial, input.Pass, selected, note, scaffold)
	if err != nil {
		return "", err
	}
	task := AgentStartInput{
		Project: initial.project,
		Task:    "ai-clip-scenario:" + input.Pass,
		Prompt:  agentPrompt(skill, input.Pass),

		Place: &AgentPlace{Page: "scenario"},
	}
	// При постановке по утверждённым частям без эпизодов материалы
	// принадлежат этому же снимку, история других клипов здесь не нужна.
	if input.Pass == "scenes" && len(paths) > 0 {
		c := &castInputs{cards: initial.documents.Cast}
		if err := c.readImages(initial.project, initial.manifest); err != nil {
			return "", err
		}
		views, files, err := w.taskImages(initial.project, input.Pass, c, paths)
		if err != nil {
			return "", err
		}
		context.Set("castImages", views)
		task.Images = files
	}
	var late *proposalBasis
	if input.Pass == "revise" || input.Pass == "bounds" {
		late, err = w.lateStory(initial, input.Pass)
		if err != nil {
			return "", err
		}
		if late != nil && input.Pass == "revise" {
			context.Set("previousParts", late.historyParts())
			task.Prompt += storyConstraints
		}
	}
	task.Context = dynvalue.Stringify(context)
	var link *dynvalue.Object
	if input.Pass == "revise" {
		link = checkIssueLink(initial.project, input.CheckReportID, input.CheckIssue)
	}
	state := readState(initial.project)
	// Обычный запуск не является явным отклонением редакций или черновика.
	if stored, row := pendingProposal(state); row != nil && row.Value("status") == "ready" && (stored.Has("sources") || stored.Has("selectedId")) {
		return "", errProposalNotApplicable
	}
	task.BeforeStart = func(jobID string) error {
		stored := newPending(jobID, input.Pass, selected, initial.documents, initial.hashes, scaffold, initial.duration)
		if late != nil {
			stored.Set("sources", late.sourceHashes().object())
			if err := w.checkBasis(initial.project, stored); err != nil {
				return err
			}
		}
		if link != nil {
			stored.Set("checkIssue", link)
		}
		state.Set("pending", stored)
		return writeState(initial.project, state)
	}
	_, err = w.options.Agents.Start(task)
	return initial.project, err
}

// proposalContext собирает общие входы сценарного задания до добавления материалов истории.
func proposalContext(initial *inputs, pass string, selected []string, note string, scaffold any) (*dynvalue.Object, error) {
	fps, err := projectfile.FrameRate(initial.project)
	if err != nil {
		return nil, err
	}
	lyrics, err := readText(initial.project, "source/text.md")
	if err != nil {
		return nil, err
	}
	context := dynvalue.NewObject()
	context.Set("mode", "proposal")
	context.Set("pass", pass)
	if pass == "bounds" {
		context.Set("lyrics", lyrics)
		context.Set("fps", float64(fps))
		context.Set("timing", initial.timing)
		context.Set("scenes", boundaryContextScenes(initial.documents.Scenes))
		return context, nil
	}
	idea, err := readText(initial.project, "source", dynvalue.ToString(dynvalue.GetPath(initial.manifest, "idea", "path")))
	if err != nil {
		return nil, err
	}
	context.Set("selectedIds", stringArray(selected))
	context.Set("idea", idea)
	context.Set("lyrics", lyrics)
	if pass != "revise" {
		context.Set("manifest", taskFields(initial.manifest, "schema_version", "kinds", "track", "lyrics", "idea", "references"))
	}
	context.Set("fps", float64(fps))
	context.Set("timing", initial.timing)
	if pass == "treatment" {
		seed, err := cast.FromSources(initial.manifest, initial.documents.Cast, cast.LoadDefaults())
		if err != nil {
			return nil, err
		}
		context.Set("cast", seed)
	} else {
		context.Set("cast", initial.documents.Cast)
	}
	// Утверждённые части передаются явно: создание выбирает окна внутри них,
	// первый проход редактирует саму основу.
	if pass == "treatment" || pass == "scenes" {
		context.Set("treatment", initial.documents.Treatment)
	}
	if pass == "revise" {
		context.Set("scenes", revisionContextScenes(initial.documents.Scenes, selected))
	} else {
		context.Set("scenes", scaffold)
	}
	// Схемы локаций нужны постановке планов: стороны, расстояния и что где стоит. Проходу частей они не нужны;
	// проект без схем ключа не получает, его контекст прежний.
	if pass != "treatment" {
		addTaskSchemes(context, initial.project)
	}
	context.Set("note", note)
	return context, nil
}

// addTaskSchemes добавляет ориентиры без оформления редактора.
func addTaskSchemes(context *dynvalue.Object, project string) {
	if view, ok := schemes.AgentView(project); ok {
		context.Set("schemes", view)
	}
}

// readText — содержимое файла проекта как текст UTF-8.
func readText(project string, parts ...string) (string, error) {
	path := filepath.Join(append([]string{project}, parts...)...)
	data, err := os.ReadFile(path)
	if err != nil {
		return "", dynvalue.FsError("open", path, err)
	}
	return dynvalue.DecodeUTF8(data), nil
}

// agentPrompt оставляет границам только их правила, для постановки добавляет формат ответа.
func agentPrompt(skill, pass string) string {
	shape := `"patches":[{"id":"выбранный ID",...поля постановки}]`
	switch pass {
	case "treatment":
		shape = `"cast":{...},"treatment":{...}`
	case "scenes":
		shape = `"scenes":{...},"explanation":"смысл смен планов"`
	case "bounds":
		_, section, _ := strings.Cut(skill, "## pass=bounds")
		rules, _, _ := strings.Cut(section, "## pass=revise")
		return "Работай только с переданными lyrics, timing, fps и scenes. Не вызывай инструменты и не записывай файлы. Верни один JSON без Markdown.\n## pass=bounds" + rules
	}
	return skill + "\n\nРежим приложения: output=proposal, pass=" + pass +
		". Верни ровно один JSON без Markdown, без записи файлов и вызовов инструментов производства. " +
		`Оболочка: {"schemaVersion":1,"pass":"` + pass + `",` + shape + ` }. ` +
		"Не меняй source, timing и assets. Конец песни равен timing.duration_decoded. Для scenes выбери нарезку по действию внутри утверждённых частей; не используй фиксированный шаг. Для bounds сохрани число, порядок и ID планов, меняй только их границы и подписи строк; при неоднозначной привязке откажи с объяснением. " +
		"Для revise разрешены только " + strings.Join(stagingFields, ", ") +
		" выбранных ID; derived_from: null снимает признак производного плана, static_shot: false — признак сборки из опор. Не меняй глобальные поля и остальные сцены. Заполни постановку без ЗАПОЛНИТЬ; используй только объявленные изображения и свойства кастинга."
}

// errProposalNotApplicable закрывает применение до повторного разбора ответа.
var errProposalNotApplicable = errors.New(textProposalNotApplicable)

// errBoundaryPreviewChanged запрещает подмену даже допустимых окон после просмотра.
var errBoundaryPreviewChanged = errors.New("Предложение границ изменилось после просмотра. Создайте новое предложение.")

// selectedResult заново разбирает успешный ответ именно выбранного задания.
// К моменту применения история может быть недоступна после переноса проекта.
func (w *Workflow) selectedResult(root string, stored, proposal *dynvalue.Object, before Documents) (Documents, error) {
	job, known := w.options.Agents.Get(optionalString(proposal.Value("jobId")))
	if !known || job.ID != proposal.Value("jobId") || job.Status != "completed" || job.ExitCode == nil || *job.ExitCode != 0 {
		return Documents{}, errors.New(textAgentResultMissing)
	}
	pass := optionalString(proposal.Value("pass"))
	duration, _ := stored.Value("duration").(float64)
	after, err := proposalDocuments(job.Result, pass, before, proposalScaffold(stored, pass), stringItems(proposal.Value("selectedIds")), duration, scenario.ExpectedFPS(root, before.Scenes))
	if err != nil {
		return Documents{}, err
	}
	if pass == "scenes" && stored.Has("sources") {
		raw, _ := dynvalue.Parse([]byte(agents.AnswerJSON(job.Result)))
		if proposal.Has("castRequired") || dynvalue.Trim(optionalString(dynvalue.Get(raw, "castRequired"))) != "" {
			return Documents{}, errors.New("Вернитесь к кастингу и заново предложите планы.")
		}
	}
	if pass == "bounds" || stored.Has("sources") || stored.Has("revisions") {
		if !deepEqual(after.object(), proposal.Value("after")) {
			if pass == "bounds" {
				return Documents{}, errBoundaryPreviewChanged
			}
			return Documents{}, errProposalNotApplicable
		}
	}
	// Для сюжета и состава снимок сверяется при публикации и сразу становится
	// основой утверждения. Повторно читать все изображения здесь не нужно.
	if pass == "story" || pass == "cast" {
		return after, nil
	}
	if err := w.checkBasis(root, stored); err != nil {
		if errors.Is(err, errProposalNotApplicable) {
			return Documents{}, errors.New(textStaleProjectFiles)
		}
		return Documents{}, err
	}
	return after, nil
}

// Apply — scenarioWorkflow.apply: повторный разбор успешного ответа агента, проверка снимка и
// публикация; после неё — утверждение опубликованного и статус applied.
func (w *Workflow) Apply(project, id string) (View, error) {
	resolved, err := w.apply(project, id, nil, nil)
	if err != nil {
		return View{}, err
	}
	return w.View(resolved)
}

func (w *Workflow) apply(project, id string, edit *StoryEdit, castEdit *CastEdit) (string, error) {
	w.mu.Lock()
	view, initial, err := w.view(project)
	if err != nil {
		w.mu.Unlock()
		return "", err
	}
	state := readState(view.Project)
	stored, proposal := pendingProposal(state)
	if stored != nil && stored.Has("sources") && view.Proposal != nil && view.Proposal.Stale && view.Proposal.Status == "ready" {
		w.mu.Unlock()
		return "", errors.New(view.Proposal.Message)
	}
	if view.Busy || proposal == nil || !dynvalue.StrictEqual(proposal.Value("id"), id) || !dynvalue.StrictEqual(proposal.Value("status"), "ready") ||
		(view.Proposal != nil && view.Proposal.Stale) {
		w.mu.Unlock()
		return "", errProposalNotApplicable
	}
	pass := dynvalue.ToString(proposal.Value("pass"))
	early := pass == "story" || pass == "cast"
	if edit != nil && pass != "story" || castEdit != nil && pass != "cast" {
		w.mu.Unlock()
		return "", errProposalNotApplicable
	}
	if pass != "treatment" && !early && !(pass == "scenes" && stored.Has("sources")) && !view.TreatmentApproved {
		w.mu.Unlock()
		return "", errors.New(textPairApprovalStale)
	}
	if !early && len(initial.problems) > 0 {
		w.mu.Unlock()
		return "", errors.New(strings.Join(initial.problems, " "))
	}
	before := documentsFrom(dynvalue.GetPath(stored, "proposal", "before"))
	after, err := w.selectedResult(view.Project, stored, proposal, before)
	if err != nil {
		w.mu.Unlock()
		return "", err
	}
	if pass == "bounds" {
		if err := checkBoundaryAlignment(initial, before, after); err != nil {
			w.mu.Unlock()
			return "", err
		}
	}
	expected := hashesFrom(stored.Value("expectedHashes"))
	if early {
		defer w.mu.Unlock()
		b, err := w.checkedBasis(view.Project, stored, false)
		if err != nil {
			return "", err
		}
		if pass == "cast" {
			return view.Project, w.publishCast(view.Project, state, proposal, b, after, castEdit)
		}
		return view.Project, w.publishStory(view.Project, state, proposal, after.Scenes, edit, b.story)
	}

	w.preparing[view.Project] = true
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.preparing, view.Project)
		w.mu.Unlock()
	}()

	publication := Publication{Project: view.Project, Pass: pass, Before: before, After: after, ExpectedHashes: expected}
	if stored.Has("sources") {
		publication.CheckSources = func() error { return w.checkBasis(view.Project, stored) }
	}
	publication.Finalize = func(stage string) ([]scenarioapply.Change, error) {
		published, err := readInputs(stage)
		if err != nil {
			return nil, err
		}
		if pass == "treatment" {
			previous, hasPrevious := dynvalue.AsObject(state.Value("approval"))
			state.Set("approval", published.approval.object())
			if published.documents.Scenes != nil {
				var before *hashes
				if hasPrevious {
					before = hashesFrom(previous)
				}
				markScenesReview(state, published.approval, before)
			} else {
				state.Set("needsScenesReview", false)
			}
		} else if published.scenesReady {
			if pass == "scenes" && stored.Has("sources") {
				if !published.pairValid {
					return nil, errors.New(textPairApprovalStale)
				}
				state.Set("approval", published.approval.object())
			}
			state.Set("scenesApproval", scenesApproval(published))
			clearScenesReview(state)
		} else {
			// Частичная доработка может оставить пометки у соседа: её применение
			// сохраняет черновик, но не утверждает весь сценарий за пользователя.
			markScenesReview(state, published.approval, nil)
		}
		proposal.Set("status", "applied")
		proposal.Set("stale", false)
		proposal.Set("after", after.object())
		changes := stateChanges(state)
		if link := stored.Value("checkIssue"); link != dynvalue.Undefined {
			marked, err := markCheckIssueFixed(stage, link, before, after)
			if err != nil {
				return nil, err
			}
			if marked {
				data, err := scenarioapply.ReadFile(stage, CheckPath)
				if err != nil {
					return nil, err
				}
				changes = append(changes, scenarioapply.Change{Path: CheckPath, Next: data})
			}
		}
		return changes, nil
	}
	if err := w.options.Publish(publication); err != nil {
		return "", err
	}

	return view.Project, nil
}

// markScenesReview — новое утверждение пары при существующем сценарии: сцены требуют пересмотра,
// а виды входов, изменившиеся с прежнего утверждения пары, накапливаются в reviewInputs. Без них
// после утверждения пары причина пересмотра терялась бы: текущие хеши уже совпадают с новым
// утверждением. previous — прежнее утверждение пары (nil — его не было).
func markScenesReview(state *dynvalue.Object, current, previous *hashes) {
	reasons := stringItems(state.Value("reviewInputs"))
	if previous != nil {
		reasons = mergeCategories(reasons, changedCategories(current, previous))
	}
	state.Set("needsScenesReview", true)
	if len(reasons) > 0 {
		state.Set("reviewInputs", stringArray(reasons))
	} else {
		state.Delete("reviewInputs")
	}
}

// clearScenesReview — сцены утверждены заново: признак и причины пересмотра сбрасываются.
func clearScenesReview(state *dynvalue.Object) {
	state.Set("needsScenesReview", false)
	state.Delete("reviewInputs")
}

// scenesApproval — { hashes, sceneHash } утверждения сцен.
func scenesApproval(input *inputs) *dynvalue.Object {
	approval := dynvalue.NewObject()
	approval.Set("hashes", input.approval.object())
	hash, _ := input.hashes.get("plan/scenes.json")
	if hash != nil {
		approval.Set("sceneHash", *hash)
	} else {
		approval.Set("sceneHash", nil)
	}
	return approval
}

// approveStory утверждает уже сохранённый сюжет без запуска агента.
func (w *Workflow) approveStory(project string) error {
	snapshot, err := w.readStorySnapshot(project)
	if err != nil {
		return err
	}
	approval := snapshot.approval()
	if approval == nil {
		return errors.New("Для утверждения сохраните логлайн и сюжет.")
	}
	return w.saveApproval(snapshot.current.project, "storyApproval", approval)
}

// approveCast утверждает сохранённый состав и его связи с эпизодами.
func (w *Workflow) approveCast(project string) error {
	input, err := w.readCastInputs(project)
	if err != nil {
		return err
	}
	approval, err := input.approval()
	if err != nil {
		return err
	}
	return w.saveApproval(input.story.current.project, "castApproval", approval)
}

// saveApproval меняет только одно решение автора. Чтение других клипов
// уже завершено, файл ожидающего предложения не участвует в публикации.
func (w *Workflow) saveApproval(root, key string, approval *hashes) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.busy(root) {
		return errors.New(textCheckBusy)
	}
	state := readApprovals(root)
	state.Set(key, approval.object())
	return scenarioapply.NewStore(w.options.LocalDir).Publish(root, []scenarioapply.Change{approvalChange(state)})
}

// ApproveCurrent — scenarioWorkflow.approveCurrent: утверждение сохранённой пары без агента.
func (w *Workflow) ApproveCurrent(project string) (View, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	view, _, err := w.view(project)
	if err != nil {
		return View{}, err
	}
	if !view.CanApproveCurrent {
		return View{}, blocked(view, textPairApprovalUnavailable)
	}
	input, err := readInputs(view.Project)
	if err != nil {
		return View{}, err
	}
	state := readState(view.Project)
	if approval, ok := dynvalue.AsObject(state.Value("approval")); input.documents.Scenes != nil && ok && !input.matchesApproval(approval) {
		markScenesReview(state, input.approval, hashesFrom(approval))
	}
	state.Set("approval", input.approval.object())
	if err := writeState(view.Project, state); err != nil {
		return View{}, err
	}
	view, _, err = w.view(view.Project)
	return view, err
}

// ApproveScenes — scenarioWorkflow.approveScenes: ручная постановка требует собственного явного
// утверждения после изменения частей.
func (w *Workflow) ApproveScenes(project string) (View, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	view, _, err := w.view(project)
	if err != nil {
		return View{}, err
	}
	if !view.CanApproveScenes {
		return View{}, blocked(view, textScenesApprovalUnavailable)
	}
	input, err := readInputs(view.Project)
	if err != nil {
		return View{}, err
	}
	state := readState(view.Project)
	state.Set("scenesApproval", scenesApproval(input))
	clearScenesReview(state)
	if err := writeState(view.Project, state); err != nil {
		return View{}, err
	}
	view, _, err = w.view(view.Project)
	return view, err
}

// Discard — scenarioWorkflow.discard: удаление ожидающего предложения из записи прохода.
func (w *Workflow) Discard(project, id string) (View, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	input, err := readInputs(project)
	if err != nil {
		return View{}, err
	}
	state := readState(input.project)
	_, proposal := pendingProposal(state)
	if proposal == nil || !dynvalue.StrictEqual(proposal.Value("id"), id) {
		return View{}, errors.New(textProposalMissing)
	}
	state.Delete("pending")
	changes := stateChanges(state)
	if proposal.Value("pass") == "story" || proposal.Value("pass") == "cast" {
		// До разметки файла утверждений может ещё не быть.
		changes = []scenarioapply.Change{pendingChange(state)}
	}
	if err := writeStateChanges(input.project, changes); err != nil {
		return View{}, err
	}
	view, _, err := w.view(input.project)
	return view, err
}

// optionalString читает необязательное пояснение предложения, не меняя сохраняемый сценарий.
func optionalString(value any) string { text, _ := value.(string); return text }
