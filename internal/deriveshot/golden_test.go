package deriveshot

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"image/png"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"songframe/internal/applymontage"
	"songframe/internal/assetpackage"
	"songframe/internal/golden"
	"songframe/internal/mediacmd"
	"songframe/internal/toolrt"
)

// goldenFile — testdata/golden/derive-shot/cases.json: случаи CLI на копии общего образца
// checks-base с настоящим FFmpeg.
type goldenFile struct {
	FFmpegVersion string       `json:"ffmpegVersion"`
	Base          string       `json:"base"`
	Cases         []goldenCase `json:"cases"`
}

// goldenCase — операции подготовки, шаги CLI и ожидаемое состояние проекта после всех шагов.
type goldenCase struct {
	Name     string     `json:"name"`
	Setup    []setupOp  `json:"setup"`
	Steps    []stepSpec `json:"steps"`
	Expected struct {
		Steps []struct {
			Code   int    `json:"code"`
			Stdout string `json:"stdout"`
			Stderr string `json:"stderr"`
		} `json:"steps"`
		Changed   map[string]json.RawMessage `json:"changed"`
		Removed   []string                   `json:"removed"`
		Revisions []string                   `json:"revisions"`
	} `json:"expected"`
}

// setupOp — литеральная операция над копией образца.
type setupOp struct {
	Op   string `json:"op"`
	Path string `json:"path"`
	Text string `json:"text"`
	Hex  string `json:"hex"`
	From string `json:"from"`
	To   string `json:"to"`
}

// stepSpec — аргументы после --project и операции перед шагом.
type stepSpec struct {
	Args  []string  `json:"args"`
	Setup []setupOp `json:"setup"`
}

// treeEntry — запись снимка дерева в формате эталона.
type treeEntry struct {
	Dir    bool
	Text   *string
	SHA256 string
	Bytes  int64
	Media  any
	IsNew  bool
}

// real — маркеры <project>/<inputs> в путь случая.
func real(text, project, inputs string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "<project>", project), "<inputs>", inputs)
}

// applyOps выполняет операции подготовки случая над копией проекта.
func applyOps(t *testing.T, project, inputs string, ops []setupOp) {
	t.Helper()
	locate := func(name string) string {
		path := real(name, project, inputs)
		if !filepath.IsAbs(path) {
			path = filepath.Join(project, filepath.FromSlash(path))
		}
		return path
	}
	for _, op := range ops {
		name := op.Path
		if op.Op == "copy" || op.Op == "rename" {
			name = op.To
		}
		target := locate(name)
		var err error
		switch op.Op {
		case "write":
			if err = os.MkdirAll(filepath.Dir(target), 0o755); err == nil {
				err = os.WriteFile(target, []byte(op.Text), 0o644)
			}
		case "journal-state":
			setInterruptedState(t, project, target, op.Text)
		case "append":
			var data []byte
			var file *os.File
			if data, err = hex.DecodeString(op.Hex); err == nil {
				if file, err = os.OpenFile(target, os.O_APPEND|os.O_WRONLY, 0); err == nil {
					_, err = file.Write(data)
					file.Close()
				}
			}
		case "copy":
			var data []byte
			if data, err = os.ReadFile(locate(op.From)); err == nil {
				if err = os.MkdirAll(filepath.Dir(target), 0o755); err == nil {
					err = os.WriteFile(target, data, 0o644)
				}
			}
		case "rename":
			if err = os.MkdirAll(filepath.Dir(target), 0o755); err == nil {
				err = os.Rename(locate(op.From), target)
			}
		case "remove":
			err = os.Remove(target)
		case "rmtree":
			err = os.RemoveAll(target)
		case "mkdir":
			err = os.MkdirAll(target, 0o755)
		default:
			t.Fatalf("неизвестная операция %q", op.Op)
		}
		if err != nil {
			t.Fatalf("операция %+v: %v", op, err)
		}
	}
}

// setInterruptedState ставит publishing для остановки перед отметкой committed.
// Состояние failed проверяет пропуск завершённого отказа. Записи сверяются до порчи входа.
func setInterruptedState(t *testing.T, project, path, state string) {
	t.Helper()
	value, err := readJSON(path)
	if err != nil {
		t.Fatal(err)
	}
	journal, ok := value.(*toolrt.Dict)
	if !ok || journal.Value("state") != "committed" {
		t.Fatalf("ожидался журнал завершённой приёмки: %s", path)
	}
	directory := filepath.Dir(path)
	files, err := journalFiles(journal)
	if err != nil {
		t.Fatal(err)
	}
	check := func(target string, want any) {
		t.Helper()
		actual, err := applymontage.DigestOrNone(target)
		if err != nil || !toolrt.Equal(actual, want) {
			t.Fatalf("до имитации сбоя файл не совпадает с журналом: %s (%v)", target, err)
		}
	}
	for _, entry := range files {
		name := filepath.FromSlash(entry.path)
		check(filepath.Join(project, name), entry.after)
		check(filepath.Join(directory, "before", name), entry.before)
	}
	kit := journal.Value("directory")
	for _, version := range []struct{ path, digest string }{{"path", "after"}, {"backup", "before"}, {"retired", "before"}} {
		target, err := kitField(kit, version.path, project)
		if err != nil {
			t.Fatal(err)
		}
		want, err := toolrt.Item(kit, version.digest)
		if err != nil {
			t.Fatal(err)
		}
		actual, err := treeDigest(target)
		if err != nil || !toolrt.Equal(actual, want) {
			t.Fatalf("до имитации сбоя комплект не совпадает с журналом: %s (%v)", target, err)
		}
	}
	journal.Set("state", state)
	if err := saveJournal(directory, journal); err != nil {
		t.Fatal(err)
	}
}

// mediaSummary — сводка ffprobe видео и звука в формате эталона.
func mediaSummary(t *testing.T, path string) any {
	t.Helper()
	result, err := mediacmd.Run(context.Background(), mediacmd.FFprobe(), "-v", "error", "-show_streams", "-of", "json", path)
	if err != nil || result.Code != 0 {
		return nil
	}
	var probe struct {
		Streams []map[string]any `json:"streams"`
	}
	if err := json.Unmarshal(result.Stdout, &probe); err != nil {
		t.Fatal(err)
	}
	summary := map[string]any{}
	pick := func(stream map[string]any, keys ...string) map[string]any {
		values := map[string]any{}
		for _, key := range keys {
			values[key] = stream[key]
		}
		return values
	}
	for _, stream := range probe.Streams {
		switch stream["codec_type"] {
		case "video":
			summary["video"] = pick(stream, "codec_name", "width", "height", "r_frame_rate", "nb_frames", "pix_fmt")
		case "audio":
			summary["audio"] = pick(stream, "codec_name", "sample_rate", "channels", "duration")
		}
	}
	return summary
}

// treeSnapshot — снимок дерева folder относительно base в формате эталона.
func treeSnapshot(t *testing.T, folder, base string) map[string]treeEntry {
	t.Helper()
	result := map[string]treeEntry{}
	err := filepath.Walk(folder, func(path string, info os.FileInfo, err error) error {
		if err != nil || path == folder {
			return err
		}
		relativeName, _ := filepath.Rel(folder, path)
		name := filepath.ToSlash(relativeName)
		if info.IsDir() {
			result[name] = treeEntry{Dir: true}
			return nil
		}
		extension := filepath.Ext(name)
		backup := strings.Contains(name, "/before/") || strings.Contains(name, "/before-kit/")
		if !backup && (extension == ".json" || extension == ".md") {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text := toolrt.DecodeReplace(data)
			result[name] = treeEntry{Text: &text}
			return nil
		}
		digest, err := assetpackage.FileSHA256(path)
		if err != nil {
			return err
		}
		entry := treeEntry{SHA256: digest}
		if _, err := os.Stat(filepath.Join(base, relativeName)); !backup && extension == ".mp4" && err != nil {
			entry.IsNew, entry.Bytes = true, info.Size()
			entry.Media = mediaSummary(t, path)
		}
		result[name] = entry
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// expectedEntry — запись changed эталона в виде treeEntry.
func expectedEntry(t *testing.T, raw json.RawMessage) treeEntry {
	t.Helper()
	var dir string
	if json.Unmarshal(raw, &dir) == nil {
		return treeEntry{Dir: dir == "dir"}
	}
	var value struct {
		Text   *string `json:"text"`
		SHA256 string  `json:"sha256"`
		Bytes  *int64  `json:"bytes"`
		Media  any     `json:"media"`
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	entry := treeEntry{Text: value.Text, SHA256: value.SHA256, Media: value.Media}
	if value.Bytes != nil {
		entry.IsNew, entry.Bytes = true, *value.Bytes
	}
	return entry
}

// sameEntry сравнивает записи; сводку ffprobe — через JSON-кодирование (числа и строки сравниваются
// по записи).
func sameEntry(want, got treeEntry) bool {
	if want.Dir != got.Dir || want.SHA256 != got.SHA256 || want.IsNew != got.IsNew || want.Bytes != got.Bytes {
		return false
	}
	if (want.Text == nil) != (got.Text == nil) || (want.Text != nil && *want.Text != *got.Text) {
		return false
	}
	left, _ := json.Marshal(want.Media)
	right, _ := json.Marshal(got.Media)
	return bytes.Equal(left, right)
}

// describe — краткое описание записи для сообщения об ошибке.
func describe(entry treeEntry) string {
	switch {
	case entry.Dir:
		return "dir"
	case entry.Text != nil:
		return "text " + *entry.Text
	}
	data, _ := json.Marshal(entry.Media)
	return "sha " + entry.SHA256 + " " + string(data)
}

// cardPNG — карточка аниматика в проекте или её резервная копия в журнале.
func cardPNG(name string) bool {
	directory := filepath.ToSlash(filepath.Dir(name))
	return strings.HasSuffix(name, ".png") && (directory == "plan/animatic/cards" || strings.HasSuffix(directory, "/before/plan/animatic/cards"))
}

// checkPNG — перерисованная карточка остаётся PNG 1280×720.
func checkPNG(t *testing.T, project, name string) {
	t.Helper()
	file, err := os.Open(filepath.Join(project, filepath.FromSlash(name)))
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return
	}
	defer file.Close()
	config, err := png.DecodeConfig(file)
	if err != nil || config.Width != 1280 || config.Height != 720 {
		t.Errorf("%s: не PNG 1280×720: %v", name, err)
	}
}

// maskCards — текст для сравнения без SHA-256 PNG карточек: байты карточек эталон не фиксирует
// (правило эталона scene-views), всё остальное сравнивается побайтно.
func maskCards(name, text string) string {
	value, err := toolrt.LoadsJSON(text)
	if err != nil {
		return text
	}
	switch {
	case name == "plan/animatic/cards/manifest.json":
		if cards, ok := value.(*toolrt.Dict).Value("cards").(*toolrt.Dict); ok {
			for _, sid := range cards.Keys() {
				cards.Value(sid).(*toolrt.Dict).Set("sha256", "<sha256>")
			}
		}
	case strings.HasPrefix(name, History+"/") && strings.HasSuffix(name, "/journal.json"):
		journal, ok := value.(*toolrt.Dict)
		if !ok {
			return text
		}
		list, ok := journal.Value("files").([]any)
		if !ok {
			return text
		}
		files := []any{}
		for _, raw := range list {
			entry := raw.(*toolrt.Dict)
			path := entry.Value("path").(string)
			if cardPNG(path) {
				continue
			}
			if path == "plan/animatic/cards/manifest.json" {
				entry.Set("after", "<sha256>")
				entry.Set("before", "<sha256>")
			}
			files = append(files, entry)
		}
		journal.Set("files", files)
	default:
		return text
	}
	masked, _ := toolrt.DumpsJSON(value, toolrt.Indented)
	return masked
}

// compareTrees сверяет changed/removed эталона с фактической разностью снимков.
func compareTrees(t *testing.T, project string, before, after map[string]treeEntry, item goldenCase) {
	t.Helper()
	got := map[string]treeEntry{}
	for name, entry := range after {
		if previous, ok := before[name]; !ok || !sameEntry(previous, entry) {
			got[name] = entry
		}
	}
	removed := []string{}
	for name := range before {
		if _, ok := after[name]; !ok {
			removed = append(removed, name)
		}
	}
	sort.Strings(removed)
	if strings.Join(removed, "\n") != strings.Join(item.Expected.Removed, "\n") {
		t.Errorf("удалены %v, ожидалось %v", removed, item.Expected.Removed)
	}
	names := map[string]bool{}
	for name := range got {
		names[name] = true
	}
	for name := range item.Expected.Changed {
		names[name] = true
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	for _, name := range sorted {
		raw, expected := item.Expected.Changed[name]
		entry, changed := got[name]
		if cardPNG(name) && (changed || expected) {
			if changed {
				checkPNG(t, project, name)
			}
			continue
		}
		if expected && changed && entry.Text != nil {
			if want := expectedEntry(t, raw); want.Text != nil && maskCards(name, *want.Text) == maskCards(name, *entry.Text) {
				continue
			}
		}
		switch {
		case !expected:
			t.Errorf("лишнее изменение %s: %s", name, describe(entry))
		case !changed:
			t.Errorf("нет изменения %s: ожидалось %s", name, describe(expectedEntry(t, raw)))
		case !sameEntry(expectedEntry(t, raw), entry):
			t.Errorf("%s:\n got  %s\n want %s", name, describe(entry), describe(expectedEntry(t, raw)))
		}
	}
}

// copyDir — копия образца в каталог случая (права 0644/0755, как у checkout).
func copyDir(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.Walk(from, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relativeName, _ := filepath.Rel(from, path)
		target := filepath.Join(to, relativeName)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// injectIDs подменяет NewID идентификаторами транзакций эталона по порядку создания.
func injectIDs(t *testing.T, ids []string) {
	t.Helper()
	queue := append([]string{}, ids...)
	previous := NewID
	NewID = func() string {
		if len(queue) == 0 {
			t.Fatal("транзакций больше, чем в эталоне")
		}
		id := queue[0]
		queue = queue[1:]
		return id
	}
	t.Cleanup(func() {
		NewID = previous
		if len(queue) != 0 {
			t.Errorf("не созданы транзакции эталона: %v", queue)
		}
	})
}

// loadGolden читает эталон и сообщает, совпадает ли локальный FFmpeg с версией из эталона.
func loadGolden(t *testing.T) (goldenFile, bool) {
	t.Helper()
	var file goldenFile
	if err := json.Unmarshal(golden.ReadFile(t, "derive-shot", "cases.json"), &file); err != nil {
		t.Fatal(err)
	}
	same := false
	if _, err := exec.LookPath(mediacmd.FFmpeg()); err == nil {
		if result, err := mediacmd.Run(context.Background(), mediacmd.FFmpeg(), "-version"); err == nil {
			first, _, _ := strings.Cut(string(result.Stdout), "\n")
			same = first == file.FFmpegVersion
		}
	}
	return file, same
}

// baseProject — каталог общего образца checks-base/project.
func baseProject(t *testing.T, base string) string {
	t.Helper()
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, base, "project")
}

// renders отличает создание MP4 от справки и отказов до запуска FFmpeg.
// Приёмка использует байты уже собранного кандидата.
func (item *goldenCase) renders(index int) bool {
	args := item.Steps[index].Args
	return item.Expected.Steps[index].Code == 0 && len(args) > 0 && args[0] == "build" && !slices.Contains(args, "--help") && !slices.Contains(args, "-h")
}

// TestDeriveShotGolden запускает Run на каждом случае эталона и сверяет коды, потоки и всё
// изменённое дерево проекта: тексты манифестов, журналов и представлений побайтно, новые MP4 —
// SHA-256, размером и сводкой ffprobe. ID транзакций выдаются те же, что в эталоне. Случаи со
// сборкой требуют той же версии FFmpeg: токен результата зависит от байтов кандидата.
func TestDeriveShotGolden(t *testing.T) {
	file, sameFFmpeg := loadGolden(t)
	base := baseProject(t, file.Base)
	for _, item := range file.Cases {
		t.Run(item.Name, func(t *testing.T) {
			if len(item.Steps) != len(item.Expected.Steps) {
				t.Fatal("число шагов и ожидаемых результатов различается")
			}
			for index := range item.Steps {
				if !sameFFmpeg && item.renders(index) {
					t.Skip("версия FFmpeg отличается от съёмки: байты MP4 и токены не совпадут")
				}
			}
			folder := t.TempDir()
			project, inputs := filepath.Join(folder, "project"), filepath.Join(folder, "inputs")
			copyDir(t, base, project)
			if err := os.MkdirAll(inputs, 0o755); err != nil {
				t.Fatal(err)
			}
			applyOps(t, project, inputs, item.Setup)
			before := treeSnapshot(t, project, base)
			injectIDs(t, item.Expected.Revisions)
			programs := mediacmd.Programs
			requests := 0
			replaced(t, &mediacmd.Programs, func() (string, string) {
				requests++
				return programs()
			})
			for index, step := range item.Steps {
				applyOps(t, project, inputs, step.Setup)
				args := make([]string, len(step.Args))
				for position, arg := range step.Args {
					args[position] = real(arg, project, inputs)
				}
				want := item.Expected.Steps[index]
				// Подготовка шага может менять саму пробу. Отказ обязан сохранить
				// и эту версию, даже если итоговая сверка остановится на выводе CLI.
				var unchanged map[string]golden.TreeEntry
				// При порче вложенного исходника уже начата транзакция.
				// Её журнал failed входит в итоговую сверку дерева.
				if want.Code != 0 && item.Name != "accept-nested-changed" {
					unchanged = golden.BundleTree(t, folder)
				}
				previous := requests
				output := Run(context.Background(), project, args)
				if requests != previous && !item.renders(index) {
					t.Errorf("шаг %d: лишний запрос медиапрограмм", index)
				}
				if unchanged != nil && !maps.Equal(unchanged, golden.BundleTree(t, folder)) {
					t.Errorf("шаг %d: отказ изменил файлы или папки", index)
				}
				mark := func(text string) string {
					return strings.ReplaceAll(strings.ReplaceAll(text, project, "<project>"), inputs, "<inputs>")
				}
				if output.Code != want.Code || mark(output.Stdout) != want.Stdout || mark(output.Stderr) != want.Stderr {
					t.Fatalf("шаг %d: код %d stdout %q stderr %q; ожидалось %d %q %q", index, output.Code,
						mark(output.Stdout), mark(output.Stderr), want.Code, want.Stdout, want.Stderr)
				}
			}
			compareTrees(t, project, before, treeSnapshot(t, project, base), item)
		})
	}
}
