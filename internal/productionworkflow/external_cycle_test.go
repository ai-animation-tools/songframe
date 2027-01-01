package productionworkflow

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"songframe/internal/jobs"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// Внешний файл можно переместить сразу после выбора участка. Обрыв скачивания
// после списания воспроизводит повторное открытие и получение по номеру заказа.
func TestExternalVideoCycle(t *testing.T) {
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip("Не установлен " + name)
		}
	}
	for _, direction := range []string{"", "motion_direction"} {
		t.Run("external_"+direction, func(t *testing.T) {
			ctx := t.Context()
			run := ownRun(t)
			root := run.project
			for _, name := range []string{"assets/shots/M02", "plan/production-status.json"} {
				if err := os.Rename(filepath.Join(root, name), filepath.Join(t.TempDir(), filepath.Base(name))); err != nil {
					t.Fatal(err)
				}
			}
			fake, err := mediatest.New(t.TempDir(), nil)
			if err != nil {
				t.Fatal(err)
			}
			w := editWorkflow(t, run)
			w.options.ProbeVideo = nil
			w.options.CutVideo = nil
			t.Cleanup(mediaadapters.Register(mediatest.ID, editTestRules{refsTestRules{requestRules{fake}}}))
			method, command, model := "replace", "edit_video", "test-edit"
			if direction != "" {
				method, command, model = "motion", "motion_control", "test-motion"
			}
			choices, err := w.ShootingChoices(ctx, root, "M02")
			if err != nil || !slices.ContainsFunc(choices.Options, func(o ShootingOption) bool { return o.Method == method && o.Model == model && o.Unavailable == "" }) {
				t.Fatalf("В прогнозе нет %s: %+v, %v", method, choices, err)
			}
			photo := testSheet(t, 80).Path
			source := filepath.Join(t.TempDir(), "Эталон.mp4")
			if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=green:s=1920x1080:r=24:d=7", "-c:v", "libx264", "-preset", "ultrafast", source).CombinedOutput(); err != nil {
				t.Fatal(err, string(out))
			}
			v, err := w.CreateEdit(ctx, EditInput{Project: root, Shot: "M02", ExternalPath: source, MotionDirection: direction, Start: 1, End: 5, Images: []EditImage{{Path: photo}}, Request: "Герой поднимает руку."})
			if err != nil {
				t.Fatal(err)
			}
			dir := *v.PackageDir
			for _, f := range []string{photo, source} {
				if err := os.Rename(f, f+".moved"); err != nil {
					t.Fatal(err)
				}
			}
			prompt := "Replace the actor in [#V01] with [#R01]."
			if direction != "" {
				prompt = "The actor raises his hand."
			}
			if _, err = w.SaveOwn(ctx, OwnInput{Project: root, Shot: "M02", Stage: "prompt", PackageDir: dir, Prompt: prompt}); err != nil {
				t.Fatal(err)
			}
			decideApprove(t, run, dir)
			if _, err = w.PrepareRequest(ctx, root, "M02", dir, nil); err != nil {
				t.Fatal(err)
			}
			read := func(path string) *production.PackageView {
				t.Helper()
				p, err := production.ReadPackage(root, path)
				if err != nil || p == nil || p.Request == nil || len(p.Request.Inputs) != 2 || p.Edit == nil || p.Edit.From != "external" || p.Edit.MotionDirection != direction || p.Edit.StartSeconds != 1 || p.Edit.EndSeconds != 5 || p.Edit.Seconds != 4 {
					t.Fatal("Потерян способ или участок", path, err)
				}
				if string(p.Request.Command) != `"`+command+`"` || string(p.Request.Model) != `"`+model+`"` {
					t.Fatal("Способ или модель не совпадают с прогнозом", string(p.Request.Command), string(p.Request.Model))
				}
				return p
			}
			load := func(path string) []byte {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			p := read(dir)
			src := load(p.Request.Inputs[0].ImagePath)
			img := load(photo + ".moved")
			video := sheetVideo(t, fake.Dir, photo+".moved", 0)
			if err = fake.Configure(toolcli.Record("submit", toolcli.Record("credits_consumed", toolrt.NewInt(17)), "results", toolcli.Record("video", "video.mp4"), "fetch_errors", []any{toolrt.NewInt(1)})); err != nil {
				t.Fatal(err)
			}
			m := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
			opt := production.Options{Jobs: m}
			s := production.New(opt)
			wait := func(j jobs.Info, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				if done, err := m.Wait(ctx, j.ID); err != nil || done.Status != jobs.StatusDone {
					t.Fatal(err, done.Log)
				}
			}
			q, err := s.Quote(root, dir, *p.Request.SHA256, p.DecisionToken)
			if err != nil {
				t.Fatal(err)
			}
			j, err := s.Submit(root, dir, *p.Request.SHA256, p.DecisionToken, q.Token, q.Token)
			if err != nil {
				t.Fatal(err)
			}
			if done, err := m.Wait(ctx, j.ID); err != nil || done.Status != jobs.StatusFailed || len(fake.Calls("fetch")) != 1 {
				t.Fatal("Не воспроизведён обрыв", err, done.Log)
			}
			s = production.New(opt)
			wait(s.Resume(root, dir))
			p = read(dir)
			if p.Request.CreditsConsumed == nil || *p.Request.CreditsConsumed != 17 {
				t.Fatal("Потеряно списание")
			}
			cleanup, err := production.AcceptCleanupFor(root, "M02", dir)
			if err != nil {
				t.Fatal(err)
			}
			start, end := 0., 4.
			wait(s.Accept(root, "M02", dir, production.AcceptOptions{Mode: "cut", CutStart: &start, CutEnd: &end, ExpectedResultToken: p.ResultToken, ExpectedCleanup: cleanup}))
			start, end = 1, 5
			wait(s.Recut(root, "M02", production.AcceptOptions{Mode: "cut", CutStart: &start, CutEnd: &end}))
			kit, err := production.AcceptedKitFor(root, "M02")
			if err != nil || kit == nil || kit.EditSource == nil || len(kit.Images) != 1 || !bytes.Equal(load(kit.EditSource.Path), src) || !bytes.Equal(load(kit.Images[0].Path), img) || !bytes.Equal(load(filepath.Join(root, "assets/shots/M02/original.mp4")), video) {
				t.Fatal("Комплект не сохранил оригинал и входы", err)
			}
			wait(s.Regenerate(root, "M02", ""))
			repeat := read(filepath.Join(root, "plan/batches/M02-attempt-02"))
			if repeat.Pending() == nil || !bytes.Equal(p.Request.Parameters, repeat.Request.Parameters) || !bytes.Equal(load(repeat.Request.Inputs[0].ImagePath), src) || !bytes.Equal(load(repeat.Request.Inputs[1].ImagePath), img) || len(fake.Calls("submit")) != 1 {
				t.Fatal("Повтор изменил заказ или отправился сам")
			}
		})
	}
}
