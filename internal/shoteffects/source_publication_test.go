package shoteffects

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/effects"
	"songframe/internal/filedigest"
	"songframe/internal/projectfs"
)

const (
	effectPublicationShot   = "M07"
	effectPublicationInput  = "source version alpha"
	effectPublicationOutput = "synthetic effect output"
)

// effectPublicationPut создаёт только синтетические байты; декодирование не требуется.
func effectPublicationPut(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0o640); err != nil {
		t.Fatal(err)
	}
}

// effectPublicationSHA вычисляет ожидаемый отпечаток собственных входов теста.
func effectPublicationSHA(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

// effectPublicationManifest хранит минимальный принятый комплект с независимыми
// метаданными, чтобы сверка рецепта не зависела от производственного проекта.
func effectPublicationManifest(t *testing.T, root string, current kit, extra string) {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"shot": effectPublicationShot, "extra": extra,
		"accepted_edit": map[string]any{
			"fps": current.fps, "frames": current.frames,
			"video": map[string]any{"path": filepath.Base(current.video.Path), "sha256": current.video.SHA256},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	effectPublicationPut(t, filepath.Join(root, "assets", "shots", effectPublicationShot, "manifest.json"), data)
}

// effectPublicationProject готовит прежний свежий эффект: при отказе публикации
// его рецепт и ролик должны остаться точными, включая исходное форматирование JSON.
func effectPublicationProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	current := kit{
		video: File{Path: "assets/shots/" + effectPublicationShot + "/video.mp4", SHA256: effectPublicationSHA(effectPublicationInput)},
		fps:   24, frames: 61,
	}
	effectPublicationPut(t, filepath.Join(root, filepath.FromSlash(current.video.Path)), []byte(effectPublicationInput))
	effectPublicationManifest(t, root, current, "исходные метаданные")
	steps, err := Apply([]Step{{Effect: "light"}})
	if err != nil {
		t.Fatal(err)
	}
	previous := Recipe{
		SchemaVersion: SchemaVersion, Shot: effectPublicationShot, Source: current.video,
		Steps: steps, FPS: current.fps, Frames: current.frames, FFmpeg: "синтетический кодировщик",
		Output: File{Path: "assets/effects/" + effectPublicationShot + "/video-old.mp4", SHA256: effectPublicationSHA("прежний эффект")},
	}
	data, err := json.MarshalIndent(previous, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	effectPublicationPut(t, filepath.Join(root, filepath.FromSlash(previous.Output.Path)), []byte("прежний эффект"))
	effectPublicationPut(t, filepath.Join(folder(root, effectPublicationShot), recipeName), append(data, '\n'))
	return root
}

// effectPublicationTree сравнивает точные байты, права и состав папки эффекта.
func effectPublicationTree(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(folder(root, effectPublicationShot), func(name string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		result[filepath.ToSlash(relative)] = fmt.Sprintf("%04o %s", info.Mode().Perm(), data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// effectPublicationSource заменяет декодер: повторные открытия проверяются чтением
// path в тесте, а Close сохраняет контракт освобождения источника при любом исходе.
type effectPublicationSource struct {
	path     string
	size     effects.Size
	closed   bool
	closeErr error
}

// Size возвращает кадр и длину принятого комплекта для задания рендера.
func (s *effectPublicationSource) Size() effects.Size { return s.size }

// Frame нужен контракту Source; потоковый stub кодирования не запрашивает RGB-кадры.
func (s *effectPublicationSource) Frame(int) *effects.Frame {
	return effects.NewFrame(s.size.Width, s.size.Height)
}

// Close отмечает завершение чтения и позволяет независимо воспроизвести его отказ.
func (s *effectPublicationSource) Close() error {
	s.closed = true
	return s.closeErr
}

// effectPublicationStub управляет событиями между закреплением входа и публикацией,
// сохраняя настоящую файловую часть операции и не запуская внешние программы.
type effectPublicationStub struct {
	scratch, output string
	source          *effectPublicationSource
	reversed        bool
	during          func()
	versionErr      error
	openErr         error
	renderErr       error
	closeErr        error
}

// stubEffectPublication подменяет только границу медиа; TMPDIR делает проверяемой
// уборку закреплённой копии даже при отказе до открытия декодера.
func stubEffectPublication(t *testing.T) *effectPublicationStub {
	t.Helper()
	stub := &effectPublicationStub{scratch: t.TempDir()}
	t.Setenv("TMPDIR", stub.scratch)
	previousVersion, previousOpen, previousRender := ffmpegVersion, openVideoSource, renderVideo
	t.Cleanup(func() {
		ffmpegVersion, openVideoSource, renderVideo = previousVersion, previousOpen, previousRender
	})
	ffmpegVersion = func(context.Context) (string, error) {
		return "синтетический кодировщик", stub.versionErr
	}
	openVideoSource = func(_ context.Context, path string, size effects.Size, reversed bool) (videoSource, error) {
		stub.reversed = reversed
		if stub.openErr != nil {
			return nil, stub.openErr
		}
		stub.source = &effectPublicationSource{path: path, size: size, closeErr: stub.closeErr}
		return stub.source, nil
	}
	renderVideo = func(_ context.Context, job effects.Job, progress func(int, int)) error {
		stub.output = job.Output
		if job.Source != stub.source || job.FPS != 24 || job.Source.Size().Frames != 61 {
			t.Fatal("кодирование получило другой источник или тайминг")
		}
		effectPublicationPut(t, job.Output, []byte(effectPublicationOutput))
		if stub.during != nil {
			stub.during()
		}
		if progress != nil {
			progress(61, 61)
		}
		return stub.renderErr
	}
	return stub
}

// checkEffectPublicationCleanup проверяет закрытие источника и отсутствие обоих
// видов временных материалов: копии входа вне проекта и результата внутри проекта.
func checkEffectPublicationCleanup(t *testing.T, root string, stub *effectPublicationStub) {
	t.Helper()
	if stub.source != nil && !stub.source.closed {
		t.Fatal("источник рендера не закрыт")
	}
	entries, err := os.ReadDir(stub.scratch)
	if err != nil || len(entries) != 0 {
		t.Fatalf("закреплённый источник остался во временной папке: %v, %v", entries, err)
	}
	leftovers, err := filepath.Glob(filepath.Join(folder(root, effectPublicationShot), temporaryPattern))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("промежуточный результат остался в проекте: %v, %v", leftovers, err)
	}
}

// TestEffectPublicationRejectsUnverifiedSource проверяет отказ закрепления до медиа:
// неверные байты исходника не оставляют даже пустую служебную папку вне проекта.
func TestEffectPublicationRejectsUnverifiedSource(t *testing.T) {
	root := effectPublicationProject(t)
	before := effectPublicationTree(t, root)
	stub := stubEffectPublication(t)
	effectPublicationPut(t, filepath.Join(root, "assets", "shots", effectPublicationShot, "video.mp4"), []byte("подменённый исходник"))
	if _, err := Render(context.Background(), root, effectPublicationShot, []Step{{Effect: "light"}}, nil); err == nil {
		t.Fatal("несверенный исходник принят для рендера")
	}
	if stub.source != nil || stub.output != "" {
		t.Fatal("медиа запущено до сверки источника")
	}
	if got := effectPublicationTree(t, root); !reflect.DeepEqual(got, before) {
		t.Fatalf("отказ закрепления изменил прежний эффект: %v", got)
	}
	checkEffectPublicationCleanup(t, root, stub)
}

// TestEffectPublicationRejectsChangedKit меняет каждый вход рецепта отдельно.
// Замок в stub также доказывает, что длительный рендер не удерживает проект.
func TestEffectPublicationRejectsChangedKit(t *testing.T) {
	for _, change := range []string{"path", "sha", "fps", "frames", "missing", "broken"} {
		t.Run(change, func(t *testing.T) {
			root := effectPublicationProject(t)
			before := effectPublicationTree(t, root)
			stub := stubEffectPublication(t)
			stub.during = func() {
				lock := projectfs.LockProject(root)
				defer lock.Unlock()
				current, err := readKit(root, effectPublicationShot)
				if err != nil {
					t.Fatal(err)
				}
				manifest := filepath.Join(root, "assets", "shots", effectPublicationShot, "manifest.json")
				switch change {
				case "path":
					current.video.Path = "assets/shots/" + effectPublicationShot + "/other.mp4"
					effectPublicationPut(t, filepath.Join(root, filepath.FromSlash(current.video.Path)), []byte(effectPublicationInput))
				case "sha":
					current.video.SHA256 = strings.Repeat("0", 64)
				case "fps":
					current.fps++
				case "frames":
					current.frames++
				case "missing":
					if err := os.Remove(manifest); err != nil {
						t.Fatal(err)
					}
					return
				case "broken":
					effectPublicationPut(t, manifest, []byte("{незаконченная квитанция"))
					return
				}
				effectPublicationManifest(t, root, current, "изменённый вход")
			}
			if _, err := Render(context.Background(), root, effectPublicationShot, []Step{{Effect: "light"}}, nil); err == nil {
				t.Fatal("изменённый комплект опубликован")
			}
			if got := effectPublicationTree(t, root); !reflect.DeepEqual(got, before) {
				t.Fatalf("отказ изменил прежний эффект: %v", got)
			}
			checkEffectPublicationCleanup(t, root, stub)
		})
	}
}

// TestEffectPublicationPinnedReverseRejectsByteChange повторно читает закреплённый
// путь после замены живого исходника и после записи в тот же inode. Восстановленные
// размер и mtime не должны скрыть новые байты при проверке перед публикацией.
func TestEffectPublicationPinnedReverseRejectsByteChange(t *testing.T) {
	for _, inPlace := range []bool{false, true} {
		t.Run(fmt.Sprint(inPlace), func(t *testing.T) {
			root := effectPublicationProject(t)
			before := effectPublicationTree(t, root)
			live := filepath.Join(root, "assets", "shots", effectPublicationShot, "video.mp4")
			if _, ok := filedigest.File(live); !ok {
				t.Fatal("исходник не прочитан")
			}
			stub := stubEffectPublication(t)
			stub.during = func() {
				if !stub.reversed || stub.source.path == live || !strings.HasPrefix(stub.source.path, stub.scratch+string(os.PathSeparator)) {
					t.Fatal("реверс не получил закреплённый источник вне проекта")
				}
				for read := 0; read < 2; read++ {
					data, err := os.ReadFile(stub.source.path)
					if err != nil || string(data) != effectPublicationInput {
						t.Fatalf("повторное чтение реверса получило другую версию: %q, %v", data, err)
					}
					if read != 0 {
						continue
					}
					info, err := os.Stat(live)
					if err != nil {
						t.Fatal(err)
					}
					if inPlace {
						effectPublicationPut(t, live, []byte("source version omega"))
					} else if err := projectfs.WriteFile(live, []byte("source version omega"), 0o640); err != nil {
						t.Fatal(err)
					}
					if err := os.Chtimes(live, info.ModTime(), info.ModTime()); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err := Render(context.Background(), root, effectPublicationShot, []Step{{Effect: "reverse"}}, nil); err == nil {
				t.Fatal("подмена байтов при прежнем описателе не обнаружена")
			}
			if got := effectPublicationTree(t, root); !reflect.DeepEqual(got, before) {
				t.Fatalf("отказ изменил прежний эффект: %v", got)
			}
			checkEffectPublicationCleanup(t, root, stub)
		})
	}
}

// TestEffectPublicationMediaFailurePreservesPrevious проверяет отмену после рендера
// и независимые отказы версии, открытия, кодирования и закрытия источника.
func TestEffectPublicationMediaFailurePreservesPrevious(t *testing.T) {
	for _, failure := range []string{"version", "open", "render", "close", "cancel"} {
		t.Run(failure, func(t *testing.T) {
			root := effectPublicationProject(t)
			before := effectPublicationTree(t, root)
			stub := stubEffectPublication(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			want := errors.New("синтетический отказ медиа")
			switch failure {
			case "version":
				stub.versionErr = want
			case "open":
				stub.openErr = want
			case "render":
				stub.renderErr = want
			case "close":
				stub.closeErr = want
			case "cancel":
				stub.during = cancel
				want = context.Canceled
			}
			if _, err := Render(ctx, root, effectPublicationShot, []Step{{Effect: "light"}}, nil); !errors.Is(err, want) {
				t.Fatalf("потеряна ошибка операции: %v", err)
			}
			if got := effectPublicationTree(t, root); !reflect.DeepEqual(got, before) {
				t.Fatalf("отказ изменил прежний эффект: %v", got)
			}
			checkEffectPublicationCleanup(t, root, stub)
		})
	}
}

// TestEffectPublicationUnchangedInputPublishes допускает независимую правку другого
// плана и дополнительных полей манифеста: они не входят в контракт свежести эффекта.
func TestEffectPublicationUnchangedInputPublishes(t *testing.T) {
	for _, independent := range []bool{false, true} {
		t.Run(fmt.Sprint(independent), func(t *testing.T) {
			root := effectPublicationProject(t)
			stub := stubEffectPublication(t)
			if independent {
				stub.during = func() {
					lock := projectfs.LockProject(root)
					defer lock.Unlock()
					current, err := readKit(root, effectPublicationShot)
					if err != nil {
						t.Fatal(err)
					}
					effectPublicationManifest(t, root, current, "независимая правка описания")
					effectPublicationPut(t, filepath.Join(root, "assets", "shots", "M08", "manifest.json"), []byte("другой план"))
				}
			}
			state, err := Render(context.Background(), root, effectPublicationShot, []Step{{Effect: "light"}}, nil)
			if err != nil || !state.Applied || state.Stale != "" {
				t.Fatalf("неизменный вход не опубликован свежим: %+v, %v", state, err)
			}
			recipe, found, err := readRecipe(root, effectPublicationShot)
			if err != nil || !found || recipe.Source.Path != "assets/shots/"+effectPublicationShot+"/video.mp4" {
				t.Fatalf("рецепт сохранил временный источник: %+v, %v", recipe, err)
			}
			if _, err := os.Stat(filepath.Join(folder(root, effectPublicationShot), "video-old.mp4")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("прежний ролик не убран после записи рецепта: %v", err)
			}
			checkEffectPublicationCleanup(t, root, stub)
		})
	}
}

// TestEffectPublicationRecipeFailureRemovesOnlyNewOutput создаёт настоящий отказ
// атомарной записи рецепта без hooks файловой системы. Новый бесхозный ролик убирается,
// а существовавший до рендера файл и прежний ролик остаются на месте.
func TestEffectPublicationRecipeFailureRemovesOnlyNewOutput(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(fmt.Sprint(existing), func(t *testing.T) {
			root := effectPublicationProject(t)
			stub := stubEffectPublication(t)
			recipe := filepath.Join(folder(root, effectPublicationShot), recipeName)
			if err := os.Remove(recipe); err != nil {
				t.Fatal(err)
			}
			effectPublicationPut(t, filepath.Join(recipe, "препятствие.txt"), []byte("не заменять каталог"))
			if existing {
				name := outputPrefix + effectPublicationSHA(effectPublicationOutput)[:12] + ".mp4"
				effectPublicationPut(t, filepath.Join(folder(root, effectPublicationShot), name), []byte(effectPublicationOutput))
			}
			before := effectPublicationTree(t, root)
			if _, err := Render(context.Background(), root, effectPublicationShot, []Step{{Effect: "light"}}, nil); err == nil {
				t.Fatal("отказ записи рецепта не обнаружен")
			}
			if got := effectPublicationTree(t, root); !reflect.DeepEqual(got, before) {
				t.Fatalf("ошибка рецепта оставила новый ролик или удалила прежний: %v", got)
			}
			checkEffectPublicationCleanup(t, root, stub)
		})
	}
}
