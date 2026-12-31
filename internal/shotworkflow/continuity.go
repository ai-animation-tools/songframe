package shotworkflow

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"songframe/internal/dynvalue"
)

// FrameOriginsFile хранит сведения об использованных кадрах в папке continuity.
const FrameOriginsFile = "manifest.json"

var batchAttempt = regexp.MustCompile(`^[0-9]+$`)

// FrameName распознаёт собственный кадр стыка.
var FrameName = regexp.MustCompile(`^(M\d{2}(?:\.\d+)?)-(first|last)\.png$`)

// UsedFrameOrigins собирает только собственные continuity-пути, названные реальными входами.
// У референсов workflow поле source принадлежит referencesTree; source_path в этом контракте нет.
func UsedFrameOrigins(project, directory string, workflow any) []string {
	relative, err := filepath.Rel(project, directory)
	if err != nil || filepath.IsAbs(relative) || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return []string{}
	}
	prefix := filepath.ToSlash(filepath.Join(relative, "continuity")) + "/"
	names := map[string]bool{}
	// У подготовленного повтора нет редактируемого плана опор. Список принадлежит самой копии.
	inherited, _ := dynvalue.AsArray(dynvalue.Get(workflow, "retry_frame_origins"))
	for _, item := range inherited {
		if name, ok := item.(string); ok && FrameName.MatchString(name) {
			names[name] = true
		}
	}
	shot, _ := dynvalue.Get(workflow, "shot").(string)
	queued := strings.HasPrefix(prefix, "plan/awaiting/") && shot != ""
	add := func(value any) {
		text, ok := value.(string)
		if !ok {
			return
		}
		name, own := strings.CutPrefix(text, prefix)
		// В уже отложенном пакете путь мог остаться адресом попытки до переноса.
		// Читается только локальная копия в этой папке, даже если старое имя занято снова.
		if !own && queued {
			batch, rest, found := strings.Cut(text, "/continuity/")
			number, sameShot := strings.CutPrefix(batch, "plan/batches/"+shot+"-attempt-")
			if found && sameShot && batchAttempt.MatchString(number) {
				name, own = rest, true
			}
		}
		if own && FrameName.MatchString(name) {
			names[name] = true
		}
	}
	raw, _ := dynvalue.ReadJSONFile(filepath.Join(directory, "keyframe-prompts.json"))
	if prompts, ok := dynvalue.AsArray(raw); ok {
		for _, row := range prompts {
			refs, _ := dynvalue.AsArray(dynvalue.Get(row, "referencePaths"))
			for _, reference := range refs {
				add(reference)
			}
			add(dynvalue.Get(row, "copyOf"))
		}
	}
	references, _ := dynvalue.AsArray(dynvalue.Get(workflow, "references"))
	for _, reference := range references {
		add(dynvalue.Get(reference, "source"))
	}
	result := make([]string, 0, len(names))
	for name := range names {
		result = append(result, name)
	}
	slices.Sort(result)
	return result
}

// RelocateFramePrompts переносит только собственные continuity-пути плана опор.
// Формат остаётся проектным: source-пути, копии по ID и чужие пакеты не меняются;
// неизвестные поля строк и различия null/отсутствия сохраняются клонированием.
func RelocateFramePrompts(project, from, to string, value any) (any, bool) {
	if from == "" || from == to {
		return value, false
	}
	result := dynvalue.DeepClone(value)
	rows, ok := dynvalue.AsArray(result)
	if !ok {
		return value, false
	}
	old := filepath.ToSlash(dynvalue.Relative(project, filepath.Join(from, "continuity"))) + "/"
	next := filepath.ToSlash(dynvalue.Relative(project, filepath.Join(to, "continuity"))) + "/"
	changed := false
	move := func(value any) any {
		text, ok := value.(string)
		if !ok {
			return value
		}
		name, own := strings.CutPrefix(text, old)
		if !own || !FrameName.MatchString(name) {
			return value
		}
		changed = true
		return next + name
	}
	for _, value := range rows {
		row, ok := value.(*dynvalue.Object)
		if !ok {
			continue
		}
		if refs, ok := row.Value("referencePaths").(*dynvalue.Array); ok {
			for index, value := range refs.Items {
				refs.Items[index] = move(value)
			}
		}
		if source := row.Value("copyOf"); source != dynvalue.Undefined {
			row.Set("copyOf", move(source))
		}
	}
	return result, changed
}
