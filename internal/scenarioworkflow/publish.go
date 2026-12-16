package scenarioworkflow

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenesave"
	"songframe/internal/sources"
	"songframe/internal/tools"
)

// Публикация сценарного предложения.
// Проход частей записывает кастинг и части сценария plan/scenes.json (и описания в описи); проход
// сцен сначала собирает копию проекта во временной папке (staging), записывает туда новый
// реестр и прогоняет штатные проверки lint_registry, continuity_brief по каждому плану и фазе,
// update_scene_views и update_scene_views --check. Только если копия прошла все проверки и
// входы проекта не изменились, в проект публикуются реестр и производные виды копии — одной
// транзакцией журнала scenarioapply.Store (резервы, замены, откат при сбое).
//
// Инструменты — реализации internal/tools в процессе приложения, внешний интерпретатор не нужен;
// карточки копии рисует internal/animaticcards.

// Publication — ScenarioPublication: что публикуется и снимок входов, на котором агент готовил
// предложение.
type Publication struct {
	Project        string
	Pass           string
	Before, After  Documents
	ExpectedHashes *hashes
	// CheckSources сверяет другие проекты после подготовки копии, до блокировки текущего.
	CheckSources func() error
	// Prepare заменяет обычную подготовку документов для исправления отчёта на копии.
	// Finalize добавляет утверждения, предложение и отчёт к той же публикации.
	Prepare  func(stage string) ([]scenarioapply.Change, error)
	Finalize func(stage string) ([]scenarioapply.Change, error)
}

// copyExtensions — метаданные и изображения, которые нужны проверкам копии.
var copyExtensions = map[string]bool{".json": true, ".md": true, ".txt": true, ".png": true, ".jpg": true, ".jpeg": true, ".webp": true,
	".gif": true, ".bmp": true, ".tif": true, ".tiff": true, ".avif": true, ".svg": true}

// skipDirectories — имена, которые staging не копирует.
var skipDirectories = map[string]bool{".git": true, ".local": true, "node_modules": true, "cache": true}

var kitManifest = regexp.MustCompile(`^assets/shots/M\d{2}(?:\.\d+)?/manifest\.json$`)

// Точки подмены для проверок сбоя: запуск инструмента в копии и момент перед публикацией.
var (
	runTool       = tools.Run
	beforePublish = func(string) error { return nil }
)

// extName — расширение имени с точкой: у имени, начинающегося с точки и без другой точки, расширения нет.
func extName(name string) string {
	index := strings.LastIndex(name, ".")
	if index <= 0 {
		return ""
	}
	return name[index:]
}

// fileDigest — SHA-256 байтов файла проекта без перехода по ссылкам; nil — файла нет.
func fileDigest(project, relative string) (*string, error) {
	data, err := scenarioapply.ReadFile(project, relative)
	if err != nil || data == nil {
		return nil, err
	}
	text := digestText(data)
	return &text, nil
}

// verifyHashes — каждый путь снимка с прежним содержимым. Для
// source/manifest.json и схем сравниваются содержательные входы: обложка, время и цвет
// редактора не влияют на предложение. Отсутствие схем тоже входит в снимок.
func verifyHashes(project string, expected *hashes) error {
	for _, path := range expected.keys {
		want := expected.values[path]
		if path == schemesKey {
			current, err := fileHash(project, path)
			if err != nil {
				return err
			}
			if !sameDigest(current, want) {
				return errors.New(textStaleFile(path))
			}
			continue
		}
		if path == "source/manifest.json" {
			if current, err := fileHash(project, path); err == nil && sameDigest(current, want) && current != nil {
				continue
			}
		}
		current, err := fileDigest(project, path)
		if err != nil {
			return err
		}
		if !sameDigest(current, want) {
			return errors.New(textStaleFile(path))
		}
	}
	return nil
}

// stageInputs — входы копии: метаданные и изображения source/, plan/, assets/ и
// ROADMAP.md, плюс принятые видео комплектов (их читает update_scene_views). Ссылки и
// необычные каталоги — отказ: копия не должна подменять рабочие данные. Пути отсортированы.
func stageInputs(project string) ([]string, error) {
	files := map[string]bool{}
	var visit func(relative string) error
	visit = func(relative string) error {
		directory := filepath.Join(project, filepath.FromSlash(relative))
		info, err := lstat(directory)
		if err != nil {
			return err
		}
		if info == nil {
			return nil
		}
		if !info.IsDir() {
			return errors.New(textStagingDirectoryRequired(relative))
		}
		entries, err := os.ReadDir(directory)
		if err != nil {
			return dynvalue.FsError("scandir", directory, err)
		}
		for _, entry := range entries {
			if skipDirectories[entry.Name()] {
				continue
			}
			child := relative + "/" + entry.Name()
			switch {
			case entry.Type()&fs.ModeSymlink != 0:
				return errors.New(textStagingSymlink(child))
			case entry.IsDir():
				if err := visit(child); err != nil {
					return err
				}
			case entry.Type().IsRegular() && copyExtensions[strings.ToLower(extName(entry.Name()))]:
				files[child] = true
			}
		}
		return nil
	}
	for _, folder := range []string{"source", "plan", "assets"} {
		if err := visit(folder); err != nil {
			return nil, err
		}
	}
	roadmap, err := scenarioapply.CheckedPath(project, "ROADMAP.md")
	if err != nil {
		return nil, err
	}
	if info, err := lstat(roadmap); err != nil {
		return nil, err
	} else if info != nil {
		files["ROADMAP.md"] = true
	}
	for path := range files {
		if !kitManifest.MatchString(path) {
			continue
		}
		data, err := scenarioapply.ReadFile(project, path)
		if err != nil {
			return nil, err
		}
		value, err := dynvalue.Parse([]byte(dynvalue.DecodeUTF8(data)))
		if err != nil {
			return nil, err
		}
		video, ok := dynvalue.GetPath(value, "accepted_edit", "video", "path").(string)
		if !ok || !scenarioapply.RelativePath(video) {
			return nil, errors.New(textAcceptedVideoPathRequired(path))
		}
		accepted := strings.TrimSuffix(path, "manifest.json") + video
		target, err := scenarioapply.CheckedPath(project, accepted)
		if err != nil {
			return nil, err
		}
		if info, err := lstat(target); err != nil {
			return nil, err
		} else if info == nil {
			return nil, errors.New(textAcceptedVideoMissing(accepted))
		}
		files[accepted] = true
	}
	result := make([]string, 0, len(files))
	for path := range files {
		result = append(result, path)
	}
	sort.Slice(result, func(i, j int) bool { return dynvalue.LessUTF16(result[i], result[j]) })
	return result, nil
}

// jsonBytes — JSON с отступом в два пробела и переводом строки: формат записи документов сценария.
func jsonBytes(value any) []byte { return scenario.Encode(value) }

// sliceTail — последние limit кодовых единиц UTF-16 текста.
func sliceTail(text string, limit int) string {
	units := 0
	for index := len(text); index > 0; {
		r, size := lastRune(text[:index])
		width := 1
		if r > 0xFFFF {
			width = 2
		}
		if units+width > limit {
			return text[index:]
		}
		units += width
		index -= size
	}
	return text
}

func lastRune(text string) (rune, int) {
	for size := 1; size <= 4 && size <= len(text); size++ {
		if r := []rune(text[len(text)-size:]); len(r) == 1 {
			return r[0], size
		}
	}
	return rune(text[len(text)-1]), 1
}

// publisher — публикация через журнал Store каталога состояния.
type publisher struct{ store scenarioapply.Store }

// publish получает полный снимок под общей границей проекта, проверяет предложение в
// отдельной копии и повторно сверяет байты перед единой публикацией. Медиа не кодируются;
// состояние другого владельца между снимком и финалом отменяет применение до первой замены.
func (p publisher) publish(input Publication) error {
	project, err := filepath.Abs(input.Project)
	if err != nil {
		return err
	}
	if input.ExpectedHashes == nil || len(input.ExpectedHashes.keys) == 0 {
		return errors.New(textSnapshotMissing)
	}
	stage, err := os.MkdirTemp("", "songframe-scenario-apply-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	var captured *projectfs.Snapshot
	// Предложение исключено из общего снимка представлений, но здесь это вход применения.
	metadata := map[string]*string{}
	err = func() error {
		lock := projectfs.LockProject(project)
		defer lock.Unlock()
		if err := verifyHashes(project, input.ExpectedHashes); err != nil {
			return err
		}
		if _, ok := input.ExpectedHashes.get("ROADMAP.md"); ok {
			outputs, err := scenarioOutputPaths(project)
			if err != nil {
				return err
			}
			for _, path := range outputs {
				if _, known := input.ExpectedHashes.get(path); !known {
					return errors.New(textStaleAddedFile(path))
				}
			}
		}
		if p.store.Pending(project) {
			return errors.New(textRecoveryPending)
		}
		if err := projectfs.CheckWrite(project); err != nil {
			return err
		}
		if input.Pass != "treatment" {
			// Сохраняем требования сценарного staging к обычным файлам и принятому видео.
			if _, err := stageInputs(project); err != nil {
				return err
			}
		}
		for _, path := range []string{StatePath, PendingPath, CheckPath} {
			sum, err := fileDigest(project, path)
			if err != nil {
				return err
			}
			metadata[path] = sum
		}
		var err error
		captured, err = projectfs.SnapshotProject(project)
		if err != nil {
			return err
		}
		return captured.CopyTo(project, stage)
	}()
	if err != nil {
		return err
	}
	var candidates []scenarioapply.Change
	if input.Prepare != nil {
		candidates, err = input.Prepare(stage)
	} else if input.Pass == "treatment" {
		candidates, err = p.preparePair(stage, input)
	} else {
		candidates, err = p.prepareScenes(stage, input)
	}
	if err != nil {
		return err
	}
	// Нормализованные документы пары ещё не записаны в staging. Финализация должна читать
	// именно будущую канонику, включая изменения описаний в описи, а не только ответ агента.
	if input.Finalize != nil && (input.Pass == "treatment" || input.Prepare != nil) {
		if err := writeStageChanges(stage, candidates); err != nil {
			return err
		}
		extra, err := input.Finalize(stage)
		if err != nil {
			return err
		}
		candidates = append(candidates, extra...)
	}
	if err := beforePublish(project); err != nil {
		return err
	}
	if input.CheckSources != nil {
		if err := input.CheckSources(); err != nil {
			return err
		}
	}
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if err := verifyHashes(project, input.ExpectedHashes); err != nil {
		return err
	}
	if err := captured.Verify(project); err != nil {
		return err
	}
	for path, want := range metadata {
		got, err := fileDigest(project, path)
		if err != nil {
			return err
		}
		if !sameDigest(want, got) {
			return errors.New(textStaleFile(path))
		}
	}
	changes, err := p.store.Changes(project, candidates)
	if err != nil {
		return err
	}
	if len(changes) > 0 {
		defer lock.Changed()
	}
	return p.store.PublishLocked(project, changes)
}

// preparePair рассчитывает кастинг, части и опись только по неизменяемой копии проекта.
func (p publisher) preparePair(project string, input Publication) ([]scenarioapply.Change, error) {
	castDocument, castOK := dynvalue.AsObject(input.After.Cast)
	treatment, treatmentOK := dynvalue.AsObject(input.After.Treatment)
	if !castOK || !treatmentOK {
		return nil, errors.New(textApplyPairRequired)
	}
	timingBytes, err := scenarioapply.ReadFile(project, "plan/audio/timing.json")
	if err != nil {
		return nil, err
	}
	var duration any
	if timingBytes != nil {
		value, err := dynvalue.Parse([]byte(dynvalue.DecodeUTF8(timingBytes)))
		if err != nil {
			return nil, err
		}
		duration = dynvalue.ToNumber(dynvalue.Get(value, "duration_decoded"))
	}
	problems, err := cast.Validate(input.After.Cast)
	if err != nil {
		return nil, err
	}
	treatmentProblems, err := scenario.ValidateTreatment(treatment, duration, scenario.ExpectedFPS(project, input.After.Scenes))
	if err != nil {
		return nil, err
	}
	if problems = append(problems, treatmentProblems...); len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, " "))
	}
	manifest, err := sources.DescriptionManifest(project)
	if err != nil {
		return nil, err
	}
	plan, err := cast.PlanDescriptions(castDocument, manifest, true)
	if err != nil {
		return nil, err
	}
	candidates := []scenarioapply.Change{{Path: "plan/cast.json", Next: jsonBytes(plan.Cast)}}
	if plan.Manifest != nil && dynvalue.Stringify(plan.Manifest) != dynvalue.Stringify(manifest) {
		candidates = append(candidates, scenarioapply.Change{Path: "source/manifest.json", Next: jsonBytes(plan.Manifest)})
	}
	// Карта references сценария выводится из кастинга и публикуется вместе с ним, части — из ответа.
	scenesBytes, err := cast.ScenesWithReferences(project, plan.Cast)
	if err != nil {
		return nil, err
	}
	if scenesBytes == nil {
		if scenesBytes, err = scenarioapply.ReadFile(project, cast.ScenesPath); err != nil {
			return nil, err
		}
	}
	var current any
	if scenesBytes != nil {
		if current, err = dynvalue.Parse([]byte(dynvalue.DecodeUTF8(scenesBytes))); err != nil || !dynvalue.IsRecord(current) {
			current = nil
		}
	}
	scenes := scenario.WithTreatment(current, treatment, scenario.ExpectedFPS(project, dynvalue.Get(current, "fps")))
	candidates = append(candidates, scenarioapply.Change{Path: cast.ScenesPath, Next: jsonBytes(scenes)})
	return candidates, nil
}

// prepareScenes проверяет новый реестр и строит производные виды в полной копии проекта.
// В копии присутствуют трек, видео эффектов, итоговый MP4 и опоры рабочих пакетов.
func (p publisher) prepareScenes(project string, input Publication) ([]scenarioapply.Change, error) {
	// Предложение границ проходит того же владельца оценки и сохранения, что ручная
	// правка. Пустой keep не переносит принятие на новую длину; все действия идут в staging.
	if input.Pass == "bounds" {
		if _, err := scenesave.SaveImpact(project, input.After.Scenes); err != nil {
			return nil, err
		}
		normalized, err := scenesave.SaveScenesKeeping(project, input.After.Scenes, nil)
		if err != nil {
			return nil, err
		}
		input.After.Scenes = normalized
	}

	if input.After.Scenes == nil {
		return nil, errors.New(textProposedRegistryMissing)
	}
	problems, err := scenario.ValidateScenes(input.After.Scenes, input.After.Cast, scenario.ExpectedFPS(project, input.After.Scenes), scenario.ProjectDuration(project))
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, " "))
	}
	initial, err := cast.InitialStates(input.After.Cast)
	if err != nil {
		return nil, err
	}
	if _, err := scenario.ResolveStates(input.After.Scenes, initial); err != nil {
		return nil, err
	}
	initialOutputs, err := scenarioOutputPaths(project)
	if err != nil {
		return nil, err
	}
	stage := project
	scenesPath := filepath.Join(stage, "plan", "scenes.json")
	if err := os.MkdirAll(filepath.Dir(scenesPath), 0o777); err != nil {
		return nil, err
	}
	if err := os.WriteFile(scenesPath, jsonBytes(input.After.Scenes), 0o600); err != nil {
		return nil, err
	}
	// Представления читают уже будущее утверждение, иначе ROADMAP сохранит снятый
	// признак пересмотра. Метаданные остаются в staging до общей финальной публикации.
	extra := []scenarioapply.Change{}
	if input.Finalize != nil {
		extra, err = input.Finalize(stage)
		if err != nil {
			return nil, err
		}
		if err := writeStageChanges(stage, extra); err != nil {
			return nil, err
		}
	}
	run := func(name string, args ...string) error {
		result, err := runTool(stage, name, args)
		if err != nil {
			return err
		}
		if result.Code == nil || *result.Code != 0 {
			details := result.Stderr
			if details == "" {
				details = result.Stdout
			}
			if details == "" {
				details = textValidationExitCode(result.Code)
			}
			return errors.New(textValidationFailed(name, sliceTail(dynvalue.Trim(details), 1200)))
		}
		return nil
	}
	// Рабочие запросы других планов диагностирует полная проверка производства.
	// Здесь проверяется будущая постановка и её собственные входы.
	if err := run("lint_registry", "--scenario-only"); err != nil {
		return nil, err
	}
	for _, scene := range arrayItems(dynvalue.Get(input.After.Scenes, "scenes")) {
		id := dynvalue.ToString(dynvalue.Get(scene, "id"))
		for _, phase := range []string{"before", "after"} {
			if err := run("continuity_brief", id, "--phase", phase, "--json"); err != nil {
				return nil, err
			}
		}
	}
	if err := run("update_scene_views"); err != nil {
		return nil, err
	}
	if err := run("update_scene_views", "--check"); err != nil {
		return nil, err
	}
	candidates := append([]scenarioapply.Change{{Path: "plan/scenes.json", Next: jsonBytes(input.After.Scenes)}}, extra...)
	stageOutputs, err := scenarioOutputPaths(stage)
	if err != nil {
		return nil, err
	}
	added := map[string]bool{"plan/scenes.json": true}
	for _, relative := range append(append([]string(nil), initialOutputs...), stageOutputs...) {
		if added[relative] {
			continue
		}
		added[relative] = true
		data, err := scenarioapply.ReadFile(stage, relative)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, scenarioapply.Change{Path: relative, Next: data})
	}
	return candidates, nil
}

// writeStageChanges накладывает рассчитанные документы на отдельную копию перед чтением
// утверждений и построением представлений; живой проект этот шаг никогда не меняет.
func writeStageChanges(stage string, changes []scenarioapply.Change) error {
	for _, change := range changes {
		path := filepath.Join(stage, filepath.FromSlash(change.Path))
		if change.Next == nil {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
		} else if err := projectfs.WriteFile(path, change.Next, 0o600); err != nil {
			return err
		}
	}
	return nil
}
