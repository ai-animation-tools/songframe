package animaticfresh

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
	"songframe/internal/sourceinputs"
)

// approvalInputs — постоянная часть снимка сценарного утверждения. Виды проверяем по описи
// отдельно от решения о составе.
var approvalInputs = []string{
	"source/manifest.json", "source/track.mp3", "source/text.md", "source/description.md",
	"plan/audio/timing.json", "plan/cast.json", "plan/scenes.json#parts",
}

// ScenarioNeedsReview читает только постоянные утверждения сценария: готовые предложения
// и задания агента не опрашиваются. Пустая или повреждённая запись, как в сценарном проходе,
// не вводит обязательного утверждения для проекта, у которого его прежде не было.
func ScenarioNeedsReview(root string) (bool, error) {
	state, ok := dynvalue.AsObject(readJSON(filepath.Join(root, "plan", "scenario-workflow.json")))
	if !ok || !validState(state) {
		return false, nil
	}
	if _, ok := dynvalue.AsObject(readJSON(filepath.Join(root, "plan", "scenes.json"))); !ok {
		return false, nil
	}
	if state.Value("needsScenesReview") == true {
		return true, nil
	}
	for _, key := range []string{"approval", "scenesApproval"} {
		saved := state.Value(key)
		if saved == dynvalue.Undefined {
			continue
		}
		if key == "scenesApproval" {
			saved = dynvalue.Get(saved, "hashes")
		}
		matches, err := approvalMatches(root, saved.(*dynvalue.Object))
		if err != nil {
			return false, err
		}
		if !matches {
			return true, nil
		}
	}
	return false, nil
}

// validState повторяет форму постоянной части записи прохода; неверное утверждение не
// превращается в требование пересмотра, поскольку сам проход читает такую запись пустой.
func validState(state *dynvalue.Object) bool {
	if !dynvalue.StrictEqual(state.Value("schemaVersion"), 1.0) {
		return false
	}
	if value := state.Value("approval"); value != dynvalue.Undefined && !validHashes(value) {
		return false
	}
	if value := state.Value("scenesApproval"); value != dynvalue.Undefined {
		record, ok := dynvalue.AsObject(value)
		if !ok || !validHashes(record.Value("hashes")) {
			return false
		}
		hash := record.Value("sceneHash")
		if hash != dynvalue.Undefined && hash != nil {
			text, ok := hash.(string)
			if !ok || !sha256Pattern.MatchString(text) {
				return false
			}
		}
	}
	if value := state.Value("needsScenesReview"); value != dynvalue.Undefined {
		if _, ok := value.(bool); !ok {
			return false
		}
	}
	if value := state.Value("reviewInputs"); value != dynvalue.Undefined {
		values, ok := dynvalue.AsArray(value)
		if !ok {
			return false
		}
		for _, value := range values {
			if _, ok := value.(string); !ok {
				return false
			}
		}
	}
	return true
}

// validHashes принимает ту же форму снимка: локальный путь и строковый отпечаток либо null.
func validHashes(value any) bool {
	record, ok := dynvalue.AsObject(value)
	if !ok {
		return false
	}
	for _, name := range record.Keys() {
		if name == "" || strings.HasPrefix(name, "/") {
			return false
		}
		for _, part := range strings.Split(name, "/") {
			if part == ".." {
				return false
			}
		}
		hash := record.Value(name)
		if hash != nil {
			text, ok := hash.(string)
			if !ok || !sha256Pattern.MatchString(text) {
				return false
			}
		}
	}
	return true
}

// approvalMatches сверяет постановку и проверяет целостность текущих материалов.
func approvalMatches(root string, saved *dynvalue.Object) (bool, error) {
	// Для полного снимка, включающего виды, проверяем все файлы.
	// Путь берём из текущей описи, а не из проверяемой записи решения.
	manifest, ok := dynvalue.AsObject(readJSON(filepath.Join(root, sourceinputs.ManifestPath)))
	if !ok || manifest.Value("schema_version") != 1.0 {
		return false, nil
	}
	normalized, err := cast.Normalize(readJSON(filepath.Join(root, "plan/cast.json")), cast.LoadDefaults())
	if err != nil {
		return false, nil
	}
	cards, err := cast.ProjectDescriptions(normalized, manifest)
	if err != nil {
		return false, nil
	}
	// В описи без видов количество путей у двух снимков совпадает.
	full := saved.Value(sourceinputs.ManifestPath) != digestBytes([]byte(scenario.CanonicalJSON(scenario.StorySources(manifest))))
	count, valid := validSources(root, manifest, cards, saved, full)
	if !valid || saved.Len() != len(approvalInputs)+count {
		return false, nil
	}
	for _, name := range approvalInputs {
		if !saved.Has(name) {
			return false, nil
		}
		if !full && name == "plan/cast.json" {
			if saved.Value(name) != digestBytes([]byte(scenario.CanonicalJSON(scenario.CastComposition(cards)))) {
				return false, nil
			}
			continue
		}
		if !full && name == sourceinputs.ManifestPath {
			continue
		}
		path := name
		if name == "plan/scenes.json#parts" {
			path = "plan/scenes.json"
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		var digest any
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				return false, err
			}
		} else if name == "plan/scenes.json#parts" {
			value, err := dynvalue.Parse(data)
			if err == nil && dynvalue.IsRecord(value) {
				digest = digestBytes(scenario.Encode(scenario.TreatmentOf(value)))
			}
		} else if name == sourceinputs.ManifestPath {
			digest = sourceinputs.DigestBytes(data)
		} else {
			digest = digestBytes(data)
		}
		if !dynvalue.StrictEqual(saved.Value(name), digest) {
			return false, nil
		}
	}
	return true, nil
}

// digestBytes считает байтовый отпечаток без кэша для содержательных проекций документов.
func digestBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// validSources отличает штатную замену видов вместе с описью от утраты или подмены файла.
func validSources(root string, manifest *dynvalue.Object, cards any, saved *dynvalue.Object, full bool) (int, bool) {
	records := []any{manifest.Value("track"), manifest.Value("lyrics"), manifest.Value("idea")}
	refs, ok := dynvalue.AsArray(manifest.Value("references"))
	if !ok {
		return 0, false
	}
	for _, ref := range refs {
		files, ok := dynvalue.AsArray(dynvalue.Get(ref, "files"))
		if !ok {
			return 0, false
		}
		records = append(records, files...)
	}
	paths := map[string]bool{}
	for _, record := range records {
		name, ok := dynvalue.Get(record, "path").(string)
		if !ok || !filepath.IsLocal(name) {
			return 0, false
		}
		expected, ok := dynvalue.Get(record, "sha256").(string)
		if !ok || !dynvalue.StrictEqual(digestOf(filepath.Join(root, "source", name)), expected) {
			return 0, false
		}
		paths["source/"+name] = true
	}
	entities, _ := dynvalue.AsArray(dynvalue.Get(cards, "entities"))
	for _, entity := range entities {
		images, _ := dynvalue.AsArray(dynvalue.Get(entity, "images"))
		for _, image := range images {
			name := image.(string)
			if !filepath.IsLocal(name) || !dynvalue.Exists(filepath.Join(root, "source", name)) {
				return 0, false
			}
			paths["source/"+name] = true
		}
	}
	if !full {
		return 0, true
	}
	for _, name := range approvalInputs {
		delete(paths, name)
	}
	for name := range paths {
		if !dynvalue.StrictEqual(saved.Value(name), digestOf(filepath.Join(root, name))) {
			return 0, false
		}
	}
	return len(paths), true
}
