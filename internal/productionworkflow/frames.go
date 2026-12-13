package productionworkflow

import (
	"context"
	"errors"
	"math"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"songframe/internal/derivedshot"
	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediafile"
	"songframe/internal/mediaproviders"
	"songframe/internal/production"
)

// framesPlan — проверенный запуск следующей опоры: контекст плана, описание опоры из плана
// пакета, замечания к ней и провайдер изображений проекта.
type framesPlan struct {
	context *Context
	prompt  any
	notes   []string
	info    mediaproviders.Info
	hashes  *dynvalue.Object
}

// ensureFramesAvailable обновляет предложение через вид плана и возвращает ту же причину,
// что видна в карточке. Импорту не нужны промпт, происхождение стыка и лимит генератора.
func (w *Workflow) ensureFramesAvailable(project, shot, packageDir string, generate bool) (*Context, error) {
	c, err := ReadContext(project, shot, packageDir)
	if err != nil {
		return nil, err
	}
	if c.DerivedFrom != "" {
		return nil, errors.New(derivedshot.Reason(c.DerivedFrom))
	}
	view, err := w.view(c.Project, shot, packageDir)
	if err != nil {
		return nil, err
	}
	// После обновления задания проверяем предложение всего плана, включая другие попытки.
	if !view.Busy && w.store.Read(c.Project, shot).active() {
		return nil, errors.New(textResolveProposalFirstError)
	}
	if reason := view.Reasons.Frames; reason != nil {
		return nil, errors.New(*reason)
	}
	if reason := view.Reasons.GenerateFrame; generate && reason != nil {
		return nil, errors.New(*reason)
	}
	return c, nil
}

// framesForImport — контекст импорта: обычные условия опор либо замена кандидата той опоры, о
// которой открыт вопрос. Замена не требует замечания: Apply задаст вопрос о новом файле.
func (w *Workflow) framesForImport(project, shot, packageDir string, images []FrameCandidate) (*Context, error) {
	view, err := w.view(project, shot, packageDir)
	if err != nil {
		return nil, err
	}
	if view.ReplaceFrame != nil && len(images) == 1 && images[0].ID == *view.ReplaceFrame {
		return ReadContext(view.Project, shot, packageDir)
	}
	return w.ensureFramesAvailable(project, shot, packageDir, false)
}

// planFrames — синхронная часть GenerateFrames до запуска генерации: проверки, снимок
// входов, следующая опора по плану и провайдер изображений проекта. Снимок обходит выбранный
// пакет контекста (реальный путь), а не строку packageDir от renderer: иначе при пути проекта
// через ссылку один пакет попал бы в снимок дважды под разными ключами.
func (w *Workflow) planFrames(project, shot, packageDir string) (*framesPlan, error) {
	c, err := w.ensureFramesAvailable(project, shot, packageDir, true)
	if err != nil {
		return nil, err
	}
	if origins := production.CheckFrameOrigins(c.Project, c.PackageDir); len(origins.Problems) > 0 || len(origins.Missing) > 0 {
		return nil, errors.New(strings.Join(append(origins.Problems, origins.Missing...), " "))
	}
	hashes, err := Snapshot(c.Project, c.PackageDir, c.PackageDir, c.AllowedPaths)
	if err != nil {
		return nil, err
	}
	// Опоры создаются по одной: задание готовит следующую по плану, а решение по ней открывает следующую.
	target := c.NextFrame()
	prompt := c.promptForFrame(target)
	if prompt == nil {
		if undecided := c.UndecidedFrame(); undecided != nil {
			return nil, errors.New(textAcceptFrameFirst(undecided))
		}
		return nil, errors.New(textAllFramesCreated)
	}
	// Опору без промпта (своё описание) создать нечем: её делает пользователь своим файлом.
	if text, _ := dynvalue.Get(prompt, "prompt").(string); dynvalue.Trim(text) == "" {
		return nil, errors.New(textFramePromptMissing(target))
	}
	generation, err := projectGeneration(c.Project)
	if err != nil {
		return nil, err
	}
	provider := dynvalue.Get(dynvalue.Get(generation, "image"), "provider")
	if !mediaproviders.Supports(provider, mediaproviders.Image) {
		return nil, errors.New(textImageProviderRequired(providerTitles(mediaproviders.Image)))
	}
	info, _ := mediaproviders.Lookup(provider.(string))
	return &framesPlan{context: c, prompt: prompt, notes: c.FrameNotes(dynvalue.Get(prompt, "id")), info: info, hashes: hashes}, nil
}

// referenceEntities — сущность кастинга плана для каждого её изображения: путь от проекта
// (source/ и путь из images), как его пишет план опор в referencePaths.
func referenceEntities(cast *dynvalue.Array) map[string]mediaapi.ReferenceEntity {
	result := map[string]mediaapi.ReferenceEntity{}
	if cast == nil {
		return result
	}
	for _, entity := range cast.Items {
		id, _ := dynvalue.Get(entity, "id").(string)
		name, _ := dynvalue.Get(entity, "name").(string)
		kind, _ := dynvalue.Get(entity, "kind").(string)
		images, _ := dynvalue.AsArray(dynvalue.Get(entity, "images"))
		for _, image := range images {
			if file, ok := image.(string); ok && id != "" {
				result[path.Clean("source/"+file)] = mediaapi.ReferenceEntity{ID: id, Name: name, Kind: kind}
			}
		}
	}
	return result
}

// promptForFrame находит исходную запись опоры для карточки и запуска задания.
func (c *Context) promptForFrame(id any) any {
	for _, item := range c.FramePrompts.Items {
		if dynvalue.Get(item, "id") == id {
			return item
		}
	}
	return nil
}

// framePrompt — ProductionFramePrompt из плана опор пакета для запроса провайдеру.
func framePrompt(value any) mediaapi.FramePrompt {
	frame := mediaapi.FramePrompt{ReferencePaths: []string{}}
	frame.ID, _ = dynvalue.Get(value, "id").(string)
	frame.Role, _ = dynvalue.Get(value, "role").(string)
	frame.TimeSeconds, _ = dynvalue.Get(value, "timeSeconds").(float64)
	frame.Prompt, _ = dynvalue.Get(value, "prompt").(string)
	if paths, ok := dynvalue.AsArray(dynvalue.Get(value, "referencePaths")); ok {
		for _, path := range paths {
			text, _ := path.(string)
			frame.ReferencePaths = append(frame.ReferencePaths, text)
		}
	}
	return frame
}

// nearestApproved — утверждённая опора, ближайшая по времени к создаваемой frame: у неё поза и расстановка
// ближе всего к новому кадру, поэтому правка меняет меньше. Время — из плана опор пакета; при равенстве
// берётся более ранняя. nil — утверждённых нет или ни у одной нет строки в плане опор.
func nearestApproved(c *Context, frame mediaapi.FramePrompt, approved []mediaapi.ApprovedFrame) *mediaapi.ApprovedFrame {
	times := map[string]float64{}
	for _, item := range c.FramePrompts.Items {
		id, _ := dynvalue.Get(item, "id").(string)
		if seconds, ok := dynvalue.Get(item, "timeSeconds").(float64); ok && id != "" {
			times[id] = seconds
		}
	}
	var nearest *mediaapi.ApprovedFrame
	best := math.Inf(1)
	for index := range approved {
		seconds, ok := times[approved[index].ID]
		if !ok {
			continue
		}
		gap := math.Abs(seconds - frame.TimeSeconds)
		if gap < best || (nearest != nil && gap == best && seconds < times[nearest.ID]) {
			nearest, best = &approved[index], gap
		}
	}
	if nearest == nil {
		return nil
	}
	base := *nearest
	return &base
}

// GenerateFrames создаёт следующую по плану неутверждённую опору пакета.
// Провайдер-агент создаёт её заданием программы-агента (утверждённые опоры пакета — референсы
// согласованности, действующие замечания — исправления), запись предложения frames ждёт его
// завершения. Платный провайдер готовит неизменяемый запрос одной опоры и вопрос согласования в
// пакете; замечания входят в текст промпта, а значит в SHA и подтверждение цены. Пока готовится
// платный запрос, план занят. Доступ к провайдеру проверяет сервис до вызова.
func (w *Workflow) GenerateFrames(ctx context.Context, project, shot, packageDir string) (View, error) {
	w.mu.Lock()
	plan, err := w.planFrames(project, shot, packageDir)
	if err != nil {
		w.mu.Unlock()
		return View{}, err
	}
	c := plan.context
	frame := framePrompt(plan.prompt)
	if w.options.Media == nil {
		w.mu.Unlock()
		return View{}, errors.New(textImageAdapterMissing(plan.info.Title))
	}
	approved, err := approvedFrames(c)
	if err != nil {
		w.mu.Unlock()
		return View{}, err
	}
	// Провайдер без исполнителя-агента готовит платный запрос на одну опору.
	if plan.info.Executor == "" {
		if len(plan.notes) > 0 {
			frame.Prompt += framesCorrectionsLabel + strings.Join(plan.notes, " ")
		}
		planKey := key(c.Project, shot)
		w.busy[planKey] = true
		w.mu.Unlock()
		err := w.prepareImageRequest(ctx, mediaapi.ImagesInput{Project: c.Project, Shot: shot, PackageDir: c.PackageDir, Frames: []mediaapi.FramePrompt{frame}, ApprovedFrames: &approved})
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.busy, planKey)
		if err != nil {
			return View{}, err
		}
		return w.view(c.Project, shot, packageDir)
	}
	defer w.mu.Unlock()
	notes := slices.Clone(plan.notes)
	input := agentFrameInput(c, frame, approved)
	input.Shot, input.Notes = shot, &notes
	input.Frame, input.Scheme, input.CameraMoves = c.Frame, c.Scheme, c.CameraMoves
	// Неподвижная камера: фон у всех опор плана один, и следующая опора — правка утверждённой, а не новый кадр.
	if c.CameraStill && !c.StaticShot {
		input.EditBase = nearestApproved(c, frame, approved)
	}
	// Снимок вида из камеры — схема композиции опоры; включённый, но устаревший снимок останавливает генерацию:
	// интерфейс снимет новый по текущей точке съёмки.
	generation, err := projectGeneration(c.Project)
	if err != nil {
		return View{}, err
	}
	composition, err := c.composition(agentImageProvider(generation))
	if err != nil {
		return View{}, err
	}
	if snapshot, ok, err := compositionFor(composition, frame.Role); err != nil {
		return View{}, err
	} else if ok {
		input.Composition = &mediaapi.CompositionSnapshot{ApprovedFrame: mediaapi.ApprovedFrame{ID: frame.ID, Role: snapshot.Phase, Path: snapshot.Path},
			Characters: composition.figures - len(composition.Vehicles), Vehicles: len(composition.Vehicles)}
	}
	rules := c.RulesFor("frames")
	rules.FramePrompts = &dynvalue.Array{Items: []any{plan.prompt}}
	stored := &Stored{Tree: dynvalue.NewObject()}
	stored.Tree.Set("proposal", proposalTree(randomUUID(), "", "frames", keyframesBefore(c)))
	stored.Tree.Set("packageDir", c.PackageDir)
	stored.Tree.Set("target", c.PackageDir)
	stored.Tree.Set("hashes", plan.hashes)
	stored.Tree.Set("rules", rules.Tree())
	stored.Tree.Set("imageJob", true)
	input.BeforeStart = func(jobID string) error {
		stored.Proposal().Set("jobId", jobID)
		return w.store.Write(c.Project, shot, stored)
	}
	if _, err := w.generateImages(c.Project, input); err != nil {
		return View{}, err
	}
	return w.view(c.Project, shot, packageDir)
}

// approvedFrames — утверждённые опоры пакета контекста c с файлами: референсы согласованности
// следующего кадра (внешность, одежда, свет и расстановка). Их получают и агент, и платный
// провайдер. Ошибка — путь опоры вне пакета.
func approvedFrames(c *Context) ([]mediaapi.ApprovedFrame, error) {
	approved := []mediaapi.ApprovedFrame{}
	for _, item := range keyframes(c.Workflow) {
		if !dynvalue.Truthy(dynvalue.Get(item, "approved")) || !dynvalue.Truthy(dynvalue.Get(item, "path")) {
			continue
		}
		path, err := packageFile(c, dynvalue.Get(item, "path"))
		if err != nil {
			return nil, err
		}
		id, _ := dynvalue.Get(item, "id").(string)
		role, _ := dynvalue.Get(item, "role").(string)
		approved = append(approved, mediaapi.ApprovedFrame{ID: id, Role: role, Path: path})
	}
	return approved, nil
}

// agentFrameInput — вход задания опоры frame провайдеру-агенту без замечаний, схемы композиции и
// фактов кадра: утверждённые опоры approved, прежний вариант этой опоры и база опоры-состояния.
// Общий для GenerateFrames и подсчёта референсов в виде (frameReferences): обязательные картинки
// предела генератора считаются по одному и тому же входу.
func agentFrameInput(c *Context, frame mediaapi.FramePrompt, approved []mediaapi.ApprovedFrame) mediaapi.ImagesInput {
	input := mediaapi.ImagesInput{
		Project: c.Project, PackageDir: c.PackageDir, Frames: []mediaapi.FramePrompt{frame}, ApprovedFrames: &approved,
		ReferenceEntities: addShotFrameEntities(c, referenceEntities(c.Cast)),
	}
	if previous := previousFrameFile(c, frame.ID); previous != "" {
		input.PreviousFrames = []mediaapi.ApprovedFrame{{ID: frame.ID, Role: frame.Role, Path: previous}}
	}
	// Опора-состояние плана из опор — правка утверждённой базовой опоры: при сборке из неё
	// берётся только область, отличающаяся от базы, поэтому остальной кадр должен совпасть.
	if c.StaticShot && frame.ID != "K01" {
		for _, base := range approved {
			if base.ID == "K01" {
				input.StateBase = &mediaapi.ApprovedFrame{ID: base.ID, Role: base.Role, Path: base.Path}
			}
		}
	}
	return input
}

// keyframesBefore — before предложения опор: сериализованный JSON поля keyframes пакета, «[]» без него.
func keyframesBefore(c *Context) string {
	value := c.workflowValue("keyframes")
	if dynvalue.IsNullish(value) {
		return "[]"
	}
	return dynvalue.Stringify(value)
}

// CheckImportImages — проверка входа импорта опор: каждый
// выбранный файл — настоящее изображение (обычный файл PNG, JPEG или WebP по заголовку, который
// декодирует validate). nil — список не передан.
func CheckImportImages(images []FrameCandidate, validate func(string) bool) error {
	if images == nil || slices.ContainsFunc(images, func(image FrameCandidate) bool {
		return !mediafile.IsImage(image.Path) || !validate(image.Path)
	}) {
		return errors.New(TextActualImagesRequired)
	}
	return nil
}

// ImportFrames вместе с проверкой входа: свои изображения для
// любых неутверждённых опор пакета (утверждённую сначала возвращают на доработку) становятся
// готовым предложением опор без задания агента. Кандидаты — в порядке плана, без повторов, по
// абсолютным путям. Выбранные файлы копируются в папку предложений проекта (Store.pinCandidates):
// предложение ссылается на копии и запоминает SHA-256 их байтов, изменение копии делает его
// устаревшим. Файлы пакета не меняются: кандидатов регистрирует Apply.
func (w *Workflow) ImportFrames(project, shot, packageDir string, images []FrameCandidate) (View, error) {
	if err := CheckImportImages(images, w.options.ValidateImage); err != nil {
		return View{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	c, err := w.framesForImport(project, shot, packageDir, images)
	if err != nil {
		return View{}, err
	}
	open := []any{}
	for _, prompt := range c.FramePrompts.Items {
		// Копию другой опоры не загружают: её файл приходит при принятии источника.
		if isFrameCopy(prompt) {
			continue
		}
		id := dynvalue.Get(prompt, "id")
		if !slices.ContainsFunc(keyframes(c.Workflow), func(frame any) bool {
			return dynvalue.Get(frame, "id") == id && dynvalue.Truthy(dynvalue.Get(frame, "approved"))
		}) {
			open = append(open, prompt)
		}
	}
	checked, err := CheckFrameCandidates(candidatesTree(images), &dynvalue.Array{Items: open})
	if err != nil {
		return View{}, err
	}
	hashes, err := Snapshot(c.Project, c.PackageDir, c.PackageDir, c.AllowedPaths)
	if err != nil {
		return View{}, err
	}
	pinned, imageHashes, err := w.store.pinCandidates(c.Project, shot, checked)
	if err != nil {
		return View{}, err
	}
	after := dynvalue.NewObject()
	after.Set("schemaVersion", float64(1))
	after.Set("stage", "frames")
	after.Set("images", candidatesTree(pinned))
	proposal := proposalTree(randomUUID(), "", "frames", keyframesBefore(c))
	proposal.Set("status", "ready")
	proposal.Set("after", after)
	stored := &Stored{Tree: dynvalue.NewObject()}
	stored.Tree.Set("proposal", proposal)
	stored.Tree.Set("packageDir", c.PackageDir)
	stored.Tree.Set("target", c.PackageDir)
	stored.Tree.Set("hashes", hashes)
	stored.Tree.Set("rules", c.RulesFor("frames").Tree())
	stored.Tree.Set("imageHashes", imageHashes)
	if err := w.store.Write(c.Project, shot, stored); err != nil {
		return View{}, err
	}
	return w.view(c.Project, shot, packageDir)
}

// previousFrameFile — прежний вариант неутверждённой опоры id: файл frames/<id>.<ext> пакета,
// который остаётся после снятия кандидата замечанием. Из нескольких расширений берётся самый
// новый файл. Пустая строка — прежнего варианта нет (первая генерация) или опора уже утверждена.
func previousFrameFile(c *Context, id string) string {
	for _, item := range keyframes(c.Workflow) {
		if dynvalue.Get(item, "id") == id && dynvalue.Truthy(dynvalue.Get(item, "approved")) {
			return ""
		}
	}
	best, newest := "", time.Time{}
	for _, suffix := range []string{".png", ".jpg", ".jpeg", ".webp"} {
		candidate, err := packageFile(c, path.Join("frames", id+suffix))
		if err != nil || !mediafile.IsImage(candidate) {
			continue
		}
		info, err := os.Stat(candidate)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if best == "" || info.ModTime().After(newest) {
			best, newest = candidate, info.ModTime()
		}
	}
	return best
}
