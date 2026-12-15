package applymontage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"songframe/internal/assetpackage"
	"songframe/internal/mediacmd"
	"songframe/internal/projectfs"
	"songframe/internal/toolrt"
)

// publicationMedia подменяет обе программы исполнителями только синтетических байтов.
// Настоящие FFmpeg/ffprobe не ищутся и не запускаются даже при подготовке проекта.
func publicationMedia(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("подставные POSIX-исполнители требуют /bin/sh")
	}
	directory := t.TempDir()
	ffmpeg, ffprobe := filepath.Join(directory, "encode"), filepath.Join(directory, "probe")
	scripts := map[string]string{
		ffmpeg: `#!/bin/sh
if [ "$1" = "-version" ]; then printf 'ffmpeg synthetic-publication\n'; exit 0; fi
frames=0
previous=
for arg do
  if [ "$previous" = "-frames:v" ]; then frames="$arg"; fi
  previous="$arg"
  target="$arg"
done
if [ "$target" = "-" ]; then dd if=/dev/zero bs=32000 count=30 2>/dev/null; exit; fi
if [ "$frames" = 0 ]; then printf 'synthetic preview' > "$target"; exit; fi
printf '{"streams":[{"codec_type":"video","width":1920,"height":1080,"r_frame_rate":"30/1","avg_frame_rate":"30/1","duration":"30","nb_frames":"%s"}],"format":{"duration":"30"}}' "$frames" > "$target"
`,
		ffprobe: `#!/bin/sh
for target do :; done
case "$target" in
  */revisions/*/video.mp4) cat "$target" ;;
  *.mp3) printf '{"streams":[{"codec_type":"audio","duration":"30"}],"format":{"duration":"30"}}' ;;
  *) printf '{"streams":[{"codec_type":"video","width":1920,"height":1080,"r_frame_rate":"30/1","avg_frame_rate":"30/1","duration":"30","nb_frames":"900"}],"format":{"duration":"30"}}' ;;
esac
`,
	}
	for path, script := range scripts {
		if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	previous := mediacmd.Programs
	mediacmd.Programs = func() (string, string) { return ffmpeg, ffprobe }
	t.Cleanup(func() { mediacmd.Programs = previous })
}

// publicationProject копирует только синтетический образец; медиапроцессы уже подменены.
func publicationProject(t *testing.T) string {
	t.Helper()
	publicationMedia(t)
	root := filepath.Join(t.TempDir(), "project")
	copyDir(t, baseProject(t, "checks-base"), root)
	return root
}

// publicationWait — ограниченный барьер теста, чтобы ошибка блокировки завершалась
// понятным сообщением, а не зависанием всего пакета.
func publicationWait(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatal("не достигнут барьер публикации")
	}
}

// checkSnapshotRefusal отличает смену проекта во время рендера от отказа
// до рендера по уже устаревшему снимку сценария в самом черновике.
func checkSnapshotRefusal(t *testing.T, result *toolrt.Dict, err error) {
	t.Helper()
	if result != nil || !errors.Is(err, projectfs.ErrSnapshotChanged) {
		t.Fatalf("ожидался отказ из-за изменения проекта: %v, %v", result, err)
	}
	if err.Error() != projectfs.ErrSnapshotChanged.Error() || strings.TrimSpace(err.Error()) == "" {
		t.Fatal("потеряно объяснение смены снимка")
	}
}

// TestPublicationConcurrentMontagesKeepOneRevision запускает обе подготовки до публикации:
// второй монтаж обязан отказаться по общему снимку, не смешав комплекты первого.
func TestPublicationConcurrentMontagesKeepOneRevision(t *testing.T) {
	root := publicationProject(t)
	before := projectFiles(t, root)
	first := makeDraft(t, root, interval{"M01", 0, 240}, interval{"M02", 0, 120})
	second := makeDraft(t, root, interval{"M01", 5, 245}, interval{"M02", 5, 125})
	ids := []string{strings.Repeat("a", 32), strings.Repeat("b", 32)}
	var index atomic.Int32
	previousID := NewID
	NewID = func() string { return ids[index.Add(1)-1] }
	t.Cleanup(func() { NewID = previousID })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	firstRendering, secondRendering := make(chan struct{}), make(chan struct{})
	firstPublishing, releaseFirst := make(chan struct{}), make(chan struct{})
	secondRendered, secondPublishing := make(chan struct{}), make(chan struct{})
	var firstOnce, secondOnce, renderedOnce sync.Once
	var renders atomic.Int32
	previousRender := renderEditHook
	renderEditHook = func(ctx context.Context, source, filter string, frames toolrt.Int, target string, fps int64) error {
		renders.Add(1)
		if strings.Contains(filepath.ToSlash(target), History+"/"+ids[0]+"/") {
			firstOnce.Do(func() { close(firstRendering) })
			select {
			case <-secondRendering:
			case <-ctx.Done():
				return ctx.Err()
			}
		} else {
			secondOnce.Do(func() { close(secondRendering) })
			select {
			case <-firstPublishing:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		err := RenderEdit(ctx, source, filter, frames, target, fps)
		if strings.Contains(filepath.ToSlash(target), History+"/"+ids[1]+"/") && strings.Contains(filepath.ToSlash(target), "/M02/") {
			renderedOnce.Do(func() { close(secondRendered) })
		}
		return err
	}
	t.Cleanup(func() { renderEditHook = previousRender })
	var firstPublishOnce, secondPublishOnce sync.Once
	previousPublish := publishFileHook
	publishFileHook = func(source, target string) error {
		if strings.Contains(filepath.ToSlash(source), History+"/"+ids[0]+"/") {
			firstPublishOnce.Do(func() {
				// Барьер стоит до первой замены: без общего замка второй монтаж
				// успел бы пройти собственную проверку и начать ту же публикацию.
				close(firstPublishing)
				select {
				case <-releaseFirst:
				case <-ctx.Done():
				}
			})
		} else {
			secondPublishOnce.Do(func() { close(secondPublishing) })
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return PublishFile(source, target)
	}
	t.Cleanup(func() { publishFileHook = previousPublish })
	var workers sync.WaitGroup
	t.Cleanup(workers.Wait)
	var firstResult, secondResult *toolrt.Dict
	firstError, secondError := make(chan error, 1), make(chan error, 1)
	workers.Add(1)
	go func() {
		defer workers.Done()
		var err error
		firstResult, err = Apply(ctx, first, root, false)
		firstError <- err
	}()
	publicationWait(t, firstRendering)
	workers.Add(1)
	go func() {
		defer workers.Done()
		var err error
		secondResult, err = Apply(ctx, second, root, false)
		secondError <- err
	}()
	publicationWait(t, firstPublishing)
	publicationWait(t, secondRendered)
	interleaved := false
	select {
	case <-secondPublishing:
		interleaved = true
	case <-time.After(100 * time.Millisecond):
	}
	close(releaseFirst)
	firstErr := <-firstError
	secondErr := <-secondError
	if interleaved {
		t.Fatalf("второй монтаж начал замену файлов до завершения первой публикации; результаты: %v, %v", firstErr, secondErr)
	}
	if firstErr != nil || firstResult == nil || firstResult.Value("revision") != ids[0] || firstResult.Value("status") != "applied" {
		t.Fatalf("первая публикация: %v, %v", firstResult, firstErr)
	}
	checkSnapshotRefusal(t, secondResult, secondErr)
	select {
	case <-secondPublishing:
		t.Fatal("второй монтаж попытался заменить файл после первой публикации")
	default:
	}
	if renders.Load() != 4 {
		t.Fatalf("ожидался один рендер каждого из двух планов в каждой подготовке, всего вызовов %d", renders.Load())
	}
	for i, state := range []string{"committed", "failed"} {
		dir := join(root, History+"/"+ids[i])
		journal, err := toolrt.LoadJSONFile(filepath.Join(dir, "journal.json"))
		if err != nil || journal.(*toolrt.Dict).Value("state") != state || toolrt.Exists(filepath.Join(dir, "staging")) {
			t.Fatalf("ожидался журнал %s без рабочей копии: %v", state, err)
		}
	}
	if toolrt.Exists(join(root, History+"/"+ids[1]+"/before")) {
		t.Fatal("устаревший монтаж дошёл до резервирования")
	}
	// При неизменных стыках реестр, оригиналы и соседние планы должны сохраниться.
	// Два манифеста заменены первой публикацией, их прежние байты лежат в ревизиях.
	after := projectFiles(t, root)
	for _, shot := range []string{"M01", "M02"} {
		base := "assets/shots/" + shot + "/"
		revisionDir := base + "revisions/" + ids[0] + "/"
		saved, err := os.ReadFile(join(root, revisionDir+"previous-manifest.json"))
		if err != nil || string(saved) != string(before[base+"manifest.json"]) {
			t.Fatalf("не сохранён прежний манифест %s: %v", shot, err)
		}
		if !toolrt.IsFile(join(root, revisionDir+"video.mp4")) || toolrt.Exists(join(root, base+"revisions/"+ids[1])) {
			t.Fatalf("неверный состав ревизий %s", shot)
		}
		delete(before, base+"manifest.json")
		delete(after, base+"manifest.json")
		value, err := assetpackage.ValidatePackage(join(root, base+"manifest.json"), shot, root)
		if err != nil {
			t.Fatal(err)
		}
		edit := value.Value("accepted_edit").(*toolrt.Dict)
		revision := edit.Value("montage_revision").(*toolrt.Dict).Value("id")
		if revision != ids[0] {
			t.Fatalf("план %s принадлежит другой публикации: %v", shot, revision)
		}
	}
	sameFiles(t, before, after)
}

// TestPublicationRecoveryWaitsForLiveMontage удерживает публикацию после первой замены.
// Recover ждёт её завершения и затем видит committed вместо отката живого задания.
func TestPublicationRecoveryWaitsForLiveMontage(t *testing.T) {
	root := publicationProject(t)
	draft := makeDraft(t, root, interval{"M01", 0, 240}, interval{"M02", 0, 120})
	publishing, release, recoveryStarted := make(chan struct{}), make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var once sync.Once
	previous := publishFileHook
	publishFileHook = func(source, target string) error {
		if err := PublishFile(source, target); err != nil {
			return err
		}
		once.Do(func() {
			close(publishing)
			select {
			case <-release:
			case <-ctx.Done():
			}
		})
		return ctx.Err()
	}
	t.Cleanup(func() { publishFileHook = previous })
	var workers sync.WaitGroup
	t.Cleanup(workers.Wait)
	applied, recovered := make(chan error, 1), make(chan error, 1)
	workers.Add(1)
	go func() {
		defer workers.Done()
		_, err := Apply(ctx, draft, root, false)
		applied <- err
	}()
	publicationWait(t, publishing)
	workers.Add(1)
	go func() {
		defer workers.Done()
		close(recoveryStarted)
		recovered <- Recover(root)
	}()
	publicationWait(t, recoveryStarted)
	select {
	case err := <-recovered:
		close(release)
		t.Fatalf("восстановление прошло сквозь живую публикацию: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-applied; err != nil {
		t.Fatal(err)
	}
	if err := <-recovered; err != nil {
		t.Fatal(err)
	}
	paths := toolrt.Glob(filepath.Join(root, filepath.FromSlash(History)), "*/journal.json")
	if len(paths) != 1 {
		t.Fatalf("число журналов: %d", len(paths))
	}
	journal, err := toolrt.LoadJSONFile(paths[0])
	if err != nil || journal.(*toolrt.Dict).Value("state") != "committed" {
		t.Fatalf("восстановление откатило завершённый монтаж: %v, %v", journal, err)
	}
}
