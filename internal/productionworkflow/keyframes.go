package productionworkflow

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"songframe/internal/agents"
	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediafile"
	"songframe/internal/mediaproviders"
	"songframe/internal/providers"
	"songframe/internal/providers/agentexec"
)

// frameID — ID опоры K01…K99.
var frameID = regexp.MustCompile(`^K\d{2}$`)

// copySuffix — ID сущности, который можно дописать к имени копии референса без экранирования.
var copySuffix = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

// sha256Hex — SHA-256 в hex, как записывает job.json.
var sha256Hex = regexp.MustCompile(`^[a-f0-9]{64}$`)

// jobFolderName — имя рабочей папки задания опор: UUID версии 4 (randomUUID). Уборка трогает
// только такие папки.
var jobFolderName = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// ImageJobsFolder — каталог рабочих папок заданий опор внутри каталога состояния. Менеджер
// агентов разрешает программе-агенту запись только в подпапки этого каталога (StartImages).
const ImageJobsFolder = "image-jobs"

// ImageAgents — часть менеджера агентов, которая запускает задание кандидатов изображений
// (agents.Manager.StartImages): программа и модель задаются провайдером изображений, запись
// разрешена только в рабочей папке задания.
type ImageAgents interface {
	StartImages(input agents.StartInput, workDir string, config agents.Settings) (agents.Job, error)
}

// KeyframeImages — опоры провайдера-агента.
// Программа-агент пишет только кандидатов в рабочую папку <LocalDir>/image-jobs/<UUID>; регистрация
// и принятие принадлежат производственному проходу. Рабочая папка хранит закреплённые копии
// референсов (только чтение) и job.json — связь задания с согласованным SHA запроса, по которой
// результат собирается и после перезапуска приложения. Второго журнала нет.
//
// Рабочая папка нужна только до регистрации кандидатов в проекте. Её удаляют: ошибка Start;
// проход производства, когда запись предложения задания перешла из running в итоговый статус
// (releaseImageJob из Workflow.refresh); и однократная уборка при первом обращении к Start,
// Collect или RequestSha (sweepStale) — папки, которые не ждёт ни одна запись running.
//
// Реализует agentexec.Images для исполнителей провайдеров-агентов (internal/providers/codex).
// Из состояния в памяти — только признак выполненной уборки: методы безопасны для конкурентного
// вызова, если LocalDir общий только для одного приложения. Значение не копируется (sync.Once).
type KeyframeImages struct {
	// LocalDir — каталог состояния приложения.
	LocalDir string
	// Agents — менеджер агентов (StartImages).
	Agents ImageAgents
	// ValidateImage — дополнительная проверка кандидата декодированием изображения;
	// nil — только заголовок формата.
	ValidateImage func(path string) bool
	// swept — уборка оставшихся рабочих папок выполнена (sweepStale).
	swept sync.Once
}

var _ agentexec.Images = (*KeyframeImages)(nil)

// imagesInput — вход job.json: исходный файл, его закреплённая копия в рабочей папке и SHA-256.
type imagesInput struct {
	Path   string `json:"path"`
	Copy   string `json:"copy"`
	SHA256 string `json:"sha256"`
}

// base — реальный путь каталога заданий опор; создаётся при необходимости. Каталог
// разыменовывается один раз: кандидат принимается только при совпадении пути с реальным, и без
// этого символическая ссылка в пути каталога состояния (например, ~/.config на другом диске)
// отклоняла бы каждого кандидата.
func (k *KeyframeImages) base(create bool) (string, error) {
	base := filepath.Join(k.LocalDir, ImageJobsFolder)
	if create {
		if err := os.MkdirAll(base, 0o777); err != nil {
			return "", err
		}
	} else if !dynvalue.Exists(base) {
		return "", nil
	}
	return dynvalue.Realpath(base)
}

// Start готовит рабочую папку задания (копии референсов и утверждённых опор
// только для чтения), запускает программу-агента провайдера и записывает job.json. Референсы — файлы
// изображений внутри проекта (каждый копируется один раз), утверждённые опоры — изображения пакета.
// Ошибка удаляет рабочую папку: без job.json задание не собрать. Если программа-агент уже
// запущена, а job.json не записан, задание тоже не собрать, и его папка не нужна.
func (k *KeyframeImages) Start(input mediaapi.ImagesInput, request agentexec.ImagesRequest) (job agents.Job, err error) {
	k.sweepOnce()
	project, err := dynvalue.Realpath(input.Project)
	if err != nil {
		return agents.Job{}, err
	}
	if len(input.Frames) == 0 || slices.ContainsFunc(input.Frames, func(frame mediaapi.FramePrompt) bool {
		return !frameID.MatchString(frame.ID) || dynvalue.Trim(frame.Prompt) == ""
	}) {
		return agents.Job{}, errors.New(textFrameDescriptionsRequired)
	}
	// Предел входных картинок генератора агента проверяется до рабочей папки и запуска.
	budgets := make([]frameImageBudget, len(input.Frames))
	for index, frame := range input.Frames {
		if budgets[index], err = imageBudget(input, frame, request.Agent.Provider); err != nil {
			return agents.Job{}, err
		}
	}
	base, err := k.base(true)
	if err != nil {
		return agents.Job{}, err
	}
	directory := filepath.Join(base, randomUUID())
	if err := os.MkdirAll(directory, 0o777); err != nil {
		return agents.Job{}, err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(directory)
		}
	}()
	inputs := []imagesInput{}
	copies := map[string]string{}
	// Подписи копий: файл и сущность кастинга, которой он принадлежит, в порядке копирования.
	labels := []any{}
	// shotFrameCopies — среди копий есть кадр другого плана: промпт объясняет, как им пользоваться.
	shotFrameCopies := false
	// droppedNotes — референсы кадров, не вошедшие в предел входа генератора: видны в названии задания.
	droppedNotes := []string{}
	frames := make([]any, len(input.Frames))
	for index, frame := range input.Frames {
		references := make([]any, 0, len(frame.ReferencePaths))
		kept, dropped := budgets[index].keptReferences(project, frame.ReferencePaths)
		if len(dropped) > 0 {
			droppedNotes = append(droppedNotes, textImagesDroppedReferences(frame.ID, budgets[index].limit, dropped))
		}
		// copied — файл, повторённый в referencePaths, копируется один раз: так он и посчитан в пределе.
		copied := map[string]bool{}
		for _, path := range frame.ReferencePaths {
			source := dynvalue.Resolve(project, path)
			if !kept[source] || copied[source] {
				continue
			}
			copied[source] = true
			real, err := dynvalue.Realpath(source)
			if err != nil {
				return agents.Job{}, err
			}
			local := dynvalue.Relative(project, real)
			if dynvalue.IsAbs(local) || strings.HasPrefix(local, "..") || !mediafile.IsImage(source) {
				return agents.Job{}, errors.New(textReferenceUnavailable(path))
			}
			name, seen := copies[source]
			if !seen {
				entity, known := input.ReferenceEntities[pathpkg.Clean(filepath.ToSlash(path))]
				name = "reference-" + twoDigits(len(copies)+1)
				// ID сущности в имени повторяет подпись: имя файла само говорит, чей он.
				if known && copySuffix.MatchString(entity.ID) {
					name += "-" + entity.ID
				}
				name += extname(source)
				digest, err := pinCopy(source, filepath.Join(directory, name))
				if err != nil {
					return agents.Job{}, err
				}
				copies[source] = name
				inputs = append(inputs, imagesInput{Path: source, Copy: name, SHA256: digest})
				label := dynvalue.NewObject()
				label.Set("file", name)
				switch {
				case known && entity.Kind == shotFrameKind:
					// Кадр другого плана клипа — не сущность кастинга: подпись называет план.
					label.Set("shot", entity.ID)
					label.Set("name", entity.Name)
					shotFrameCopies = true
				case known:
					label.Set("entity", entity.ID)
					label.Set("name", entity.Name)
					label.Set("kind", entity.Kind)
				}
				labels = append(labels, label)
			}
			references = append(references, name)
		}
		item := dynvalue.NewObject()
		item.Set("id", frame.ID)
		item.Set("role", frame.Role)
		item.Set("timeSeconds", frame.TimeSeconds)
		item.Set("prompt", frame.Prompt)
		item.Set("referencePaths", &dynvalue.Array{Items: references})
		frames[index] = item
	}
	// Утверждённые опоры пакета копируются рядом с референсами: следующий кадр согласуется с ними.
	approved := []any{}
	approvedCopies := map[string]string{}
	if input.ApprovedFrames != nil {
		for _, frame := range *input.ApprovedFrames {
			if !frameID.MatchString(frame.ID) || !mediafile.IsImage(frame.Path) {
				return agents.Job{}, errors.New(textApprovedFrameUnavailable(frame.ID))
			}
			name := "approved-" + frame.ID + extname(frame.Path)
			digest, err := pinCopy(frame.Path, filepath.Join(directory, name))
			if err != nil {
				return agents.Job{}, err
			}
			approvedCopies[frame.ID] = name
			inputs = append(inputs, imagesInput{Path: frame.Path, Copy: name, SHA256: digest})
			item := dynvalue.NewObject()
			item.Set("id", frame.ID)
			item.Set("role", frame.Role)
			item.Set("path", name)
			approved = append(approved, item)
		}
	}
	// Прежний вариант переделываемой опоры: замечание относится к нему, без него агенту не на чем
	// править «только часы» — он может лишь нарисовать кадр заново.
	previous := []any{}
	for _, frame := range input.PreviousFrames {
		if !frameID.MatchString(frame.ID) || !mediafile.IsImage(frame.Path) {
			continue
		}
		name := "previous-" + frame.ID + extname(frame.Path)
		digest, err := pinCopy(frame.Path, filepath.Join(directory, name))
		if err != nil {
			return agents.Job{}, err
		}
		inputs = append(inputs, imagesInput{Path: frame.Path, Copy: name, SHA256: digest})
		item := dynvalue.NewObject()
		item.Set("id", frame.ID)
		item.Set("path", name)
		previous = append(previous, item)
	}
	// Базовая опора плана из опор: опора-состояние редактирует её, а не рисует кадр заново.
	var stateBase *dynvalue.Object
	if base := input.StateBase; base != nil && frameID.MatchString(base.ID) && mediafile.IsImage(base.Path) {
		name := "base-" + base.ID + extname(base.Path)
		digest, err := pinCopy(base.Path, filepath.Join(directory, name))
		if err != nil {
			return agents.Job{}, err
		}
		inputs = append(inputs, imagesInput{Path: base.Path, Copy: name, SHA256: digest})
		stateBase = dynvalue.NewObject()
		stateBase.Set("id", base.ID)
		stateBase.Set("path", name)
	}
	// Снимок вида из камеры — схема композиции создаваемой опоры: ракурс, горизонт и места фигур.
	var composition *dynvalue.Object
	if snapshot := input.Composition; snapshot != nil && frameID.MatchString(snapshot.ID) && mediafile.IsImage(snapshot.Path) {
		name := "composition-" + snapshot.ID + extname(snapshot.Path)
		digest, err := pinCopy(snapshot.Path, filepath.Join(directory, name))
		if err != nil {
			return agents.Job{}, err
		}
		inputs = append(inputs, imagesInput{Path: snapshot.Path, Copy: name, SHA256: digest})
		composition = dynvalue.NewObject()
		composition.Set("id", snapshot.ID)
		composition.Set("path", name)
	}
	// Основа правки при неподвижной камере — одна из утверждённых: отдельной копии нет, контекст называет её копию.
	var editBase *dynvalue.Object
	if base := input.EditBase; base != nil && approvedCopies[base.ID] != "" {
		editBase = dynvalue.NewObject()
		editBase.Set("id", base.ID)
		editBase.Set("path", approvedCopies[base.ID])
	}
	notes := []any{}
	if input.Notes != nil {
		for _, note := range *input.Notes {
			if text := dynvalue.Trim(note); text != "" {
				notes = append(notes, text)
			}
		}
	}
	ids := make([]string, len(input.Frames))
	for index, frame := range input.Frames {
		ids[index] = frame.ID
	}
	context := dynvalue.NewObject()
	context.Set("stage", "frames")
	context.Set("shot", input.Shot)
	if len(labels) > 0 {
		context.Set("references", &dynvalue.Array{Items: labels})
	}
	context.Set("frames", &dynvalue.Array{Items: frames})
	if len(approved) > 0 {
		context.Set("approvedFrames", &dynvalue.Array{Items: approved})
	}
	if len(previous) > 0 {
		context.Set("previousFrames", &dynvalue.Array{Items: previous})
	}
	if stateBase != nil {
		context.Set("stateBase", stateBase)
	}
	if editBase != nil {
		context.Set("editBase", editBase)
	}
	if composition != nil {
		context.Set("composition", composition)
	}
	if len(notes) > 0 {
		context.Set("notes", &dynvalue.Array{Items: notes})
	}
	layout := input.Frame != nil
	if layout {
		context.Set("frame", input.Frame)
		if input.Scheme != nil {
			context.Set("scheme", input.Scheme)
		}
	}
	job, err = k.Agents.StartImages(agents.StartInput{
		Project: project,
		Task:    textImagesJobTitle(input.Shot, strings.Join(ids, ", "), providers.Title(request.Provider, generationProviderFallback)) + textImagesDroppedSuffix(droppedNotes),
		Prompt: textImagesPrompt(imagesPrompt{
			approved: len(approved) > 0, notes: len(notes) > 0, shotFrames: shotFrameCopies, previous: len(previous) > 0, layout: layout,
			stateBase: stateBase != nil, editBase: editBase != nil, cameraMoves: input.CameraMoves, composition: compositionFigures(composition, input.Composition),
		}),
		Context:     dynvalue.Stringify(context),
		Place:       &agents.Place{Page: "production", Shot: input.Shot},
		BeforeStart: input.BeforeStart,
	}, directory, request.Agent)
	if err != nil {
		return agents.Job{}, err
	}
	record := dynvalue.NewObject()
	record.Set("schemaVersion", float64(1))
	record.Set("jobId", job.ID)
	record.Set("project", project)
	record.Set("provider", request.Provider)
	record.Set("requestSha", request.RequestSha)
	record.Set("ids", stringsArray(ids))
	items := make([]any, len(inputs))
	for index, item := range inputs {
		object := dynvalue.NewObject()
		object.Set("path", item.Path)
		object.Set("copy", item.Copy)
		object.Set("sha256", item.SHA256)
		items[index] = object
	}
	record.Set("inputs", &dynvalue.Array{Items: items})
	return job, writeJSON(filepath.Join(directory, "job.json"), record)
}

// pinCopy копирует файл в рабочую папку задания с правами только на чтение и возвращает SHA-256
// исходника: программа-агент не должна менять закреплённые входы.
func pinCopy(source, target string) (string, error) {
	data, err := os.ReadFile(source)
	if err != nil {
		return "", dynvalue.FsError("open", source, err)
	}
	if err := os.WriteFile(target, data, 0o666); err != nil {
		return "", err
	}
	if err := os.Chmod(target, 0o444); err != nil {
		return "", err
	}
	return fileSHA(source)
}

// fileSHA — SHA-256 содержимого файла.
func fileSHA(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", dynvalue.FsError("open", path, err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// extname — расширение имени в нижнем регистре: у имени из одной точки в начале
// (.png) расширения нет.
func extname(path string) string {
	name := filepath.Base(path)
	index := strings.LastIndex(name, ".")
	if index <= 0 {
		return ""
	}
	return strings.ToLower(name[index:])
}

// jobRecord — job.json задания job: рабочая папка и разобранная запись. found=false — такой
// записи нет (повреждённые и чужие записи пропускаются).
func (k *KeyframeImages) jobRecord(job agents.Job) (directory string, record any, found bool, err error) {
	base, err := k.base(false)
	if err != nil || base == "" {
		return "", nil, false, err
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return "", nil, false, nil
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		directory := filepath.Join(base, entry.Name())
		value, err := readJSON(filepath.Join(directory, "job.json"))
		if err != nil || !dynvalue.IsRecord(value) && !dynvalue.IsArray(value) {
			continue
		}
		if dynvalue.Get(value, "jobId") != job.ID {
			continue
		}
		return directory, value, true, nil
	}
	return "", nil, false, nil
}

// Collect возвращает кандидатов завершённого задания job в порядке согласованных опор.
// Проверяются целостность записи и закреплённых входов, контракт
// ответа программы и каждый файл: обычное изображение внутри рабочей папки (не ссылка, не копия
// входа), расширение по фактическому формату, ровно согласованные опоры. Ответ не JSON —
// textImagesFileListMissing, отсутствующий файл кандидата — textImagesFrameImageRequired.
// Необязательное поле prompt элемента — промпт, который программа передала генератору; его
// читает generatorPrompts.
// requestSha записи отдельно не сверяется: единственный путь сбора (CollectJob исполнителя) берёт
// ожидаемый SHA из этой же записи.
func (k *KeyframeImages) Collect(job agents.Job) ([]mediaapi.FrameCandidate, error) {
	k.sweepOnce()
	if job.Status != "completed" || job.ExitCode == nil || *job.ExitCode != 0 {
		return nil, errors.New(textImagesJobIncomplete)
	}
	directory, record, found, err := k.jobRecord(job)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errors.New(textImagesWorkDirUnavailable)
	}
	provider, _ := dynvalue.Get(record, "provider").(string)
	info, known := mediaproviders.Lookup(provider)
	ids, idsOK := dynvalue.AsArray(dynvalue.Get(record, "ids"))
	inputs, inputsOK := dynvalue.AsArray(dynvalue.Get(record, "inputs"))
	// Задание выполнила программа-агент провайдера из записи: её название и показывается в ошибках.
	if dynvalue.Get(record, "schemaVersion") != float64(1) || dynvalue.Get(record, "project") != job.Project ||
		!known || !slices.Contains(info.Kinds, mediaproviders.Image) || info.Executor != job.Provider || !idsOK || !inputsOK {
		return nil, errors.New(textImagesJobRecordCorrupt)
	}
	title := providers.Title(provider, generationProviderFallback)
	copies := []string{}
	for _, item := range inputs {
		path, _ := dynvalue.Get(item, "path").(string)
		copy, _ := dynvalue.Get(item, "copy").(string)
		expected := dynvalue.Get(item, "sha256")
		copies = append(copies, copy)
		if !matchesFile(path, expected) || !matchesFile(filepath.Join(directory, copy), expected) {
			return nil, errors.New(textImagesReferencesChanged)
		}
	}
	parsed, err := dynvalue.Parse([]byte(agents.AnswerJSON(job.Result)))
	if err != nil {
		return nil, errors.New(fileListMissingMessage(title, job.Result))
	}
	response, ok := parsed.(*dynvalue.Object)
	if !ok {
		return nil, errors.New(textImagesFileListMissing(title))
	}
	images, imagesOK := dynvalue.AsArray(response.Value("images"))
	_, reasonIsText := response.Value("reason").(string)
	_, moderationIsFlag := response.Value("moderation").(bool)
	// Лишние поля ответа и записей опор не читаются и результат не отменяют: агент иногда дописывает
	// свои пометки, а годные изображения из-за них терять нельзя — генерация долгая и ограничена.
	if response.Value("schemaVersion") != float64(1) || response.Value("stage") != "frames" || !imagesOK ||
		(response.Has("reason") && !reasonIsText) || (response.Has("moderation") && !moderationIsFlag) {
		return nil, errors.New(textImagesResultInvalid)
	}
	candidates := make([]mediaapi.FrameCandidate, 0, len(images))
	for _, value := range images {
		item, isObject := value.(*dynvalue.Object)
		if !isObject {
			return nil, errors.New(textImagesFrameEntryInvalid)
		}
		id, idOK := item.Value("id").(string)
		path, pathOK := item.Value("path").(string)
		_, promptOK := item.Value("prompt").(string)
		if !idOK || !pathOK || (item.Has("prompt") && !promptOK) {
			return nil, errors.New(textImagesFramePathInvalid)
		}
		file := dynvalue.Resolve(directory, path)
		if !k.candidateFile(directory, file, path, copies) {
			return nil, errors.New(textImagesFrameImageRequired(id))
		}
		if !mediafile.ExtensionMatches(file) {
			return nil, errors.New(textImagesFrameExtensionMismatch(id))
		}
		candidates = append(candidates, mediaapi.FrameCandidate{ID: id, Path: file})
	}
	unique := map[string]bool{}
	for _, candidate := range candidates {
		unique[candidate.ID] = true
	}
	expected := []string{}
	for _, id := range ids {
		text, _ := id.(string)
		expected = append(expected, text)
	}
	if len(candidates) != len(ids) || len(unique) != len(ids) || slices.ContainsFunc(candidates, func(candidate mediaapi.FrameCandidate) bool {
		return !slices.Contains(expected, candidate.ID)
	}) {
		return nil, errors.New(framesIncompleteMessage(title, job.Result))
	}
	result := make([]mediaapi.FrameCandidate, len(expected))
	for index, id := range expected {
		position := slices.IndexFunc(candidates, func(candidate mediaapi.FrameCandidate) bool { return candidate.ID == id })
		result[index] = candidates[position]
	}
	return result, nil
}

// executorReason — причина, по которой исполнитель опор вернул не всё: необязательное поле reason
// ответа (дословное сообщение генератора) либо, если ответ не JSON, сам текст агента. Текст очищен
// от секретов и ограничен так же, как показанный ответ агента. moderated — генератор отклонил
// запрос по правилам содержания: об этом исполнитель сообщает полем moderation (формат задан
// заданием опор), а в обычном тексте причины узнаётся по словам об модерации и правилах содержания.
func executorReason(raw string) (reason string, moderated bool) {
	parsed, err := dynvalue.Parse([]byte(agents.AnswerJSON(raw)))
	if err != nil {
		reason = AgentResponseText(raw, "frames")
	} else {
		text, _ := dynvalue.Get(parsed, "reason").(string)
		reason = AgentResponseText(text, "frames")
		moderated = dynvalue.Get(parsed, "moderation") == true
	}
	return reason, moderated || moderationWording(reason)
}

// moderationMarkers — фразы отказа генератора по правилам содержания (в нижнем регистре).
var moderationMarkers = []string{"moderation", "content policy", "safety system", "модерац", "правилам содержания", "политике содержания"}

// moderationWording — в тексте причины названа модерация генератора.
func moderationWording(reason string) bool {
	lowered := strings.ToLower(reason)
	return slices.ContainsFunc(moderationMarkers, func(marker string) bool { return strings.Contains(lowered, marker) })
}

// fileListMissingMessage — ошибка ответа, не разобранного как список опор: обычно это текст агента
// (например, отказ генератора). Он показывается вместе с общей фразой, а явная модерация
// называется понятным отказом.
func fileListMissingMessage(title, raw string) string {
	reason, moderated := executorReason(raw)
	if moderated {
		return agents.WithReason(textImagesFramesModerated(title), reason)
	}
	return agents.WithReason(textImagesFileListMissing(title), reason)
}

// framesIncompleteMessage — ошибка неполного ответа исполнителя опор: общая фраза либо, если
// генератор отклонил запрос по правилам содержания, понятный отказ; в обоих случаях с причиной,
// названной исполнителем. Без причины в ответе текст остаётся прежней общей фразой.
func framesIncompleteMessage(title, raw string) string {
	reason, moderated := executorReason(raw)
	if moderated {
		return agents.WithReason(textImagesFramesModerated(title), reason)
	}
	return agents.WithReason(textImagesFramesIncomplete(title), reason)
}

// generatorPrompts — промпты генератора из ответа задания опор raw (поле prompt элементов images)
// по ID опоры, без пустых. Ответ к этому моменту проверен Collect. nil — промптов в ответе нет.
func generatorPrompts(raw string) *dynvalue.Object {
	parsed, _ := dynvalue.Parse([]byte(agents.AnswerJSON(raw)))
	images, _ := dynvalue.AsArray(dynvalue.Get(parsed, "images"))
	prompts := dynvalue.NewObject()
	for _, image := range images {
		id, _ := dynvalue.Get(image, "id").(string)
		prompt, _ := dynvalue.Get(image, "prompt").(string)
		if id != "" && dynvalue.Trim(prompt) != "" {
			prompts.Set(id, prompt)
		}
	}
	if len(prompts.Keys()) == 0 {
		return nil
	}
	return prompts
}

// candidateFile — кандидат file (path из ответа) — обычный файл изображения прямо в рабочей папке:
// не копия входа, не абсолютный путь и не выход наружу, не ссылка и не путь через ссылку.
func (k *KeyframeImages) candidateFile(directory, file, path string, copies []string) bool {
	local := dynvalue.Relative(directory, file)
	if slices.Contains(copies, local) || dynvalue.IsAbs(path) || strings.HasPrefix(local, "..") || dynvalue.IsAbs(local) {
		return false
	}
	info, err := os.Lstat(file)
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	if real, err := dynvalue.Realpath(file); err != nil || real != file {
		return false
	}
	return mediafile.IsImage(file) && (k.ValidateImage == nil || k.ValidateImage(file))
}

// matchesFile — файл есть и его SHA-256 равен expected.
func matchesFile(path string, expected any) bool {
	if path == "" || !dynvalue.Exists(path) {
		return false
	}
	digest, err := fileSHA(path)
	return err == nil && digest == expected
}

// RequestSha возвращает SHA согласованного запроса задания job из его job.json.
// После перезапуска связь задания с запросом восстанавливается из той же записи.
func (k *KeyframeImages) RequestSha(job agents.Job) (string, error) {
	k.sweepOnce()
	_, record, found, err := k.jobRecord(job)
	if err != nil {
		return "", err
	}
	if !found {
		return "", errors.New(textImagesWorkDirUnavailable)
	}
	if dynvalue.Get(record, "schemaVersion") != float64(1) || dynvalue.Get(record, "project") != job.Project {
		return "", errors.New(textImagesJobRecordCorrupt)
	}
	sha, ok := dynvalue.Get(record, "requestSha").(string)
	if !ok || !sha256Hex.MatchString(sha) {
		return "", errors.New(textImagesRequestHashCorrupt)
	}
	return sha, nil
}

// sweepOnce выполняет уборку sweepStale один раз за жизнь значения — при первом обращении к
// заданиям опор после запуска приложения. Конкурентные вызовы ждут её окончания, поэтому Start
// создаёт новую папку только после уборки и она не попадает под удаление.
func (k *KeyframeImages) sweepOnce() {
	k.swept.Do(k.sweepStale)
}

// sweepStale удаляет рабочие папки заданий опор, которые уже не соберут: без читаемого job.json
// (сбой Start или аварийное завершение) и те, чьё задание не ждёт ни одна запись предложения
// running/invalid в проекте из job.json (pendingImageJob). Незавершённое задание после перезапуска
// по-прежнему собирается: его запись остаётся running до первого вида плана, и папка сохраняется.
// Трогаются только подпапки с именем-UUID (jobFolderName): других владельцев у
// <LocalDir>/image-jobs нет — обложки и референсы держат свои image-jobs в папке своей сессии
// (internal/covergen). Ошибки чтения и удаления не мешают работе: папку уберёт следующий запуск.
func (k *KeyframeImages) sweepStale() {
	base, err := k.base(false)
	if err != nil || base == "" {
		return
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !jobFolderName.MatchString(entry.Name()) {
			continue
		}
		directory := filepath.Join(base, entry.Name())
		value, err := readJSON(filepath.Join(directory, "job.json"))
		jobID, _ := dynvalue.Get(value, "jobId").(string)
		project, _ := dynvalue.Get(value, "project").(string)
		if err == nil && dynvalue.IsRecord(value) && pendingImageJob(project, jobID) {
			continue
		}
		_ = os.RemoveAll(directory)
	}
}

// pendingImageJob — в папке записей проекта project есть предложение опор задания jobID со
// статусом running или invalid: проход ещё соберёт кандидатов либо сохраняет отвергнутый проверкой исходник. Записи
// читаются как есть, без проверки формы: достаточно связи по jobId. Нечитаемая папка записей и
// пустые project или jobID — «не ждёт».
func pendingImageJob(project, jobID string) bool {
	if project == "" || jobID == "" {
		return false
	}
	folder := Store{}.Folder(project)
	entries, err := os.ReadDir(folder)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") || strings.HasSuffix(name, "-request.json") {
			continue
		}
		value, err := readJSON(filepath.Join(folder, name))
		if err != nil || dynvalue.Get(value, "imageJob") != true {
			continue
		}
		status := dynvalue.GetPath(value, "proposal", "status")
		if dynvalue.GetPath(value, "proposal", "jobId") == jobID && (status == "running" || status == "invalid") {
			// Отказ проверки не является отклонением полученного оригинала пользователем.
			return true
		}
	}
	return false
}

// releaseImageJob удаляет рабочую папку задания опор jobID в каталоге состояния localDir.
// Вызывает проход производства, когда запись предложения задания записана в итоговом статусе:
// кандидаты уже скопированы в проект (Store.pinCandidates) либо собирать больше нечего (отказ,
// остановка, ошибка, прерывание). Папка ищется по jobId из job.json; пустые localDir и jobID и
// отсутствие папки ничего не делают. Ошибка удаления не мешает записанному предложению: папку
// уберёт уборка следующего запуска (sweepStale).
func releaseImageJob(localDir, jobID string) {
	if localDir == "" || jobID == "" {
		return
	}
	directory, _, found, err := (&KeyframeImages{LocalDir: localDir}).jobRecord(agents.Job{ID: jobID})
	if err != nil || !found {
		return
	}
	_ = os.RemoveAll(directory)
}

// compositionFigures — легенда снимка вида из камеры для задания; nil — снимок не скопирован в задание (copied nil).
func compositionFigures(copied *dynvalue.Object, snapshot *mediaapi.CompositionSnapshot) *compositionLegend {
	if copied == nil || snapshot == nil {
		return nil
	}
	return &compositionLegend{characters: snapshot.Characters, vehicles: snapshot.Vehicles}
}
