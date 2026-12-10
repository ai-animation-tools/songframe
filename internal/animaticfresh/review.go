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

// approvalInputs — постоянная часть снимка сценарного утверждения. Дополнительные исходники
// обнаруживаются содержательным отпечатком описи и кастинга, где записаны их пути.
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

// approvalMatches сверяет сохранённые пути и обязательную часть текущего снимка. Изменение
// состава референсов меняет опись/кастинг, поэтому новые пути не теряются при этой сверке.
func approvalMatches(root string, saved *dynvalue.Object) (bool, error) {
	current := approvalPaths(root)
	if len(current) != saved.Len() {
		return false, nil
	}
	for name := range current {
		if !saved.Has(name) {
			return false, nil
		}
	}
	for _, name := range saved.Keys() {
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
		} else if name == "source/manifest.json" {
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

// approvalPaths собирает состав содержательного снимка, включая пути из текущей описи и
// нормализованного кастинга. Останавливается на том же первом непригодном source-входе,
// что сценарный проход; лишний сохранённый путь также делает утверждение несовпадающим.
func approvalPaths(root string) map[string]bool {
	result := map[string]bool{}
	for _, name := range approvalInputs {
		result[name] = true
	}
	sourcePath := func(value any) (string, bool) {
		name, ok := value.(string)
		if !ok || name == "" || dynvalue.IsAbs(name) {
			return "", false
		}
		base := filepath.Join(root, "source")
		local := dynvalue.Relative(base, dynvalue.Resolve(base, name))
		if strings.HasPrefix(local, "..") || dynvalue.IsAbs(local) {
			return "", false
		}
		return "source/" + strings.ReplaceAll(local, "\\", "/"), true
	}
	manifest, valid := dynvalue.AsObject(readJSON(filepath.Join(root, "source", "manifest.json")))
	if valid && dynvalue.Exists(filepath.Join(root, "plan", "project.json")) && dynvalue.StrictEqual(manifest.Value("schema_version"), 1.0) && dynvalue.IsArray(manifest.Value("references")) {
		accept := func(value any) bool {
			record, ok := dynvalue.AsObject(value)
			if !ok {
				return false
			}
			expected, ok := record.Value("sha256").(string)
			if !ok {
				return false
			}
			name, ok := sourcePath(record.Value("path"))
			if !ok {
				return false
			}
			result[name] = true
			return dynvalue.StrictEqual(digestOf(filepath.Join(root, filepath.FromSlash(name))), expected)
		}
		complete := true
		for _, name := range []string{"track", "lyrics", "idea"} {
			if !accept(manifest.Value(name)) {
				complete = false
				break
			}
		}
		if complete {
			references, _ := dynvalue.AsArray(manifest.Value("references"))
			for _, value := range references {
				record, ok := dynvalue.AsObject(value)
				valid := ok && dynvalue.IsArray(record.Value("files"))
				for _, key := range []string{"id", "kind", "name", "short_name", "description"} {
					_, text := dynvalue.Get(value, key).(string)
					valid = valid && text
				}
				if !valid {
					break
				}
				files, _ := dynvalue.AsArray(record.Value("files"))
				for _, file := range files {
					if !accept(file) {
						complete = false
						break
					}
				}
				if !complete {
					break
				}
			}
		}
	}
	normalized, err := cast.Normalize(readJSON(filepath.Join(root, "plan", "cast.json")), cast.LoadDefaults())
	if err == nil {
		entities, _ := dynvalue.AsArray(normalized.Value("entities"))
		for _, entity := range entities {
			images, _ := dynvalue.AsArray(dynvalue.Get(entity, "images"))
			for _, image := range images {
				if name, ok := sourcePath(image); ok {
					result[name] = true
				}
			}
		}
	}
	return result
}
