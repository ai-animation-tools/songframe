package montage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/timing"
)

// Эталон testdata/golden/montage/cases.json фиксирует операции монтажа: черновики, экспорт и
// применение, путь и копию пробы, восстановление прерванной публикации.
// Сценарий — последовательность шагов над пустой папкой проекта: входные операции (write, remove,
// mkdir, mtime) и действия с ожидаемым исходом (result/error, записанные файлы, запущенное
// задание, копия пробы, дерево после восстановления).

// goldenScenario — сценарий эталона; шаги сохраняются сырыми, чтобы сравнивать исход целиком.
type goldenScenario struct {
	Name  string            `json:"name"`
	Steps []json.RawMessage `json:"steps"`
}

// fakeJobs — Starter теста: записывает параметры jobs.Start и возвращает job-N, как в эталоне.
type fakeJobs struct{ started []jobs.Spec }

func (f *fakeJobs) Start(spec jobs.Spec) (jobs.Info, error) {
	f.started = append(f.started, spec)
	return jobs.Info{ID: "job-" + strconv.Itoa(len(f.started)), Kind: spec.Kind, Title: spec.Title, Status: jobs.StatusRunning}, nil
}

// jobJSON — сведения о задании подставного менеджера в форме эталона: только id, kind, title и
// status.
func jobJSON(info jobs.Info) map[string]any {
	return map[string]any{"id": info.ID, "kind": string(info.Kind), "title": info.Title, "status": string(info.Status)}
}

// startedJSON — спецификация запущенного задания (вид, название, проект, шаги) в форме эталона.
func startedJSON(spec jobs.Spec) map[string]any {
	steps := []any{}
	for _, step := range spec.Steps {
		args := []any{}
		for _, arg := range step.Args {
			args = append(args, arg)
		}
		steps = append(steps, map[string]any{"tool": step.Tool, "args": args, "label": step.Label})
	}
	return map[string]any{"kind": string(spec.Kind), "title": spec.Title, "project": spec.Project, "steps": steps}
}

var (
	anyUUID = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	anyTime = regexp.MustCompile(`"(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z)"`)
	marker  = regexp.MustCompile(`<uuid\d+>`)
)

// marks — нормализация исхода, как в эталоне: пути проекта и назначения — маркерами, случайные
// UUID — <uuidN> по первому появлению, время изменения в пределах прогона — <time>.
type marks struct {
	project, out string
	started      time.Time
	ids          map[string]string
	names        map[string]string
}

func (m *marks) mark(t *testing.T, value any) any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(strings.ReplaceAll(string(data), m.project, "<project>"), m.out, "<out>")
	text = anyUUID.ReplaceAllStringFunc(text, func(id string) string {
		if strings.HasPrefix(id, "00000000-") {
			return id
		}
		if _, ok := m.ids[id]; !ok {
			name := "<uuid" + strconv.Itoa(len(m.ids)+1) + ">"
			m.ids[id], m.names[name] = name, id
		}
		return m.ids[id]
	})
	text = anyTime.ReplaceAllStringFunc(text, func(match string) string {
		moment, err := time.Parse("2006-01-02T15:04:05.000Z", strings.Trim(match, `"`))
		if err == nil && !moment.Before(m.started.Add(-time.Second)) && !moment.After(time.Now().Add(time.Minute)) {
			return `"<time>"`
		}
		return match
	})
	var result any
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func (m *marks) unmark(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "<project>", m.project), "<out>", m.out)
	return marker.ReplaceAllStringFunc(text, func(name string) string {
		if id, ok := m.names[name]; ok {
			return id
		}
		return name
	})
}

// treeText — снимок дерева: каталоги «dir», файлы — текстом UTF-8, ключи по возрастанию.
func treeText(t *testing.T, root string) map[string]any {
	t.Helper()
	result := map[string]any{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || path == root {
			return err
		}
		relative, _ := filepath.Rel(root, path)
		if info.IsDir() {
			result[filepath.ToSlash(relative)] = "dir"
			return nil
		}
		data, err := os.ReadFile(path)
		result[filepath.ToSlash(relative)] = dynvalue.DecodeUTF8(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// Для отказов без параметров проверяем саму причину, для остальных —
// сообщение владельца с указанными в сценарии путями, именами и кодами планов.
var montageErrors = map[string]error{
	"relativePathRequired": errRelativePathRequired,
	"invalidDraftID":       errInvalidDraftID,
	"invalidDraft":         errInvalidDraft,
	"snapshotMissing":      errSnapshotMissing,
	"invalidAudioBounds":   errInvalidAudioBounds,
	"duplicateClip":        errDuplicateClip,
	"totalLengthExceeded":  errTotalLengthExceeded,
	"lengthMismatch":       errLengthMismatch,
	"audioChanged":         errAudioChanged,
	"audioBoundsExceeded":  errAudioBoundsExceeded,
	"registryChanged":      errRegistryChanged,
	"manifestsChanged":     errManifestsChanged,
	"exportVideoMissing":   errExportVideoMissing,
	"exportRecipeMissing":  errExportRecipeMissing,
	"exportUnconfirmed":    errExportUnconfirmed,
	"exportDestination":    errExportDestination,
}

// Только для заведомо оборванного журнала «{» берём причину у парсера JSON.
// Путь журнала и выбор сообщения определяются независимо от него.
func montageMessages() map[string]string {
	_, syntax := dynvalue.Parse([]byte("{"))
	return map[string]string{
		"emptyScenario":           textEmptyScenario,
		"invalidScenario":         textInvalidScenario,
		"lyricTimingMissing":      textLyricTimingMissing,
		"lyricTrackChanged":       textLyricTrackChanged,
		"lyricTimingInvalid":      textLyricTimingInvalid,
		"lyricTimingEmpty":        textLyricTimingEmpty,
		"sceneCard":               textSceneCard,
		"exportStep":              textExportStep,
		"applyStep":               textApplyStep,
		"scenarioRequired":        textScenarioRequired,
		"original":                textOriginal,
		"accepted":                textAccepted,
		"lyricsRequired":          timing.TextLyricsRequired,
		"unreadableTiming":        timing.TextUnreadableTiming,
		"trackChanged":            timing.TextTrackChanged,
		"lyricsChanged":           timing.TextLyricsChanged,
		"readDraft":               textReadFailed(labelDraft),
		"sceneMaterials":          "${scene}: " + textReadFailed(labelSceneMaterials),
		"workflow":                "${name}: " + textReadFailed(labelWorkflow),
		"request":                 "${name}: " + textReadFailed(labelRequest),
		"draftUnreadable":         textDraftReadFailed("${file}", textReadFailed(labelDraft)),
		"draftMalformed":          textDraftReadFailed("${file}", errInvalidDraft.Error()),
		"sceneFileMissing":        "${scene}: " + textProjectFileMissing("${path}"),
		"fileMissing":             dynvalue.FsError("open", "${path}", os.ErrNotExist).Error(),
		"invalidJournal":          textLocalReadFailed("${path}", syntax.Error()),
		"invalidProjectPath":      textInvalidProjectPath("${value}"),
		"projectFileMissing":      textProjectFileMissing("${value}"),
		"attemptSource":           textAttemptSource("${name}"),
		"sceneMediaMissing":       textSceneMediaMissing("${scene}", "${path}"),
		"invalidManifestSnapshot": textInvalidManifestSnapshot("${scene}"),
		"unknownClipKind":         textUnknownClipKind("${scene}"),
		"invalidClipBounds":       textInvalidClipBounds("${scene}"),
		"invalidSourceLength":     textInvalidSourceLength("${scene}"),
		"invalidCardStart":        textInvalidCardStart("${scene}"),
		"sourceBoundsExceeded":    textSourceBoundsExceeded("${scene}"),
		"sceneMissing":            textSceneMissing("${scene}"),
		"exportTitle":             textExportTitle("${name}"),
		"applyTitle":              textApplyTitle("${name}"),
		"unknownJournal":          textUnknownJournal("${path}"),
		"recoveryFileChanged":     textRecoveryFileChanged("${path}", "${directory}"),
		"recoveryBackupCorrupt":   textRecoveryBackupCorrupt("${path}", "${directory}"),
	}
}

// expandMontage раскрывает только подписи интерфейса. Названия планов, строки
// песни и неизвестные поля загруженного черновика остаются данными пользователя.
func expandMontage(t *testing.T, step map[string]any, messages map[string]string) {
	t.Helper()
	expand := func(value any) string { return golden.Message(t, value.(map[string]any), messages) }
	result, _ := step["result"].(map[string]any)
	if step["op"] == "view" && result != nil {
		if problem := result["lyricProblem"]; problem != nil {
			result["lyricProblem"] = expand(problem)
		}
		problems := result["problems"].([]any)
		for i, v := range problems {
			problems[i] = expand(v)
		}
		for _, v := range result["sources"].([]any) {
			source := v.(map[string]any)
			source["label"] = expand(source["label"])
		}
	}
	if started, ok := step["started"].(map[string]any); ok {
		job := result
		if step["op"] == "export" {
			job = result["job"].(map[string]any)
		}
		job["title"] = expand(job["title"])
		started["title"] = expand(started["title"])
		for _, v := range started["steps"].([]any) {
			item := v.(map[string]any)
			item["label"] = expand(item["label"])
		}
	}
}

// checkMontageError проверяет и выбор сообщения, и доступные детали причины
// до преобразования ошибки в строку на границе приложения.
func (m *marks) checkMontageError(t *testing.T, problem map[string]any, err error, messages map[string]string) {
	t.Helper()
	key := problem["key"].(string)
	if cause := montageErrors[key]; cause != nil {
		if len(problem) != 1 || !errors.Is(err, cause) || err.Error() != cause.Error() || strings.TrimSpace(err.Error()) == "" {
			t.Fatalf("ожидался отказ %s, получено %v", key, err)
		}
		return
	}
	switch key {
	case "fileMissing":
		var file *dynvalue.FileError
		if !errors.As(err, &file) || file.Code != "ENOENT" {
			t.Fatalf("ожидалось отсутствие файла, получено %v", err)
		}
	case "recoveryFileChanged":
		var conflict *FileConflictError
		if !errors.As(err, &conflict) || conflict.Path != problem["path"] || m.mark(t, conflict.Directory) != problem["directory"] {
			t.Fatalf("неверный конфликт восстановления: %v", err)
		}
	}
	want := golden.Message(t, problem, messages)
	if err == nil || m.mark(t, err.Error()) != want {
		t.Fatalf("ожидался отказ %s (%s), получено %v", key, want, err)
	}
}

// checkProject дополняет снимок только разрешёнными записями. При отказе
// даже перечисленный в files повреждённый черновик должен остаться прежним.
func (m *marks) checkProject(t *testing.T, step map[string]any, before map[string]golden.TreeEntry) {
	t.Helper()
	files, _ := step["files"].(map[string]any)
	for name, value := range files {
		path := m.unmark(name)
		entry := golden.TreeEntry{Content: m.unmark(value.(string))}
		if step["error"] != nil {
			if got, ok := before[path]; !ok || got != entry {
				t.Fatalf("неверный исходный файл %s", name)
			}
			continue
		}
		before[path] = entry
		if !filepath.IsLocal(path) {
			t.Fatalf("ожидался путь от проекта: %s", name)
		}
		for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
			before[filepath.ToSlash(dir)] = golden.TreeEntry{Type: os.ModeDir}
		}
	}
	if step["op"] == "copyVideo" && step["error"] == nil {
		if name, ok := strings.CutPrefix(step["result"].(string), "<project>/"); ok {
			before[name] = golden.TreeEntry{Content: step["copied"].(string)}
		}
	}
	after := golden.BundleTree(t, m.project)
	for name, entry := range before {
		if got, ok := after[name]; !ok || got != entry {
			t.Errorf("удалён или изменён %s", name)
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			t.Errorf("лишняя запись %s", name)
		}
	}
}

// TestMontageGolden воспроизводит сценарии эталона и сверяет каждый исход действия.
func TestMontageGolden(t *testing.T) {
	var file struct {
		Scenarios []goldenScenario `json:"scenarios"`
	}
	if err := json.Unmarshal(golden.ReadFile(t, "montage", "cases.json"), &file); err != nil {
		t.Fatal(err)
	}
	messages := montageMessages()
	for _, scenario := range file.Scenarios {
		t.Run(scenario.Name, func(t *testing.T) {
			work, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			m := &marks{project: filepath.Join(work, "project"), out: filepath.Join(work, "out"), started: time.Now(), ids: map[string]string{}, names: map[string]string{}}
			for _, dir := range []string{m.project, m.out} {
				if err := os.Mkdir(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			starter := &fakeJobs{}
			service := New(starter)
			for index, raw := range scenario.Steps {
				var expected map[string]any
				if err := json.Unmarshal(raw, &expected); err != nil {
					t.Fatal(err)
				}
				var step map[string]json.RawMessage
				if err := json.Unmarshal([]byte(m.unmark(string(raw))), &step); err != nil {
					t.Fatal(err)
				}
				var op string
				_ = json.Unmarshal(step["op"], &op)
				text := func(key string) string {
					var value string
					_ = json.Unmarshal(step[key], &value)
					return value
				}
				path := func() string { return filepath.Join(m.project, filepath.FromSlash(text("path"))) }
				draft := func() any {
					value, err := ParseDraft(step["draft"])
					if err != nil {
						t.Fatal(err)
					}
					return value
				}
				outcome := map[string]any{}
				var project map[string]golden.TreeEntry
				switch op {
				case "view", "load", "save", "export", "apply", "videoPath", "copyVideo":
					project = golden.BundleTree(t, m.project)
				}
				done := func(result any, err error) {
					t.Helper()
					if problem, ok := expected["error"]; ok {
						m.checkMontageError(t, problem.(map[string]any), err, messages)
						return
					}
					if err != nil {
						t.Fatalf("шаг %d (%s): %v", index, op, err)
					}
					outcome["result"] = result
				}
				before := len(starter.started)
				switch op {
				case "write":
					if err := os.MkdirAll(filepath.Dir(path()), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path(), []byte(text("text")), 0o644); err != nil {
						t.Fatal(err)
					}
					continue
				case "remove":
					if err := os.RemoveAll(path()); err != nil {
						t.Fatal(err)
					}
					continue
				case "mkdir":
					if err := os.MkdirAll(path(), 0o755); err != nil {
						t.Fatal(err)
					}
					continue
				case "mtime":
					var seconds float64
					_ = json.Unmarshal(step["seconds"], &seconds)
					moment := time.Unix(0, int64(seconds*1e9))
					if err := os.Chtimes(path(), moment, moment); err != nil {
						t.Fatal(err)
					}
					continue
				case "view":
					done(ViewProject(m.project))
				case "load":
					value, err := Load(m.project, text("id"))
					done(dynvalue.Raw(value), err)
				case "save":
					var id *string
					if _, ok := step["id"]; ok {
						value := text("id")
						id = &value
					}
					done(Save(m.project, draft(), id))
				case "export":
					result, err := service.Export(m.project, draft())
					done(map[string]any{"job": jobJSON(result.Job), "video": result.Video}, err)
				case "apply":
					info, err := service.Apply(m.project, draft())
					done(jobJSON(info), err)
				case "videoPath":
					done(VideoPath(m.project, text("video")))
				case "copyVideo":
					target, err := CopyVideo(m.project, text("video"), text("destination"))
					done(target, err)
					if err == nil {
						data, readErr := os.ReadFile(target)
						if readErr != nil {
							t.Fatal(readErr)
						}
						outcome["copied"] = string(data)
					}
					outcome["out"] = treeText(t, m.out)
				case "recover":
					err := RecoverApplications(m.project)
					done(nil, err)
					outcome["tree"] = treeText(t, m.project)
				default:
					t.Fatalf("неизвестный шаг %q", op)
				}
				expandMontage(t, expected, messages)
				starts := 0
				if expected["started"] != nil {
					starts = 1
				}
				if count := len(starter.started) - before; count != starts {
					t.Fatalf("шаг %d (%s): запусков %d, ожидалось %d", index, op, count, starts)
				}
				if starts == 1 {
					outcome["started"] = startedJSON(starter.started[len(starter.started)-1])
				}
				// Поля исхода обходятся в порядке эталона: UUID нумеруются по первому появлению.
				ordered := []string{"result", "copied", "out", "tree", "started"}
				for _, key := range ordered {
					want, wantOK := expected[key]
					value, gotOK := outcome[key]
					if gotOK {
						value = m.mark(t, value)
					}
					if wantOK != gotOK || !reflect.DeepEqual(want, value) {
						t.Errorf("шаг %d (%s) %s:\n got  %s\n want %s", index, op, key, short(value), short(want))
					}
				}
				if project != nil {
					m.checkProject(t, expected, project)
				}
			}
		})
	}
}

// short — JSON значения для сообщения, с ограничением длины.
func short(value any) string {
	data, _ := json.Marshal(value)
	text := string(data)
	if len(text) > 1500 {
		text = text[:1500] + "…"
	}
	return text
}
