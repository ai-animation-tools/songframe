package app

import (
	"context"
	"errors"
	"songframe/internal/projectgit"

	"songframe/internal/agents"
	"songframe/internal/dashboard"
	"songframe/internal/desktop"
	"songframe/internal/jobs"
	"songframe/internal/production"
	"songframe/internal/scenarioworkflow"
	"songframe/internal/speech"
	"songframe/internal/spend"
	"songframe/internal/staticshot"
	"songframe/internal/wire"
)

// Тексты ошибок маршрутов производства.
const (
	textPackageBusy            = "Для этого пакета уже выполняется задание. Дождитесь завершения."
	textOwnVideoUnavailable    = "Своё видео плана недоступно: проход производства не подключён."
	textShotBusy               = "Для этого кадра уже выполняется задание. Дождитесь завершения."
	textScenarioReviewRequired = "Кастинг, части сценария или исходники изменились: проверьте и утвердите актуальный сценарий на странице «Сценарий»."
)

func textScenarioReviewFailed(reason string) string {
	return "Не удалось проверить актуальность сценария: " + reason
}

// ProductionFlow — то, что маршрутам производства нужно от прохода агента производства:
// занятость плана и непринятые предложения агента. nil — прохода нет, планы не
// заняты и предложений нет.
type ProductionFlow interface {
	// Busy — у плана shot (и пакета packageDir, если задан) идёт задание прохода.
	Busy(project, shot, packageDir string) bool
	// Proposals — непринятые предложения агента по планам и подпись «Ждут вашего действия».
	Proposals(project string) map[string]Proposal
	// CreateOwnVideo — новая попытка своего видео плана без описания и опор попытки, с необязательными
	// входами и промптом пользователя; возвращает её папку.
	CreateOwnVideo(ctx context.Context, project, shot string, generation production.OwnVideoGeneration) (string, error)
	// ViewGate — занятие чтения вида производства на время записи вопроса и ответа применения
	// (productionworkflow.Workflow.ViewGate); вызывающий снимает его возвращённой функцией.
	ViewGate() (release func())
}

// Proposal — непринятое предложение агента для плана: сам документ и его подпись внимания.
type Proposal struct {
	Value     []byte
	Attention string
}

// ProductionService реализует window.api.production: просмотр пакетов, ответы на вопросы,
// оценку и одноразовое согласие стоимости, отправку, получение, повтор и приёмку. Состояние
// оценок и заданий принадлежит production.Service; здесь — проверки маршрутов:
// доступ к сервису (выбор и вход провайдера), занятость прохода агента и проблема
// актуальности сценария.
type ProductionService struct {
	production *production.Service
	access     *agents.AccessChecker
	workflow   *scenarioworkflow.Workflow
	flow       ProductionFlow
}

// NewProductionService связывает группу с доменным сервисом, проверкой доступа и сценарным
// проходом (для проблемы «проверьте сценарий»); flow — проход агента производства или nil.
func NewProductionService(service *production.Service, access *agents.AccessChecker, workflow *scenarioworkflow.Workflow, flow ProductionFlow) *ProductionService {
	return &ProductionService{production: service, access: access, workflow: workflow, flow: flow}
}

// reviewProblem возвращает проблему актуальности сценария: он требует проверки после правки
// кастинга, частей сценария или исходников.
func reviewProblem(workflow *scenarioworkflow.Workflow, project string) string {
	if workflow == nil {
		return ""
	}
	view, err := workflow.View(project)
	if err != nil {
		return textScenarioReviewFailed(err.Error())
	}
	if view.ScenesNeedReview {
		return textScenarioReviewRequired
	}
	return ""
}

// idle — productionIdle: пакет не занят проходом агента производства.
func (s *ProductionService) idle(project, packageDir string) error {
	if s.flow == nil {
		return nil
	}
	view, err := production.ReadPackage(project, packageDir)
	if err == nil && view != nil && s.flow.Busy(project, view.Shot, packageDir) {
		return errors.New(textPackageBusy)
	}
	return nil
}

// packageAccess — requirePackageAccess: выбор и вход провайдера сохранённого запроса.
func (s *ProductionService) packageAccess(ctx context.Context, project, packageDir string) error {
	return production.RequirePackageAccess(ctx, project, packageDir, func(ctx context.Context, project, kind string) error {
		if s.access == nil {
			return nil
		}
		selected := project
		return s.access.RequireAccess(ctx, &selected, kind)
	})
}

// View — production.view: планы, пакеты, сломанные папки и проблемы; непринятые предложения
// агента видны в списке и попадают в «Ждут вашего действия».
func (s *ProductionService) View(project string) (production.View, error) {
	// Применение текста с ответом пишет вопрос и ответ подряд: вид их не разделяет.
	if s.flow != nil {
		defer s.flow.ViewGate()()
	}
	view, err := production.ViewProduction(project)
	if err != nil {
		return wire.Done(view, err)
	}
	// Извлечение карточек принадлежит заданиям, а не времени ответа чтения страницы.
	if err := s.production.ScheduleCardFrames(project, view); err != nil {
		view.Problems = append(view.Problems, "Не удалось запустить подготовку картинок: "+err.Error())
	}
	if problem := reviewProblem(s.workflow, project); problem != "" {
		view.Problems = append(view.Problems, problem)
	}
	if s.flow != nil {
		proposals := s.flow.Proposals(project)
		for _, shot := range view.Shots {
			if proposal, found := proposals[shot.ID]; found {
				shot.Proposal = proposal.Value
				if shot.Attention == nil && proposal.Attention != "" {
					attention := proposal.Attention
					shot.Attention = &attention
				}
			}
		}
	}
	return wire.Done(view, nil)
}

// Decide — ответ на вопрос пакета (кроме send).
func (s *ProductionService) Decide(project, packageDir, verdict, note, decisionToken, noteScope string) error {
	if err := s.idle(project, packageDir); err != nil {
		return err
	}
	return s.production.Decide(project, packageDir, verdict, note, decisionToken, noteScope)
}

// ReopenFrame — вернуть утверждённую опору на доработку.
func (s *ProductionService) ReopenFrame(project, packageDir, frame, note, noteScope string) error {
	if err := s.idle(project, packageDir); err != nil {
		return err
	}
	return s.production.ReopenFrame(project, packageDir, frame, note, noteScope)
}

// RestoreFrame — прежний вариант опоры variant (имя из Variants представления) снова кандидат.
func (s *ProductionService) RestoreFrame(project, packageDir, frame, variant string) error {
	if err := s.idle(project, packageDir); err != nil {
		return err
	}
	return s.production.RestoreFrame(project, packageDir, frame, variant)
}

// ReplaceFrame — свой файл source (абсолютный путь из диалога выбора) вместо утверждённой опоры.
func (s *ProductionService) ReplaceFrame(project, packageDir, frame, source string) error {
	if err := s.idle(project, packageDir); err != nil {
		return err
	}
	return s.production.ReplaceFrame(project, packageDir, frame, source)
}

// KeepPackageForScene — оставить неотправленный пакет в силе для текущей постановки.
func (s *ProductionService) KeepPackageForScene(project, packageDir string) error {
	if err := s.idle(project, packageDir); err != nil {
		return err
	}
	return s.production.KeepPackageForScene(project, packageDir)
}

// AddKeyframeNote — необязательное указание к опоре до её создания.
func (s *ProductionService) AddKeyframeNote(project, packageDir, frame, note, noteScope string) error {
	if err := s.idle(project, packageDir); err != nil {
		return err
	}
	return s.production.AddKeyframeNote(project, packageDir, frame, note, noteScope)
}

// SetKeyframeNote — включить или снять замечание к опорам.
func (s *ProductionService) SetKeyframeNote(project, packageDir string, id float64, active bool) error {
	if err := s.idle(project, packageDir); err != nil {
		return err
	}
	return s.production.SetKeyframeNote(project, packageDir, id, active)
}

// Quote — оценка стоимости показанного запроса и одноразовый token согласия.
func (s *ProductionService) Quote(ctx context.Context, project, packageDir, expectedSha, decisionToken string) (production.Quote, error) {
	if err := s.packageAccess(ctx, project, packageDir); err != nil {
		return production.Quote{}, err
	}
	if err := s.idle(project, packageDir); err != nil {
		return production.Quote{}, err
	}
	return wire.Done(s.production.Quote(project, packageDir, expectedSha, decisionToken))
}

// Submit — платная отправка по показанной оценке; новое согласие на каждую отправку.
func (s *ProductionService) Submit(ctx context.Context, project, packageDir, expectedSha, decisionToken, quoteToken, unknownCostConsentToken string) (jobs.Info, error) {
	if err := s.packageAccess(ctx, project, packageDir); err != nil {
		return jobs.Info{}, err
	}
	if err := s.idle(project, packageDir); err != nil {
		return jobs.Info{}, err
	}
	return wire.Done(s.production.Submit(project, packageDir, expectedSha, decisionToken, quoteToken, unknownCostConsentToken))
}

// Resume — получение по сохранённому ID задания без новой отправки.
func (s *ProductionService) Resume(ctx context.Context, project, packageDir string) (jobs.Info, error) {
	provider, err := production.RetrievalProvider(project, packageDir)
	if err != nil {
		return jobs.Info{}, err
	}
	if provider != "" && s.access != nil {
		if err := s.access.RequireProviderLogin(ctx, provider); err != nil {
			return jobs.Info{}, err
		}
	}
	if err := s.idle(project, packageDir); err != nil {
		return jobs.Info{}, err
	}
	return wire.Done(s.production.Resume(project, packageDir))
}

// AttachResult — неизвестный исход: файл из истории генераций сервиса становится оригиналом.
// Файлы уже на диске. Принадлежность попытки и отсутствие ID проверяет production,
// текущий выбор сервиса и вход в него для копирования не нужны.
func (s *ProductionService) AttachResult(project, packageDir string, files []string, partial bool) (jobs.Info, error) {
	if err := s.idle(project, packageDir); err != nil {
		return jobs.Info{}, err
	}
	return wire.Done(s.production.AttachResult(project, packageDir, files, partial))
}

// AttachManual — видео, созданное вне приложения по пакету ручной генерации, становится оригиналом.
// Вход в сервис провайдера не нужен: видео уже создано и только копируется в попытку.
func (s *ProductionService) AttachManual(project, packageDir string, result production.ManualResult) (jobs.Info, error) {
	if err := s.idle(project, packageDir); err != nil {
		return jobs.Info{}, err
	}
	return wire.Done(s.production.AttachManual(project, packageDir, result))
}

// ReplaceManual — другое видео вместо загруженного вручную и ещё не принятого: новый файл
// проверяется до записей, прежняя копия в попытке заменяется, сведения попытки остаются.
func (s *ProductionService) ReplaceManual(project, packageDir string, result production.ManualResult) (jobs.Info, error) {
	if err := s.idle(project, packageDir); err != nil {
		return jobs.Info{}, err
	}
	return wire.Done(s.production.ReplaceManual(project, packageDir, result))
}

// OwnVideoStart — запущенная загрузка своего видео: папка новой попытки (страница сразу открывает
// её) и задание загрузки.
type OwnVideoStart struct {
	PackageDir string    `json:"packageDir"`
	Job        jobs.Info `json:"job"`
}

// AttachOwnVideo — своё видео плана: файл, источник, входы и промпт проверяются до записей, затем
// проход создаёт попытку без описания и опор попытки (с входами и промптом, если пользователь их
// указал), а видео загружается в неё тем же заданием, что результат ручной генерации. Сервис провайдера не участвует, вход в него не нужен. Если задание не
// запустилось, попытка остаётся ждать видео: загрузить его можно на её шаге «Своё видео».
func (s *ProductionService) AttachOwnVideo(ctx context.Context, project, shot string, result production.ManualResult, generation production.OwnVideoGeneration) (OwnVideoStart, error) {
	if s.flow == nil {
		return OwnVideoStart{}, errors.New(textOwnVideoUnavailable)
	}
	if err := production.CheckManualResult(result); err != nil {
		return OwnVideoStart{}, err
	}
	if err := production.CheckOwnVideoGeneration(generation); err != nil {
		return OwnVideoStart{}, err
	}
	directory, err := s.flow.CreateOwnVideo(ctx, project, shot, generation)
	if err != nil {
		return OwnVideoStart{}, err
	}
	job, err := s.production.AttachManual(project, directory, result)
	if err != nil {
		return OwnVideoStart{}, err
	}
	return wire.Done(OwnVideoStart{PackageDir: directory, Job: job}, nil)
}

// MarkNotCreated — неизвестный исход: генерации нет, попытка снова ждёт подтверждения.
func (s *ProductionService) MarkNotCreated(ctx context.Context, project, packageDir string) error {
	view, err := production.ReadPackage(project, packageDir)
	if err != nil {
		return err
	}
	// После записи решения остался только местный переход к новому вопросу.
	if view == nil || view.Request == nil || !view.Request.NotCreatedRecovery {
		if err := s.packageAccess(ctx, project, packageDir); err != nil {
			return err
		}
	}
	if err := s.idle(project, packageDir); err != nil {
		return err
	}
	return s.production.MarkNotCreated(project, packageDir)
}

// SelectImage — выбор кандидата опоры.
func (s *ProductionService) SelectImage(project, packageDir string, index float64, expectedResultToken string) error {
	if err := s.idle(project, packageDir); err != nil {
		return err
	}
	return s.production.SelectImage(project, packageDir, index, expectedResultToken)
}

// Regenerate — подготовка повтора по сохранённому запросу; выбор провайдера проверяется без входа
// в сервис. Повтор не создаёт пакет одновременно с применением предложения того же кадра.
func (s *ProductionService) Regenerate(project, shot, packageDir string) (jobs.Info, error) {
	if s.flow != nil && s.flow.Busy(project, shot, "") {
		return jobs.Info{}, errors.New(textShotBusy)
	}
	return wire.Done(s.production.Regenerate(project, shot, packageDir))
}

// Accept — приёмка полученного видео в assets.
func (s *ProductionService) Accept(project, shot, packageDir string, options production.AcceptOptions) (jobs.Info, error) {
	if err := s.idle(project, packageDir); err != nil {
		return jobs.Info{}, err
	}
	projectgit.Before(context.Background(), project, projectgit.OperationShotAccept)
	return wire.Done(s.production.Accept(project, shot, packageDir, options))
}

// Recut — production:recut: новый участок принятого плана из оригинала комплекта, без повторной
// загрузки и новой записи расхода. Перед изменением комплекта — снимок Git клипа, как у приёмки.
func (s *ProductionService) Recut(project, shot string, options production.AcceptOptions) (jobs.Info, error) {
	if s.flow != nil && s.flow.Busy(project, shot, "") {
		return jobs.Info{}, errors.New(textShotBusy)
	}
	projectgit.Before(context.Background(), project, projectgit.OperationShotAccept)
	return wire.Done(s.production.Recut(project, shot, options))
}

// KeepAcceptedForScene — production:keepAcceptedForScene: принятое видео плана остаётся в силе для
// изменённой постановки. Перед записью — снимок Git клипа, чтобы решение можно было вернуть.
func (s *ProductionService) KeepAcceptedForScene(project, shot string) error {
	if s.flow != nil && s.flow.Busy(project, shot, "") {
		return errors.New(textShotBusy)
	}
	projectgit.Before(context.Background(), project, projectgit.OperationProductionApply)
	return s.production.KeepAcceptedForScene(project, shot)
}

// RecutPreview — production:recutPreview: предпросмотр нового участка принятого плана под звук окна песни.
func (s *ProductionService) RecutPreview(ctx context.Context, project, shot string, options production.AcceptOptions) (*production.CutPreview, error) {
	return wire.Done(s.production.RecutPreview(ctx, project, shot, options))
}

// TakeFrame — production:takeFrame: кадр frame принятого видео плана без эффекта в PNG полного
// размера в папке загрузок пользователя под именем папки проекта — для референсов и своих опор.
// Файлы проекта не меняются.
func (s *ProductionService) TakeFrame(ctx context.Context, project, shot string, frame int) (*production.AcceptedFrame, error) {
	folder, err := desktop.DownloadsDir()
	if err != nil {
		return nil, err
	}
	return wire.Done(production.TakeAcceptedFrame(ctx, project, shot, frame, folder))
}

// ContactSheet — техническая сводка пакета: задание contact_sheet с одним шагом.
func (s *ProductionService) ContactSheet(project, packageDir string) (jobs.Info, error) {
	if err := s.idle(project, packageDir); err != nil {
		return jobs.Info{}, err
	}
	return wire.Done(s.production.ContactSheet(project, packageDir))
}

// Park — отложить пакет в очередь.
func (s *ProductionService) Park(project, packageDir string) error {
	if err := s.idle(project, packageDir); err != nil {
		return err
	}
	return s.production.Park(project, packageDir)
}

// speechLimits — длительность запроса пакета и lipSync провайдера видео проекта из реестра.
func speechLimits(project, packageDir string) (speech.Limits, error) {
	seconds, lipSync, err := production.SpeechLimits(project, packageDir)
	limits := speech.Limits{RequestSeconds: seconds}
	if lipSync != nil {
		limits.LipSync = &speech.Range{Min: lipSync.Min, Max: lipSync.Max}
	}
	return limits, err
}

// SpeechPlan — строки песни в окне речевого плана и предложенные границы среза.
func (s *ProductionService) SpeechPlan(project, shot, packageDir string) (speech.Plan, error) {
	limits, err := speechLimits(project, packageDir)
	if err != nil {
		return speech.Plan{}, err
	}
	return wire.Done(speech.PlanFor(project, shot, limits))
}

// AcceptedKit — источник генерации, опоры, промпт и срез речи принятого плана по его комплекту;
// nil — комплекта из генерации нет. Рабочий пакет попытки к этому моменту уже удалён приёмкой.
func (s *ProductionService) AcceptedKit(project, shot string) (*production.AcceptedKit, error) {
	return wire.Done(production.AcceptedKitFor(project, shot))
}

// Spend — production:spend: расход плана по журналу отправок и живым попыткам — число попыток и
// отправок, суммы в исходных единицах, неизвестный расход и стоимость секунды принятого материала.
func (s *ProductionService) Spend(project, shot string) (spend.Summary, error) {
	return wire.Done(production.SpendFor(project, shot))
}

// ProjectSpend — production:projectSpend: расход клипа по всем планам реестра — суммы по единицам
// и источникам с планами, планы без цены и с неизвестным списанием, счётчики отправок.
func (s *ProductionService) ProjectSpend(project string) (production.ProjectSpend, error) {
	return wire.Done(production.ProjectSpendFor(project))
}

// SetSpendAmount — production:setSpendAmount: указать или исправить стоимость записи расхода,
// которую не сообщил сервис; amount null снимает её. Пишет только plan/spend.json.
func (s *ProductionService) SetSpendAmount(project string, ref spend.Ref, amount *float64, unit string) error {
	return production.SetSpendAmount(project, ref, amount, unit)
}

// PriceAccepted — production:priceAccepted: цена принятого плана без записи в журнале.
func (s *ProductionService) PriceAccepted(project, shot string, amount float64, unit string) error {
	return production.PriceAccepted(project, shot, amount, unit)
}

// ResultMedia — production:resultMedia: длина, кадр и частота показанного оригинала попытки по
// ffprobe; окно приёмки по ним решает, можно ли принять видео целиком. null — оригинала нет.
func (s *ProductionService) ResultMedia(ctx context.Context, project, packageDir string) (*production.ResultMedia, error) {
	return wire.Done(production.ResultMediaFor(ctx, project, packageDir))
}

// KitMedia — production:kitMedia: длина, кадр и частота оригинала принятого комплекта по ffprobe;
// окно «Изменить участок» по ним знает границы оригинала. null — оригинала в комплекте нет.
func (s *ProductionService) KitMedia(ctx context.Context, project, shot string) (*production.ResultMedia, error) {
	return wire.Done(production.KitMediaFor(ctx, project, shot))
}

// AcceptCleanup — production:acceptCleanup: другие попытки плана, которые удалит приёмка пакета
// packageDir, с оплаченной генерацией или загруженным видео и их ценой; окно приёмки называет их до
// нажатия. Только чтение.
func (s *ProductionService) AcceptCleanup(project, shot, packageDir string) ([]production.CleanupAttempt, error) {
	return wire.Done(production.AcceptCleanupFor(project, shot, packageDir))
}

// CutPreview — production:cutPreview: предпросмотр участка оригинала попытки так, как его примет
// приёмка (скорость, удержания, окно плана), под звук окна песни, со строками песни окна.
func (s *ProductionService) CutPreview(ctx context.Context, project, packageDir string, options production.AcceptOptions) (*production.CutPreview, error) {
	return wire.Done(production.CutPreviewFor(ctx, project, packageDir, options))
}

// PrepareSpeech — точный срез WAV липсинка инструментом cut_speech; прежний срез пакета заменяется.
func (s *ProductionService) PrepareSpeech(project, packageDir string, bounds *production.Bounds) (*production.PackageView, error) {
	if err := s.idle(project, packageDir); err != nil {
		return nil, err
	}
	limits, err := speechLimits(project, packageDir)
	if err != nil {
		return nil, err
	}
	// Без липсинка у провайдера видео создаётся вручную вне приложения: допустимую длину звука
	// приложение не знает и не ограничивает.
	if bounds != nil && limits.LipSync != nil && (bounds.End-bounds.Start < limits.LipSync.Min-1e-6 || bounds.End-bounds.Start > limits.LipSync.Max+1e-6) {
		return nil, errors.New(production.TextSpeechDuration(limits.LipSync.Min, limits.LipSync.Max))
	}
	return wire.Done(s.production.PrepareSpeech(project, packageDir, bounds))
}

// ReopenQuestion — снова задать вопрос о полученном результате.
func (s *ProductionService) ReopenQuestion(project, packageDir string) error {
	return s.production.ReopenQuestion(project, packageDir)
}

// DiscardAttempt — удалить пакет попытки целиком.
func (s *ProductionService) DiscardAttempt(project, packageDir string) error {
	return s.production.DiscardAttempt(project, packageDir)
}

// ExportBundleOptions — ExportBundleOptions контракта.
type ExportBundleOptions struct {
	Target string `json:"target"`
	Copy   bool   `json:"copy"`
}

// ExportBundle — задание сборки пакета для монтажёра в пустую папку; проверок доступа маршрут не
// имеет: пакет собирается из уже принятых материалов без провайдеров.
func (s *ProductionService) ExportBundle(project string, options ExportBundleOptions) (jobs.Info, error) {
	return wire.Done(s.production.ExportBundle(project, options.Target, options.Copy))
}

// ListBundles — собранные пакеты для монтажёра внутри plan/batches.
func (s *ProductionService) ListBundles(project string) ([]production.Bundle, error) {
	return wire.Done(production.ListBundles(project))
}

// RemoveBundle — удаление собранного пакета для монтажёра.
func (s *ProductionService) RemoveBundle(project, path string) error {
	return s.production.RemoveBundle(project, path)
}

// DashboardService реализует window.api.dashboard: карточки планов на странице «Сцены».
type DashboardService struct {
	workflow *scenarioworkflow.Workflow
}

// NewDashboardService — дашборд с проблемой актуальности сценария из сценарного прохода.
func NewDashboardService(workflow *scenarioworkflow.Workflow) *DashboardService {
	return &DashboardService{workflow: workflow}
}

// View — dashboard.view: только чтение файлов проекта.
func (s *DashboardService) View(project string) (dashboard.View, error) {
	view, err := dashboard.ViewDashboard(project)
	if err != nil {
		return wire.Done(view, err)
	}
	if problem := reviewProblem(s.workflow, project); problem != "" {
		view.Problems = append(view.Problems, problem)
	}
	return wire.Done(view, nil)
}

// StaticShot — шаг «Сборка» попытки плана из опор: опоры-состояния, моменты смены, параметры и
// последний предпросмотр. Только чтение.
func (s *ProductionService) StaticShot(project, packageDir string) (staticshot.View, error) {
	return wire.Done(s.production.StaticShot(project, packageDir))
}

// SaveStaticRecipe — моменты смены и параметры сборки плана из опор попытки.
func (s *ProductionService) SaveStaticRecipe(project, packageDir string, recipe staticshot.Recipe) (staticshot.View, error) {
	if err := s.idle(project, packageDir); err != nil {
		return staticshot.View{}, err
	}
	return wire.Done(s.production.SaveStaticRecipe(project, packageDir, recipe))
}

// BuildStatic — задание сборки предпросмотра плана из опор из утверждённых опор.
func (s *ProductionService) BuildStatic(project, packageDir string) (jobs.Info, error) {
	if err := s.idle(project, packageDir); err != nil {
		return jobs.Info{}, err
	}
	return wire.Done(s.production.BuildStatic(project, packageDir))
}

// AcceptStatic — приёмка свежего предпросмотра плана из опор в assets/shots/Mxx.
func (s *ProductionService) AcceptStatic(project, shot, packageDir string, replace bool, expected []production.CleanupAttempt) (jobs.Info, error) {
	if err := s.idle(project, packageDir); err != nil {
		return jobs.Info{}, err
	}
	projectgit.Before(context.Background(), project, projectgit.OperationShotAccept)
	return wire.Done(s.production.AcceptStatic(project, shot, packageDir, replace, expected))
}
