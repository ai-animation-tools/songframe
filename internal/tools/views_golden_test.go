package tools_test

import (
	"bytes"
	"image/png"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/projectviews"
	"songframe/internal/toolrt"
	"songframe/internal/tools"
)

// checkStreams — сверка кода завершения и потоков результата tools.Run с эталоном
// (`<project>` вместо пути копии; необработанная ошибка сверяется целиком). compare
// подменяет сравнение stdout/stderr, если оно не побайтное (список карточек scene-views).
func checkStreams(t *testing.T, expected *toolrt.Dict, result tools.Result, root string, compare func(want, got string) bool) {
	t.Helper()
	normalize := func(text string) string { return strings.ReplaceAll(text, root, golden.ProjectMarker) }
	if want := expected.Value("code").(toolrt.Int).String(); result.Code == nil || want != toolrt.NewInt(int64(*result.Code)).String() {
		t.Errorf("код завершения: ожидалось %s, получено %v", want, result)
	}
	if compare == nil {
		compare = func(want, got string) bool { return want == got }
	}
	if want, got := golden.ValueString(t, expected, "stdout"), normalize(result.Stdout); !compare(want, got) {
		t.Errorf("stdout:\n--- ожидалось\n%s\n--- получено\n%s", want, got)
	}
	wantErr, gotErr := golden.ValueString(t, expected, "stderr"), normalize(result.Stderr)
	checkStderr(t, expected, wantErr, gotErr, compare)
}

// caseArgs — аргументы случая после --project.
func caseArgs(spec *toolrt.Dict) []string {
	args := []string{}
	for _, arg := range spec.Value("args").([]any) {
		args = append(args, arg.(string))
	}
	return args
}

// viewsProject собирает вход с наложением на общий образец. При отсутствии
// проекта проверяем и создание пустой папки, которой нет в снимке файлов.
func viewsProject(t *testing.T, c golden.Case, readOnly bool) string {
	t.Helper()
	if !c.HasProject() {
		return c.ReadOnlyProject(t)
	}
	root := c.BuildProject(t)
	if readOnly {
		golden.ExpectUnchanged(t, root)
	}
	return root
}

// TestContinuityBriefGolden запускает continuity_brief через tools.Run на входах эталона
// continuity-brief (checks-base с разностью случая) и сверяет код, stdout и stderr с эталоном;
// инструмент только читает проект.
func TestContinuityBriefGolden(t *testing.T) {
	for _, c := range golden.Load(t, "continuity-brief") {
		t.Run(c.Name, func(t *testing.T) {
			spec := c.ReadValue(t, "case.json")
			root := viewsProject(t, c, true)
			result, err := tools.Run(root, "continuity_brief", caseArgs(spec))
			if err != nil {
				t.Fatalf("tools.Run: %v", err)
			}
			checkStreams(t, c.ReadValue(t, "expected.json"), result, root, nil)
		})
	}
}

// cardRule — допустимое отличие списка карточек от эталона (internal/sceneviews, записано в
// testdata/golden/README.md): Go перерисовывает карточки, не подтверждённые квитанцией, и тогда
// перечисляет все ожидаемые карточки, а не только те, чьи пиксели изменились в эталоне.
// cards — все ожидаемые файлы карточек по квитанции эталона.
type cardRule struct{ cards []string }

// compare разрешает только замену начального списка карточек полным.
// Порядок документов, разделители и завершающий перевод строки остаются частью вывода.
func (r cardRule) compare(want, got string) bool {
	const prefix = "Устарели представления: "
	if want == got {
		return true
	}
	list, ok := strings.CutPrefix(want, prefix)
	if !ok || len(r.cards) == 0 {
		return false
	}
	paths := strings.Split(strings.TrimSuffix(list, "\n"), ", ")
	for len(paths) > 0 && slices.Contains(r.cards, paths[0]) {
		paths = paths[1:]
	}
	return got == prefix+strings.Join(slices.Concat(r.cards, paths), ", ")+"\n"
}

// normalizeReceipt — квитанция карточек с маркером вместо SHA-256 файлов карточек: байты PNG
// эталоном не фиксируются (кодек может меняться), остальное содержимое квитанции сравнивается побайтно.
func normalizeReceipt(t *testing.T, data []byte) string {
	t.Helper()
	value, err := toolrt.LoadsJSON(string(data))
	if err != nil {
		t.Fatalf("квитанция карточек: %v", err)
	}
	cards := value.(*toolrt.Dict).Value("cards").(*toolrt.Dict)
	for _, sid := range cards.Keys() {
		entry := cards.Value(sid).(*toolrt.Dict)
		entry.Set("sha256", "<sha256>")
		if last, ok := entry.Value("last").(*toolrt.Dict); ok {
			last.Set("sha256", "<sha256>")
		}
	}
	text, err := toolrt.DumpsJSON(value, toolrt.DumpOptions{Indent: 2, Pretty: true})
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// TestSceneViewsGolden запускает update_scene_views через tools.Run на входах эталона scene-views и
// сверяет с эталоном код, потоки, состояние файлов после записи (created/changed/removed), точные
// байты записанных текстовых файлов, квитанцию карточек (без SHA-256 PNG) и повторную проверку.
// Карточки сверяются по правилу cardRule; PNG Go — 1280×720, их SHA-256 в квитанции совпадает с
// файлами. Режим --check не меняет дерево.
func TestSceneViewsGolden(t *testing.T) {
	for _, c := range golden.Load(t, "scene-views") {
		t.Run(c.Name, func(t *testing.T) {
			spec := c.ReadValue(t, "case.json")
			expected := c.ReadValue(t, "expected.json")
			args := caseArgs(spec)
			rule := cardRule{}
			if cards, ok := expected.Value("cards").([]any); ok {
				for _, card := range cards {
					rule.cards = append(rule.cards, card.(string))
				}
			}
			states, writes := expected.Value("files").(*toolrt.Dict)
			root := viewsProject(t, c, !writes || states.Len() == 0 || slices.Contains(args, "--check"))
			var initial map[string][]byte
			if writes {
				initial = golden.TreeFiles(t, root)
			}
			result, err := tools.Run(root, "update_scene_views", args)
			if err != nil {
				t.Fatalf("tools.Run: %v", err)
			}
			if !writes {
				checkStreams(t, expected, result, root, rule.compare)
				return
			}
			after := golden.TreeFiles(t, root)
			gotStates := golden.Changes(initial, after)
			wantStates := map[string]string{}
			for _, path := range states.Keys() {
				wantStates[path] = states.Value(path).(string)
			}
			// Допускается перерисовка всех карточек вместо указанного подмножества.
			// При этом сохраняем проверку создания, замены и удаления каждого файла.
			wantCards, gotCards := []string{}, []string{}
			for _, card := range rule.cards {
				if states.Has(card) && states.Value(card) != "removed" {
					wantCards = append(wantCards, card)
				}
				if state, ok := gotStates[card]; ok && state != "removed" {
					gotCards = append(gotCards, card)
					if !states.Has(card) {
						wantStates[card] = "created"
						if _, exists := initial[card]; exists {
							wantStates[card] = "changed"
						}
					}
				}
			}
			if !slices.Equal(wantCards, gotCards) && !slices.Equal(rule.cards, gotCards) {
				t.Errorf("перерисованные карточки: ожидалось %v (или все %v), получено %v", wantCards, rule.cards, gotCards)
			}
			// Другие байты PNG могут потребовать дополнительной записи квитанции.
			rerendered := len(gotCards) > 0
			const receiptPath = "plan/animatic/cards/manifest.json"
			extra := rerendered && !states.Has(receiptPath) && gotStates[receiptPath] == "changed"
			if extra {
				wantStates[receiptPath] = "changed"
			}
			// Различие в одном документе не должно прерывать сверку потоков и повторный --check.
			if !maps.Equal(wantStates, gotStates) {
				t.Errorf("изменения файлов: ожидалось %v, получено %v", wantStates, gotStates)
			}
			for path, state := range gotStates {
				if state == "removed" {
					continue
				}
				data := after[path]
				switch {
				case strings.HasSuffix(path, ".png"):
					config, err := png.DecodeConfig(bytes.NewReader(data))
					if err != nil || config.Width != 1280 || config.Height != 720 {
						t.Errorf("%s: не PNG 1280×720: %v", path, err)
					}
				case path == receiptPath:
					// При дополнительной записи меняются только отпечатки PNG.
					want := initial[path]
					if !extra {
						want = c.Read(t, "files/"+path)
					}
					if normalizeReceipt(t, want) != normalizeReceipt(t, data) {
						t.Errorf("квитанция карточек:\n--- ожидалось\n%s\n--- получено\n%s", normalizeReceipt(t, want), normalizeReceipt(t, data))
					}
					checkReceiptDigests(t, root, data)
				default:
					if want := c.Read(t, "files/"+path); !bytes.Equal(want, data) {
						t.Errorf("байты %s:\n--- ожидалось\n%s\n--- получено\n%s", path, want, data)
					}
				}
			}
			// Счёт «Обновлено представлений: N» отличается ровно на разницу списков карточек и
			// лишнюю запись квитанции.
			wantOut := golden.ValueString(t, expected, "stdout")
			if delta := len(wantStates) - states.Len(); delta != 0 && strings.HasPrefix(wantOut, "Обновлено представлений: ") {
				count, _ := toolrt.ParseInt(strings.TrimSuffix(strings.TrimPrefix(wantOut, "Обновлено представлений: "), ".\n"))
				value, _ := count.Int64()
				expected.Set("stdout", "Обновлено представлений: "+toolrt.NewInt(value+int64(delta)).String()+".\n")
			}
			checkStreams(t, expected, result, root, nil)
			recheck, ok := expected.Value("recheck").(*toolrt.Dict)
			if !ok {
				t.Fatal("нет ожидания повторной проверки")
			}
			golden.ExpectUnchanged(t, root)
			again, err := tools.Run(root, "update_scene_views", []string{"--check"})
			if err != nil {
				t.Fatal(err)
			}
			// Готовность планов в ROADMAP не зависит от байтов карточек аниматика.
			// После перерисовки на том же входе должны быть актуальны все документы.
			if rerendered {
				if again.Code == nil || *again.Code != 0 || again.Stdout != "Представления актуальны.\n" || again.Stderr != "" {
					t.Errorf("повторная проверка после перерисовки: %v, stdout %q, stderr %q", again, again.Stdout, again.Stderr)
				}
				return
			}
			recheck.Set("unhandled", toolrt.IsUnhandled(golden.ValueString(t, recheck, "stderr")))
			checkStreams(t, recheck, again, root, rule.compare)
		})
	}
}

// checkReceiptDigests — SHA-256 карточек в квитанции Go совпадают с файлами на диске.
func checkReceiptDigests(t *testing.T, root string, data []byte) {
	t.Helper()
	value, _ := toolrt.LoadsJSON(string(data))
	cards := value.(*toolrt.Dict).Value("cards").(*toolrt.Dict)
	for _, sid := range cards.Keys() {
		entry := cards.Value(sid).(*toolrt.Dict)
		records := []*toolrt.Dict{entry}
		if last, ok := entry.Value("last").(*toolrt.Dict); ok {
			records = append(records, last)
		}
		for _, record := range records {
			path := record.Value("path").(string)
			actual, err := projectviews.FileSHA(filepath.Join(root, filepath.FromSlash(path)))
			if err != nil || actual != record.Value("sha256") {
				t.Errorf("квитанция: SHA-256 %s не совпадает с файлом (%v)", path, err)
			}
		}
	}
}
