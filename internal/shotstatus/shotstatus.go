// Package shotstatus считает статусы планов (инструмент shot_status) по сценарию,
// выбранным комплектам assets, очереди plan/awaiting и рабочим попыткам
// plan/batches; кандидат next, таблица для человека, JSON для приложения и проверка независимости
// партии планов (--independent).
//
// Вывод всех веток зафиксирован эталоном testdata/golden/shot-status: ожидаемые отказы
// (ValueError, OSError, KeyError) — текст в stderr и код 1, прочие исключения — необработанная
// ошибка (toolrt.Unhandled).
// Пакет только читает файлы проекта.
package shotstatus

import (
	"os"
	"sort"
	"strings"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolcli"
	"songframe/internal/toolregex"
	"songframe/internal/toolrt"
)

// Parser — аргументы инструмента shot_status (toolrt.ArgParser).
var Parser = toolrt.ArgParser{
	Prog:        "shot_status",
	Description: "Статусы планов по сценарию, assets, очереди и рабочим попыткам; @link README.md",
	Flags: []toolrt.Flag{
		{Name: "--filter", Value: true, Choices: []string{"all", "planned", "progress", "completed", "stale", "outdated", "unknown"}},
		{Name: "--json", Help: "Машиночитаемый вывод для приложения."},
		{Name: "--next", Help: "Только кандидат next и очередь."},
		{Name: "--independent", Plus: true, Metavar: "Mxx", Help: "Проверить независимость партии планов."},
	},
}

// statusOrder и statusLabels — подписи статусов плана: порядок ключей задаёт порядок сводки таблицы.
var (
	statusOrder  = []string{"planned", "progress", "completed", "stale", "outdated", "unknown"}
	statusLabels = map[string]string{
		"planned":   "запланирована",
		"progress":  "в работе",
		"completed": "готова",
		"stale":     "постановка изменена",
		"outdated":  "попытка по прежней постановке",
		"unknown":   "статус не установлен",
	}
)

// stageLabels — подписи этапов workflow.json пакета.
var stageLabels = map[string]string{
	"description_review":   "описание на согласовании",
	"image_request_choice": "запрос изображения на подтверждении",
	"image_submitted":      "изображение генерируется",
	"image_downloaded":     "изображение получено, ожидает выбора",
	"keyframes_review":     "опоры на согласовании",
	"prompt_review":        "видеопромпт на согласовании",
	"request_choice":       "запрос на подтверждении",
	"ready":                "отложено в plan/awaiting",
	"awaiting":             "отложено в plan/awaiting",
	"needs_revision":       "требует исправления",
	"edit_review":          "генерация принята, монтажный участок не выбран",
	"accepted":             "принята, перенос в assets не завершён",
	"submitted":            "генерируется",
	"downloaded":           "результат получен, ожидает просмотра",
}

// attemptLabels — подписи состояний исполнения attempt.json.
var attemptLabels = map[string]string{
	"prepared":               "запрос на подтверждении",
	"manual_pending":         "ожидает загрузки своего видео",
	"submitting":             "исход отправки неизвестен",
	"submission_unknown":     "исход отправки неизвестен",
	"submitted":              "генерируется",
	"running":                "генерируется",
	"downloading":            "получение результата",
	"download_pending":       "получение результата",
	"watermark_free_pending": "получение результата без логотипа",
	"outputs_pending":        "получение результатов",
	"downloaded":             "результат получен, ожидает просмотра",
	"failed":                 "ошибка генерации, требует решения",
}

// waitLabels — подписи причин отложенного пакета.
var waitLabels = map[string]string{
	"user_saved":              "отложено по решению пользователя",
	"insufficient_balance":    "нехватка средств",
	"cost_or_balance_unknown": "стоимость или баланс неизвестны",
}

// shotPrefix — код плана в начале имени папки без учёта регистра.
var shotPrefix = toolregex.MustCompile(`^(m\d{2}(?:\.\d+)?)(?![\d.])`, toolregex.IgnoreCase)

// document — результат readJSON: значение, отсутствие файла (nil) или ошибка чтения/разбора.
// Проверку формы объекта выполняет packageState, сохраняя повреждение в диагностике папки.
type document struct {
	value   any
	damaged bool
}

// readJSON читает JSON-документ пакета: отсутствующий файл — nil, нечитаемый или битый — damaged.
func readJSON(path string) document {
	value, damaged := toolrt.ReadJSON(path)
	return document{value: value, damaged: damaged}
}

// isNone — файла нет (значение nil без повреждения).
func (d document) isNone() bool { return !d.damaged && d.value == nil }

// dict — документ-словарь или nil.
func (d document) dict() *toolrt.Dict {
	if d.damaged {
		return nil
	}
	result, _ := d.value.(*toolrt.Dict)
	return result
}

// pkg — состояние рабочего пакета: план (nil — не определён), подпись этапа, признак неизвестного
// состояния, вид (awaiting/batch) и путь от корня проекта.
type pkg struct {
	shot       any
	stage      string
	unknown    bool
	kind       string
	path       string
	modified   int64
	pending    string
	hasPending bool
	outdated   bool
	broken     string
}

// shotOf — план пакета: поле shot документов или код в имени папки.
func shotOf(directory string, documents ...*toolrt.Dict) any {
	for _, document := range documents {
		if document == nil {
			continue
		}
		if shot, ok := document.Value("shot").(string); ok {
			return shot
		}
	}
	if match, ok := shotPrefix.Search(toolrt.PathName(directory)); ok {
		code, _ := match.Group(1)
		return strings.ToUpper(code)
	}
	return nil
}

// TextWorkflowNotObject — документ попытки не удалось прочитать как объект.
const TextWorkflowNotObject = "workflow.json повреждён: ожидается объект"

// packageState — этап одного пакета очереди или попытки; nil — в папке
// нет workflow.json. Отсутствие документа в распознанной папке учитывает workPackages.
func packageState(directory string, fingerprints map[string]string) (*pkg, error) {
	workflow := readJSON(toolrt.JoinPath(directory, "workflow.json"))
	if workflow.isNone() && !toolrt.IsFile(toolrt.JoinPath(directory, "workflow.json")) {
		return nil, nil
	}
	result := &pkg{shot: shotOf(directory, workflow.dict())}
	broken := func(reason string) (*pkg, error) {
		result.unknown, result.stage, result.broken = true, reason, reason
		return result, nil
	}
	workflowDoc := workflow.dict()
	if workflowDoc == nil {
		return broken(TextWorkflowNotObject)
	}
	shot, hasShot := workflowDoc.Value("shot").(string)
	raw, hasStage := workflowDoc.Value("stage").(string)
	if !hasShot || shot == "" || !hasStage || raw == "" {
		return broken("workflow.json повреждён: нужны строки shot и stage")
	}
	stage, known := stageLabels[raw]
	if !known {
		return broken("workflow.json повреждён: неизвестный этап " + raw)
	}
	// Некорректная форма рабочих документов остаётся диагностикой одной попытки:
	// соседние попытки и принятый комплект должны оставаться доступными.
	for _, key := range []string{"keyframes", "keyframe_notes", "image_requests"} {
		if value, exists := workflowDoc.Get(key); exists {
			if _, ok := value.([]any); !ok {
				return broken("workflow.json повреждён: " + key + " должен быть списком")
			}
		}
	}
	if pending := workflowDoc.Value("pending_decision"); toolrt.Truthy(pending) {
		question, ok := pending.(*toolrt.Dict)
		if !ok {
			return broken("workflow.json повреждён: pending_decision должен быть объектом")
		}
		text, ok := question.Value("question").(string)
		if !ok {
			return broken("workflow.json повреждён: question должен быть строкой")
		}
		result.pending, result.hasPending = text, true
	}
	requestKey := "request_dir"
	image := strings.HasPrefix(raw, "image_")
	if image {
		requestKey = "image_request_dir"
	}
	active := workflowDoc.Value(requestKey)
	if active != nil {
		if _, ok := active.(string); !ok {
			return broken("workflow.json повреждён: " + requestKey + " должен быть строкой")
		}
	}
	if toolrt.Truthy(active) {
		name := active.(string)
		requestDir := toolrt.JoinPath(directory, name)
		request, attempt := readJSON(toolrt.JoinPath(requestDir, "request.json")), readJSON(toolrt.JoinPath(requestDir, "attempt.json"))
		if request.dict() == nil || attempt.dict() == nil {
			return broken("документы активного запроса отсутствуют или повреждены")
		}
		provider, providerOK := request.dict().Value("provider").(string)
		kind, kindOK := request.dict().Value("kind").(string)
		if !providerOK || strings.TrimSpace(provider) == "" || !kindOK || (image && kind != "image") || (!image && kind != "video") {
			return broken("документ активного запроса повреждён: провайдер или вид медиа")
		}
		status, ok := attempt.dict().Value("status").(string)
		if !ok || attemptLabels[status] == "" {
			return broken("состояние активной попытки не определено")
		}
		// Состояние исполнения относится к выбранному workflow запросу, включая изображение.
		// Неактивные request-папки и файлы в корне пакета не подменяют его документы.
		if status != "prepared" {
			stage = attemptLabels[status]
		}
	}
	if raw == "description_review" && workflowDoc.Value("description_approved") == true {
		stage = "описание принято"
	}
	if prompt, ok := workflowDoc.Value("prompt").(*toolrt.Dict); ok && raw == "prompt_review" && prompt.Value("approved") == true {
		stage = "видеопромпт утверждён"
	}
	if raw == "keyframes_review" && toolrt.Truthy(workflowDoc.Value("current_keyframe")) {
		stage = "кадр " + toolrt.Str(workflowDoc.Value("current_keyframe")) + " на согласовании"
	}
	if wait, ok := workflowDoc.Value("wait_reason").(string); ok && waitLabels[wait] != "" {
		stage += "; " + waitLabels[wait]
	}
	result.stage = stage
	if raw != "accepted" && fingerprints[shot] != "" && !toolrt.Equal(workflowDoc.Value("scene_sha256"), fingerprints[shot]) {
		result.outdated = true
	}
	return result, nil
}

// workflowTime — время документа пакета; без доступного workflow порядок задаёт путь.
func workflowTime(directory string) int64 {
	info, err := os.Stat(toolrt.JoinPath(directory, "workflow.json"))
	if err != nil {
		return 0
	}
	return info.ModTime().UnixNano()
}

// packages — пакеты по ключу плана в порядке первого появления.
type packages struct {
	order []string
	items map[string][]*pkg
}

// add — добавляет состояние в список ключа; новый ключ встаёт в конец порядка.
func (p *packages) add(key string, state *pkg) {
	if _, ok := p.items[key]; !ok {
		p.order = append(p.order, key)
	}
	p.items[key] = append(p.items[key], state)
}

// packageKey — state["shot"] or folder.name.
func packageKey(state *pkg, folder string) string {
	if shot, ok := state.shot.(string); ok && shot != "" {
		return shot
	}
	return toolrt.PathName(folder)
}

// workPackages — пакеты очереди и рабочих папок по планам и пробы
// review_pending (ключ — HashKey кода плана из рецепта).
func workPackages(root string, fingerprints map[string]string) (*packages, map[string][]string, error) {
	result := &packages{items: map[string][]*pkg{}}
	reviews := map[string][]string{}
	relative := func(path string) string {
		text, _ := toolrt.RelativeTo(path, root)
		return text
	}
	awaiting := toolrt.Glob(toolrt.JoinPath(root, "plan", "awaiting"), "*")
	toolrt.SortPaths(awaiting)
	for _, folder := range awaiting {
		if !toolrt.IsDir(folder) {
			continue
		}
		state, err := packageState(folder, fingerprints)
		if err != nil {
			return nil, nil, err
		}
		if state == nil {
			state = &pkg{shot: shotOf(folder), stage: "пакет очереди без workflow.json", unknown: true, broken: "пакет очереди без workflow.json"}
		}
		state.kind, state.path = "awaiting", relative(folder)
		state.modified = workflowTime(folder)
		result.add(packageKey(state, folder), state)
	}
	batches := toolrt.Glob(toolrt.JoinPath(root, "plan", "batches"), "*")
	toolrt.SortPaths(batches)
	for _, folder := range batches {
		if !toolrt.IsDir(folder) {
			continue
		}
		state, err := packageState(folder, fingerprints)
		if err != nil {
			return nil, nil, err
		}
		// Документы запроса без workflow распознают оставшуюся папку попытки даже без
		// кода в имени. Их содержимое не становится состоянием активного запроса.
		orphan := false
		for _, name := range []string{"request.json", "attempt.json", "request/request.json", "request/attempt.json"} {
			orphan = orphan || toolrt.IsFile(toolrt.JoinPath(folder, name))
		}
		if state == nil && (shotOf(folder) != nil || orphan) && !toolrt.IsFile(toolrt.JoinPath(folder, "montage.json")) && !toolrt.IsFile(toolrt.JoinPath(folder, "review.json")) {
			state = &pkg{shot: shotOf(folder), stage: "папка попытки без workflow.json", unknown: true, broken: "папка попытки без workflow.json"}
		}
		if state != nil {
			state.kind, state.path = "batch", relative(folder)
			state.modified = workflowTime(folder)
			result.add(packageKey(state, folder), state)
		}
		// Рецепты проб обходятся в порядке каталога, без сортировки.
		for _, review := range toolrt.Glob(folder, "*.json") {
			recipe := readJSON(review).dict()
			if recipe == nil || !toolrt.Equal(recipe.Value("status"), "review_pending") {
				continue
			}
			shots, err := toolrt.DictGet(recipe, "shots", []any{})
			if err != nil {
				return nil, nil, err
			}
			items, err := toolrt.Iter(shots)
			if err != nil {
				return nil, nil, err
			}
			for _, item := range items {
				entry, ok := item.(*toolrt.Dict)
				if !ok || !toolrt.Truthy(entry.Value("id")) {
					continue
				}
				key, err := toolrt.HashKey(entry.Value("id"))
				if err != nil {
					return nil, nil, err
				}
				reviews[key] = append(reviews[key], relative(review))
			}
		}
	}
	for _, own := range result.items {
		sort.SliceStable(own, func(i, j int) bool {
			if own[i].modified != own[j].modified {
				return own[i].modified > own[j].modified
			}
			return own[i].path < own[j].path
		})
	}
	return result, reviews, nil
}

// row — строка статуса плана в JSON и таблице.
type row struct {
	id, interval, duration any
	lipsync                bool
	status, stage          string
	notes                  []string
}

// result — итог collect: строки планов, очередь, кандидат next и пакеты вне реестра.
type result struct {
	rows       []row
	queue      []string
	next       any
	unassigned *toolrt.Dict
	states     map[string]ShotState
	broken     []BrokenPackage
}

// staleStage — подпись устаревшего комплекта по коду причины единого правила приёмки.
func staleStage(reason any, source string) string {
	switch reason {
	case sceneregistry.SourceChanged:
		return "материал источника " + source + " изменён: нужно пересобрать и принять производный план"
	case sceneregistry.SourceUnavailable:
		return "источник " + source + " не готов или его выбранный клип повреждён: нужно восстановить источник и пересобрать производный план"
	case sceneregistry.SourceReceiptMissing:
		return "версия источника " + source + " неизвестна: нужно пересобрать и принять производный план"
	case sceneregistry.DerivedLinkChanged:
		return "связь с источником изменена: нужно новое производство плана"
	}
	return "постановка изменена после приёмки: нужно новое производство"
}

// get — значение ключа объекта, который должен быть словарём: иначе AttributeError.
func get(value any, key string) (any, error) {
	document, ok := value.(*toolrt.Dict)
	if !ok {
		return nil, toolrt.Raise(toolrt.AttributeError, "ожидается объект, получено: %s", toolrt.TypeName(value))
	}
	return document.Value(key), nil
}

// collect собирает статусы всех планов реестра проекта root: комплекты, очередь и рабочие пакеты.
func collect(root string) (*result, error) {
	root = toolrt.ResolvePath(root)
	data, err := sceneregistry.Load(root)
	if err != nil {
		return nil, err
	}
	initial, err := sceneregistry.InitialStatesFor(root)
	if err != nil {
		return nil, err
	}
	items, err := sceneregistry.Shots(data, initial)
	if err != nil {
		return nil, err
	}
	// Приёмка уже вычисляет текущие отпечатки один раз. Тот же результат нужен пакетам:
	// повторный расчёт по каждому плану и чтение полного production-вида здесь не требуются.
	text, err := toolrt.DumpsJSON(data, toolrt.DumpOptions{Compact: true})
	if err != nil {
		return nil, err
	}
	registry, err := dynvalue.Parse([]byte(text))
	if err != nil {
		return nil, err
	}
	accepted, err := acceptance.Compute(root, registry)
	if err != nil {
		return nil, err
	}
	work, reviews, err := workPackages(root, accepted.Fingerprints)
	if err != nil {
		return nil, err
	}
	output := &result{queue: []string{}, unassigned: toolrt.NewDict(), states: map[string]ShotState{}, broken: []BrokenPackage{}}
	for _, key := range work.order {
		for _, attempt := range work.items[key] {
			if attempt.broken != "" {
				shot, _ := attempt.shot.(string)
				output.broken = append(output.broken, BrokenPackage{Shot: shot, Path: attempt.path, Reason: attempt.broken})
			}
		}
	}
	ids := map[string]bool{}
	for _, scene := range items {
		sid := scene.Value("id").(string)
		ids[sid] = true
		own := work.items[sid]
		notes := []string{}
		for _, state := range own {
			notes = append(notes, state.kind+": "+state.path+" ("+state.stage+")")
		}
		for _, path := range reviews[mustHash(sid)] {
			notes = append(notes, "проба: "+path)
		}
		state, selected := resolveState(accepted.Accepted[sid], own)
		output.states[sid] = state
		status, stage := state.State, "постановка в сценарии, работа не начата"
		switch status {
		case "completed":
			stage = "выбранный комплект в assets"
		case "stale":
			source := ""
			if derived, ok := scene.Value("derived_from").(*toolrt.Dict); ok {
				source, _ = derived.Value("shot").(string)
			}
			stage = staleStage(accepted.Reasons[sid], source)
			if selected != nil {
				stage += "; новая работа: " + selected.stage
			}
		default:
			if selected != nil {
				stage = selected.stage
			}
		}
		if selected != nil && state.PendingPath != "" {
			stage += "; ждёт ответа: " + selected.pending
		}
		output.rows = append(output.rows, row{
			id: sid, interval: scene.Value("interval"), duration: scene.Value("duration"),
			lipsync: toolrt.Truthy(scene.Value("lipsync")), status: status, stage: stage, notes: notes,
		})
	}
	for _, line := range output.rows {
		sid := line.id.(string)
		for _, state := range work.items[sid] {
			if state.kind == "awaiting" {
				output.queue = append(output.queue, sid)
				break
			}
		}
		if output.next == nil && line.status != "completed" {
			output.next = sid
		}
	}
	for _, key := range work.order {
		if ids[key] {
			continue
		}
		paths := []any{}
		for _, state := range work.items[key] {
			paths = append(paths, state.path)
		}
		output.unassigned.Set(key, paths)
	}
	return output, nil
}

// mustHash — HashKey строки (у строки он всегда есть).
func mustHash(text string) string {
	key, _ := toolrt.HashKey(text)
	return key
}

// document — JSON результата collect для --json; порядок полей зафиксирован эталоном.
func (r *result) document() *toolrt.Dict {
	shots := make([]any, len(r.rows))
	for index, line := range r.rows {
		shots[index] = toolcli.Record(
			"id", line.id, "interval", line.interval, "duration", line.duration, "lipsync", line.lipsync,
			"status", line.status, "label", statusLabels[line.status], "stage", line.stage, "notes", toolcli.Strings(line.notes),
		)
	}
	return toolcli.Record("shots", shots, "queue", toolcli.Strings(r.queue), "next", r.next, "unassigned_packages", r.unassigned)
}

// table — таблица Markdown с фильтром статуса, сводка, очередь и кандидат next.
func (r *result) table(filter string) string {
	lines := []string{"| План | Окно | Статус | Этап | Примечания |", "| --- | --- | --- | --- | --- |"}
	for _, line := range r.rows {
		if filter != "all" && line.status != filter {
			continue
		}
		notes := strings.Join(line.notes, "; ")
		if notes == "" {
			notes = "—"
		}
		lines = append(lines, "| "+toolrt.Str(line.id)+" | "+toolrt.Str(line.interval)+" · "+toolrt.Str(line.duration)+" с | "+
			statusLabels[line.status]+" | "+line.stage+" | "+notes+" |")
	}
	summary := []string{}
	for _, status := range statusOrder {
		count := 0
		for _, line := range r.rows {
			if line.status == status {
				count++
			}
		}
		if count > 0 {
			summary = append(summary, statusLabels[status]+": "+toolrt.NewInt(int64(count)).String())
		}
	}
	lines = append(lines, "", "Всего "+toolrt.NewInt(int64(len(r.rows))).String()+"; "+strings.Join(summary, ", ")+".")
	if len(r.queue) > 0 {
		lines = append(lines, "Очередь plan/awaiting: "+strings.Join(r.queue, ", ")+".")
	}
	next := "нет, все планы готовы"
	if text, ok := r.next.(string); ok && text != "" {
		next = text
	}
	lines = append(lines, "Кандидат next: "+next+".")
	for _, key := range r.unassigned.Keys() {
		paths := []string{}
		for _, path := range r.unassigned.Value(key).([]any) {
			paths = append(paths, path.(string))
		}
		lines = append(lines, "Пакет без плана в сценарии: "+key+" — "+strings.Join(paths, ", ")+".")
	}
	return strings.Join(lines, "\n")
}

// sceneIndex — словарь {id: scene} и порядок кодов реестра (ancestors, independence).
type sceneIndex struct {
	scenes map[string]*toolrt.Dict
	order  []any
}

// indexScenes — {s["id"]: s for s in data["scenes"]} и [s["id"] for s in data["scenes"]].
func indexScenes(data *toolrt.Dict) (*sceneIndex, error) {
	items, err := toolrt.Iter(data.Value("scenes"))
	if err != nil {
		return nil, err
	}
	index := &sceneIndex{scenes: map[string]*toolrt.Dict{}}
	for _, item := range items {
		scene := item.(*toolrt.Dict)
		key, err := toolrt.HashKey(scene.Value("id"))
		if err != nil {
			return nil, err
		}
		index.scenes[key] = scene
		index.order = append(index.order, scene.Value("id"))
	}
	return index, nil
}

// scene — scenes[sid]: KeyError для неизвестного кода, TypeError для нехешируемого.
func (s *sceneIndex) scene(sid any) (*toolrt.Dict, error) {
	key, err := toolrt.HashKey(sid)
	if err != nil {
		return nil, err
	}
	scene, ok := s.scenes[key]
	if !ok {
		return nil, toolrt.NewKeyError(sid)
	}
	return scene, nil
}

// position — номер плана sid в порядке реестра; плана нет в списке — ValueError.
func (s *sceneIndex) position(sid any) (int, error) {
	for index, item := range s.order {
		if toolrt.Equal(item, sid) {
			return index, nil
		}
	}
	return 0, toolrt.New(toolrt.ValueError, "нет в списке: "+toolrt.Repr(sid))
}

// ancestors — все планы, от которых наследуется состояние sid, включая
// повтор same.
func (s *sceneIndex) ancestors(sid any) ([]any, error) {
	result := []any{}
	current := sid
	for {
		scene, err := s.scene(current)
		if err != nil {
			return nil, err
		}
		position, err := s.position(current)
		if err != nil {
			return nil, err
		}
		var source any
		if position > 0 {
			source = s.order[position-1]
		}
		if value, ok := scene.Get("state_from"); ok {
			source = value
		}
		if reference, ok := source.(*toolrt.Dict); ok {
			source = reference.Value("scene")
		}
		if found, _ := toolrt.Contains(result, source); source == nil || found {
			return result, nil
		}
		result = append(result, source)
		current = source
	}
}

// hasChanges — есть ли у плана изменения состояния до или после него.
func hasChanges(scene *toolrt.Dict) (bool, error) {
	changes, err := toolrt.DictGet(scene, "state_changes", toolrt.NewDict())
	if err != nil {
		return false, err
	}
	for _, phase := range []string{"before", "after"} {
		value, err := get(changes, phase)
		if err != nil {
			return false, err
		}
		if toolrt.Truthy(value) {
			return true, nil
		}
	}
	return false, nil
}

// independence проверяет партию ids: более поздний план партии наследует изменения более
// раннего из той же партии.
func (s *sceneIndex) independence(ids []string) ([]any, error) {
	missing := []string{}
	for _, sid := range ids {
		if _, ok := s.scenes[mustHash(sid)]; !ok {
			missing = append(missing, sid)
		}
	}
	if len(missing) > 0 {
		return nil, toolrt.New(toolrt.ValueError, "Неизвестные планы: "+strings.Join(missing, ", "))
	}
	unique := map[string]bool{}
	for _, sid := range ids {
		unique[sid] = true
	}
	if len(unique) != len(ids) {
		return nil, toolrt.New(toolrt.ValueError, "План указан в партии дважды.")
	}
	conflicts := []any{}
	for _, later := range ids {
		chain, err := s.ancestors(later)
		if err != nil {
			return nil, err
		}
		for _, earlier := range ids {
			if earlier == later {
				continue
			}
			if found, _ := toolrt.Contains(chain, earlier); !found {
				continue
			}
			changed, err := hasChanges(s.scenes[mustHash(earlier)])
			if err != nil {
				return nil, err
			}
			if changed {
				conflicts = append(conflicts, toolcli.Record("shot", later, "depends_on", earlier,
					"reason", later+" наследует состояние после изменений "+earlier))
			}
		}
	}
	return conflicts, nil
}

// adjacentPairs — соседи по шкале, стык которых сверяется только после
// получения обоих.
func (s *sceneIndex) adjacentPairs(ids []string) ([]any, error) {
	type position struct {
		index int
		sid   string
	}
	positions := []position{}
	for _, sid := range ids {
		index, err := s.position(sid)
		if err != nil {
			return nil, err
		}
		positions = append(positions, position{index, sid})
	}
	sort.SliceStable(positions, func(a, b int) bool {
		if positions[a].index != positions[b].index {
			return positions[a].index < positions[b].index
		}
		return positions[a].sid < positions[b].sid
	})
	pairs := []any{}
	for index := 0; index+1 < len(positions); index++ {
		first, second := positions[index], positions[index+1]
		if second.index == first.index+1 {
			pairs = append(pairs, toolcli.Record("first", first.sid, "second", second.sid,
				"reason", first.sid+" и "+second.sid+" соседи по монтажной шкале: стык между ними проверяется только после получения обоих"))
		}
	}
	return pairs, nil
}

// expected — ожидаемый отказ Run: ValueError, OSError, KeyError.
func expected(err error) bool {
	return toolrt.IsAny(err, toolrt.ValueError, toolrt.OSError, toolrt.KeyError)
}

// failure — завершение Run по исключению: ожидаемый отказ — текст и код 1, иначе необработанная
// ошибка.
func failure(printer *toolcli.Printer, err error) toolcli.Output {
	if expected(err) {
		return printer.Fail(err.Error())
	}
	return printer.Crash(err)
}

// printJSON — печать value как JSON с отступом два пробела, не-ASCII без экранирования.
func printJSON(printer *toolcli.Printer, value any) error {
	text, err := toolcli.JSON(value)
	if err != nil {
		return err
	}
	return printer.Print(text)
}

// runIndependent — ветка --independent.
func runIndependent(root string, ids []string, asJSON bool, printer *toolcli.Printer) toolcli.Output {
	data, err := sceneregistry.Load(root)
	if err != nil {
		return failure(printer, err)
	}
	index, err := indexScenes(data)
	if err != nil {
		return failure(printer, err)
	}
	conflicts, err := index.independence(ids)
	if err != nil {
		return failure(printer, err)
	}
	adjacent, err := index.adjacentPairs(ids)
	if err != nil {
		return failure(printer, err)
	}
	switch {
	case asJSON:
		if err := printJSON(printer, toolcli.Record("shots", toolcli.Strings(ids), "conflicts", conflicts, "adjacent", adjacent)); err != nil {
			return failure(printer, err)
		}
	case len(conflicts) > 0:
		reasons := []string{}
		for _, conflict := range conflicts {
			reasons = append(reasons, conflict.(*toolrt.Dict).Value("reason").(string))
		}
		return printer.Fail(strings.Join(reasons, "\n"))
	default:
		if err := printer.Print("Планы независимы по состоянию: " + strings.Join(ids, ", ") + "."); err != nil {
			return failure(printer, err)
		}
		for _, pair := range adjacent {
			if err := printer.Print("Предупреждение: " + pair.(*toolrt.Dict).Value("reason").(string) + "."); err != nil {
				return failure(printer, err)
			}
		}
	}
	return printer.Exit(0)
}

// Run — инструмент shot_status на разрешённом корне проекта.
func Run(root string, args []string) toolcli.Output {
	parsed, exit := toolcli.Args(Parser, args)
	if exit != nil {
		return *exit
	}
	printer := &toolcli.Printer{}
	asJSON, next := parsed.Bools["--json"], parsed.Bools["--next"]
	if ids := parsed.Values["--independent"]; len(ids) > 0 {
		return runIndependent(root, ids, asJSON, printer)
	}
	output, err := collect(root)
	if err != nil {
		return failure(printer, err)
	}
	switch {
	case asJSON && next:
		err = printJSON(printer, toolcli.Record("next", output.next, "queue", toolcli.Strings(output.queue)))
	case asJSON:
		err = printJSON(printer, output.document())
	case next:
		candidate := "нет"
		if text, ok := output.next.(string); ok && text != "" {
			candidate = text
		}
		err = printer.Print("Кандидат next: " + candidate + ".")
		if err == nil && len(output.queue) > 0 {
			err = printer.Print("Очередь plan/awaiting: " + strings.Join(output.queue, ", ") + ".")
		}
	default:
		filter := "all"
		if values := parsed.Values["--filter"]; len(values) > 0 {
			filter = values[0]
		}
		err = printer.Print(output.table(filter))
	}
	if err != nil {
		// UnicodeEncodeError — подкласс ValueError: сбой печати — ожидаемый отказ с кодом 1.
		return failure(printer, err)
	}
	return printer.Exit(0)
}
