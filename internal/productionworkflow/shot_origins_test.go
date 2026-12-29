package productionworkflow

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"songframe/internal/dynvalue"
	"songframe/internal/jobs"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/shotworkflow"
	"songframe/internal/tools"
)

// continuityReady сохраняет описание и утверждает опору и промпт. Кадр из синтетического
// видео извлекается через менеджер текущего прогона без кодека и внешнего сервиса.
func continuityReady(t *testing.T) (*goldenRun, *Workflow, OwnInput, string) {
	t.Helper()
	run := ownRun(t)
	w := requestWorkflow(t, run)
	w.options.Jobs = run.workflow.options.Jobs
	c, err := ReadContext(run.project, "M02", "")
	if err != nil {
		t.Fatal(err)
	}
	seconds := math.Floor(c.Window) + 1
	w.options.ExtractFrame = func(_ context.Context, video, position, target string, _ int) error {
		data, err := os.ReadFile(video)
		if err != nil {
			return err
		}
		return os.WriteFile(target, append(bytes.Clone(mediatest.BuiltinPNG), data...), 0o600)
	}
	dir := filepath.Join(run.project, "plan/batches/M02-attempt-01")
	input := OwnInput{Project: run.project, Shot: "M02", Stage: "description", Description: "Продолжение предыдущего плана.", RequestSeconds: seconds, Keyframes: ownFrames(1, seconds)}
	input.Keyframes[0].ReferencePaths = []string{rel(run.project, filepath.Join(dir, "continuity/M01-last.png"))}
	if _, err := w.SaveOwn(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	runTool(t, run.project, "shot_workflow", "decide", "--dir", dir, "--verdict", "approve")
	old, err := os.ReadFile(filepath.Join(dir, "continuity/M01-last.png"))
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "frame.png")
	if err := os.WriteFile(source, old, 0o600); err != nil {
		t.Fatal(err)
	}
	runTool(t, run.project, "shot_workflow", "approve", "--dir", dir, "K01", source)
	if _, err := w.SaveOwn(context.Background(), OwnInput{Project: run.project, Shot: "M02", PackageDir: dir, Stage: "prompt", Prompt: "Движение продолжается."}); err != nil {
		t.Fatal(err)
	}
	runTool(t, run.project, "shot_workflow", "decide", "--dir", dir, "--verdict", "approve")
	input.PackageDir = dir
	return run, w, input, dir
}

// replaceContinuityVideo имитирует публикацию нового принятого монтажа тем же владельцем
// файлов: ролик и его дескриптор согласованы, имя остаётся прежним.
func replaceContinuityVideo(t *testing.T, project string) {
	t.Helper()
	publishContinuityVideo(t, project, "video.mp4")
}

func publishContinuityVideo(t *testing.T, project, name string) string {
	t.Helper()
	file := filepath.Join(project, "assets/shots/M01", name)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	data := []byte("новая версия с другим последним кадром")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(project, "assets/shots/M01/manifest.json")
	manifest, err := readJSON(path)
	if err != nil {
		t.Fatal(err)
	}
	video := dynvalue.Get(dynvalue.Get(manifest, "accepted_edit"), "video").(*dynvalue.Object)
	video.Set("path", name)
	video.Set("sha256", digestHex(data))
	if err := writeProjectJSON(path, manifest); err != nil {
		t.Fatal(err)
	}
	return file
}

// Переобрезка оставляет прежнее видео рядом с новым. Оба задания должны
// показать именно новый участок и заметить его замену до применения.
func TestRecutContinuityAttachments(t *testing.T) {
	r := ownRun(t)
	p := r.project
	file := publishContinuityVideo(t, p, "revisions/recut/video.mp4")
	var seen []string
	r.workflow.options.ProbeVideo = func(_ context.Context, input string) (EditProbe, error) {
		if input != file {
			t.Fatalf("выбран другой монтаж %s", input)
		}
		return EditProbe{Seconds: 6}, nil
	}
	r.workflow.options.ExtractFrame = func(_ context.Context, input, _, out string, _ int) error {
		seen = append(seen, input)
		return os.WriteFile(out, mediatest.BuiltinPNG, 0600)
	}
	if _, err := r.workflow.Start(t.Context(), StartInput{Project: p, Shot: "M02", Action: "prepare"}); err != nil {
		t.Fatal(err)
	}
	want := []string{file, file, file, file}
	if !slices.Equal(seen, want) {
		t.Fatalf("кадры описания: %v", seen)
	}
	c, err := ReadContext(p, "M02", "")
	if err != nil {
		t.Fatal(err)
	}
	set, err := shotFrames(p, "M02")
	if err != nil {
		t.Fatal(err)
	}
	seen = nil
	_, _, materials, _ := r.workflow.promptAttachments(t.Context(), c, "M02", set)
	shots, _ := dynvalue.AsArray(materials.Value("acceptedShots"))
	if !slices.Equal(seen, want) || len(shots) != 1 || dynvalue.Get(shots[0], "video") != rel(p, file) {
		t.Fatalf("кадр промпта: %v, %v", seen, shots)
	}
	stored := r.workflow.store.Read(p, "M02")
	if stored == nil {
		t.Fatal("нет задания описания")
	}
	if ok, err := r.workflow.sameSnapshot(p, "M02", stored); err != nil || !ok {
		t.Fatalf("выбранный участок уже устарел: %v", err)
	}
	if err := os.WriteFile(file, []byte("заменили сам участок"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.workflow.sameSnapshot(p, "M02", stored); err != nil || ok {
		t.Fatalf("замена участка не распознана: %v", err)
	}
}

// checkOriginRequest отличает смену видео от отсутствия квитанции. Во втором
// случае открытие остаётся без предупреждений, но новый запрос тоже запрещён.
func checkOriginRequest(t *testing.T, run *goldenRun, w *Workflow, dir string, missing bool) {
	t.Helper()
	before := treeBytes(t, run.project)
	check := production.CheckFrameOrigins(run.project, dir)
	if len(check.Problems)+len(check.Missing) != 1 || (len(check.Missing) == 1) != missing {
		t.Fatalf("причины стыка: %+v", check)
	}
	view, err := w.View(run.project, "M02", dir)
	if err != nil || !slices.Equal(view.Problems, check.Problems) || view.CanContinue != missing ||
		!view.CanRevise || view.ReviseStage == nil || *view.ReviseStage != "description" {
		t.Fatalf("доступность исправления стыка: %+v, %v", view, err)
	}
	if !reflect.DeepEqual(before, treeBytes(t, run.project)) {
		t.Fatal("чтение изменило проект")
	}
	err = rejectedRequest(t, run, w, "M02", dir, nil, 0)
	var refusal *requestOriginsError
	if !errors.As(err, &refusal) || !slices.Equal(refusal.problems, check.Problems) || !slices.Equal(refusal.missing, check.Missing) {
		t.Fatalf("причина запрета запроса: %v", err)
	}
	if err.Error() != strings.Join(append(check.Problems, check.Missing...), " ") || !strings.Contains(err.Error(), "M01") {
		t.Fatalf("не передано объяснение стыка: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "request-01")); !os.IsNotExist(err) {
		t.Fatalf("отказ создал запрос: %v", err)
	}
}

// Изменение реального принятого источника останавливает новый запрос, оставляя описание
// доступным для исправления. Обновление описания сохраняет старую опору в истории и снимает
// зависимое утверждение; приёмка/просмотр готовых материалов не получают этих предупреждений.
func TestContinuityOriginsLifecycle(t *testing.T) {
	run, w, input, dir := continuityReady(t)
	metadataPath := filepath.Join(dir, "continuity", production.FrameOriginsFile)
	metadata, err := readJSON(metadataPath)
	if err != nil {
		t.Fatal(err)
	}
	metadata.(*dynvalue.Object).Set("extra", &dynvalue.Array{Items: []any{}})
	dynvalue.Get(metadata, "frames").(*dynvalue.Object).Value("M01-last.png").(*dynvalue.Object).Set("extra", nil)
	if err := writeProjectJSON(metadataPath, metadata); err != nil {
		t.Fatal(err)
	}
	original := treeBytes(t, dir)
	origin, ok := production.ReadFrameOrigin(dir, "M01-last.png")
	if !ok {
		t.Fatal("происхождение не записано")
	}
	if filepath.IsAbs(origin.SourceVideoPath) {
		t.Fatal("в квитанцию попал абсолютный путь")
	}
	replaceContinuityVideo(t, run.project)
	checkOriginRequest(t, run, w, dir, false)
	// Явная доработка заменяет производный кадр, снимает утверждение и удерживает старые байты.
	if _, err := w.SaveOwn(context.Background(), input); err != nil {
		t.Fatalf("доработка заблокирована: %v", err)
	}
	preserved, err := readJSON(metadataPath)
	if err != nil {
		t.Fatal(err)
	}
	if extra, ok := dynvalue.Get(preserved, "extra").(*dynvalue.Array); !ok || len(extra.Items) != 0 {
		t.Fatal("расширение корня квитанции потеряно")
	}
	record := dynvalue.Get(preserved, "frames").(*dynvalue.Object).Value("M01-last.png").(*dynvalue.Object)
	if !record.Has("extra") || record.Value("extra") != nil {
		t.Fatal("расширение строки квитанции потеряно")
	}
	updated, ok := production.ReadFrameOrigin(dir, "M01-last.png")
	if !ok || updated.SourceVideoSHA256 == origin.SourceVideoSHA256 {
		t.Fatal("версия источника не обновлена")
	}
	current, err := ReadContext(run.project, "M02", dir)
	if err != nil {
		t.Fatal(err)
	}
	if dynvalue.Get(keyframes(current.Workflow)[0], "approved") != false {
		t.Fatal("новая версия удержала старое утверждение")
	}
	variants, err := shotworkflow.FrameVariants(dir, "K01")
	if err != nil || len(variants) != 1 {
		t.Fatalf("история: %v %v", variants, err)
	}
	if data, err := os.ReadFile(variants[0].ImagePath); err != nil || !bytes.Equal(data, original["frames/K01.png"]) {
		t.Fatalf("прежняя опора потеряна: %v", err)
	}
	if problems := production.CheckFrameOrigins(run.project, dir); len(problems.Problems)+len(problems.Missing) != 0 {
		t.Fatalf("доработка не сняла проблему: %+v", problems)
	}
}

// Без квитанции старая попытка молчит при открытии и не меняет дерево. Только подготовка
// нового запроса требует явного описания; уже принятый материал не получает предупреждений.
func TestContinuityOriginsLegacyAndAccepted(t *testing.T) {
	run, w, _, dir := continuityReady(t)
	if err := os.Remove(filepath.Join(dir, "continuity", production.FrameOriginsFile)); err != nil {
		t.Fatal(err)
	}
	checkOriginRequest(t, run, w, dir, true)
	workflow, err := packageDocument(dir, textWorkflowMissing)
	if err != nil {
		t.Fatal(err)
	}
	workflow.Set("stage", "accepted")
	if err := writeProjectJSON(filepath.Join(dir, "workflow.json"), workflow); err != nil {
		t.Fatal(err)
	}
	if check := production.CheckFrameOrigins(run.project, dir); len(check.Problems)+len(check.Missing) != 0 {
		t.Fatalf("готовый материал получил предупреждение: %+v", check)
	}
}

// Источник изменён подставным извлекателем посреди подготовки: публикация отклоняется,
// готовый пакет сохраняется. Отказ после записи PNG и квитанции откатывает оба вместе.
func TestContinuityOriginsPublicationRefusals(t *testing.T) {
	for _, during := range []bool{false, true} {
		t.Run(map[bool]string{true: "источник", false: "после публикации"}[during], func(t *testing.T) {
			run, w, input, dir := continuityReady(t)
			before := treeBytes(t, dir)
			if during {
				original := w.options.ExtractFrame
				w.options.ExtractFrame = func(ctx context.Context, video, position, target string, side int) error {
					if err := original(ctx, video, position, target, side); err != nil {
						return err
					}
					replaceContinuityVideo(t, run.project)
					return nil
				}
			} else {
				replaceContinuityVideo(t, run.project)
				original := w.options.Run
				w.options.Run = func(ctx context.Context, project, name string, args []string) (tools.Result, error) {
					if name == "shot_workflow" && len(args) > 0 && args[0] == "ask" {
						return tools.Result{}, errors.New("Подставной отказ после квитанции")
					}
					return original(ctx, project, name, args)
				}
			}
			if _, err := w.SaveOwn(context.Background(), input); err == nil {
				t.Fatal("ожидался отказ")
			}
			if !reflect.DeepEqual(before, treeBytes(t, dir)) {
				t.Fatal("отказ изменил прежние PNG, квитанцию или опору")
			}
		})
	}
}

// Источник может измениться после подготовки, пока вопрос об отправке ещё открыт.
// Доработка описания заменяет вопрос, сохраняя прежний неизменяемый запрос без отправки.
func TestContinuityOriginsPreparedRequestRecovery(t *testing.T) {
	run, w, input, dir := continuityReady(t)
	if _, err := w.PrepareRequest(context.Background(), run.project, "M02", dir, nil); err != nil {
		t.Fatalf("актуальный кадр не прошёл: %v", err)
	}
	requestBefore := treeBytes(t, filepath.Join(dir, "request-01"))
	replaceContinuityVideo(t, run.project)
	view, err := w.View(run.project, "M02", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !view.CanRevise || view.ReviseStage == nil || *view.ReviseStage != "description" {
		t.Fatal("вопрос запроса закрыл доработку описания")
	}
	if _, err := w.SaveOwn(context.Background(), input); err != nil {
		t.Fatalf("доработка при вопросе об отправке: %v", err)
	}
	if !reflect.DeepEqual(requestBefore, treeBytes(t, filepath.Join(dir, "request-01"))) {
		t.Fatal("прежний запрос переписан")
	}
}

// Повтор переносит исходное происхождение, не приписывая старому PNG нынешнее видео.
// Старый оплаченный пакет остаётся пригодным для просмотра, а новый показывает проблему.
func TestContinuityOriginsRetryPreservesVersion(t *testing.T) {
	run, w, _, dir := continuityReady(t)
	origin, ok := production.ReadFrameOrigin(dir, "M01-last.png")
	if !ok {
		t.Fatal("нет происхождения")
	}
	workflow, err := packageDocument(dir, textWorkflowMissing)
	if err != nil {
		t.Fatal(err)
	}
	workflow.Set("stage", "downloaded")
	if err := writeProjectJSON(filepath.Join(dir, "workflow.json"), workflow); err != nil {
		t.Fatal(err)
	}
	replaceContinuityVideo(t, run.project)
	before := treeBytes(t, dir)
	paid, err := w.View(run.project, "M02", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(paid.Problems) != 0 {
		t.Fatalf("полученный материал заблокирован: %v", paid.Problems)
	}
	pkg, err := production.ReadPackage(run.project, dir)
	if err != nil || pkg == nil || len(pkg.Problems) != 0 {
		t.Fatalf("просмотр оплаченного: %+v %v", pkg, err)
	}
	view, err := w.RetryWithFrames(context.Background(), run.project, "M02", dir)
	if err != nil {
		t.Fatal(err)
	}
	// retry отдаёт вид ещё внутри своей busy-границы; перечитываем после выхода операции.
	view, err = w.View(run.project, "M02", *view.PackageDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Problems) != 1 || view.CanContinue || !view.CanRevise {
		t.Fatalf("повтор забыл источник: %+v", view)
	}
	next, ok := production.ReadFrameOrigin(*view.PackageDir, "M01-last.png")
	if !ok || origin != next {
		t.Fatal("повтор подменил происхождение")
	}
	if !reflect.DeepEqual(before, treeBytes(t, dir)) {
		t.Fatal("повтор изменил оплаченный пакет")
	}
}

// Остановка до публикации оставляет прежнюю попытку. Остановка после завершения
// сохраняет новый кадр и его квитанцию вместе с успешным итогом.
func TestContinuityOriginsCancellationKeepsFiles(t *testing.T) {
	for _, mode := range []string{"отмена вызова", "выход до публикации", "выход после завершения"} {
		t.Run(mode, func(t *testing.T) {
			run, w, input, dir := continuityReady(t)
			before := treeBytes(t, dir)
			replaceContinuityVideo(t, run.project)
			manager := w.options.Jobs
			previousJobs := len(manager.List())
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			stopBeforePublication := mode != "выход после завершения"
			if stopBeforePublication {
				extracted := make(chan struct{})
				original := w.options.ExtractFrame
				w.options.ExtractFrame = func(ctx context.Context, video, position, target string, side int) error {
					if err := original(ctx, video, position, target, side); err != nil {
						return err
					}
					// Кадр уже есть во временной папке. Возвращаем его вызывающему
					// после получения сигнала остановки самим заданием.
					close(extracted)
					select {
					case <-ctx.Done():
						return nil
					case <-time.After(5 * time.Second):
						return errors.New("остановка не дошла до задания")
					}
				}
				result := make(chan error, 1)
				go func() {
					_, err := w.SaveOwn(ctx, input)
					result <- err
				}()
				select {
				case <-extracted:
				case err := <-result:
					t.Fatalf("сохранение завершилось до контрольной точки извлечения: %v", err)
				}
				if mode == "отмена вызова" {
					cancel()
				} else if err := manager.Shutdown(context.Background(), ""); err != nil {
					t.Fatal(err)
				}
				if err := <-result; !errors.Is(err, context.Canceled) {
					t.Fatalf("сохранение не вернуло отмену: %v", err)
				}
				if !reflect.DeepEqual(before, treeBytes(t, dir)) {
					t.Fatal("остановка изменила прежний пакет, включая PNG и квитанцию")
				}
			} else if _, err := w.SaveOwn(ctx, input); err != nil {
				t.Fatal(err)
			}

			list := manager.List()
			if len(list) != previousJobs+1 || len(list[0].Steps) != 1 || list[0].Steps[0].Tool != "description_frames" {
				t.Fatalf("ожидалось одно новое задание подготовки кадров: %+v", list)
			}
			job := list[0]
			if stopBeforePublication {
				if job.Status != jobs.StatusFailed || job.Steps[0].Status != jobs.StepFailed || job.Error == nil || *job.Error != jobs.StoppedMessage {
					t.Fatalf("неверный итог остановленного задания: %+v", job)
				}
				return
			}
			if job.Status != jobs.StatusDone || job.Steps[0].Status != jobs.StepDone || job.Error != nil {
				t.Fatalf("неверный итог завершённого задания: %+v", job)
			}
			published := treeBytes(t, dir)
			if err := manager.Shutdown(context.Background(), ""); err != nil {
				t.Fatal(err)
			}
			final, ok := manager.Get(job.ID)
			if !ok || !reflect.DeepEqual(job, final) || !reflect.DeepEqual(published, treeBytes(t, dir)) {
				t.Fatal("выход изменил итог либо файлы завершённого задания")
			}
			const videoPath = "assets/shots/M01/video.mp4"
			video, err := os.ReadFile(filepath.Join(run.project, videoPath))
			if err != nil {
				t.Fatal(err)
			}
			want := append(bytes.Clone(mediatest.BuiltinPNG), video...)
			if frame := published["continuity/M01-last.png"]; bytes.Equal(frame, before["continuity/M01-last.png"]) || !bytes.Equal(frame, want) {
				t.Fatal("успешный итог не соответствует новому PNG")
			}
			origin, ok := production.ReadFrameOrigin(dir, "M01-last.png")
			if !ok || origin != (production.FrameOrigin{
				Shot: "M01", Position: "last", SourceVideoPath: videoPath, SourceVideoSHA256: digestHex(video), FrameSHA256: digestHex(want),
			}) {
				t.Fatal("квитанция не соответствует новому PNG и принятому видео")
			}
		})
	}
}
