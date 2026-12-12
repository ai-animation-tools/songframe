package production_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/jobs"
	"songframe/internal/mediarequest"
	"songframe/internal/production"
	"songframe/internal/requestsnapshot"
	"songframe/internal/shotworkflow"
	"songframe/internal/tools"
)

var localNotes = []string{"-крупнее", "-\tкрупнее", "---", "- крупнее", "--help", "--note=вложенный=текст", "--", "первая строка\n-вторая строка", "\"цитата\" = точно", " \t-края \n"}

// TestLocalDecisionNote сохраняет исходные байты свободного текста через настоящий CLI.
// Разрешён только файловый decide: отправка, аккаунт и медиа не вызываются.
func TestLocalDecisionNote(t *testing.T) {
	for _, note := range localNotes {
		t.Run(note, func(t *testing.T) {
			e := newEnv(t, "test-video")
			e.prod = production.New(production.Options{Jobs: e.jobs, Run: func(ctx context.Context, root, name string, args []string) (tools.Result, error) {
				if name != "shot_workflow" || len(args) == 0 || args[0] != "decide" {
					return tools.Result{}, errors.New("запрещённый исполнитель")
				}
				return tools.RunContext(ctx, root, name, args)
			}})
			view := e.view()
			if err := e.prod.Decide(e.project, e.pkg, "revise", note, view.DecisionToken, ""); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(e.pkg, "workflow.json"))
			if err != nil {
				t.Fatal(err)
			}
			var workflow map[string]any
			if err := json.Unmarshal(data, &workflow); err != nil {
				t.Fatal(err)
			}
			if got := workflow["decision"].(map[string]any)["note"]; got != note {
				t.Fatalf("текст изменён: %q, нужно %q", got, note)
			}
			if e.paid() != 0 {
				t.Fatal("появилась отправка")
			}
		})
	}
}

// TestLocalManualNoteTokens проверяет общий сборщик первичной и заменяющей загрузки.
// Исполнитель только разбирает attach-manual настоящим Parser и останавливается до обработки видео.
func TestLocalManualNoteTokens(t *testing.T) {
	for _, replace := range []bool{false, true} {
		for _, note := range append(append([]string{}, localNotes...), "") {
			t.Run(map[bool]string{false: "первая загрузка", true: "замена"}[replace]+"/"+note, func(t *testing.T) {
				e, dir, video := localManualInput(t, replace)
				type parsedNote struct {
					note    string
					replace bool
					failed  bool
				}
				parsed := make(chan parsedNote, 1)
				service := production.New(production.Options{Jobs: e.jobs, Run: func(ctx context.Context, root string, name string, args []string) (tools.Result, error) {
					if name == "shot_workflow" && len(args) > 0 && args[0] == "set-stage" {
						return tools.RunContext(ctx, root, name, args)
					}
					if name != "media_request" || len(args) == 0 || args[0] != "attach-manual" {
						return tools.Result{}, errors.New("запрещённый исполнитель")
					}
					result, err := mediarequest.Parser.Parse(args)
					text, _ := result.Value("--note")
					parsed <- parsedNote{note: text, replace: result.Bools["--replace"], failed: err != nil}
					return tools.Result{}, errors.New("остановка до обработки медиа")
				}})
				input := production.ManualResult{File: video, Source: "Внешняя программа", Note: note}
				var info jobs.Info
				var err error
				if replace {
					info, err = service.ReplaceManual(e.project, dir, input)
				} else {
					info, err = service.AttachManual(e.project, dir, input)
				}
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				done, err := e.jobs.Wait(ctx, info.ID)
				if err != nil || done.Status != jobs.StatusFailed {
					t.Fatalf("остановка: %+v %v", done, err)
				}
				select {
				case result := <-parsed:
					if result.failed || result.note != strings.TrimSpace(note) || result.replace != replace {
						t.Fatalf("разбор: %+v", result)
					}
				default:
					t.Fatal("не вызван парсер загрузки")
				}
				if e.paid() != 0 {
					t.Fatal("появилась отправка")
				}
			})
		}
	}
}

// TestLocalManualSourceTokens проверяет состояние попытки через штатный CLI. Исполнитель
// разрешает локальную запись результата и останавливается перед подготовкой сводки.
func TestLocalManualSourceTokens(t *testing.T) {
	for _, mode := range []struct {
		name    string
		replace bool
	}{{"первая загрузка", false}, {"замена", true}} {
		for _, sample := range []struct {
			name, source, want string
		}{
			{"дефис", "-телефон", "-телефон"},
			{"похож на опцию", "--replace", "--replace"},
			{"пробелы и знак равенства", " \t--source=свой=текст \n", "--source=свой=текст"},
			{"обычное имя", "Снято на телефон", "Снято на телефон"},
		} {
			t.Run(mode.name+"/"+sample.name, func(t *testing.T) {
				e, dir, video := localManualInput(t, mode.replace)
				stop := errors.New("остановка после локальной записи")
				service := production.New(production.Options{Jobs: e.jobs, Run: func(ctx context.Context, root, name string, args []string) (tools.Result, error) {
					if name == "shot_workflow" && len(args) > 0 && args[0] == "set-stage" {
						return tools.RunContext(ctx, root, name, args)
					}
					if name != "media_request" || len(args) == 0 || args[0] != "attach-manual" {
						return tools.Result{}, errors.New("запрещённый исполнитель")
					}
					result, err := tools.RunContext(ctx, root, name, args)
					if err != nil || result.Code == nil || *result.Code != 0 {
						return result, fmt.Errorf("запись источника: %s %s (%v)", result.Stderr, result.Stdout, err)
					}
					return result, stop
				}})
				attach := service.AttachManual
				if mode.replace {
					attach = service.ReplaceManual
				}
				info, err := attach(e.project, dir, production.ManualResult{File: video, Source: sample.source})
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				done, err := e.jobs.Wait(ctx, info.ID)
				if err != nil || done.Status != jobs.StatusFailed || done.Error == nil || *done.Error != stop.Error() {
					t.Fatalf("ожидалась остановка после записи источника: состояние %s, журнал %s, ошибка %v", done.Status, done.Log, err)
				}
				data, err := os.ReadFile(filepath.Join(dir, "request-01", "attempt.json"))
				if err != nil {
					t.Fatal(err)
				}
				var attempt struct {
					ManualGeneration struct {
						Source string `json:"source"`
					} `json:"manual_generation"`
				}
				if err := json.Unmarshal(data, &attempt); err != nil {
					t.Fatal(err)
				}
				if attempt.ManualGeneration.Source != sample.want {
					t.Fatalf("записан источник %q, ожидался %q", attempt.ManualGeneration.Source, sample.want)
				}
				if e.paid() != 0 {
					t.Fatal("появилась отправка")
				}
			})
		}
	}
}

// localManualInput готовит пакет своего видео с синтетическим контейнером и, при замене, старым результатом.
func localManualInput(t *testing.T, replace bool) (*env, string, string) {
	t.Helper()
	e := newEnv(t, "test-video")
	dir := filepath.Join(e.project, "plan/batches/M04-attempt-01")
	work := filepath.Join(dir, "request-01")
	e.tool("shot_workflow", "init", "M04", "--dir", dir, "--mode", "shot")
	if _, err := requestsnapshot.PrepareManual(work, requestsnapshot.ManualSpec{Shot: "M04", Provider: "manual", OwnVideo: true}); err != nil {
		t.Fatal(err)
	}
	if err := shotworkflow.StartOwnVideo(dir, "request-01"); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(t.TempDir(), "own.mp4")
	if err := os.WriteFile(video, []byte("\x00\x00\x00\x18ftypisomсинтетический оригинал"), 0o644); err != nil {
		t.Fatal(err)
	}
	if replace {
		if _, err := mediarequest.AttachManual(e.project, work, video, mediarequest.ManualMeta{Source: "Прежний источник"}); err != nil {
			t.Fatal(err)
		}
		e.tool("shot_workflow", "set-stage", "--dir", dir, "submitted")
		e.tool("shot_workflow", "set-stage", "--dir", dir, "downloaded")
		e.tool("shot_workflow", "ask", "--dir", dir, "--stage", "downloaded")
	}
	return e, dir, video
}
