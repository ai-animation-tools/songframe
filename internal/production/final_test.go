package production_test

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
	"songframe/internal/productionworkflow"
	"songframe/internal/toolrt"
)

// draftAccount поддерживает две операции с разными номерами, суммами и оригиналами.
type draftAccount struct{ *billingAccount }

func (*draftAccount) RequestRules() mediaapi.RequestRules {
	return mediaapi.RequestRules{Video: &mediaapi.VideoRules{Command: "image_to_video", DraftModel: "test-video-fast", FinalCommand: "final_video"}}
}
func (*draftAccount) CheckFinal(context.Context, *toolrt.Dict) error { return nil }
func (a *draftAccount) Poll(ctx context.Context, dir string, req, state *toolrt.Dict, d time.Duration) (mediaapi.PollResult, error) {
	r, err := a.billingAccount.Poll(ctx, dir, req, state, d)
	if req.Value("draft") == true {
		r.Draft = toolrt.NewDict()
		r.Draft.Set("expire_tip", "До пятницы")
	}
	return r, err
}

// Два независимых подтверждения, повторное открытие и приёмка с очисткой.
func TestDraftToFinal(t *testing.T) {
	e, account := billingEnv(t, "test-video-fast")
	fakeMedia(t, "120")
	t.Cleanup(mediaadapters.Register("test", &draftAccount{account}))
	e.pkg = filepath.Join(filepath.Dir(e.pkg), "M03-attempt-02")
	e.prepareVideoAt("test-video-fast", "", "Движение камеры.", mediatest.BuiltinPNG, "480p")
	pay := func(id string, amount string) {
		t.Helper()
		configure(t, e.service, `{"balance":200,"submit":{"generation_id":"`+id+`","credits_consumed":`+amount+`}}`)
		q := e.quote()
		if q.Credits != nil {
			t.Fatal("цена другой операции", q)
		}
		if _, err := e.submit(q, ""); err == nil {
			t.Fatal("без согласия на неизвестную цену")
		}
		q = e.quote()
		j, err := e.submit(q, q.Token)
		if err != nil {
			t.Fatal(err)
		}
		if id == "final-1" {
			// До первого байта финала связь оборвалась. После оплаты важен только номер финала.
			if done := e.wait(j); done.Status != jobs.StatusFailed {
				t.Fatal("нет обрыва", done.Log)
			}
			interrupted := e.view().Request
			if interrupted.GenerationID == nil || *interrupted.GenerationID != id || *interrupted.AttemptStatus != "download_pending" {
				t.Fatal("утрачен заказ", interrupted)
			}
			j, err = e.prod.Resume(e.project, e.pkg)
			if err != nil {
				t.Fatal(err)
			}
		}
		if done := e.wait(j); done.Status != jobs.StatusDone {
			t.Fatal(done.Log)
		}
	}
	pay("draft-1", "10")
	draft := e.view()
	if draft.Request.Draft == nil || draft.Request.Draft.ExpireTip != "До пятницы" {
		t.Fatal("срок не сохранён", draft.Request)
	}
	original, err := os.ReadFile(draft.Request.Downloads[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.prod.Accept(e.project, "M03", e.pkg, production.AcceptOptions{Mode: "full", ExpectedResultToken: draft.ResultToken}); err == nil {
		t.Fatal("черновик стал принятым результатом")
	}
	open := func(token string) (productionworkflow.View, error) {
		w := productionworkflow.New(productionworkflow.Options{})
		return w.PrepareFinal(t.Context(), e.project, "M03", draft.Dir, token)
	}
	if _, err := open("другой"); err == nil {
		t.Fatal("устаревший выбор")
	}
	view, err := open(draft.ResultToken)
	if err != nil {
		t.Fatal(err)
	}
	e.pkg = *view.PackageDir
	again, err := open(draft.ResultToken)
	if err != nil || *again.PackageDir != e.pkg || e.paid() != 1 {
		t.Fatal("лишний заказ", err)
	}
	f := e.view().Request
	if f.FinalSource != "draft-1" || f.Draft != nil || f.DraftPath == "" || len(f.Inputs) != 1 {
		t.Fatal("неверный источник", f)
	}
	final := []byte("\x00\x00\x00\x18ftypmp42final video bytes")
	if err := os.WriteFile(filepath.Join(e.service.Dir, "video.mp4"), final, 0600); err != nil {
		t.Fatal(err)
	}
	configure(t, e.service, `{"fetch_errors":[2]}`)
	pay("final-1", "45")
	again, err = open(draft.ResultToken)
	if err != nil || *again.PackageDir != e.pkg || e.paid() != 2 {
		t.Fatal("повтор после оплаты", err)
	}
	if _, err := e.prod.Regenerate(e.project, "M03", e.pkg); err == nil {
		t.Fatal("повтор финала как обычной генерации")
	}
	cleanup, err := production.AcceptCleanupFor(e.project, "M03", e.pkg)
	if err != nil || len(cleanup) != 0 {
		t.Fatal("предупреждение о потере сохранённого черновика", err, cleanup)
	}
	// Рабочая папка черновика нужна сохранённой пробе стыков.
	writeJSONFile(t, filepath.Join(draft.Dir, "montage.json"), map[string]any{})
	j, err := e.prod.Accept(e.project, "M03", e.pkg, production.AcceptOptions{Mode: "full", ExpectedResultToken: e.view().ResultToken})
	if err != nil {
		t.Fatal(err)
	}
	if done := e.wait(j); done.Status != jobs.StatusDone {
		t.Fatal(done.Log)
	}
	if _, err := os.Stat(draft.Dir); err != nil {
		t.Fatal("утрачен монтаж", err)
	}
	if _, err := open(draft.ResultToken); err == nil || !strings.Contains(err.Error(), "уже заказывали") {
		t.Fatal("повтор после приёмки", err)
	}
	kit, err := production.AcceptedKitFor(e.project, "M03")
	if err != nil || kit == nil || kit.FinalSource != "draft-1" || len(kit.Images) != 1 {
		t.Fatal("нет связи", kit, err)
	}
	for path, want := range map[string][]byte{kit.DraftPath: original, filepath.Join(e.project, "assets/shots/M03/original.mp4"): final} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(want) {
			t.Fatal("утрачен оригинал", path, err)
		}
	}
	page, err := production.SpendPageFor(e.project, nil)
	if err != nil || len(page.Rows) != 2 || page.Rows[0].Status != production.SpendAccepted || page.Rows[1].Status != production.SpendAccepted {
		t.Fatal("расход на принятый материал", page.Rows, err)
	}
	summary, err := production.SpendFor(e.project, "M03")
	if err != nil || summary.Rejected != 0 || len(summary.Entries) != 2 || len(summary.Totals) != 1 || summary.Totals[0].Amount != 55 || e.paid() != 2 {
		t.Fatalf("расход %+v %v", summary, err)
	}
	for _, entry := range summary.Entries {
		if entry.DraftSource != (*entry.Ref.GenerationID == "draft-1") || entry.Accepted != (*entry.Ref.GenerationID == "final-1") {
			t.Fatal("статус оплаты", entry)
		}
	}
}
