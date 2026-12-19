package mediarequest

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/mediaadapters"
	"songframe/internal/requestsnapshot"
	"songframe/internal/toolrt"
)

// attachRecoveryPackage готовит неизвестную попытку без отправки сервису. Адаптер не умеет
// отправлять и опрашивать задания: восстановление обязано обходиться только локальными файлами.
func attachRecoveryPackage(t *testing.T, kind string, count int) (string, string, []string) {
	t.Helper()
	provider := "attach-recovery"
	t.Cleanup(mediaadapters.Register(provider, silentAdapter{}))
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	spec := filepath.Join(root, "request", "spec.json")
	attachRecoveryWrite(t, spec, []byte(`{"schema_version":1,"provider":"`+provider+`","kind":"`+kind+`","command":"text_to_`+kind+`","model":"m","outputs":`+toolrt.NewInt(int64(count)).String()+`,"prompt_file":"prompt.txt"}`))
	attachRecoveryWrite(t, filepath.Join(root, "request", "prompt.txt"), []byte("Предметы на столе."))
	work := filepath.Join(root, "plan", "batches", "M01-attempt-01", "request")
	if _, err := Prepare(root, spec, work); err != nil {
		t.Fatal(err)
	}
	_, state, err := LoadAttempt(work, false)
	if err != nil {
		t.Fatal(err)
	}
	state.Set("status", "submission_unknown")
	if err := writeState(work, state); err != nil {
		t.Fatal(err)
	}
	files := make([]string, count)
	for index := range files {
		files[index] = filepath.Join(root, "selected", twoDigits(index+1)+".result")
		data := []byte("\x89PNG\r\n\x1a\nизображение " + twoDigits(index+1))
		if kind == "video" {
			data = []byte("\x00\x00\x00\x18ftypmp42видео " + twoDigits(index+1))
		}
		attachRecoveryWrite(t, files[index], data)
	}
	t.Cleanup(func() { hooks.journal, hooks.link = nil, nil })
	return root, work, files
}

// attachRecoveryWrite создаёт только синтетические исходники или имитацию изменённого оригинала.
func attachRecoveryWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// attachRecoveryInterrupt имитирует новый процесс после panic в штатной точке сбоя.
func attachRecoveryInterrupt(t *testing.T, action func()) {
	t.Helper()
	defer func() {
		hooks.journal, hooks.link = nil, nil
		if value := recover(); value != nil {
			if _, ok := value.(interrupt); !ok {
				panic(value)
			}
		} else {
			t.Fatal("точка сбоя не прервала публикацию")
		}
	}()
	action()
}

// attachRecoveryState перечитывает журнал с диска, исключая продолжение по изменённому объекту в памяти.
func attachRecoveryState(t *testing.T, work string) *toolrt.Dict {
	t.Helper()
	_, state, err := LoadAttempt(work, false)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// attachRecoveryCompleted проверяет прежний итоговый формат и побайтную сохранность всего набора.
func attachRecoveryCompleted(t *testing.T, work string, files []string, kind string, videoSHA bool) {
	t.Helper()
	state := attachRecoveryState(t, work)
	downloads, ok := state.Value("downloads").([]any)
	if state.Value("status") != "downloaded" || state.Value("manual_result") != true || state.Has("pending_originals") || !ok || len(downloads) != len(files) {
		t.Fatalf("незавершённое состояние: %v", state)
	}
	for index, raw := range downloads {
		entry, ok := raw.(*toolrt.Dict)
		if !ok || !toolrt.Equal(entry.Value("number"), toolrt.NewInt(int64(index+1))) {
			t.Fatalf("неверный номер результата: %v", raw)
		}
		expected, err := os.ReadFile(files[index])
		if err != nil {
			t.Fatal(err)
		}
		actual, err := os.ReadFile(filepath.Join(work, entry.Value("path").(string)))
		if err != nil || !bytes.Equal(actual, expected) || !toolrt.Equal(entry.Value("bytes"), toolrt.NewInt(int64(len(expected)))) {
			t.Fatalf("оригинал %d изменился: %v", index+1, err)
		}
		if kind == "image" || videoSHA {
			digest, err := requestsnapshot.FileSHA(files[index])
			if err != nil || entry.Value("sha256") != digest {
				t.Fatalf("доказательство оригинала %d: %v, %v", index+1, entry, err)
			}
		} else if entry.Has("sha256") {
			t.Fatal("итоговый формат обычного видео получил новое поле sha256")
		}
	}
}

// TestAttachRecoverySuccess — неполный выбор оставляет попытку без изменений,
// затем все оригиналы сохраняются в исходном порядке и формате.
func TestAttachRecoverySuccess(t *testing.T) {
	for _, kind := range []string{"image", "video"} {
		t.Run(kind, func(t *testing.T) {
			root, work, files := attachRecoveryPackage(t, kind, 2)
			// При отправке уже создаётся .lock. В образце исход задан без вызова сервиса.
			if err := withLock(work, func() error { return nil }); err != nil {
				t.Fatal(err)
			}
			before, err := golden.TreeDigest(root)
			if err != nil {
				t.Fatal(err)
			}
			if result, err := Attach(root, work, files[:1]); result != nil || !toolrt.Is(err, toolrt.ValueError) {
				t.Fatalf("ожидался отказ при выборе одного файла из двух: %v, %v", result, err)
			}
			if after, err := golden.TreeDigest(root); err != nil || after != before {
				t.Fatalf("неполный набор изменил попытку: %v", err)
			}
			if _, err := Attach(root, work, files); err != nil {
				t.Fatal(err)
			}
			attachRecoveryCompleted(t, work, files, kind, false)
		})
	}
}

// TestAttachRecoveryAfterSecondLink возобновляет набор по сохранённому намерению, сохраняя первый
// оригинал. Пока набор не завершён, другие способы разрешения неизвестной оплаты запрещены.
func TestAttachRecoveryAfterSecondLink(t *testing.T) {
	root, work, files := attachRecoveryPackage(t, "image", 2)
	hooks.link = func(destination string) {
		if filepath.Base(destination) == "original-02.png" {
			panic(interrupt{})
		}
	}
	attachRecoveryInterrupt(t, func() { _, _ = Attach(root, work, files) })
	state := attachRecoveryState(t, work)
	pending, ok := state.Value("pending_originals").([]any)
	if !ok || len(pending) != 2 || state.Value("status") != "submission_unknown" || toolrt.Truthy(state.Value("downloads")) {
		t.Fatalf("потеряно намерение набора: %v", state)
	}
	for _, raw := range pending {
		entry, ok := raw.(*toolrt.Dict)
		if !ok || !entry.Has("number") || !entry.Has("path") || !entry.Has("bytes") || !toolrt.Truthy(entry.Value("sha256")) {
			t.Fatalf("неполное доказательство: %v", raw)
		}
	}
	first, err := os.Stat(filepath.Join(work, "original-01.png"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(work, "original-02.png")); !os.IsNotExist(err) {
		t.Fatalf("второй оригинал опубликован до точки сбоя: %v", err)
	}
	if _, err := NotCreated(root, work); err == nil {
		t.Fatal("not-created разрешён при незавершённой ручной публикации")
	}
	if _, err := Resume(context.Background(), root, work, "", 0, 15, 60); err == nil {
		t.Fatal("resume разрешён при незавершённой ручной публикации")
	}
	if _, err := Attach(root, work, files); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(filepath.Join(work, "original-01.png"))
	if err != nil || !os.SameFile(first, after) {
		t.Fatalf("совпадающий опубликованный оригинал заменён: %v", err)
	}
	attachRecoveryCompleted(t, work, files, "image", false)
}

// TestAttachRecoveryForeignOriginal не признаёт файл без предварительного намерения, даже если
// пользователь выбрал те же байты; чужие файлы и символические ссылки остаются на месте.
func TestAttachRecoveryForeignOriginal(t *testing.T) {
	for _, variant := range []string{"same", "different", "symlink"} {
		t.Run(variant, func(t *testing.T) {
			root, work, files := attachRecoveryPackage(t, "image", 2)
			target := filepath.Join(work, "original-01.png")
			data, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			if variant == "different" {
				data = append(data, '!')
			}
			if variant == "symlink" {
				if err := os.Symlink(files[0], target); err != nil {
					t.Fatal(err)
				}
			} else {
				attachRecoveryWrite(t, target, data)
			}
			if _, err := Attach(root, work, files); err == nil {
				t.Fatal("чужой оригинал принят без намерения")
			}
			actual, err := os.ReadFile(target)
			if err != nil || !bytes.Equal(actual, data) || (variant == "symlink" && !isSymlink(target)) {
				t.Fatalf("чужой оригинал изменён: %v", err)
			}
			if attachRecoveryState(t, work).Has("pending_originals") {
				t.Fatal("чужой оригинал получил доказательство задним числом")
			}
		})
	}
}

// TestAttachRecoveryRejectsChanged различает продолжение прежней публикации и подмену результата:
// изменённый оригинал, другие исходные байты, новый формат и ссылка не продолжают прежний набор.
func TestAttachRecoveryRejectsChanged(t *testing.T) {
	for _, variant := range []string{"published", "selected", "format", "symlink"} {
		t.Run(variant, func(t *testing.T) {
			root, work, files := attachRecoveryPackage(t, "image", 2)
			hooks.link = func(destination string) {
				if filepath.Base(destination) == "original-02.png" {
					panic(interrupt{})
				}
			}
			attachRecoveryInterrupt(t, func() { _, _ = Attach(root, work, files) })
			target := filepath.Join(work, "original-01.png")
			switch variant {
			case "published":
				attachRecoveryWrite(t, target, []byte("\x89PNG\r\n\x1a\nизменённый оригинал"))
			case "selected":
				attachRecoveryWrite(t, files[1], []byte("\x89PNG\r\n\x1a\nдругой исходник"))
			case "format":
				attachRecoveryWrite(t, files[1], []byte("\xff\xd8\xffдругой формат"))
			case "symlink":
				if err := os.Remove(target); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(files[0], target); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Attach(root, work, files); err == nil {
				t.Fatal("изменённый набор продолжил прежнюю публикацию")
			}
			after, err := os.ReadFile(target)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("опубликованный оригинал перезаписан: %v", err)
			}
			if attachRecoveryState(t, work).Value("status") == "downloaded" {
				t.Fatal("изменённый набор завершён")
			}
			for _, name := range []string{"original-02.png", "original-02.jpg"} {
				if _, err := os.Lstat(filepath.Join(work, name)); !os.IsNotExist(err) {
					t.Fatalf("опубликован файл изменённого набора %s: %v", name, err)
				}
			}
		})
	}
}

// TestAttachRecoveryJournalFailures проверяет обе стороны атомарной записи: без сохранённого
// намерения оригиналов нет, а после потери финальной записи тот же набор успешно завершается.
func TestAttachRecoveryJournalFailures(t *testing.T) {
	for _, phase := range []string{"intent", "completed"} {
		t.Run(phase, func(t *testing.T) {
			root, work, files := attachRecoveryPackage(t, "image", 2)
			hooks.journal = func(state *toolrt.Dict) {
				if phase == "intent" && state.Has("pending_originals") || phase == "completed" && state.Value("status") == "downloaded" {
					panic(interrupt{})
				}
			}
			attachRecoveryInterrupt(t, func() { _, _ = Attach(root, work, files) })
			state := attachRecoveryState(t, work)
			if state.Value("status") == "downloaded" {
				t.Fatal("несохранённая финальная запись стала видимой")
			}
			for _, name := range []string{"original-01.png", "original-02.png"} {
				_, err := os.Stat(filepath.Join(work, name))
				if phase == "intent" && !os.IsNotExist(err) || phase == "completed" && err != nil {
					t.Fatalf("оригинал %s после сбоя %s: %v", name, phase, err)
				}
			}
			if _, err := Attach(root, work, files); err != nil {
				t.Fatal(err)
			}
			attachRecoveryCompleted(t, work, files, "image", false)
		})
	}
}

// TestAttachManualRecoveryFinalWrite восстанавливает ручное видео после публикации, когда
// окончательные downloads и manual_generation ещё не успели попасть в журнал.
func TestAttachManualRecoveryFinalWrite(t *testing.T) {
	root, work := manualPackage(t, "manual-without-adapter")
	t.Cleanup(func() { hooks.journal, hooks.link = nil, nil })
	file := filepath.Join(t.TempDir(), "own.mp4")
	attachRecoveryWrite(t, file, []byte("\x00\x00\x00\x18ftypmp42синтетическое видео"))
	meta := ManualMeta{Source: "Локальный редактор", Note: "Проверка восстановления"}
	hooks.journal = func(state *toolrt.Dict) {
		if state.Value("status") == "downloaded" {
			panic(interrupt{})
		}
	}
	attachRecoveryInterrupt(t, func() { _, _ = AttachManual(root, work, file, meta) })
	state := attachRecoveryState(t, work)
	pending, ok := state.Value("pending_originals").([]any)
	if state.Value("status") != "manual_pending" || !ok || len(pending) != 1 || !toolrt.Truthy(pending[0].(*toolrt.Dict).Value("sha256")) {
		t.Fatalf("потеряно доказательство ручного видео: %v", state)
	}
	if _, err := AttachManual(root, work, file, meta); err != nil {
		t.Fatal(err)
	}
	attachRecoveryCompleted(t, work, []string{file}, "video", true)
	generation := attachRecoveryState(t, work).Value("manual_generation").(*toolrt.Dict)
	if generation.Value("source") != meta.Source || generation.Value("description") != meta.Note || generation.Value("original_name") != "own.mp4" {
		t.Fatalf("сведения ручного видео не восстановлены: %v", generation)
	}
}

// TestAttachRecoveryWriteError проверяет возврат ошибки записи, а не только обрыв процесса:
// запрещённое JSON-число срывает сохранение до замены журнала, повтор читает прежние байты.
func TestAttachRecoveryWriteError(t *testing.T) {
	for _, phase := range []string{"intent", "completed"} {
		t.Run(phase, func(t *testing.T) {
			root, work, files := attachRecoveryPackage(t, "image", 2)
			hooks.journal = func(state *toolrt.Dict) {
				if phase == "intent" || state.Value("status") == "downloaded" {
					state.Set("test_invalid_number", math.NaN())
				}
			}
			if _, err := Attach(root, work, files); err == nil {
				t.Fatal("ошибка сохранения потеряна")
			}
			hooks.journal = nil
			state := attachRecoveryState(t, work)
			if state.Has("test_invalid_number") || state.Value("status") != "submission_unknown" || state.Has("pending_originals") != (phase == "completed") {
				t.Fatalf("прежний журнал повреждён: %v", state)
			}
			if _, err := Attach(root, work, files); err != nil {
				t.Fatal(err)
			}
			attachRecoveryCompleted(t, work, files, "image", false)
		})
	}
}

// TestAttachRecoveryMoveAndReadOnly сохраняет незавершённое намерение при переносе проекта.
// Повторное чтение ничего не публикует и не переписывает; продолжение использует относительные пути.
func TestAttachRecoveryMoveAndReadOnly(t *testing.T) {
	root, work, files := attachRecoveryPackage(t, "image", 2)
	hooks.link = func(destination string) {
		if filepath.Base(destination) == "original-02.png" {
			panic(interrupt{})
		}
	}
	attachRecoveryInterrupt(t, func() { _, _ = Attach(root, work, files) })
	moved := filepath.Join(t.TempDir(), "Набор ё — перенос")
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	workRel, err := filepath.Rel(root, work)
	if err != nil {
		t.Fatal(err)
	}
	work = filepath.Join(moved, workRel)
	for i, file := range files {
		rel, err := filepath.Rel(root, file)
		if err != nil {
			t.Fatal(err)
		}
		files[i] = filepath.Join(moved, rel)
	}
	before, err := os.ReadFile(filepath.Join(work, "attempt.json"))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		_ = attachRecoveryState(t, work)
	}
	after, err := os.ReadFile(filepath.Join(work, "attempt.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("чтение записало журнал: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "original-02.png")); !os.IsNotExist(err) {
		t.Fatalf("чтение опубликовало второй файл: %v", err)
	}
	if _, err := Attach(moved, work, files); err != nil {
		t.Fatal(err)
	}
	attachRecoveryCompleted(t, work, files, "image", false)
}

// TestPartialHistory требует отдельного согласия и сохраняет исходное число заказанных вариантов.
func TestPartialHistory(t *testing.T) {
	root, work, files := attachRecoveryPackage(t, "image", 3)
	if _, err := Attach(root, work, files[:2]); err == nil {
		t.Fatal("неполный выбор принят без подтверждения")
	}
	if _, err := attach(root, work, files[:2], true); err != nil {
		t.Fatal(err)
	}
	attachRecoveryCompleted(t, work, files[:2], "image", false)
	req, _, err := LoadAttempt(work, false)
	if err != nil || !toolrt.Equal(req.Value("outputs"), toolrt.NewInt(3)) {
		t.Fatal("изменён исходный запрос", err)
	}
	if _, err := attach(root, work, files, true); err == nil {
		t.Fatal("подмена результата после завершения")
	}
}

// Во время перерыва файл на месте первой ссылки заменён другим такого же размера.
func TestAttachRecoverySameSize(t *testing.T) {
	for _, kind := range []string{"image", "video"} {
		t.Run(kind, func(t *testing.T) {
			root, work, files := attachRecoveryPackage(t, kind, 2)
			var first string
			hooks.link = func(path string) {
				if first != "" {
					panic(interrupt{})
				}
				first = path
			}
			attachRecoveryInterrupt(t, func() { _, _ = Attach(root, work, files) })
			data, err := os.ReadFile(first)
			if err != nil {
				t.Fatal(err)
			}
			data[len(data)-1] ^= 1
			attachRecoveryWrite(t, first, data)
			if _, err = Attach(root, work, files); !toolrt.Is(err, toolrt.ValueError) {
				t.Fatalf("подмена осталась незамеченной: %v", err)
			}
			actual, err := os.ReadFile(first)
			if err != nil || !bytes.Equal(actual, data) {
				t.Fatal("чужой файл перезаписан")
			}
		})
	}
}
