package productionworkflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/jobs"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/toolrt"
)

type previewAccount struct{ requestRules }

func (p previewAccount) RequestRules() mediaapi.RequestRules {
	r := p.requestRules.RequestRules()
	r.Video.DraftModel = "test-cheap"
	r.Video.FinalCommand = "convert"
	return r
}

func (previewAccount) CheckFinal(context.Context, *toolrt.Dict) error { return nil }
func (previewAccount) Connection(context.Context, time.Duration) (mediaapi.OrderConnection, error) {
	return mediaapi.OrderConnection{Route: "route", Owner: "owner"}, nil
}
func (p previewAccount) Poll(ctx context.Context, dir string, req, state *toolrt.Dict, d time.Duration) (mediaapi.PollResult, error) {
	result, err := p.Service.Poll(ctx, dir, req, state, d)
	if req.Value("draft") == true {
		result.Draft = toolrt.NewDict()
	}
	return result, err
}

// Заказ из очереди, настоящий план опор, обрыв платного перевода до ответа.
// Открытие того же черновика после перезапуска не должно создавать вторую попытку.
func TestDraftQueue(t *testing.T) {
	run := ownRun(t)
	fake, err := mediatest.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mediaadapters.Register("test", previewAccount{requestRules{fake}}))
	w := requestWorkflowWithCatalog(t, run, "test", strings.Replace(requestCaps, `"resolution":{"allowed":["1080p"]}`, `"resolution":{"allowed":["1080p","480p"]}`, 1))
	dir := approvedVideoPlan(t, run, w, 1600, 2, "Ветер качает траву.")
	ctx := t.Context()
	for _, change := range []*RequestChange{nil, {Model: "test-cheap", Resolution: "480p"}} {
		if _, err := w.PrepareRequest(ctx, run.project, "M01", dir, change); err != nil {
			t.Fatal(err)
		}
	}
	m := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	s := production.New(production.Options{Jobs: m})
	read := func(dir string) *production.PackageView {
		v, err := production.ReadPackage(run.project, dir)
		if err != nil || v == nil || v.Request == nil {
			t.Fatal(err)
		}
		return v
	}
	if err := s.Decide(run.project, dir, "park", "", read(dir).DecisionToken, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Park(run.project, dir); err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(run.project, "plan/awaiting/M01")
	send := func(dir string, want jobs.Status) {
		t.Helper()
		v := read(dir)
		q, err := s.Quote(run.project, dir, *v.Request.SHA256, v.DecisionToken)
		if err != nil {
			t.Fatal(err)
		}
		job, err := s.Submit(run.project, dir, *v.Request.SHA256, v.DecisionToken, q.Token, q.Token)
		if err != nil {
			t.Fatal(err)
		}
		if done, err := m.Wait(ctx, job.ID); err != nil || done.Status != want {
			t.Fatal(err, done.Log)
		}
	}
	send(dir, jobs.StatusDone)
	token := read(dir).ResultToken
	f, err := w.PrepareFinal(ctx, run.project, "M01", dir, token)
	if err != nil {
		t.Fatal(err)
	}
	target := *f.PackageDir
	for _, file := range []string{"description.md", "keyframe-prompts.json", "video-prompt.txt"} {
		data, err := os.ReadFile(filepath.Join(target, file))
		if err != nil || len(data) == 0 {
			t.Fatal(file, err)
		}
	}
	if _, err := w.RequestOptions(ctx, run.project, "M01", target); err == nil {
		t.Fatal("финал изменяется как обычный запрос")
	}
	config := toolrt.NewDict()
	config.Set("submit", "unknown")
	if err := fake.Configure(config); err != nil {
		t.Fatal(err)
	}
	send(target, jobs.StatusFailed)
	if v := read(target); *v.Request.AttemptStatus != "submission_unknown" {
		t.Fatal("не воспроизведён обрыв")
	}
	next, err := New(Options{}).PrepareFinal(ctx, run.project, "M01", dir, token)
	if err != nil || *next.PackageDir != target || len(fake.Calls("submit")) != 2 {
		t.Fatal("новый заказ после обрыва", err)
	}
}
