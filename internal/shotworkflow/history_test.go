package shotworkflow

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/toolrt"
)

// writeImage — «изображение» с заданным содержимым: инструмент проверяет только расширение и байты.
func writeImage(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// fixedNow подменяет время отметок: каждый вызов — следующая секунда, имена вариантов различаются.
func fixedNow(t *testing.T) {
	t.Helper()
	previous := Now
	second := 0
	Now = func() string {
		second++
		return fmt.Sprintf("2026-11-26T14:%02d:%02d+00:00", second/60, second%60)
	}
	t.Cleanup(func() { Now = previous })
}

func frameBytes(t *testing.T, directory, id string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(directory, "frames", id+".png"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Новый кандидат не стирает прежний: тот уходит в историю с отметкой генератора и возвращается
// кандидатом вместе с ней, а заменённый при возврате файл сам становится прежним вариантом.
func TestFrameVariantsKeepAndRestore(t *testing.T) {
	fixedNow(t)
	directory := writeFrameNotePackage(t)
	outside := t.TempDir()
	tool := &workflowTool{}
	if _, err := tool.approve(directory, "K01", writeImage(t, filepath.Join(outside, "first.png"), "первый"), true); err != nil {
		t.Fatal(err)
	}
	// Отметку генератора ставит производство после предложения кандидата.
	data, _ := load(directory)
	keyframe, _ := keyframeOf(data, "K01")
	keyframe.Set("provider", "codex")
	keyframe.Set("generator_prompt", "промпт первого")
	if _, err := save(directory, data); err != nil {
		t.Fatal(err)
	}
	if _, err := tool.approve(directory, "K01", writeImage(t, filepath.Join(outside, "second.png"), "второй"), true); err != nil {
		t.Fatal(err)
	}
	if got := frameBytes(t, directory, "K01"); got != "второй" {
		t.Fatalf("текущая опора %q", got)
	}
	variants, err := FrameVariants(directory, "K01")
	if err != nil || len(variants) != 1 {
		t.Fatalf("варианты %v, %v", variants, err)
	}
	if data, _ := os.ReadFile(variants[0].ImagePath); string(data) != "первый" {
		t.Fatalf("прежний вариант %q", data)
	}
	// Тот же файл ещё раз — не новый вариант.
	if _, err := tool.approve(directory, "K01", filepath.Join(outside, "second.png"), true); err != nil {
		t.Fatal(err)
	}
	if variants, _ := FrameVariants(directory, "K01"); len(variants) != 1 {
		t.Fatalf("повтор того же файла дал вариант: %v", variants)
	}

	if err := RestoreFrameVariant(directory, "K01", variants[0].Name); err != nil {
		t.Fatal(err)
	}
	if got := frameBytes(t, directory, "K01"); got != "первый" {
		t.Fatalf("после возврата %q", got)
	}
	data, _ = load(directory)
	keyframe, _ = keyframeOf(data, "K01")
	if keyframe.Value("approved") != false || keyframe.Value("provider") != "codex" || keyframe.Value("generator_prompt") != "промпт первого" {
		t.Fatalf("опора после возврата: %v", keyframe)
	}
	if data.Value("stage") != "keyframes_review" || data.Value("pending_decision") != nil {
		t.Fatalf("этап %v, вопрос %v", data.Value("stage"), data.Value("pending_decision"))
	}
	variants, _ = FrameVariants(directory, "K01")
	if len(variants) != 1 {
		t.Fatalf("после возврата вариантов %d", len(variants))
	}
	if data, _ := os.ReadFile(variants[0].ImagePath); string(data) != "второй" {
		t.Fatalf("заменённый при возврате файл %q", data)
	}
}

// Хранятся пять последних вариантов опоры: старшие удаляются вместе с записью.
func TestFrameVariantsPruned(t *testing.T) {
	fixedNow(t)
	directory := writeFrameNotePackage(t)
	outside := t.TempDir()
	tool := &workflowTool{}
	for index := range 8 {
		path := writeImage(t, filepath.Join(outside, fmt.Sprintf("k%d.png", index)), fmt.Sprintf("вариант %d", index))
		if _, err := tool.approve(directory, "K01", path, true); err != nil {
			t.Fatal(err)
		}
	}
	variants, err := FrameVariants(directory, "K01")
	if err != nil || len(variants) != historyKeep {
		t.Fatalf("варианты %d, %v", len(variants), err)
	}
	if data, _ := os.ReadFile(variants[0].ImagePath); string(data) != "вариант 6" {
		t.Fatalf("новейший прежний вариант %q", data)
	}
	entries, _ := os.ReadDir(historyDir(directory))
	if len(entries) != 2*historyKeep {
		t.Fatalf("файлов в истории %d", len(entries))
	}
}

// Вернуть вариант нельзя после утверждения видеопромпта; чужое имя варианта не принимается.
func TestRestoreFrameVariantGuards(t *testing.T) {
	fixedNow(t)
	directory := writeFrameNotePackage(t)
	outside := t.TempDir()
	tool := &workflowTool{}
	for _, content := range []string{"а", "б"} {
		if _, err := tool.approve(directory, "K01", writeImage(t, filepath.Join(outside, content+".png"), content), true); err != nil {
			t.Fatal(err)
		}
	}
	variants, err := FrameVariants(directory, "K01")
	if err != nil || len(variants) != 1 {
		t.Fatalf("история: %v, %v", variants, err)
	}
	unchanged(t, func() {
		if err := RestoreFrameVariant(directory, "K02", variants[0].Name); err == nil {
			t.Fatal("вариант другой опоры принят")
		}
		if err := RestoreFrameVariant(directory, "K01", "../K01-x"); err == nil {
			t.Fatal("путь вместо имени принят")
		}
	}, directory)
	for _, guard := range []string{"prompt", "request_dir"} {
		t.Run(guard, func(t *testing.T) {
			data, err := load(directory)
			if err != nil {
				t.Fatal(err)
			}
			data.Value("prompt").(*toolrt.Dict).Set("approved", guard == "prompt")
			if guard == "request_dir" {
				data.Set("request_dir", "request-01")
			}
			if _, err := save(directory, data); err != nil {
				t.Fatal(err)
			}
			requireRefusal(t, restoreLocked, []string{"K01"}, func() error {
				return RestoreFrameVariant(directory, "K01", variants[0].Name)
			}, directory)
			requireRefusal(t, replacementLocked, []string{"K01"}, func() error {
				return ReplaceFrameFile(directory, "K01", filepath.Join(outside, "а.png"))
			}, directory, outside)
		})
	}
}

// Свой файл вместо утверждённой опоры: одним действием, без замечания; прежняя опора уходит в
// прежние варианты, утверждение и согласование видеопромпта снимаются, отметки генератора нет.
func TestReplaceFrameFile(t *testing.T) {
	fixedNow(t)
	directory := writeFrameNotePackage(t)
	outside := t.TempDir()
	tool := &workflowTool{}
	if _, err := tool.approve(directory, "K01", writeImage(t, filepath.Join(outside, "agent.png"), "агент"), false); err != nil {
		t.Fatal(err)
	}
	data, _ := load(directory)
	keyframe, _ := keyframeOf(data, "K01")
	keyframe.Set("provider", "codex")
	keyframe.Set("generator_prompt", "промпт агента")
	if _, err := save(directory, data); err != nil {
		t.Fatal(err)
	}
	requireRefusal(t, sameFrameFile, []string{"K01"}, func() error {
		return ReplaceFrameFile(directory, "K01", filepath.Join(outside, "agent.png"))
	}, directory, outside)
	invalid := writeImage(t, filepath.Join(outside, "own.txt"), "текст")
	unchanged(t, func() {
		if err := ReplaceFrameFile(directory, "K01", invalid); err == nil {
			t.Fatal("не изображение принято")
		}
	}, directory, outside)
	if err := ReplaceFrameFile(directory, "K01", writeImage(t, filepath.Join(outside, "own.png"), "свой")); err != nil {
		t.Fatal(err)
	}
	if got := frameBytes(t, directory, "K01"); got != "свой" {
		t.Fatalf("опора %q", got)
	}
	data, _ = load(directory)
	keyframe, _ = keyframeOf(data, "K01")
	if keyframe.Value("approved") != false || keyframe.Value("provider") != nil || keyframe.Value("generator_prompt") != nil {
		t.Fatalf("опора после замены: %v", keyframe)
	}
	if notes := data.Value("keyframe_notes").([]any); len(notes) != 0 {
		t.Fatalf("появились замечания: %v", notes)
	}
	if data.Value("stage") != "keyframes_review" || data.Value("decision") != nil {
		t.Fatalf("этап %v, решение %v", data.Value("stage"), data.Value("decision"))
	}
	variants, _ := FrameVariants(directory, "K01")
	if len(variants) != 1 {
		t.Fatalf("вариантов %d", len(variants))
	}
	if content, _ := os.ReadFile(variants[0].ImagePath); string(content) != "агент" {
		t.Fatalf("прежний вариант %q", content)
	}
	// Неутверждённой опоре свой файл ставит предложение опор, а не эта замена.
	next := writeImage(t, filepath.Join(outside, "again.png"), "ещё")
	requireRefusal(t, frameNotApproved, []string{"K01"}, func() error {
		return ReplaceFrameFile(directory, "K01", next)
	}, directory, outside)
}

// Возврат без замечания приложением: утверждение снято, замечание не записано; команда reopen
// по-прежнему требует замечания.
func TestReopenFrameWithoutNote(t *testing.T) {
	fixedNow(t)
	directory := writeFrameNotePackage(t)
	if _, err := (&workflowTool{}).reopen(directory, "K02", "  ", "following"); err == nil {
		t.Fatal("команда reopen приняла пустое замечание")
	}
	if err := ReopenFrame(directory, "K02", "", "following"); err != nil {
		t.Fatal(err)
	}
	data, _ := load(directory)
	keyframe, _ := keyframeOf(data, "K02")
	if keyframe.Value("approved") != false {
		t.Fatalf("опора осталась утверждённой: %v", keyframe)
	}
	if notes := data.Value("keyframe_notes").([]any); len(notes) != 0 {
		t.Fatalf("появились замечания: %v", notes)
	}
	if verdict, _ := get(data.Value("decision"), "verdict", nil); verdict != "revise" {
		t.Fatalf("решение %v", data.Value("decision"))
	}
}

// Снятие кандидата и возврат утверждённой опоры обнуляют path, но новый файл обязан
// сохранить прежние байты в истории. Самый старый из пяти возвращается без обрезки себя.
func TestFrameHistoryAfterWithdrawAndOldestRestore(t *testing.T) {
	for _, reopen := range []bool{false, true} {
		t.Run(fmt.Sprint(reopen), func(t *testing.T) {
			fixedNow(t)
			directory := writeFrameNotePackage(t)
			outside := t.TempDir()
			tool := &workflowTool{}
			for index := range 6 {
				source := writeImage(t, filepath.Join(outside, "next.png"), fmt.Sprintf("вариант %d", index))
				if _, err := tool.approve(directory, "K01", source, !reopen); err != nil {
					t.Fatal(err)
				}
				if index < 5 {
					data, err := load(directory)
					if err != nil {
						t.Fatal(err)
					}
					frame, err := keyframeOf(data, "K01")
					if err != nil {
						t.Fatal(err)
					}
					if reopen {
						if err := ReopenFrame(directory, "K01", "Другой свет", "frame"); err != nil {
							t.Fatal(err)
						}
					} else {
						if err := withdraw(data, frame); err != nil {
							t.Fatal(err)
						}
						if _, err := save(directory, data); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			variants, err := FrameVariants(directory, "K01")
			if err != nil || len(variants) != historyKeep {
				t.Fatalf("история: %v, %v", variants, err)
			}
			oldest := variants[len(variants)-1]
			if err := RestoreFrameVariant(directory, "K01", oldest.Name); err != nil {
				t.Fatal(err)
			}
			if got := frameBytes(t, directory, "K01"); got != "вариант 0" {
				t.Fatalf("возвращён %q", got)
			}
			variants, err = FrameVariants(directory, "K01")
			if err != nil || len(variants) != historyKeep {
				t.Fatalf("история после возврата: %v, %v", variants, err)
			}
			if got, err := os.ReadFile(variants[0].ImagePath); err != nil || string(got) != "вариант 5" {
				t.Fatalf("заменённый текущий: %q, %v", got, err)
			}
		})
	}
}

// Повреждённый выбранный вариант и отказ создания архива оставляют прежние байты на месте.
func TestFrameHistoryRefusalsPreserveFiles(t *testing.T) {
	fixedNow(t)
	directory := writeFrameNotePackage(t)
	outside := t.TempDir()
	tool := &workflowTool{}
	for _, value := range []string{"первый", "второй"} {
		if _, err := tool.approve(directory, "K01", writeImage(t, filepath.Join(outside, "next.png"), value), true); err != nil {
			t.Fatal(err)
		}
	}
	variants, err := FrameVariants(directory, "K01")
	if err != nil || len(variants) != 1 {
		t.Fatalf("история: %v %v", variants, err)
	}
	if frameBytes(t, directory, "K01") != "второй" {
		t.Fatal("до возврата нет второй опоры")
	}
	writeImage(t, variants[0].ImagePath, "чужие байты")
	requireRefusal(t, variantChanged, []string{"K01"}, func() error {
		return RestoreFrameVariant(directory, "K01", variants[0].Name)
	}, directory)
	// Нефайловая цель записи метаданных заставляет архив вернуть перемещённый оригинал.
	// Время больше не движется: имя совпадает с созданной директорией.
	at := Now()
	Now = func() string { return at }
	name := "K01-" + stamp()
	if err := os.MkdirAll(filepath.Join(historyDir(directory), name+variantSuffix), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := tool.approve(directory, "K01", writeImage(t, filepath.Join(outside, "next.png"), "третий"), true); err == nil {
		t.Fatal("ожидался отказ метаданных архива")
	}
	if frameBytes(t, directory, "K01") != "второй" {
		t.Fatal("ошибка архива потеряла оригинал")
	}
}

// Один JPEG под двумя допустимыми расширениями не должен оставлять скрытую основу
// прежней постановки: описание архивирует все собственные имена, не трогая соседнюю опору.
func TestArchiveFramesAllOwnNames(t *testing.T) {
	fixedNow(t)
	directory := writeFrameNotePackage(t)
	outside := t.TempDir()
	tool := &workflowTool{}
	for _, suffix := range []string{".jpg", ".jpeg"} {
		source := writeImage(t, filepath.Join(outside, "same"+suffix), "один JPEG")
		if _, err := tool.approve(directory, "K01", source, true); err != nil {
			t.Fatal(err)
		}
	}
	neighbor := writeImage(t, filepath.Join(directory, "frames/K02.png"), "сосед")
	if err := ArchiveFrames(directory, []string{"K01"}); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".jpg", ".jpeg"} {
		if _, err := os.Stat(filepath.Join(directory, "frames/K01"+suffix)); !os.IsNotExist(err) {
			t.Fatalf("осталась старая основа %s: %v", suffix, err)
		}
	}
	variants, err := FrameVariants(directory, "K01")
	if err != nil || len(variants) != 2 {
		t.Fatalf("сохранённые имена: %v %v", variants, err)
	}
	if data, err := os.ReadFile(neighbor); err != nil || string(data) != "сосед" {
		t.Fatalf("изменён сосед: %v", err)
	}
}
