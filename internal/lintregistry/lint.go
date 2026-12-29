// Package lintregistry проверяет plan/scenes.json, кастинг, описание, комплекты assets, файл
// принятия и рабочие пакеты по встроенным JSON-схемам (подмножество JSON Schema) и правилам
// владения сведениями (хроника принятий и технические рецепты не хранятся в постановке), а также
// предупреждает о состоянии обстановки, унаследованном через смену места (stale_state.go).
//
// Вывод зафиксирован эталоном testdata/golden/lint-registry: строки «ОШИБКА/предупреждение  файл · место: текст»
// и итог, либо JSON {errors, warnings} с --json; код 1 при ошибках (и предупреждениях с --strict).
// Повреждённые узлы попадают в отчёт, а независимые проверки продолжаются. Публикация
// использует --scenario-only для сценария и его входов; полный отчёт сохраняет диагностику
// производства. Пакет только читает проект; схемы встроены, выражения — internal/toolregex.
package lintregistry

import (
	"embed"
	"path/filepath"
	"sort"
	"strings"

	"songframe/internal/assetpackage"
	"songframe/internal/castregistry"
	"songframe/internal/mediaadapters"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolcli"
	"songframe/internal/toolregex"
	"songframe/internal/toolrt"
)

//go:embed schemas/*.schema.json
var schemaFiles embed.FS

// Parser — разбор аргументов lint_registry; Prog и описание видны в справке и ошибках разбора.
var Parser = toolrt.ArgParser{
	Prog:        "lint_registry",
	Description: "Проверка сценария, комплектов и пакетов по схемам и правилам владения сведениями; @link README.md",
	Flags: []toolrt.Flag{
		{Name: "--json"},
		{Name: "--strict", Help: "Предупреждения тоже считать ошибками"},
		{Name: "--scenario-only", Help: "Проверить сценарий, кастинг и описание без производственных файлов"},
	},
}

// productionWords — основы слов производства, признак хроники в тексте постановки.
const productionWords = `(проб|участ|клип|генерац|склейк|переход|видео|кадр|монтаж|обрезк|включ|версия|v\d)`

// historyPattern — шаблон признака хроники и подпись найденного в отчёте.
type historyPattern struct {
	pattern *toolregex.Regexp
	label   string
}

// historyPatterns — признаки хроники принятий и технических рецептов в постановке (без учёта
// регистра); проверяются по порядку, на каждый шаблон — первое совпадение.
var historyPatterns = []historyPattern{
	{toolregex.MustCompile(`(?:`+productionWords+`[^.;]{0,60}\bприняты?\b)|(?:\bприняты?\b[^.;]{0,60}`+productionWords+`)|\bпринята (новая|генерация|обрезка)`, toolregex.IgnoreCase), "факт принятия"},
	{toolregex.MustCompile(`\bвключен[аоы]? в v\d+`, toolregex.IgnoreCase), "ссылка на версию аниматика"},
	{toolregex.MustCompile(`(?<![\w_-])v\d{2}\b`, toolregex.IgnoreCase), "номер версии"},
	{toolregex.MustCompile(`\bв пробе\b|\bпроба [A-ZМ]\d`, toolregex.IgnoreCase), "упоминание пробы"},
	{toolregex.MustCompile(`assets/shots/`, toolregex.IgnoreCase), "путь в assets"},
	{toolregex.MustCompile(`manifest\.json`, toolregex.IgnoreCase), "ссылка на технический файл"},
	{toolregex.MustCompile(`\bархив`, toolregex.IgnoreCase), "упоминание архива"},
	{toolregex.MustCompile(`\bпрежн(яя|ий|ие|его|ей) верси`, toolregex.IgnoreCase), "прежняя версия"},
	{toolregex.MustCompile(`\bоригинал[а-я]* \d|\bучаст(ок|ка) \d|\d[,.]\d+\s*×|\bна 1×|\bускорен[а-я]* на|\bзамедлен[а-я]* до|\d+/\d+\s*≈|\b\d+ кадр(а|ов)? (на|при) \d`, toolregex.IgnoreCase), "технический рецепт монтажа"},
	{toolregex.MustCompile(`\b(оригинал|клип|видео|версия|кандидат)[^.;]{0,40}\bсохран(ён|ены|ена|ено)\b`, toolregex.IgnoreCase), "факт сохранения"},
}

var (
	// markdownLink — цель ссылки Markdown «](цель)» в группе 1.
	markdownLink = toolregex.MustCompile(`\]\(([^)]+)\)`, 0)
	// imageLink — путь изображения по расширению png, jpg, jpeg или webp без учёта регистра.
	imageLink = toolregex.MustCompile(`\.(png|jpe?g|webp)$`, toolregex.IgnoreCase)
	// archiveMention называет архив без предположения о технической истории.
	archiveMention = toolregex.MustCompile(`\bархив[а-я]*`, toolregex.IgnoreCase)
	// archiveTechnical отличает архив результатов производства от места действия.
	archiveTechnical = toolregex.MustCompile(`assets/|manifest\.json|\b(?:генераци[а-я]*|проб[аы]|дубл[а-я]*|кандидат[а-я]*|v\d+)\b`, toolregex.IgnoreCase)
	// archiveLocation — явное употребление архива как места; неоднозначный остаток даёт подсказку.
	archiveLocation = toolregex.MustCompile(`\b(?:в|из|у|к|по|перед|возле|внутри) (?:[а-я]+ ){0,2}архив|\b(?:двер[а-я]*|здани[а-я]*|зал[а-я]*|коридор[а-я]*) архив`, toolregex.IgnoreCase)
	// derivedLinks — имена производных представлений, на которые постановка не ссылается.
	derivedLinks = toolregex.MustCompile(`edit-list\.md|production-status\.json|storyboard\.md|ROADMAP\.md`, 0)
)

// snapshotForbidden — служебные поля, которые не хранятся в снимке assets.
var snapshotForbidden = map[string]bool{
	"prepared_at": true, "account_checked_at": true, "cost": true, "available_credits": true, "video_submitted": true,
	"result_saved": true, "status": true, "notes": true, "revision": true, "revision_reason": true, "stage": true,
	"attempt": true, "cli_version": true, "approved_at": true, "approval": true, "created_at": true, "updated_at": true,
	"saved_at": true, "submitted_at": true, "submission_started_at": true, "downloaded_at": true, "last_query_at": true,
	"capabilities_checked_at": true, "balance": true, "pricing": true, "credits_consumed": true, "creditsConsumed": true, "quoted_credits": true,
	"download_status": true, "service_statuses": true, "submitted": true, "uploaded": true,
}

// snapshotAliases — каноническое имя поля снимка и его устаревшие формы; порядок групп задаёт
// порядок предупреждений.
var snapshotAliases = [][]string{
	{"generation_id", "generationId"},
	{"parameters", "arguments"},
	{"prompt", "prompt_file", "prompt_path"},
	{"provider", "service"},
}

// awaitingStages — допустимые этапы пакета в plan/awaiting.
var awaitingStages = []any{"ready", "needs_revision", "edit_review", "submitted", "downloaded", "image_request_choice", "image_submitted", "image_downloaded"}

// Тексты проверок; дословно сверяются эталоном testdata/golden/lint-registry.
const (
	textFileMissing       = "файл отсутствует"
	textAwaitingStage     = "пакет в очереди должен быть на этапе ready, needs_revision, edit_review, submitted, downloaded или image_request_choice/image_submitted/image_downloaded"
	textSnapshotService   = "служебное поле времени, состояния или баланса не хранится в assets"
	textSnapshotModel     = "снимок должен называть модель и промпт"
	textSnapshotProvider  = "снимок должен называть провайдера генерации"
	textSnapshotID        = "поле обязательно; при неизвестном ID — null и причина в provenance"
	textSnapshotReason    = "ID задания отсутствует, но причина не записана"
	textStatusObject      = "файл должен быть объектом"
	textNoWorld           = "нет сущности world: время суток, погода и стороны дороги негде хранить"
	textReferencesDrift   = "карта references расходится с кастингом: сохраните кастинг, и карта обновится."
	textCardReference     = "главный референс карточки не объявлен"
	textStaticShotLipsync = "план из опор не сочетается с липсинком"
	textStaticShotDerived = "производный план нельзя собрать из опор"
	textAcceptedNoScene   = "отпечаток принятия плана, которого нет в сценарии"
	textAcceptedNoKit     = "отпечаток принятия плана без комплекта в assets"
)

// item — запись отчёта {level, file, where, message}.
type item struct{ level, file, where, message string }

// Report — отчёт проверки: ошибки и предупреждения в порядке обнаружения.
type Report struct {
	Errors, Warnings []item
}

func (r *Report) error(file, where, message string) {
	r.Errors = append(r.Errors, item{"error", file, where, message})
}

func (r *Report) warning(file, where, message string) {
	r.Warnings = append(r.Warnings, item{"warning", file, where, message})
}

// schemaError — запись сообщения validate: место — до первого «:», текст — после первого «: ».
func (r *Report) schemaError(file, message string) {
	where, _, _ := strings.Cut(message, ":")
	_, text, _ := strings.Cut(message, ": ")
	r.error(file, where, text)
}

// readJSON — JSON файла проекта name: отсутствующий файл — nil; ValueError (JSON, UTF-8)
// — ошибка отчёта и nil; прочие ошибки чтения тоже записываются с именем файла.
func readJSON(root, name string, r *Report) (any, error) {
	value, err := toolrt.LoadJSONFile(toolrt.JoinPath(root, name))
	switch {
	case err == nil:
		if value == nil {
			r.error(name, "$", "ожидается объект, найдено null")
		}
		return value, nil
	case toolrt.Is(err, toolrt.FileNotFoundError):
		return nil, nil
	case toolrt.Is(err, toolrt.ValueError):
		r.error(name, "$", "JSON не разбирается: "+err.Error())
		return nil, nil
	}
	r.error(name, "$", "файл не читается: "+err.Error())
	return nil, nil
}

// expectString — текст для поиска регулярным выражением; нестроковое значение — исключение
// toolrt TypeError.
func expectString(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", toolrt.Raise(toolrt.TypeError, "ожидается строка, получено: %s", toolrt.TypeName(value))
	}
	return text, nil
}

// historyHits — найденные признаки хроники с контекстом ±30 символов.
func historyHits(value any) ([]string, error) {
	text, err := expectString(value)
	if err != nil {
		return nil, err
	}
	runes := toolrt.Runes(text)
	hits := []string{}
	for _, entry := range historyPatterns {
		match, ok := entry.pattern.Search(text)
		if !ok {
			continue
		}
		if entry.label == "упоминание архива" {
			// Обычное первое упоминание не скрывает технический архив в следующем предложении.
			ok = false
			for _, candidate := range entry.pattern.FindAll(text) {
				if _, technical := archiveTechnical.Search(archiveClause(text, candidate.Start(), candidate.End())); technical {
					match, ok = candidate, true
					break
				}
			}
			if !ok {
				continue
			}
		}
		start := max(0, match.Start()-30)
		end := min(len(runes), match.End()+30)
		hits = append(hits, entry.label+": «…"+toolrt.Strip(toolrt.FromRunes(runes[start:end]))+"…»")
	}
	return hits, nil
}

// archiveClause ограничивает контекст одним предложением: техническая заметка по соседству
// не превращает обычный архив из другого предложения в производственную хронику.
func archiveClause(text string, start, end int) string {
	runes := toolrt.Runes(text)
	boundary := func(r rune) bool { return strings.ContainsRune(".;!?\n", r) }
	for start > 0 && !boundary(runes[start-1]) {
		start--
	}
	for end < len(runes) && !boundary(runes[end]) {
		end++
	}
	return toolrt.FromRunes(runes[start:end])
}

// lintArchiveAmbiguity оставляет неоднозначный архив подсказкой. Место действия разрешено,
// явную техническую хронику показывает historyHits с прежней строгостью поля.
func lintArchiveAmbiguity(text, where string, r *Report) {
	for _, match := range archiveMention.FindAll(text) {
		clause := archiveClause(text, match.Start(), match.End())
		_, technical := archiveTechnical.Search(clause)
		_, location := archiveLocation.Search(clause)
		if !technical && !location {
			r.warning(sceneregistry.ScenesPath, where, "неоднозначное упоминание архива: проверьте, что это постановка, а не история производства")
			return
		}
	}
}

// links — цели всех ссылок Markdown текста по порядку.
func links(value any) ([]string, error) {
	text, err := expectString(value)
	if err != nil {
		return nil, err
	}
	result := []string{}
	for _, match := range markdownLink.FindAll(text) {
		target, _ := match.Group(1)
		result = append(result, target)
	}
	return result, nil
}

// get — значение ключа словаря или fallback (toolrt.DictGet); не-словарь — AttributeError.
func get(value any, key string, fallback any) (any, error) {
	return toolrt.DictGet(value, key, fallback)
}

// lintScenes — plan/scenes.json: схема, ссылки и хроника в постановке, референсы и derived_from.
func lintScenes(root string, r *Report) (any, error) {
	data, err := readJSON(root, sceneregistry.ScenesPath, r)
	if err != nil {
		return nil, err
	}
	if data == nil {
		if len(r.Errors) == 0 {
			r.error(sceneregistry.ScenesPath, "$", textFileMissing)
		}
		return nil, nil
	}
	schema := loadSchema("scenes")
	warn := func(where, message string) { r.warning(sceneregistry.ScenesPath, where, message) }
	for _, message := range validate(data, schema, schema, "$", warn) {
		r.schemaError(sceneregistry.ScenesPath, message)
	}
	document, ok := data.(*toolrt.Dict)
	if !ok {
		return data, nil
	}
	lintFPS(root, sceneregistry.ScenesPath, "$.fps", document.Value("fps"), r)
	// Схема уже назвала неверный тип. Семантика читает только пригодные узлы,
	// чтобы повреждённое поле не скрыло находки соседнего плана или документа.
	if direction, ok := document.Value("visual_direction").(string); ok {
		targets, _ := links(direction)
		for _, target := range targets {
			if _, image := imageLink.Search(target); strings.Contains(target, "assets/") && image {
				r.error(sceneregistry.ScenesPath, "visual_direction", "референс-изображение в assets вместо source: "+target)
			} else if strings.Contains(target, "assets/") {
				r.warning(sceneregistry.ScenesPath, "visual_direction", "ссылка на принятый материал как ориентир непрерывности: "+target)
			}
		}
		lintArchiveAmbiguity(direction, "visual_direction", r)
		hits, _ := historyHits(direction)
		for _, hit := range hits {
			r.warning(sceneregistry.ScenesPath, "visual_direction", hit)
		}
	}
	sequences, _ := document.Value("sequences").([]any)
	for _, value := range sequences {
		sequence, ok := value.(*toolrt.Dict)
		if !ok {
			continue
		}
		text, ok := sequence.Value("direction").(string)
		if !ok {
			continue
		}
		id, _ := get(sequence, "id", nil)
		where := "sequences[" + toolrt.Str(id) + "].direction"
		lintArchiveAmbiguity(text, where, r)
		hits, _ := historyHits(text)
		for _, hit := range hits {
			r.error(sceneregistry.ScenesPath, where, hit)
		}
		targets, _ := links(text)
		for _, target := range targets {
			if strings.Contains(target, "assets/") {
				r.error(sceneregistry.ScenesPath, where, "ссылка в assets: "+target)
			} else if _, derived := derivedLinks.Search(target); derived {
				r.warning(sceneregistry.ScenesPath, where, "ссылка на производное представление вместо первичного источника: "+target)
			}
		}
	}
	references, _ := document.Value("references").(*toolrt.Dict)
	// Ошибки самого кастинга сообщает lintCast.
	if cast, err := castregistry.Load(root); err == nil && cast != nil {
		references = castregistry.Participants(cast)
	}
	scenes, _ := document.Value("scenes").([]any)
	safeScenes := []any{}
	for _, value := range scenes {
		scene, ok := value.(*toolrt.Dict)
		if !ok {
			continue
		}
		safeScenes = append(safeScenes, scene)
		sidValue, _ := get(scene, "id", "?")
		sid := toolrt.Str(sidValue)
		for _, field := range []string{"action", "continuity", "notes"} {
			if text, ok := scene.Value(field).(string); ok {
				lintArchiveAmbiguity(text, sid+"."+field, r)
				hits, _ := historyHits(text)
				for _, hit := range hits {
					r.error(sceneregistry.ScenesPath, sid+"."+field, hit)
				}
			}
		}
		keys, _ := scene.Value("references").([]any)
		for _, value := range keys {
			key, ok := value.(string)
			if !ok || key == "—" || references == nil {
				continue
			}
			if !references.Has(key) {
				r.error(sceneregistry.ScenesPath, sid+".references", "неизвестный референс "+key)
			}
		}
		if card, ok := scene.Value("card").(*toolrt.Dict); ok && references != nil {
			if primary, ok := card.Value("primary_reference").(string); ok && primary != "" && primary != "—" && !references.Has(primary) {
				r.error(sceneregistry.ScenesPath, sid+".card", textCardReference)
			}
		}
	}
	// Проверка ссылок получает только словари со строковыми ID: остальные узлы
	// уже отмечены схемой, и их нельзя использовать как ключи графа.
	graphScenes := []any{}
	for _, value := range safeScenes {
		if scene := value.(*toolrt.Dict); scene.Has("id") {
			if _, ok := scene.Value("id").(string); ok {
				graphScenes = append(graphScenes, scene)
			}
		}
	}
	problems, err := sceneregistry.DerivedFromProblems(graphScenes)
	if err != nil {
		return data, err
	}
	for _, problem := range problems {
		if problem.Message != sceneregistry.DerivedFormat {
			message := strings.TrimRight(strings.TrimPrefix(problem.Message, "derived_from "), ".")
			r.error(sceneregistry.ScenesPath, toolrt.Str(problem.Shot)+".derived_from", message)
		}
	}
	for _, value := range safeScenes {
		scene := value.(*toolrt.Dict)
		if scene.Value("static_shot") != true {
			continue
		}
		path := toolrt.Str(scene.Value("id")) + ".static_shot"
		if scene.Value("lipsync") == true {
			r.error(sceneregistry.ScenesPath, path, textStaticShotLipsync)
		} else if scene.Has("derived_from") {
			r.error(sceneregistry.ScenesPath, path, textStaticShotDerived)
		}
	}
	return data, nil
}

// castReferences — референсы кастинга по id сущности (имя, путь первого изображения в source/,
// краткое имя) для сверки с реестром. Непригодная ветка не даёт достоверной карты:
// сверка пропускается, а её форму отдельно показывает схема.
// nonString — у сущности с изображением нестроковый id: такой ключ не совпадёт с JSON-картой.
func castReferences(cast *toolrt.Dict) (result *toolrt.Dict, nonString, ok bool, err error) {
	result = toolrt.NewDict()
	entities, _ := cast.Value("entities").([]any)
	caught := func(err error) (*toolrt.Dict, bool, bool, error) {
		if toolrt.IsAny(err, toolrt.KeyError, toolrt.TypeError) {
			return nil, false, false, nil
		}
		return nil, false, false, err
	}
	for _, value := range entities {
		entity, valid := value.(*toolrt.Dict)
		if !valid {
			return nil, false, false, nil
		}
		images, err := get(entity, "images", nil)
		if err != nil {
			return caught(err)
		}
		if !toolrt.Truthy(images) {
			continue
		}
		if _, ok := images.([]any); !ok {
			return nil, false, false, nil
		}
		name, err := toolrt.Item(entity, "name")
		if err != nil {
			return caught(err)
		}
		first, err := toolrt.GetItem(images, toolrt.NewInt(0))
		if err != nil {
			return caught(err)
		}
		path, err := toolrt.Add("source/", first)
		if err != nil {
			return caught(err)
		}
		reference := toolrt.NewDict()
		reference.Set("name", name)
		reference.Set("path", path)
		if short := entity.Value("short_name"); toolrt.Truthy(short) && !toolrt.Equal(short, name) {
			reference.Set("short_name", short)
		}
		id, err := toolrt.Item(entity, "id")
		if err != nil {
			return caught(err)
		}
		if _, err := toolrt.HashKey(id); err != nil {
			return caught(err)
		}
		if text, isString := id.(string); isString {
			result.Set(text, reference)
		} else {
			nonString = true
		}
	}
	return result, nonString, true, nil
}

// lintCast — необязательный plan/cast.json валиден и согласован с references реестра.
func lintCast(root string, scenes any, r *Report) error {
	if !toolrt.IsFile(toolrt.JoinPath(root, castregistry.CastPath)) {
		return nil
	}
	data, err := readJSON(root, castregistry.CastPath, r)
	if err != nil || data == nil {
		return err
	}
	for _, message := range validateSchema(data, "cast") {
		r.schemaError(castregistry.CastPath, message)
	}
	// Валидатор кастинга проверяет семантику всего документа. Неверные images уже
	// названы схемой; исключаем только эту ветку в независимой копии, чтобы она
	// не скрыла повтор ID или отсутствие имени у других сущностей. Исходник не меняется.
	validation := toolrt.DeepCopy(data)
	if document, ok := validation.(*toolrt.Dict); ok {
		entities, _ := document.Value("entities").([]any)
		for _, value := range entities {
			if entity, ok := value.(*toolrt.Dict); ok {
				if images := entity.Value("images"); toolrt.Truthy(images) {
					if _, ok := images.([]any); !ok {
						entity.Set("images", []any{})
					}
				}
			}
		}
	}
	problems, err := castregistry.Validate(validation)
	if err != nil {
		r.error(castregistry.CastPath, "$", err.Error())
	}
	for _, problem := range problems {
		r.error(castregistry.CastPath, "$", problem)
	}
	cast, isDict := data.(*toolrt.Dict)
	if !isDict {
		return nil
	}
	entities, isList := cast.Value("entities").([]any)
	if !isList {
		return nil
	}
	world := false
	for _, value := range entities {
		entity, ok := value.(*toolrt.Dict)
		if !ok {
			continue
		}
		imagesValue, _ := get(entity, "images", []any{})
		if !toolrt.Truthy(imagesValue) {
			imagesValue = []any{}
		}
		images, ok := imagesValue.([]any)
		if !ok {
			continue
		}
		for _, image := range images {
			if text, isString := image.(string); isString && !toolrt.IsFile(toolrt.JoinPath(root, "source", text)) {
				r.error(castregistry.CastPath, toolrt.Str(entity.Value("id"))+".images", "нет файла source/"+text)
			}
		}
	}
	for _, value := range entities {
		if entity, ok := value.(*toolrt.Dict); ok && toolrt.Equal(entity.Value("kind"), "world") {
			world = true
			break
		}
	}
	if !world {
		r.warning(castregistry.CastPath, "entities", textNoWorld)
	}
	derived, nonString, ok, err := castReferences(cast)
	if err != nil || !ok {
		return err
	}
	if registry, isDict := scenes.(*toolrt.Dict); isDict {
		current := registry.Value("references")
		if nonString || !toolrt.Equal(current, derived) {
			r.error(sceneregistry.ScenesPath, "references", textReferencesDrift)
		}
	}
	return nil
}

// textHeroUnused — предупреждение о герое, которого нет ни в планах, ни в описании клипа.
func textHeroUnused(title string) string {
	return "герой «" + title + "» не участвует ни в одном плане и не упоминается в описании клипа: " +
		"добавьте его в сценарий или описание либо удалите из исходников"
}

// foldMention приводит текст к виду для поиска упоминания: нижний регистр, «ё» как «е».
// Имя героя в описании стоит и в начале предложения, и внутри него, и пишется с «е».
func foldMention(text string) string {
	return strings.ReplaceAll(strings.ToLower(text), "ё", "е")
}

// usedReferences — ключи референсов, которые указаны в references хотя бы одного плана.
// Данные неожиданной формы здесь не ошибка: их показывают схемные проверки реестра.
func usedReferences(document *toolrt.Dict) map[string]bool {
	used := map[string]bool{}
	scenes, err := toolrt.Iter(document.Value("scenes"))
	if err != nil {
		return used
	}
	for _, scene := range scenes {
		entry, ok := scene.(*toolrt.Dict)
		if !ok {
			continue
		}
		keys, err := toolrt.Iter(entry.Value("references"))
		if err != nil {
			continue
		}
		for _, key := range keys {
			if name, isString := key.(string); isString {
				used[name] = true
			}
		}
	}
	return used
}

// lintDescription — каждый герой реестра (референс из source/heroes/) участвует в сценарии: указан
// в references хотя бы одного плана или, пока планов с ним нет, упомянут в source/description.md.
// Упоминание ищется по первому слову имени без учёта регистра и различия «ё» и «е».
func lintDescription(root string, data any, r *Report) error {
	path := toolrt.JoinPath(root, "source", "description.md")
	document, isDict := data.(*toolrt.Dict)
	if !toolrt.IsFile(path) || !isDict {
		return nil
	}
	text, err := toolrt.ReadText(path)
	if err != nil {
		r.error("source/description.md", "$", err.Error())
		return nil
	}
	if _, ok := document.Value("scenes").([]any); !ok {
		return nil
	}
	used := usedReferences(document)
	text = foldMention(text)
	referencesValue, _ := get(document, "references", toolrt.NewDict())
	references, ok := referencesValue.(*toolrt.Dict)
	if !ok {
		return nil
	}
	for _, key := range references.Keys() {
		reference, ok := references.Value(key).(*toolrt.Dict)
		if !ok {
			continue
		}
		title, nameOK := reference.Value("name").(string)
		location, pathOK := reference.Value("path").(string)
		if !nameOK || !pathOK || !strings.HasPrefix(location, "source/heroes/") {
			continue
		}
		words := strings.FieldsFunc(title, toolrt.IsSpace)
		if len(words) == 0 {
			continue
		}
		if !used[key] && !strings.Contains(text, foldMention(words[0])) {
			r.warning("source/description.md", key, textHeroUnused(title))
		}
	}
	return nil
}

// lintSnapshot — технический снимок запроса принятого комплекта.
func lintSnapshot(root, name string, r *Report) error {
	snapshot, err := readJSON(root, name, r)
	if err != nil || snapshot == nil {
		return err
	}
	if _, ok := snapshot.(*toolrt.Dict); !ok {
		r.error(name, "$", "ожидается объект, найдено "+toolrt.TypeName(snapshot))
		return nil
	}
	keys, err := toolrt.SetOf(snapshot)
	if err != nil {
		return err
	}
	forbidden := []string{}
	for _, key := range keys.Items() {
		if text, isString := key.(string); isString && snapshotForbidden[text] {
			forbidden = append(forbidden, text)
		}
	}
	sort.Strings(forbidden)
	for _, key := range forbidden {
		r.error(name, key, textSnapshotService)
	}
	present := map[string]string{}
	for _, names := range snapshotAliases {
		for _, candidate := range names {
			found, err := toolrt.Contains(snapshot, candidate)
			if err != nil {
				return err
			}
			if found {
				present[names[0]] = candidate
				if candidate != names[0] {
					r.warning(name, candidate, "устаревшее имя поля; каноническое — "+names[0])
				}
				break
			}
		}
	}
	model, err := toolrt.Contains(snapshot, "model")
	if err != nil {
		return err
	}
	if _, prompt := present["prompt"]; !model || !prompt {
		r.error(name, "$", textSnapshotModel)
	}
	if _, provider := present["provider"]; !provider {
		r.error(name, "provider", textSnapshotProvider)
	}
	if key, ok := present["generation_id"]; !ok {
		r.error(name, "generation_id", textSnapshotID)
	} else {
		value, err := toolrt.GetItem(snapshot, key)
		if err != nil {
			return err
		}
		if value == nil {
			provenance, err := get(snapshot, "provenance", nil)
			if err != nil {
				return err
			}
			if !toolrt.Truthy(provenance) {
				r.error(name, "provenance", textSnapshotReason)
			}
		}
	}
	key := "provider"
	if found, ok := present["provider"]; ok {
		key = found
	}
	provider, err := get(snapshot, key, nil)
	if err != nil {
		return err
	}
	// Модельные предупреждения знает только адаптер провайдера; общая проверка о сервисах не знает.
	if !mediaadapters.Known(provider) {
		return nil
	}
	adapter, _ := mediaadapters.Get(provider)
	if warner, ok := adapter.(mediaadapters.SnapshotWarner); ok {
		warnings, err := warner.SnapshotWarnings(snapshot.(*toolrt.Dict))
		if err != nil {
			return err
		}
		for _, warning := range warnings {
			r.warning(name, warning.Where, warning.Message)
		}
	}
	return nil
}

// lintAssets — манифесты assets/shots/M*/manifest.json и их снимки запроса.
func lintAssets(root string, r *Report) error {
	manifests := toolrt.Glob(toolrt.JoinPath(root, "assets", "shots"), "M*/manifest.json")
	toolrt.SortPaths(manifests)
	for _, manifest := range manifests {
		name, err := toolrt.RelativeTo(manifest, root)
		if err != nil {
			return err
		}
		packageValue, err := readJSON(root, name, r)
		if err != nil {
			return err
		}
		if packageValue == nil {
			continue
		}
		// План «Сборка из опор» (и производный от него план) собран без промпта и запроса: у него своя
		// схема комплекта.
		schema := "manifest"
		if document, ok := packageValue.(*toolrt.Dict); ok && assetpackage.StaticGeneration(document) {
			schema = "static-manifest"
		}
		for _, message := range validateSchema(packageValue, schema) {
			r.schemaError(name, message)
		}
		var request any
		if document, ok := packageValue.(*toolrt.Dict); ok {
			if edit, ok := document.Value("accepted_edit").(*toolrt.Dict); ok {
				lintFPS(root, name, "$.accepted_edit.fps", edit.Value("fps"), r)
			}
			if generation, ok := document.Value("generation").(*toolrt.Dict); ok {
				request = generation.Value("request")
			}
		}
		requestDict, ok := request.(*toolrt.Dict)
		if !ok || !toolrt.Truthy(requestDict.Value("path")) {
			continue
		}
		location, isString := requestDict.Value("path").(string)
		if !isString {
			continue
		}
		snapshot, err := toolrt.RelativeTo(toolrt.JoinPath(filepath.Dir(manifest), location), root)
		if err != nil {
			r.error(name, "$.generation.request.path", err.Error())
			continue
		}
		if err := lintSnapshot(root, snapshot, r); err != nil {
			r.error(snapshot, "$", err.Error())
		}
	}
	return nil
}

// lintFPS — частота документа (реестра или принятого монтажа) совпадает с частотой проекта.
// Недопустимое значение уже отмечено схемой, а нечитаемый plan/project.json — не дело этой
// проверки: тогда сверка пропускается.
func lintFPS(root, file, where string, value any, r *Report) {
	project, err := sceneregistry.ProjectFPS(root)
	if err != nil || value == nil {
		return
	}
	if !toolrt.Equal(value, project) && sceneregistry.RegistryFPS(value) {
		r.error(file, where, "частота кадров "+toolrt.Str(value)+" не совпадает с частотой проекта "+toolrt.Str(project))
	}
}

// lintPackages — workflow.json и request.json пакетов plan/awaiting и plan/batches.
func lintPackages(root string, r *Report) error {
	folders := []string{}
	for _, base := range []string{"awaiting", "batches"} {
		entries := toolrt.Glob(toolrt.JoinPath(root, "plan", base), "*")
		toolrt.SortPaths(entries)
		for _, entry := range entries {
			if toolrt.IsDir(entry) {
				folders = append(folders, entry)
			}
		}
	}
	for _, folder := range folders {
		workflow := toolrt.JoinPath(folder, "workflow.json")
		if toolrt.IsFile(workflow) {
			name, err := toolrt.RelativeTo(workflow, root)
			if err != nil {
				return err
			}
			data, err := readJSON(root, name, r)
			if err != nil {
				return err
			}
			if data != nil {
				for _, message := range validateSchema(data, "workflow") {
					r.schemaError(name, message)
				}
				if document, ok := data.(*toolrt.Dict); ok && toolrt.PathName(filepath.Dir(folder)) == "awaiting" {
					found, _ := toolrt.Contains(awaitingStages, document.Value("stage"))
					if !found {
						r.error(name, "stage", textAwaitingStage)
					}
				}
			}
		}
		requests := append(toolrt.Glob(folder, "request.json"), toolrt.Glob(folder, "*/request.json")...)
		for _, request := range requests {
			name, err := toolrt.RelativeTo(request, root)
			if err != nil {
				return err
			}
			data, err := readJSON(root, name, r)
			if err != nil {
				return err
			}
			if data != nil {
				for _, message := range validateSchema(data, "request") {
					r.schemaError(name, message)
				}
			}
		}
	}
	return nil
}

// lintProductionStatus — форма отпечатков принятия и их планы.
func lintProductionStatus(root string, data any, r *Report) error {
	value, err := readJSON(root, sceneregistry.ProductionStatus, r)
	if err != nil {
		return err
	}
	status, ok := value.(*toolrt.Dict)
	if !ok {
		if value != nil {
			r.error(sceneregistry.ProductionStatus, "$", textStatusObject)
		}
		return nil
	}
	accepted, err := sceneregistry.AcceptedFingerprints(status)
	if toolrt.Is(err, toolrt.ValueError) {
		r.error(sceneregistry.ProductionStatus, "shots", strings.TrimPrefix(err.Error(), sceneregistry.ProductionStatus+": "))
		return nil
	}
	if err != nil {
		return err
	}
	ids := toolrt.NewSet()
	if document, isDict := data.(*toolrt.Dict); isDict {
		scenesValue, _ := get(document, "scenes", []any{})
		scenes, _ := scenesValue.([]any)
		for _, scene := range scenes {
			if entry, ok := scene.(*toolrt.Dict); ok {
				if id, ok := entry.Value("id").(string); ok {
					_ = ids.Add(id)
				}
			}
		}
	}
	for _, sid := range accepted.Keys() {
		if !ids.Contains(sid) {
			r.warning(sceneregistry.ProductionStatus, "shots."+sid, textAcceptedNoScene)
		} else if !toolrt.IsFile(toolrt.JoinPath(root, "assets", "shots", sid, "manifest.json")) {
			r.warning(sceneregistry.ProductionStatus, "shots."+sid, textAcceptedNoKit)
		}
	}
	return nil
}

// Lint возвращает полный отчёт проекта, сохраняя находки независимых документов.
func Lint(root string) (*Report, error) { return lint(root, false) }

// lint разделяет предмет публикации и полную проверку производства. Ошибка чтения
// остаётся ошибкой с именем файла; она не превращается в отсутствие данных или пустой отчёт.
func lint(root string, scenarioOnly bool) (*Report, error) {
	r := &Report{}
	data, err := lintScenes(root, r)
	if err != nil {
		r.error(sceneregistry.ScenesPath, "$", err.Error())
	}
	for _, check := range []struct {
		file string
		run  func() error
	}{
		{castregistry.CastPath, func() error { return lintCast(root, data, r) }},
		{"source/description.md", func() error { return lintDescription(root, data, r) }},
	} {
		if err := check.run(); err != nil {
			r.error(check.file, "$", err.Error())
		}
	}
	lintStaleState(root, r)
	if !scenarioOnly {
		for _, check := range []struct {
			file string
			run  func() error
		}{
			{"assets/shots", func() error { return lintAssets(root, r) }},
			{sceneregistry.ProductionStatus, func() error { return lintProductionStatus(root, data, r) }},
			{"plan/batches", func() error { return lintPackages(root, r) }},
		} {
			if err := check.run(); err != nil {
				r.error(check.file, "$", err.Error())
			}
		}
	}
	return r, nil
}

// render — текстовый отчёт: строки ошибок, затем предупреждений, затем итог.
func render(r *Report) string {
	lines := []string{}
	for _, entry := range append(append([]item{}, r.Errors...), r.Warnings...) {
		level := "предупреждение"
		if entry.level == "error" {
			level = "ОШИБКА"
		}
		lines = append(lines, level+"  "+entry.file+" · "+entry.where+": "+entry.message)
	}
	lines = append(lines, "Ошибок: "+itoa(len(r.Errors))+", предупреждений: "+itoa(len(r.Warnings))+".")
	return strings.Join(lines, "\n")
}

func itoa(value int) string { return toolrt.NewInt(int64(value)).String() }

// records — записи отчёта как словари {level, file, where, message}.
func records(items []item) []any {
	result := make([]any, len(items))
	for index, entry := range items {
		result[index] = toolcli.Record("level", entry.level, "file", entry.file, "where", entry.where, "message", entry.message)
	}
	return result
}

// Run — запуск инструмента на разрешённом корне проекта: отчёт текстом или JSON, код 1 при
// ошибках (и предупреждениях с --strict).
func Run(root string, args []string) toolcli.Output {
	parsed, exit := toolcli.Args(Parser, args)
	if exit != nil {
		return *exit
	}
	printer := &toolcli.Printer{}
	report, err := lint(root, parsed.Bools["--scenario-only"])
	if err != nil {
		return printer.Crash(err)
	}
	text := render(report)
	if parsed.Bools["--json"] {
		if text, err = toolcli.JSON(toolcli.Record("errors", records(report.Errors), "warnings", records(report.Warnings))); err != nil {
			return printer.Crash(err)
		}
	}
	if err := printer.Print(text); err != nil {
		return printer.Crash(err)
	}
	if len(report.Errors) > 0 || (parsed.Bools["--strict"] && len(report.Warnings) > 0) {
		return printer.Exit(1)
	}
	return printer.Exit(0)
}
