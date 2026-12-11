package production_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"songframe/internal/jobs"
	"songframe/internal/mediarequest"
	"songframe/internal/production"
	"songframe/internal/requestsnapshot"
	"songframe/internal/shotworkflow"
	"songframe/internal/tools"
)

// TestReplaceManualJobFailures проверяет границу запуска: ни отказ менеджера,
// ни ошибка исполнителя, ни отмена задания не снимают прежнее видео и сводку.
func TestReplaceManualJobFailures(t *testing.T) {
	for _, mode := range []string{"отказ запуска", "ошибка исполнителя", "отмена задания"} {
		t.Run(mode, func(t *testing.T) {
			e := newEnv(t, "test-video")
			dir := filepath.Join(e.project, "plan", "batches", "M04-attempt-01")
			work := filepath.Join(dir, "request-01")
			e.tool("shot_workflow", "init", "M04", "--dir", dir, "--mode", "shot")
			if _, err := requestsnapshot.PrepareManual(work, requestsnapshot.ManualSpec{Shot: "M04", Provider: "manual", OwnVideo: true}); err != nil {
				t.Fatal(err)
			}
			if err := shotworkflow.StartOwnVideo(dir, "request-01"); err != nil {
				t.Fatal(err)
			}
			video := filepath.Join(t.TempDir(), "own.mp4")
			if err := os.WriteFile(video, []byte("\x00\x00\x00\x18ftypisomпрежнее видео"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := mediarequest.AttachManual(e.project, work, video, mediarequest.ManualMeta{Source: "Старый источник", Note: "Не терять"}); err != nil {
				t.Fatal(err)
			}
			e.tool("shot_workflow", "set-stage", "--dir", dir, "submitted")
			e.tool("shot_workflow", "set-stage", "--dir", dir, "downloaded")
			e.tool("shot_workflow", "ask", "--dir", dir, "--stage", "downloaded")
			preview := filepath.Join(dir, "preview", "frame.png")
			if err := os.MkdirAll(filepath.Dir(preview), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(preview, []byte("прежний кадр"), 0o644); err != nil {
				t.Fatal(err)
			}
			before := map[string][]byte{}
			for _, path := range []string{preview, filepath.Join(work, "original.mp4"), filepath.Join(work, "attempt.json"), filepath.Join(dir, "workflow.json")} {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				before[path] = data
			}
			jobRoot := t.TempDir()
			if mode == "отказ запуска" {
				if err := os.WriteFile(filepath.Join(jobRoot, "jobs"), []byte("нельзя создать каталог"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			manager := jobs.New(jobRoot, jobs.Options{SkipRestore: true})
			started := make(chan bool, 1)
			service := production.New(production.Options{Jobs: manager, Run: func(ctx context.Context, _ string, name string, args []string) (tools.Result, error) {
				started <- name == "media_request" && len(args) > 0 && args[0] == "attach-manual" && slices.Contains(args, "--replace")
				if mode == "отмена задания" {
					<-ctx.Done()
					return tools.Result{}, ctx.Err()
				}
				return tools.Result{}, errors.New("подставной отказ загрузки")
			}})
			info, err := service.ReplaceManual(e.project, dir, production.ManualResult{File: video, Source: "Новый источник"})
			if mode == "отказ запуска" {
				if err == nil {
					t.Fatal("задание запущено с недоступным каталогом")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				select {
				case correct := <-started:
					if !correct {
						t.Fatal("задание не использует атомарную замену")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("исполнитель не начался")
				}
				if mode == "отмена задания" {
					manager.Cancel(info.ID, "отмена теста")
				}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				finished, err := manager.Wait(ctx, info.ID)
				if err != nil || finished.Status == jobs.StatusDone {
					t.Fatalf("исход задания: %s, %v", finished.Status, err)
				}
			}
			for path, want := range before {
				got, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(want, got) {
					t.Fatalf("отказ изменил %s: %v", filepath.Base(path), err)
				}
			}
		})
	}
}
