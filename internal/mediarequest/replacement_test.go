package mediarequest

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/mediaadapters"
	"songframe/internal/projectfs"
	"songframe/internal/requestsnapshot"
	"songframe/internal/toolrt"
)

// replacementPackage даёт прежнее ручное видео, решение, сводку и расход;
// все медиа синтетические и проверяются только по сигнатуре MP4.
func replacementPackage(t *testing.T) (string, string, string, map[string][]byte) {
	t.Helper()
	root, work := manualPackage(t, "manual-without-adapter")
	local := t.TempDir()
	previous := mediaadapters.StateDir
	mediaadapters.StateDir = func() (string, error) { return local, nil }
	t.Cleanup(func() { mediaadapters.StateDir = previous })
	file := filepath.Join(t.TempDir(), "old.mp4")
	if err := os.WriteFile(file, []byte("\x00\x00\x00\x18ftypisomпрежнее видео"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := AttachManual(root, work, file, ManualMeta{Source: "Прежний источник", Note: "Прежняя заметка"}); err != nil {
		t.Fatal(err)
	}
	_, state, err := LoadAttempt(work, false)
	if err != nil {
		t.Fatal(err)
	}
	state.Set("additional_data", "Сохранить идентичность")
	if err := writeState(work, state); err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Dir(work)
	paths := map[string][]byte{
		filepath.Join(pkg, "workflow.json"):        []byte(`{"schema_version":1,"shot":"M05","stage":"downloaded","request_dir":"request-01","keyframes":[],"approved_frames":{},"keyframe_notes":[],"pending_decision":null,"decision":{"stage":"downloaded","verdict":"revise"}}`),
		filepath.Join(pkg, "preview", "frame.png"): []byte("прежний кадр"),
		filepath.Join(pkg, "preview", "video.mp4"): []byte("прежняя сводка"),
		filepath.Join(root, "plan", "spend.json"):  []byte(`{"пользовательская_стоимость":75}`),
	}
	for path, data := range paths {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"attempt.json", "original.mp4", "request.json"} {
		path := filepath.Join(work, name)
		paths[path], err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	newFile := filepath.Join(t.TempDir(), "new.mp4")
	if err := os.WriteFile(newFile, []byte("\x00\x00\x00\x18ftypisomновое видео"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, work, newFile, paths
}

func assertReplacementUnchanged(t *testing.T, before map[string][]byte) {
	t.Helper()
	for path, want := range before {
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("отказ изменил %s: %v", filepath.Base(path), err)
		}
	}
}

// TestReplaceManualPublication проверяет согласованную замену и сохранение запроса,
// дополнительных полей, исходного файла пользователя и независимого журнала расходов.
func TestReplaceManualPublication(t *testing.T) {
	root, work, file, before := replacementPackage(t)
	result, err := ReplaceManual(context.Background(), root, work, file, ManualMeta{Source: "Новый источник"})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, filepath.Join(work, "original.mp4")} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != "\x00\x00\x00\x18ftypisomновое видео" {
			t.Fatalf("новый оригинал: %v", err)
		}
	}
	oldState, _ := toolrt.LoadsJSON(string(before[filepath.Join(work, "attempt.json")]))
	if result.Value("request_sha256") != oldState.(*toolrt.Dict).Value("request_sha256") || result.Value("additional_data") != "Сохранить идентичность" || result.Value("status") != "downloaded" {
		t.Fatalf("идентичность попытки: %v", result)
	}
	download := result.Value("downloads").([]any)[0].(*toolrt.Dict)
	digest, _ := requestsnapshot.FileSHA(filepath.Join(work, "original.mp4"))
	if download.Value("sha256") != digest || result.Value("manual_generation").(*toolrt.Dict).Value("source") != "Новый источник" {
		t.Fatal("новое видео и метаданные расходятся")
	}
	pkg := filepath.Dir(work)
	workflow, err := readJSON(filepath.Join(pkg, "workflow.json"))
	if err != nil || workflow.(*toolrt.Dict).Value("decision") != nil || workflow.(*toolrt.Dict).Value("pending_decision").(*toolrt.Dict).Value("stage") != "downloaded" {
		t.Fatalf("вопрос нового результата: %v", err)
	}
	for _, name := range []string{"frame.png", "video.mp4"} {
		if _, err := os.Stat(filepath.Join(pkg, "preview", name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("прежняя сводка осталась: %v", err)
		}
	}
	assertReplacementUnchanged(t, map[string][]byte{
		filepath.Join(work, "request.json"):       before[filepath.Join(work, "request.json")],
		filepath.Join(root, "plan", "spend.json"): before[filepath.Join(root, "plan", "spend.json")],
	})
}

// TestReplaceManualPreparationFailures доказывает сохранность при отказе копии,
// валидации и записи staging, а также при отмене после готовности нового оригинала.
func TestReplaceManualPreparationFailures(t *testing.T) {
	for _, failure := range []string{"нет файла", "не MP4", "пустой источник", "обрыв записи staging", "журнал не записан", "отмена", "изменился запрос", "новый черновик", "шлюз закрылся"} {
		t.Run(failure, func(t *testing.T) {
			root, work, file, before := replacementPackage(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			meta := ManualMeta{Source: "Новый источник"}
			previousHooks := hooks
			t.Cleanup(func() { hooks = previousHooks; projectfs.SetWriteCheck("replacement-test", nil) })
			switch failure {
			case "нет файла":
				file += ".нет"
			case "не MP4":
				if err := os.WriteFile(file, []byte("не видео"), 0o644); err != nil {
					t.Fatal(err)
				}
			case "пустой источник":
				meta.Source = " "
			case "журнал не записан":
				local := filepath.Join(t.TempDir(), "профиль-файл")
				if err := os.WriteFile(local, []byte("не каталог"), 0o644); err != nil {
					t.Fatal(err)
				}
				mediaadapters.StateDir = func() (string, error) { return local, nil }
			default:
				hooks.journal = func(state *toolrt.Dict) {
					if state.Value("status") != "downloaded" {
						return
					}
					switch failure {
					case "обрыв записи staging":
						panic("запись staging прервана")
					case "отмена":
						cancel()
					case "изменился запрос":
						path := filepath.Join(work, "request.json")
						data := append(append([]byte{}, before[path]...), '\n')
						if err := os.WriteFile(path, data, 0o644); err != nil {
							t.Fatal(err)
						}
						before[path] = data
					case "новый черновик":
						folder := filepath.Join(root, "plan", "montage")
						if err := os.MkdirAll(folder, 0o755); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filepath.Join(folder, "draft.json"), []byte(`{"clips":[{"path":"plan/batches/M05-attempt-01/request-01/original.mp4"}]}`), 0o644); err != nil {
							t.Fatal(err)
						}
					case "шлюз закрылся":
						projectfs.SetWriteCheck("replacement-test", func(string) []string { return []string{"публикация заблокирована"} })
					}
				}
			}
			func() {
				defer func() {
					if failure == "обрыв записи staging" && recover() == nil {
						t.Fatal("не прервана запись staging")
					}
				}()
				if _, err := ReplaceManual(ctx, root, work, file, meta); err == nil {
					t.Fatal("замена принята после отказа")
				}
			}()
			assertReplacementUnchanged(t, before)
		})
	}
}

// TestManualReplacementCLIProfile передаёт профиль через штатную точку CLI:
// замена использует его вместо глобального, а чтение статуса не требует профиля.
func TestManualReplacementCLIProfile(t *testing.T) {
	for _, replace := range []bool{false, true} {
		name := "статус без профиля"
		if replace {
			name = "замена с профилем вызывающего"
		}
		t.Run(name, func(t *testing.T) {
			root, work, file, _ := replacementPackage(t)
			local := t.TempDir()
			mediaadapters.StateDir = func() (string, error) {
				t.Error("обращение к глобальному профилю вместо переданного")
				return "", errors.New("профиль адаптеров недоступен")
			}
			args := []string{"status", "--work-dir", work}
			if replace {
				args = []string{"attach-manual", "--replace", "--work-dir", work, "--file", file, "--source", "Новое видео"}
			}
			calls := 0
			output := RunWithLocalDir(context.Background(), root, args, nil, func() (string, error) {
				calls++
				return local, nil
			})
			if output.Code != 0 || replace && calls != 1 || !replace && calls != 0 {
				t.Fatalf("CLI: code=%d stderr=%q, обращений к профилю=%d", output.Code, output.Stderr, calls)
			}
		})
	}
}
