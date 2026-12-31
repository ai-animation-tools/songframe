package production_test

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"songframe/internal/acceptshot"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/toolrt"
)

// savedRequest подставляет состояние прежнего сохранения уже подготовленного запроса.
func (e *env) savedRequest(image bool) {
	e.t.Helper()
	if image {
		localImageRecovery(e.t, e)
	}
	e.pkg = mediatest.SavedRequest(e.t, e.project, e.pkg, image)
}

// TestPreparedNeighbour сохраняет активный запрос при приёмке другого дубля.
// После отмены подтверждение больше не действует. Повторное открытие читает те же входы.
func TestPreparedNeighbour(t *testing.T) {
	for _, kind := range []string{"video", "image", "saved-video", "saved-image", "old-question"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t, "test-video")
			stage := "request_choice"
			switch kind {
			case "saved-video", "saved-image":
				e.savedRequest(kind == "saved-image")
				if kind == "saved-image" {
					stage = "image_request_choice"
				}
			case "image":
				// У новой опоры вопрос остаётся открытым в рабочей папке.
				localImageRecovery(t, e)
				stage = "image_request_choice"
				e.tool("shot_workflow", "set-stage", "--dir", e.pkg, stage)
				e.tool("shot_workflow", "ask", "--dir", e.pkg, "--stage", stage)
			case "old-question":
				path := filepath.Join(e.pkg, "workflow.json")
				value, err := toolrt.LoadJSONFile(path)
				if err != nil {
					t.Fatal(err)
				}
				pending := value.(*toolrt.Dict).Value("pending_decision").(*toolrt.Dict)
				pending.Set("question", "Отправить запрос или сохранить пакет в очередь?")
				pending.Set("options", []any{"send", "park", "revise"})
				if err := toolrt.WriteJSONAtomic(path, value); err != nil {
					t.Fatal(err)
				}
			}
			before := bundleProjectTree(t, e.pkg)
			v := e.view()
			if v.Stage != stage || v.Pending() == nil || !slices.Equal(v.Pending().Options, []string{"send", "revise"}) || v.DecisionVerdict() != "" {
				t.Fatalf("вопрос %s: %+v", v.Stage, v.Pending())
			}
			q := e.quote()
			e.prod.DiscardQuote(q.Token)
			if _, err := e.submit(q, ""); err != production.ErrQuoteRequired {
				t.Fatal("отменённое подтверждение принято")
			}
			accepted := filepath.Join(e.project, "plan/batches/M03-attempt-02")
			writeJSONFile(t, filepath.Join(accepted, "workflow.json"), map[string]any{"shot": "M03", "stage": "accepted"})
			folders, err := acceptshot.CleanupFolders(e.project, "M03", accepted)
			if err != nil || len(folders) > 0 {
				t.Fatalf("предложена очистка запроса: %v %v", folders, err)
			}
			if _, err := acceptshot.CleanWork(e.project, "M03", accepted, nil); err != nil {
				t.Fatal(err)
			}
			view, err := production.ViewProduction(e.project)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(view.Shots, func(s *production.ShotProduction) bool { return s.ID == "M03" && s.AttentionDir == e.pkg }) {
				t.Fatal("нет запроса среди ожидающих")
			}
			if e.quote().RequestSha != q.RequestSha || !maps.Equal(before, bundleProjectTree(t, e.pkg)) || e.paid() != 0 {
				t.Fatal("отмена или приёмка затронула запрос")
			}
			if kind == "saved-image" {
				if err := e.prod.Decide(e.project, e.pkg, "revise", "Изменить фон", v.DecisionToken, ""); err != nil || e.view().Stage != "keyframes_review" {
					t.Fatal("не удалось вернуть опору", err)
				}
			}
		})
	}
}
