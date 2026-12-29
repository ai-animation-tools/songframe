package sceneregistry_test

import (
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"

	"songframe/internal/castregistry"
	"songframe/internal/golden"
	"songframe/internal/project"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolrt"
)

// Эталоны scene-registry: cases.json — чистые функции на синтетических данных, каталоги случаев —
// функции, читающие проект. Сверяем тип и полное сообщение исключения,
// а у результатов сохраняем порядок ключей и точное представление значений.

// item — поле объекта эталона.
func item(value any, key string) any { return value.(*toolrt.Dict).Value(key) }

// TestRegistryCasesGolden — чистые функции на cases.json.
func TestRegistryCasesGolden(t *testing.T) {
	cases, ok := golden.ValueFile(t, "scene-registry", "cases.json").([]any)
	if !ok || len(cases) == 0 {
		t.Fatal("scene-registry/cases.json: нет случаев")
	}
	for _, entry := range cases {
		name := golden.ValueString(t, entry, "name")
		call := golden.ValueString(t, entry, "call")
		args := item(entry, "args").(*toolrt.Dict)
		expected := item(entry, "expected").(*toolrt.Dict)
		t.Run(name, func(t *testing.T) {
			arg := func(key string) string { return golden.ValueString(t, args, key) }
			switch call {
			case "registry":
				checkRegistry(t, args, expected)
			case "project":
				data := func() any { return golden.ParseValue(t, arg("data")) }
				validate := func(generation bool) func() (any, error) {
					return func() (any, error) { return sceneregistry.ValidateProject(data(), generation) }
				}
				outcomes := map[string]func() (any, error){
					"validate":      validate(true),
					"validateLoose": validate(false),
					"video":         func() (any, error) { return sceneregistry.GenerationSettings(data(), "video") },
					"image":         func() (any, error) { return sceneregistry.GenerationSettings(data(), "image") },
					"other":         func() (any, error) { return sceneregistry.GenerationSettings(data(), "audio") },
				}
				checkOutcomes(t, expected, outcomes)
			case "status":
				updates := golden.ParseDict(t, arg("updates"))
				clear := args.Value("clear") == true
				with := func() (*toolrt.Dict, error) {
					return sceneregistry.WithAcceptedFingerprints(golden.ParseDict(t, arg("status")), updates, clear)
				}
				checkOutcomes(t, expected, map[string]func() (any, error){
					"accepted": func() (any, error) { return sceneregistry.AcceptedFingerprints(golden.ParseDict(t, arg("status"))) },
					"with":     func() (any, error) { return with() },
					"withBytes": func() (any, error) {
						value, err := with()
						if err != nil {
							return nil, err
						}
						data, err := toolrt.EncodeIndented(value)
						return string(data), err
					},
				})
				want := expected.Value("with").(*toolrt.Dict)
				if want.Has("error") {
					checkRejectedWrite(t, arg("status"), updates, clear, want)
				}
			case "seconds":
				value, err := sceneregistry.Seconds(golden.ParseValue(t, arg("value")), toolrt.NewInt(30))
				golden.AssertOutcome(t, "seconds", expected.Value("seconds"), value, err, "", sceneregistry.RegistryMessages)
			case "clock":
				value, err := sceneregistry.Clock(golden.ParseValue(t, arg("value")))
				golden.AssertOutcome(t, "clock", expected.Value("clock"), value, err, "", sceneregistry.RegistryMessages)
			case "acceptance":
				checkAcceptance(t, name, args, expected)
			default:
				t.Fatalf("неизвестный вызов %s", call)
			}
		})
	}
}

// checkRejectedWrite передаёт ту же ошибку статуса или обновления через
// запись на диск. Ни статус, ни остальные файлы при отказе меняться не должны.
func checkRejectedWrite(t *testing.T, status string, updates *toolrt.Dict, clear bool, want *toolrt.Dict) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, sceneregistry.ProductionStatus)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(status), 0600); err != nil {
		t.Fatal(err)
	}
	golden.ExpectUnchanged(t, root)
	err := sceneregistry.WriteAcceptedFingerprints(root, updates, clear)
	golden.AssertOutcome(t, "write", want, nil, err, root, sceneregistry.RegistryMessages)
}

// checkOutcomes вызывает функции эталона в порядке ключей и сверяет каждый исход.
func checkOutcomes(t *testing.T, expected *toolrt.Dict, outcomes map[string]func() (any, error)) {
	t.Helper()
	keys := make([]string, 0, len(outcomes))
	for key := range outcomes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		want, ok := expected.Get(key)
		if !ok {
			t.Fatalf("в эталоне нет исхода %s", key)
		}
		value, err := outcomes[key]()
		golden.AssertOutcome(t, key, want, value, err, "", sceneregistry.RegistryMessages)
	}
}

// checkRegistry — Validate, SceneFingerprints, ResolveStates, DerivedFromProblems, Shots и
// по каждому коду плана SceneState и SceneFingerprint. Каждый вызов получает свою копию
// реестра: функции не должны видеть изменений друг друга.
func checkRegistry(t *testing.T, args, expected *toolrt.Dict) {
	t.Helper()
	data := func() any { return golden.ParseValue(t, golden.ValueString(t, args, "data")) }
	var initial sceneregistry.CastContext
	if text, ok := args.Value("initial").(string); ok {
		initial.Initial = golden.ParseDict(t, text)
	}
	outcomes := map[string]func() (any, error){
		"validate": func() (any, error) {
			_, err := sceneregistry.Validate(data(), initial)
			return "ok", err
		},
		"fingerprints": func() (any, error) { return sceneregistry.SceneFingerprints(data(), initial) },
		"states":       func() (any, error) { return sceneregistry.ResolveStates(data(), initial.Initial) },
		"derived": func() (any, error) {
			scenes, err := toolrt.Item(data(), "scenes")
			if err != nil {
				return nil, err
			}
			problems, err := sceneregistry.DerivedFromProblems(scenes)
			result := []any{}
			for _, problem := range problems {
				result = append(result, []any{problem.Shot, problem.Message})
			}
			return result, err
		},
	}
	if expected.Has("shots") {
		outcomes["shots"] = func() (any, error) {
			shots, err := sceneregistry.Shots(data(), sceneregistry.CastContext{})
			result := []any{}
			for _, shot := range shots {
				result = append(result, shot)
			}
			return result, err
		}
	}
	for _, key := range []string{"state", "fingerprint"} {
		perShot := expected.Value(key).(*toolrt.Dict)
		for _, sid := range perShot.Keys() {
			sid, key := sid, key
			want := perShot.Value(sid)
			t.Run(key+" "+sid, func(t *testing.T) {
				var value any
				var err error
				if key == "state" {
					value, err = sceneregistry.SceneState(data(), sid, initial)
				} else {
					value, err = sceneregistry.SceneFingerprint(data(), sid, initial)
				}
				golden.AssertOutcome(t, key, want, value, err, "", sceneregistry.RegistryMessages)
			})
		}
	}
	// В списке нарушений код плана и сообщение — отдельные значения.
	derived := expected.Value("derived").(*toolrt.Dict)
	if problems, ok := derived.Value("problems").([]any); ok {
		for _, problem := range problems {
			pair := problem.([]any)
			pair[1] = golden.ToolMessage(t, pair[1], sceneregistry.DerivedMessages)
		}
		text, err := toolrt.DumpsJSON(problems, toolrt.DumpOptions{})
		if err != nil {
			t.Fatal(err)
		}
		derived.Set("result", text)
	}
	stripped := expected.Clone()
	stripped.Delete("state")
	stripped.Delete("fingerprint")
	checkOutcomes(t, stripped, outcomes)
}

// snapshots — функция снимка по словарю эталона {Mxx: sha}; JSON null — функции нет.
func snapshots(t *testing.T, text string) sceneregistry.Snapshot {
	values := golden.ParseDict(t, text)
	if values == nil {
		return nil
	}
	return func(shot string) (string, bool) {
		value, ok := values.Value(shot).(string)
		return value, ok
	}
}

// checkAcceptance — shot_acceptance с результатом и словарём причин.
func checkAcceptance(t *testing.T, name string, args, expected *toolrt.Dict) {
	t.Helper()
	arg := func(key string) string { return golden.ValueString(t, args, key) }
	input := sceneregistry.AcceptanceInput{
		Kits:             golden.ParseDict(t, arg("kits")),
		Accepted:         golden.ParseDict(t, arg("accepted")),
		Cast:             sceneregistry.CastContext{Initial: golden.ParseDict(t, arg("initial"))},
		SourceSnapshot:   snapshots(t, arg("sourceSnapshots")),
		SourceReviews:    golden.ParseDict(t, arg("reviews")),
		AcceptedSnapshot: snapshots(t, arg("acceptedSnapshots")),
	}
	result, err := sceneregistry.ShotAcceptance(golden.ParseValue(t, arg("data")), input)
	if expected.Has("error") {
		golden.AssertOutcome(t, "acceptance", expected, nil, err, "", sceneregistry.RegistryMessages)
		return
	}
	wrap := func(key string) *toolrt.Dict {
		outcome := toolrt.NewDict()
		outcome.Set("result", expected.Value(key))
		return outcome
	}
	golden.AssertOutcome(t, "result", wrap("result"), result.States, err, "", sceneregistry.RegistryMessages)
	golden.AssertOutcome(t, "reasons", wrap("reasons"), result.Reasons, err, "", sceneregistry.RegistryMessages)
	if name == "acceptance-source-unavailable" {
		// При двух причинах у производного плана приоритет у его собственной
		// постановки. Сверка недоступного источника не должна затереть причину.
		input.Accepted.Set("M03", input.Accepted.Value("M01"))
		stale, err := sceneregistry.ShotAcceptance(golden.ParseValue(t, arg("data")), input)
		if err != nil || stale.States.Value("M03") != "stale" || stale.Reasons.Value("M03") != "scene_changed" {
			t.Errorf("приоритет причины M03: %v, %v (%v)", stale.States, stale.Reasons, err)
		}
	}
}

// TestRegistryProjectsGolden — функции, читающие проект: кастинг, plan/project.json, файл
// принятия, load, project_shot_acceptance, снимки роликов и запись принятых отпечатков.
func TestRegistryProjectsGolden(t *testing.T) {
	for _, c := range golden.Load(t, "scene-registry") {
		t.Run(c.Name, func(t *testing.T) {
			root := c.ReadOnlyProject(t)
			expected := c.ReadValue(t, "expected.json")
			messages := maps.Clone(sceneregistry.RegistryMessages)
			// Для пропавшего сценария важны путь от корня и подсказка именно по ENOENT.
			messages["missingScenes"], _ = project.FileProblem(syscall.ENOENT, filepath.Join(root, "plan", "scenes.json"))
			check := func(key string, value *toolrt.Dict, err error) {
				t.Helper()
				if err != nil && value != nil {
					t.Errorf("%s: при отказе получен непустой результат", key)
				}
				golden.AssertOutcome(t, key, expected.Value(key), value, err, root, messages)
			}
			cast, err := castregistry.Load(root)
			check("load_cast", cast, err)
			initial, err := sceneregistry.CastFor(root)
			check("initial_states_for", initial.Initial, err)
			settings, err := sceneregistry.LoadProject(root, false)
			check("load_project", settings, err)
			settings, err = sceneregistry.LoadProject(root, true)
			check("load_project_generation", settings, err)
			status, err := sceneregistry.ReadProductionStatus(root)
			check("read_production_status", status, err)
			loaded, err := sceneregistry.Load(root)
			if err != nil {
				check("load", loaded, err)
			} else {
				fingerprints, err := sceneregistry.SceneFingerprints(loaded, initial)
				check("load", fingerprints, err)
			}
			var acceptance *toolrt.Dict
			result, err := sceneregistry.ProjectShotAcceptance(root, nil)
			if err == nil {
				acceptance = toolrt.NewDict()
				acceptance.Set("result", result.States)
				acceptance.Set("reasons", result.Reasons)
			} else if result.States != nil || result.Reasons != nil {
				t.Error("при отказе получена частичная приёмка")
			}
			check("project_shot_acceptance", acceptance, err)
			checkSnapshots(t, root, golden.ValueString(t, expected, "source_video_snapshot"))
			// Повреждённый статус блокирует и повторную приёмку. Та же копия
			// остаётся под контролем ReadOnlyProject до конца теста.
			if expected.Value("read_production_status").(*toolrt.Dict).Has("error") {
				updates := toolrt.NewDict()
				updates.Set("M01", strings.Repeat("a", 64))
				err := sceneregistry.WriteAcceptedFingerprints(root, updates, false)
				golden.AssertOutcome(t, "write", expected.Value("read_production_status"), nil, err, root, messages)
			}
			if write := c.ReadValue(t, "case.json").Value("write"); write != nil {
				checkWrite(t, c, write.(*toolrt.Dict), expected)
			}
		})
	}
}

// checkSnapshots — source_video_snapshot для каждого комплекта assets/shots и отсутствующего M99,
// без и с allow_derived.
func checkSnapshots(t *testing.T, root, want string) {
	t.Helper()
	names := []string{}
	if entries, err := os.ReadDir(filepath.Join(root, "assets", "shots")); err == nil {
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	got := toolrt.NewDict()
	for _, name := range append(names, "M99") {
		pair := []any{}
		for _, derived := range []bool{false, true} {
			if sha, ok := sceneregistry.SourceVideoSnapshot(root, name, derived); ok {
				pair = append(pair, sha)
			} else {
				pair = append(pair, nil)
			}
		}
		got.Set(name, pair)
	}
	text, err := toolrt.DumpsJSON(got, toolrt.DumpOptions{})
	if err != nil || text != want {
		t.Errorf("source_video_snapshot:\n  ожидалось %s\n  получено  %s (%v)", want, text, err)
	}
}

// checkWrite — write_accepted_fingerprints: исход и байты plan/production-status.json.
func checkWrite(t *testing.T, c golden.Case, write, expected *toolrt.Dict) {
	t.Helper()
	root := c.CopyProject(t)
	before := golden.TreeFiles(t, root)
	err := sceneregistry.WriteAcceptedFingerprints(root, write.Value("updates").(*toolrt.Dict), write.Value("clear") == true)
	golden.AssertOutcome(t, "write", expected.Value("write"), nil, err, root, sceneregistry.RegistryMessages)
	after := golden.TreeFiles(t, root)
	const path = sceneregistry.ProductionStatus
	changes := map[string]string{}
	if state := golden.ValueString(t, expected, "writeFile"); state != "unchanged" {
		changes[path] = state
		if want := c.Read(t, "files/"+path); string(after[path]) != string(want) {
			t.Errorf("байты %s:\n--- ожидалось\n%s\n--- получено\n%s", path, want, after[path])
		}
		info, err := os.Stat(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("права файла принятия %v, эталон создаёт 0600", info.Mode().Perm())
		}
	}
	golden.AssertFiles(t, changes, golden.Changes(before, after))
}
