package productionworkflow

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/jobs"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/providers/kling"
	"songframe/internal/regenerateshot"
	"songframe/internal/toolrt"
)

// Режим правки берёт пропорции из исходника. Оба вида видео сохраняют свой участок.
func TestRepeatEditSegment(t *testing.T) {
	for _, aspect := range []string{"16:9", "auto"} {
		t.Run(aspect, func(t *testing.T) {
			run := ownRun(t)
			if aspect == "auto" {
				p := filepath.Join(run.project, "plan/project.json")
				b, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(p, bytes.Replace(b, []byte("16:9"), []byte("auto"), 1), 0644); err != nil {
					t.Fatal(err)
				}
			}
			w := editWorkflow(t, run)
			w.options.Decide = production.New(production.Options{Jobs: w.options.Jobs}).DecideOpen
			dir := ""
			if aspect == "auto" {
				dir = editAttempt(t, run, w)
			} else {
				editKit(t, run, "M02")
				image := editPNG(t, run, "source/props/bus.png", "bus")
				view, err := w.CreateEdit(t.Context(), EditInput{Project: run.project, Shot: "M02", Video: editAccepted, Start: 2, End: 8, Request: "Заменить фургон автобусом.", Images: []EditImage{{Path: image}}})
				if err != nil {
					t.Fatal(err)
				}
				dir = *view.PackageDir
			}
			_, err := w.SaveOwn(t.Context(), OwnInput{Project: run.project, Shot: "M02", PackageDir: dir, Stage: "prompt", Prompt: "Keep [#V01], replace the van with [#R01].", Approve: true})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.PrepareRequest(t.Context(), run.project, "M02", dir, nil); err != nil {
				t.Fatal(err)
			}
			a, err := production.ReadPackage(run.project, dir)
			if err != nil || a.Edit == nil || a.Edit.StartSeconds != 2 || a.Edit.EndSeconds != 8 {
				t.Fatal("нет участка", err)
			}
			m := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
			s := production.New(production.Options{Jobs: m})
			j, err := s.Regenerate(run.project, "M02", "")
			if err != nil {
				t.Fatal(err)
			}
			done, err := m.Wait(t.Context(), j.ID)
			if err != nil || done.Status != jobs.StatusDone {
				t.Fatal(err, done.Log)
			}
			b, err := production.ReadPackage(run.project, filepath.Join(filepath.Dir(dir), "M02-attempt-02"))
			if err != nil || b == nil || b.Request == nil || b.Pending() == nil {
				t.Fatal("нет повтора", err)
			}
			x, err := os.ReadFile(a.Request.Inputs[0].ImagePath)
			if err != nil {
				t.Fatal(err)
			}
			y, err := os.ReadFile(b.Request.Inputs[0].ImagePath)
			if err != nil || !bytes.Equal(x, y) {
				t.Fatal("вход изменён", err)
			}
			if _, err = s.Quote(run.project, b.Dir, *b.Request.SHA256, b.DecisionToken); err != nil {
				t.Fatal(err)
			}
			if b.Edit == nil || b.Edit.StartSeconds != 2 || b.Edit.EndSeconds != 8 || b.Edit.Seconds != 6 {
				t.Error("видео совпало, в данных подтверждения повтора нет участка 2–8 с")
			}
		})
	}
}

// Перенос и повтор не должны приписывать старому кадру новую версию принятого видео.
func TestOrderOriginAfterMoveOrRepeat(t *testing.T) {
	for _, route := range []string{"direct", "queue", "old-queue", "repeat", "repeat-first", "fresh-queue", "fresh-repeat", "repeat-twice"} {
		t.Run(route, func(t *testing.T) {
			ctx := t.Context()
			run, w, _, dir := continuityReady(t)
			if _, err := w.PrepareRequest(ctx, run.project, "M02", dir, nil); err != nil {
				t.Fatal(err)
			}
			fake, err := mediatest.New(t.TempDir(), nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(fake.Register())
			m := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
			s := production.New(production.Options{Jobs: m})
			read := func() *production.PackageView {
				v, err := production.ReadPackage(run.project, dir)
				if err != nil || v == nil || v.Request == nil {
					t.Fatal("нет запроса", err)
				}
				return v
			}
			if strings.HasSuffix(route, "queue") {
				// До исправления очередь сохраняла буквальный путь рабочей папки.
				legacy, err := os.ReadFile(filepath.Join(dir, "keyframe-prompts.json"))
				if err != nil {
					t.Fatal(err)
				}
				if err = s.Decide(run.project, dir, "park", "", read().DecisionToken, ""); err != nil {
					t.Fatal(err)
				}
				if err = s.Park(run.project, dir); err != nil {
					t.Fatal(err)
				}
				dir = filepath.Join(run.project, "plan/awaiting/M02")
				plan := filepath.Join(dir, "keyframe-prompts.json")
				current, err := os.ReadFile(plan)
				if err != nil || !bytes.Contains(current, []byte("plan/awaiting/M02/continuity/M01-last.png")) {
					t.Fatal("не перенесён путь кадра", err)
				}
				if route == "old-queue" {
					if err := os.WriteFile(plan, legacy, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			if !strings.HasPrefix(route, "fresh-") && route != "repeat-first" {
				replaceContinuityVideo(t, run.project)
			}
			if strings.Contains(route, "repeat") {
				j, err := s.Regenerate(run.project, "M02", "")
				if err != nil {
					t.Fatal(err)
				}
				if done, err := m.Wait(ctx, j.ID); err != nil || done.Status != jobs.StatusDone {
					t.Fatal(err, done.Log)
				}
				dir = filepath.Join(filepath.Dir(dir), "M02-attempt-02")
				if route == "repeat-twice" {
					j, err := s.Regenerate(run.project, "M02", "")
					if err != nil {
						t.Fatal(err)
					}
					if done, err := m.Wait(ctx, j.ID); err != nil || done.Status != jobs.StatusDone {
						t.Fatal(err, done.Log)
					}
					dir = filepath.Join(filepath.Dir(dir), "M02-attempt-03")
				}
			}
			if route == "repeat-first" {
				replaceContinuityVideo(t, run.project)
			}
			v := read()
			q, err := s.Quote(run.project, dir, *v.Request.SHA256, v.DecisionToken)
			if err != nil {
				if strings.HasPrefix(route, "fresh-") || !strings.Contains(err.Error(), "M01") || len(production.CheckFrameOrigins(run.project, dir).Problems) != 1 {
					t.Fatal(err)
				}
				return
			}
			consent := ""
			if q.Credits == nil {
				consent = q.Token
			}
			j, err := s.Submit(run.project, dir, *v.Request.SHA256, v.DecisionToken, q.Token, consent)
			if err != nil {
				t.Fatal(err)
			}
			done, err := m.Wait(ctx, j.ID)
			if err != nil || done.Status != jobs.StatusDone {
				t.Fatal(err, done.Log)
			}
			calls := len(fake.Calls("submit"))
			if !strings.HasPrefix(route, "fresh-") || calls != 1 {
				t.Error("сверка версии исходного видео перед оплатой")
			}
		})
	}
}

// approvedVideoPlan готовит собственное описание и промпт с утверждёнными PNG
// высотой 900 пикселей для проверки формата первого кадра реальным адаптером.
func approvedVideoPlan(t *testing.T, run *goldenRun, w *Workflow, width, frames int, prompt string) string {
	t.Helper()
	w.options.Jobs = run.workflow.options.Jobs
	w.options.Decide = production.New(production.Options{Jobs: w.options.Jobs}).DecideOpen
	ctx := t.Context()
	plan := ownFrames(frames, 9)
	_, err := w.SaveOwn(ctx, OwnInput{Project: run.project, Shot: "M01", Stage: "description", Description: "Плакат на стене.", RequestSeconds: 9, Keyframes: plan, Approve: true})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(run.project, "plan/batches/M01-attempt-01")
	for _, frame := range plan {
		f, err := os.CreateTemp(t.TempDir(), "*.png")
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, width, 900))); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
		runTool(t, run.project, "shot_workflow", "approve", "--dir", dir, frame.ID, f.Name())
	}
	_, err = w.SaveOwn(ctx, OwnInput{Project: run.project, Shot: "M01", PackageDir: dir, Stage: "prompt", Prompt: prompt, Approve: true})
	if err != nil {
		t.Fatal(err)
	}

	return dir
}

// Модель без аргумента пропорций по-прежнему получает фактическое изображение.
func TestOrderFirstFrameRatio(t *testing.T) {
	for _, width := range []int{1600, 1200} {
		t.Run(map[int]string{1600: "16x9", 1200: "4x3"}[width], func(t *testing.T) {
			run := ownRun(t)
			w := requestWorkflow(t, run)
			paid, _ := w.options.VideoMedia(mediatest.ID)
			paid.Paid.Rules.FrameDefined = kling.RequestRules().FrameDefined
			const prompt = "Камера держит [плакат](убрать красный логотип)."
			dir := approvedVideoPlan(t, run, w, width, 2, prompt)
			_, err := w.PrepareRequest(t.Context(), run.project, "M01", dir, nil)
			if err != nil {
				if width == 1600 || !strings.Contains(err.Error(), "Начальный кадр") {
					t.Fatal(err)
				}
				return
			}
			v, err := production.ReadPackage(run.project, dir)
			if err != nil || v.Pending() == nil || v.Request.PromptText == nil || !strings.Contains(*v.Request.PromptText, prompt) {
				t.Fatal("нет запроса с исходным текстом", err)
			}
			if width == 1200 {
				t.Error("первая опора 4:3 прошла для проекта 16:9")
			}
		})
	}
}

// Снимок комплекта задаётся независимо от приёмки. Старая версия содержит
// роль и копию вырезанного входа, но по ней нельзя восстановить границы.
func TestRepeatEditFromKit(t *testing.T) {
	run := ownRun(t)
	editWorkflow(t, run)
	editKit(t, run, "M02")
	kit := filepath.Join(run.project, "assets/shots/M02")
	input := filepath.Join(kit, "generation-input-1.mp4")
	prompt := filepath.Join(kit, "generation-prompt.txt")
	data := []byte("исходный участок")
	if err := os.WriteFile(input, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prompt, []byte("Замена предмета."), 0600); err != nil {
		t.Fatal(err)
	}
	value, err := toolrt.LoadsJSON(`{"schema_version":1,"path_base":"asset_directory","provider":"test","command":"edit_video","model":"test-edit","parameters":{"aspect_ratio":"auto","duration":6,"resolution":"1080p"},"outputs":1,"prompt":"generation-prompt.txt","inputs":[{"path":"generation-input-1.mp4","role":"Исходное видео правки","slot":"video_1"}],"edit":{"start_seconds":2,"end_seconds":8,"seconds":6,"path":"generation-input-1.mp4","from":"asset","video":"original"}}`)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := value.(*toolrt.Dict)
	snapshot.Set("prompt_sha256", digestHex([]byte("Замена предмета.")))
	snapshot.Value("inputs").([]any)[0].(*toolrt.Dict).Set("sha256", digestHex(data))
	snapshot.Value("edit").(*toolrt.Dict).Set("sha256", digestHex(data))
	for _, version := range []string{"new", "legacy"} {
		if version == "legacy" {
			snapshot.Delete("edit")
		}
		if err := toolrt.WriteJSONAtomic(filepath.Join(kit, "generation-request.json"), snapshot); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(run.project, "plan/batches/M02-"+version)
		if _, err := regenerateshot.Regenerate(t.Context(), run.project, "M02", regenerateshot.Options{Source: "asset", WorkDir: dir, PrepareOnly: true}); err != nil {
			t.Fatal(err)
		}
		view, err := production.ReadPackage(run.project, dir)
		if err != nil || view == nil || view.Pending() == nil {
			t.Fatal("повтор не дошёл до подтверждения", err)
		}
		if version == "legacy" && view.Edit != nil {
			t.Fatal("старому запросу приписаны границы")
		}
		if version == "new" && (view.Edit == nil || view.Edit.StartSeconds != 2 || view.Edit.EndSeconds != 8 || view.Edit.Path == nil) {
			t.Fatal("нет участка")
		}
	}
}
