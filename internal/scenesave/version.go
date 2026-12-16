package scenesave

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
)

// VersionedImpact — оценка для подтверждения сохранения в интерфейсе. Внутренний Impact
// остаётся анализом без версии: его используют сценарные проверки в собственной копии.
type VersionedImpact struct {
	Shots             []ImpactShot `json:"shots"`
	ProductionVersion string       `json:"productionVersion"`
}

// errSaveVersionChanged требует нового выбора до подготовки. Позднюю смену
// файлов уже после подготовки отдельно сообщает projectfs.ErrSnapshotChanged.
var errSaveVersionChanged = errors.New("Производство или данные изменились после оценки. Закройте подтверждение, если оно открыто, и нажмите «Сохранить» ещё раз: выбор по планам нужно подтвердить заново.")

// versionOriginal повторяет набор скачанных оригиналов, который читает production.readRequest.
var versionOriginal = regexp.MustCompile(`^original(-\d+)?\.(mp4|png|jpg|webp)$`)

// SaveImpact получает анализ и версию под одной границей проекта: принятие или пакет
// не могут смениться между показанной оценкой и снимком её входов.
func (s Saver) SaveImpact(project string, input any) (VersionedImpact, error) {
	return s.evaluate(project, input, "scenario", SaveImpact)
}

// CastSaveImpact выдаёт версию и при пустом списке планов: автоматический keep кастинга
// также переносит принятие и требует проверки тех же входов перед сохранением.
func (s Saver) CastSaveImpact(project string, input any) (VersionedImpact, error) {
	return s.evaluate(project, input, "cast", CastSaveImpact)
}

// evaluate не вызывает записывающих функций и не меняет блокировки внутреннего анализа.
// CompareScenario продолжает использовать raw Impact без обратного захвата project lock.
func (s Saver) evaluate(project string, input any, kind string, impact func(string, any) (Impact, error)) (VersionedImpact, error) {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	value, err := impact(project, input)
	if err != nil {
		return VersionedImpact{}, err
	}
	paths, err := saveVersionPaths(project, kind)
	if err != nil {
		return VersionedImpact{}, err
	}
	snapshot, err := projectfs.SnapshotProjectSelected(project, paths.includes)
	if err != nil {
		return VersionedImpact{}, err
	}
	return VersionedImpact{Shots: value.Shots, ProductionVersion: saveVersion(snapshot, paths, kind, s.versionInput(input))}, nil
}

// versionInput включает в подтверждение также удаление всех строк списка.
func (s Saver) versionInput(input any) any {
	if s.PreviousDraft == "" {
		return input
	}
	return &dynvalue.Array{Items: []any{input, s.PreviousDraft}}
}

// saveVersion связывает выбранные производственные входы, вид редактора и канонический
// черновик. Порядок ключей JSON не является новой правкой; версия никогда не пишется в проект.
func saveVersion(snapshot *projectfs.Snapshot, paths versionPaths, kind string, input any) string {
	hash := sha256.New()
	_, _ = hash.Write([]byte("save-evaluation\x00" + kind + "\x00" + scenario.CanonicalJSON(input) + "\x00" + snapshot.Digest(paths.includes)))
	return hex.EncodeToString(hash.Sum(nil))
}

// versionPaths — адресный набор входов ShotStates и keep. Появление новых пакетов и смена
// accepted_edit.video меняют сам набор; архивные revisions, README и логи в него не входят.
type versionPaths map[string]bool

// includes также видит новый скачанный оригинал в уже активном запросе: его появление
// во время подготовки должно обнаруживаться повторным Verify того же снимка.
func (paths versionPaths) includes(name string) bool {
	return paths[name] || paths[path.Dir(name)+"/"] && versionOriginal.MatchString(path.Base(name))
}

// add ограничивает путь выбранной областью. Это отбор входов версии, а не новый механизм
// чтения документов: непригодные ссылки по-прежнему отклоняет владелец производства.
func (paths versionPaths) add(base string, value any) {
	name, ok := value.(string)
	if !ok || !scenarioapply.RelativePath(name) {
		return
	}
	paths[path.Join(base, name)] = true
}

// saveVersionPaths включает канонику, схемы для оценки наследования, приёмку и материалы активных
// пакетов. Как production.packageToken, связывает документы вопроса, запрос и его файлы;
// дополнительно связывает приёмку, ролики и рабочие workflow, которые переносит keep.
func saveVersionPaths(project, kind string) (versionPaths, error) {
	paths := versionPaths{}
	for _, name := range []string{
		"plan/project.json", "plan/scenes.json", "plan/cast.json", "source/manifest.json",
		"plan/audio/timing.json", "plan/production-status.json", "assets/shots/manifest.json",
	} {
		paths[name] = true
	}
	if kind == "scenario" {
		paths["plan/schemes.json"] = true
	}
	for _, folder := range []string{"plan/batches", "plan/awaiting", "assets/shots"} {
		entries, err := os.ReadDir(filepath.Join(project, filepath.FromSlash(folder)))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() || entry.Name() == "proposals" || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			base := folder + "/" + entry.Name()
			if folder == "assets/shots" {
				paths[base+"/manifest.json"] = true
				manifest, _ := dynvalue.ReadJSONFile(filepath.Join(project, filepath.FromSlash(base), "manifest.json"))
				paths.add(base, dynvalue.GetPath(manifest, "accepted_edit", "video", "path"))
				continue
			}
			if err := paths.packageInputs(project, base); err != nil {
				return nil, err
			}
		}
	}
	return paths, nil
}

// packageInputs повторяет адреса чтения production.readPackage/packageToken, не обходя
// весь архив запросов. Из image_requests участвуют перечисленные самим workflow запросы.
func (paths versionPaths) packageInputs(project, base string) error {
	paths[base+"/workflow.json"] = true
	paths[base+"/description.md"] = true
	paths[base+"/video-prompt.txt"] = true
	workflow, _ := dynvalue.ReadJSONFile(filepath.Join(project, filepath.FromSlash(base), "workflow.json"))
	for _, key := range []string{"path", "original", "translation"} {
		paths.add(base, dynvalue.GetPath(workflow, "prompt", key))
	}
	for _, key := range []string{"keyframes", "references"} {
		items, _ := dynvalue.AsArray(dynvalue.Get(workflow, key))
		for _, item := range items {
			paths.add(base, dynvalue.Get(item, "path"))
		}
	}
	paths.add(base, dynvalue.GetPath(workflow, "edit", "path"))
	requests := []any{dynvalue.Get(workflow, "request_dir"), dynvalue.Get(workflow, "image_request_dir")}
	images, _ := dynvalue.AsArray(dynvalue.Get(workflow, "image_requests"))
	for _, image := range images {
		requests = append(requests, dynvalue.Get(image, "request_dir"))
	}
	seen := map[string]bool{}
	for _, raw := range requests {
		request, ok := raw.(string)
		if !ok || !scenarioapply.RelativePath(request) || seen[request] {
			continue
		}
		seen[request] = true
		if err := paths.requestInputs(project, path.Join(base, request)); err != nil {
			return err
		}
	}
	return nil
}

// requestInputs связывает зафиксированный запрос, состояние попытки, его изображения,
// промпт и скачанные оригиналы; посторонние файлы соседних архивных запросов не участвуют.
func (paths versionPaths) requestInputs(project, base string) error {
	// Ключ с завершающим слешем обозначает отбор оригиналов запроса, а не файл проекта.
	paths[base+"/"] = true
	paths[base+"/request.json"] = true
	paths[base+"/attempt.json"] = true
	request, _ := dynvalue.ReadJSONFile(filepath.Join(project, filepath.FromSlash(base), "request.json"))
	prompt := dynvalue.Get(request, "prompt")
	if _, ok := prompt.(string); !ok {
		prompt = dynvalue.Coalesce(dynvalue.Get(prompt, "path"), "prompt.txt")
	}
	paths.add(base, prompt)
	inputs, _ := dynvalue.AsArray(dynvalue.Get(request, "inputs"))
	for _, input := range inputs {
		paths.add(base, dynvalue.Get(input, "path"))
	}
	attempt, _ := dynvalue.ReadJSONFile(filepath.Join(project, filepath.FromSlash(base), "attempt.json"))
	downloads, _ := dynvalue.AsArray(dynvalue.Get(attempt, "downloads"))
	for _, download := range downloads {
		paths.add(base, dynvalue.Get(download, "path"))
	}
	entries, err := os.ReadDir(filepath.Join(project, filepath.FromSlash(base)))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if versionOriginal.MatchString(entry.Name()) {
			paths[base+"/"+entry.Name()] = true
		}
	}
	return nil
}
