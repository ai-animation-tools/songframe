package acceptshot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"songframe/internal/assetpackage"
	"songframe/internal/golden"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediacmd"
	"songframe/internal/mediarequest"
	"songframe/internal/projectfs"
	"songframe/internal/requestsnapshot"
	"songframe/internal/toolrt"
)

// acceptedProject изолирует синтетический образец и состояние журнала от профиля пользователя.
func acceptedProject(t *testing.T) string {
	t.Helper()
	base, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "проект")
	if err := os.CopyFS(root, os.DirFS(filepath.Join(base, "checks-base", "project"))); err != nil {
		t.Fatal(err)
	}
	local := t.TempDir()
	previous := mediaadapters.StateDir
	mediaadapters.StateDir = func() (string, error) { return local, nil }
	t.Cleanup(func() { mediaadapters.StateDir = previous })
	return root
}

// acceptedCandidate даёт целый новый комплект с отличающимися байтами принятого видео.
func acceptedCandidate(t *testing.T, root string) string {
	t.Helper()
	candidate := t.TempDir()
	if err := CopyKit(filepath.Join(root, "assets/shots/M01"), candidate); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(candidate, "video.mp4")
	if err := os.WriteFile(name, []byte("новый синтетический монтаж"), 0644); err != nil {
		t.Fatal(err)
	}
	document, err := loadJSON(filepath.Join(candidate, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	desc, err := descriptor(candidate, "video.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if err := assetpackage.Descriptors(document, func(item *toolrt.Dict) error {
		if item.Value("path") == "video.mp4" {
			item.Set("sha256", desc.Value("sha256"))
			item.Set("bytes", desc.Value("bytes"))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(candidate, "manifest.json"), document); err != nil {
		t.Fatal(err)
	}
	return candidate
}

// TestAcceptedPublicationPreservesWholeArchive проверяет весь архив, а не только наличие MP4.
func TestAcceptedPublicationPreservesWholeArchive(t *testing.T) {
	root := acceptedProject(t)
	candidate := acceptedCandidate(t, root)
	before, err := golden.TreeDigest(filepath.Join(root, "assets/shots/M01"))
	if err != nil {
		t.Fatal(err)
	}
	lock := projectfs.LockProject(root)
	baseline, err := projectfs.SnapshotProject(root)
	lock.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	archive, err := PublishKit(context.Background(), root, "M01", candidate, "", false, true, baseline)
	if err != nil {
		t.Fatal(err)
	}
	archived, err := golden.TreeDigest(archive)
	if err != nil || before != archived {
		t.Fatalf("прежний комплект изменён: %v", err)
	}
	if _, err := assetpackage.ValidatePackage(filepath.Join(root, "assets/shots/M01/manifest.json"), "M01", root); err != nil {
		t.Fatal(err)
	}
	if _, err := PublishKit(context.Background(), root, "M01", candidate, "", false, true, baseline); err == nil {
		t.Fatal("поздняя публикация прошла по старому снимку")
	}
}

// TestAcceptedPublicationRejectsBeforeReplacement сохраняет прежний комплект при повреждении,
// отмене, отказе профиля и поздней правке; новый комплект до этих проверок не публикуется.
func TestAcceptedPublicationRejectsBeforeReplacement(t *testing.T) {
	for _, kind := range []string{"candidate", "cancel", "profile", "late"} {
		t.Run(kind, func(t *testing.T) {
			root := acceptedProject(t)
			candidate := acceptedCandidate(t, root)
			lock := projectfs.LockProject(root)
			baseline, err := projectfs.SnapshotProject(root)
			lock.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch kind {
			case "candidate":
				os.WriteFile(filepath.Join(candidate, "video.mp4"), []byte("повреждение"), 0644)
			case "cancel":
				cancel()
			case "profile":
				mediaadapters.StateDir = func() (string, error) { return "", errors.New("нет профиля") }
			case "late":
				os.WriteFile(filepath.Join(root, "ROADMAP.md"), []byte("поздняя правка"), 0644)
			}
			before, err := golden.TreeDigest(root)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := PublishKit(ctx, root, "M01", candidate, "", false, true, baseline); err == nil {
				t.Fatal("ошибка не остановила публикацию")
			}
			after, err := golden.TreeDigest(root)
			if err != nil || before != after {
				t.Fatalf("изменён проект: %v", err)
			}
		})
	}
}

// Оригинал M01 в checks-base занимает 8,5 секунды, то есть 255 кадров на шкале 30 к/с.
const acceptedOriginalProbe = `{"streams":[{"codec_type":"video","width":1920,"height":1080,"r_frame_rate":"24/1","nb_frames":"204","duration":"8.5"}]}`

// TestMain подменяет отдельные процессы buildreview.Prepare, которые обходят
// локальные mediaRun и mediaProbe при проверке длины оригинала и песни.
func TestMain(m *testing.M) {
	if os.Getenv("SONGFRAME_TEST_ACCEPT_MEDIA") != "1" {
		os.Exit(m.Run())
	}
	switch filepath.Base(os.Args[len(os.Args)-1]) {
	case "original.mp4":
		os.Stdout.WriteString(acceptedOriginalProbe)
	case "track.mp3":
		os.Stdout.WriteString(`{"streams":[{"codec_type":"audio"}]}`)
	case "-":
		// В образце 30 секунд звука. FFmpeg отдаёт моно 16 кГц, 16 бит на отсчёт.
		os.Stdout.Write(make([]byte, 30*16000*2))
	default:
		os.Exit(1)
	}
}

// fakeAcceptedMedia задаёт одинаковые сведения об оригинале при приёмке и расчёте
// участка. Рендер остаётся локальным, чтобы воспроизвести правку или отмену до публикации.
func fakeAcceptedMedia(t *testing.T, afterRender func()) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SONGFRAME_TEST_ACCEPT_MEDIA", "1")
	// Детектор гонок остаётся включённым без секундной паузы на выходе каждого помощника.
	t.Setenv("GORACE", os.Getenv("GORACE")+" atexit_sleep_ms=0")
	oldRun, oldProbe, programs := mediaRun, mediaProbe, mediacmd.Programs
	t.Cleanup(func() { mediaRun, mediaProbe, mediacmd.Programs = oldRun, oldProbe, programs })
	mediacmd.Programs = func() (string, string) { return self, self }
	mediaRun = func(ctx context.Context, program string, args ...string) ([]byte, error) {
		if len(args) == 1 && args[0] == "-version" {
			return []byte("подставной кодировщик\n"), nil
		}
		target := args[len(args)-1]
		if err := os.WriteFile(target, []byte("новый участок "+filepath.Base(filepath.Dir(target))), 0644); err != nil {
			return nil, err
		}
		if afterRender != nil {
			afterRender()
		}
		return nil, nil
	}
	mediaProbe = func(ctx context.Context, name string) (*toolrt.Dict, error) {
		data := acceptedOriginalProbe
		if filepath.Base(name) == "video.mp4" {
			data = `{"streams":[{"codec_type":"video","width":1920,"height":1080,"r_frame_rate":"30/1","nb_frames":"240"}]}`
		}
		return mediacmd.LoadProbe([]byte(data))
	}
}

// TestRecutKeepsRevisionSources проверяет повторную переобрезку и побайтную сохранность
// прежних файлов, включая видео, на которое ссылается предыдущий монтаж.
func TestRecutKeepsRevisionSources(t *testing.T) {
	root := acceptedProject(t)
	fakeAcceptedMedia(t, nil)
	kit := filepath.Join(root, "assets/shots/M01")
	before := map[string][]byte{}
	filepath.WalkDir(kit, func(name string, entry os.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if !entry.IsDir() {
			relative, _ := filepath.Rel(kit, name)
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			before[filepath.ToSlash(relative)] = data
		}
		return nil
	})
	for i := 0; i < 2; i++ {
		if _, err := Recut(context.Background(), root, "M01", CutPreview{Start: 10, End: 250}); err != nil {
			t.Fatal(err)
		}
		if _, err := assetpackage.ValidatePackage(filepath.Join(kit, "manifest.json"), "M01", root); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range before {
		if name == "manifest.json" || name == "README.md" {
			continue
		}
		current, err := os.ReadFile(filepath.Join(kit, filepath.FromSlash(name)))
		if err != nil || string(current) != string(data) {
			t.Fatalf("потерян прежний файл %s: %v", name, err)
		}
	}
	revisions, err := filepath.Glob(filepath.Join(kit, "revisions/*/previous-manifest.json"))
	if err != nil || len(revisions) != 2 {
		t.Fatalf("история: %v %v", revisions, err)
	}
	value, err := loadJSON(filepath.Join(kit, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	source := dict(dict(dict(value).Value("accepted_edit")).Value("rebuild")).Value("source")
	if dict(source).Value("path") != "original.mp4" {
		t.Fatal("рецепт указывает на прежний монтаж вместо оригинала")
	}
}

// TestRecutRejectsLateWriteAndCancel не заменяет принятый комплект по устаревшему снимку.
func TestRecutRejectsLateWriteAndCancel(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		t.Run(toolrt.Str(cancelled), func(t *testing.T) {
			root := acceptedProject(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			fakeAcceptedMedia(t, func() {
				if cancelled {
					cancel()
				} else if err := os.WriteFile(filepath.Join(root, "ROADMAP.md"), []byte("новый вид"), 0644); err != nil {
					t.Fatal(err)
				}
			})
			before, err := golden.TreeDigest(filepath.Join(root, "assets/shots"))
			if err != nil {
				t.Fatal(err)
			}
			want := projectfs.ErrSnapshotChanged
			if cancelled {
				want = context.Canceled
			}
			if _, err := Recut(ctx, root, "M01", CutPreview{Start: 10, End: 250}); !errors.Is(err, want) {
				t.Fatalf("ожидался отказ %v, получено %v", want, err)
			}
			after, err := golden.TreeDigest(filepath.Join(root, "assets/shots"))
			if err != nil || before != after {
				t.Fatalf("комплект изменён: %v", err)
			}
		})
	}
}

// TestAcceptReplaceKeepsPreviousKit проходит настоящий вход приёмки скачанного результата,
// подменяя только медиапрограммы; повтор без replace сохраняет проект побайтно.
func TestAcceptReplaceKeepsPreviousKit(t *testing.T) {
	root := acceptedProject(t)
	fakeAcceptedMedia(t, nil)
	work := acceptedManualWork(t, root)
	kit := filepath.Join(root, "assets/shots/M01")
	tree, err := golden.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	bounds := [2]toolrt.Int{toolrt.NewInt(0), toolrt.NewInt(240)}
	options := Options{WorkDir: work, Cut: &bounds, Speed: "1", HoldFirst: toolrt.NewInt(0), HoldLast: toolrt.NewInt(0)}
	if _, err := Accept(context.Background(), root, "M01", options); err == nil {
		t.Fatal("замена без replace разрешена")
	}
	after, err := golden.TreeDigest(root)
	if err != nil || after != tree {
		t.Fatalf("отказ изменил проект: %v", err)
	}
	before, err := golden.TreeDigest(kit)
	if err != nil {
		t.Fatal(err)
	}
	options.Replace = true
	result, err := Accept(context.Background(), root, "M01", options)
	if err != nil {
		t.Fatal(err)
	}
	archive, ok := result.Value("replaced").(string)
	if !ok {
		t.Fatal("нет ссылки на прежний комплект")
	}
	archived, err := golden.TreeDigest(filepath.Join(root, archive))
	if err != nil || before != archived {
		t.Fatalf("прежний комплект повреждён: %v", err)
	}
	if _, err := assetpackage.ValidatePackage(filepath.Join(kit, "manifest.json"), "M01", root); err != nil {
		t.Fatal(err)
	}
}

// TestAcceptedPublicationKeepsViewPermissions сохраняет прежние права производного
// документа, несмотря на закрытые права внутренней копии проекта.
func TestAcceptedPublicationKeepsViewPermissions(t *testing.T) {
	root := acceptedProject(t)
	candidate := acceptedCandidate(t, root)
	roadmap := filepath.Join(root, "ROADMAP.md")
	if err := os.WriteFile(roadmap, []byte("прежнее представление"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(roadmap, 0640); err != nil {
		t.Fatal(err)
	}
	lock := projectfs.LockProject(root)
	baseline, err := projectfs.SnapshotProject(root)
	lock.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PublishKit(context.Background(), root, "M01", candidate, "", true, true, baseline); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(roadmap)
	if err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("права изменены: %v %v", info, err)
	}
}

// acceptedManualWork готовит штатную ручную попытку с синтетическим источником проверки.
func acceptedManualWork(t *testing.T, root string) string {
	t.Helper()
	work := filepath.Join(root, "plan/batches/M01-attempt-01/request-01")
	kit := filepath.Join(root, "assets/shots/M01")
	_, err := requestsnapshot.PrepareManual(work, requestsnapshot.ManualSpec{Shot: "M01", Provider: "manual", Seconds: 10, Prompt: "Синтетический запрос", Inputs: []requestsnapshot.ManualInput{{Path: filepath.Join(kit, "generation-input-1.png"), Slot: "image", Role: "Опора"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mediarequest.AttachManual(root, work, filepath.Join(kit, "original.mp4"), mediarequest.ManualMeta{Source: "тестовый источник"}); err != nil {
		t.Fatal(err)
	}
	return work
}

// TestAcceptReplaceRejectsChangedRequest включает входы запроса в повторную сверку:
// поздняя правка attempt.json не позволяет заменить ранее принятый комплект.
func TestAcceptReplaceRejectsChangedRequest(t *testing.T) {
	root := acceptedProject(t)
	work := acceptedManualWork(t, root)
	fakeAcceptedMedia(t, func() {
		if err := os.WriteFile(filepath.Join(work, "attempt.json"), []byte("поздняя правка"), 0644); err != nil {
			t.Fatal(err)
		}
	})
	before, err := golden.TreeDigest(filepath.Join(root, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	bounds := [2]toolrt.Int{toolrt.NewInt(0), toolrt.NewInt(240)}
	if _, err := Accept(context.Background(), root, "M01", Options{WorkDir: work, Replace: true, Cut: &bounds, Speed: "1", HoldFirst: toolrt.NewInt(0), HoldLast: toolrt.NewInt(0)}); !errors.Is(err, projectfs.ErrSnapshotChanged) {
		t.Fatalf("ожидался отказ из-за поздней правки запроса, получено %v", err)
	}
	after, err := golden.TreeDigest(filepath.Join(root, "assets"))
	if err != nil || before != after {
		t.Fatalf("принятое изменено: %v", err)
	}
}

// TestAcceptedPublicationKeepsDirectories проверяет реальный сборщик публикации:
// пустые папки и их права архивируются, а в новом комплекте остаётся только дерево кандидата.
func TestAcceptedPublicationKeepsDirectories(t *testing.T) {
	root := acceptedProject(t)
	kit := filepath.Join(root, "assets/shots/M01")
	old := filepath.Join(kit, "пустая-папка")
	if err := os.Mkdir(old, 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(old, 0750); err != nil {
		t.Fatal(err)
	}
	candidate := acceptedCandidate(t, root)
	if err := os.Remove(filepath.Join(candidate, "пустая-папка")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(candidate, "новая-папка"), 0700); err != nil {
		t.Fatal(err)
	}
	lock := projectfs.LockProject(root)
	baseline, err := projectfs.SnapshotProject(root)
	lock.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	archive, err := PublishKit(context.Background(), root, "M01", candidate, "", false, true, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("старая папка осталась: %v", err)
	}
	info, err := os.Stat(filepath.Join(archive, "пустая-папка"))
	if err != nil || info.Mode().Perm() != 0750 {
		t.Fatalf("папка архива изменена: %v %v", info, err)
	}
	info, err = os.Stat(filepath.Join(kit, "новая-папка"))
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("новая папка изменена: %v %v", info, err)
	}
}

// TestAcceptedPublicationReservesArchiveAgain не перезаписывает появившийся во время
// подготовки архив: архивы исключены из общего снимка и требуют собственной конечной сверки.
func TestAcceptedPublicationReservesArchiveAgain(t *testing.T) {
	root := acceptedProject(t)
	candidate := acceptedCandidate(t, root)
	before, err := golden.TreeDigest(filepath.Join(root, "assets/shots"))
	if err != nil {
		t.Fatal(err)
	}
	lock := projectfs.LockProject(root)
	baseline, err := projectfs.SnapshotProject(root)
	lock.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	previous := beforeKitPublication
	t.Cleanup(func() { beforeKitPublication = previous })
	var marker string
	beforeKitPublication = func(project string) error {
		// Готовая копия уже выбрала имя; берём его из вызванного в той же сессии времени.
		marker = filepath.Join(project, "assets/replaced/M01", Now().Format("20060102T150405Z"), "чужой-оригинал.mp4")
		if err := os.MkdirAll(filepath.Dir(marker), 0755); err != nil {
			return err
		}
		return os.WriteFile(marker, []byte("сохранить архив"), 0644)
	}
	// Фиксированное время делает конкуренцию за один путь независимой от границы секунды.
	previousNow := Now
	fixed := Now()
	Now = func() time.Time { return fixed }
	t.Cleanup(func() { Now = previousNow })
	if _, err := PublishKit(context.Background(), root, "M01", candidate, "", false, true, baseline); err == nil {
		t.Fatal("занятый архив перезаписан")
	}
	after, err := golden.TreeDigest(filepath.Join(root, "assets/shots"))
	if err != nil || before != after {
		t.Fatalf("принятое изменено: %v", err)
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "сохранить архив" {
		t.Fatalf("потерян архив: %v", err)
	}
}
