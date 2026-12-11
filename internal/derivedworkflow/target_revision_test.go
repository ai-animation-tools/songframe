package derivedworkflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/deriveshot"
	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/montage"
	"songframe/internal/projectfs"
)

// targetWorkflow использует только объявленные синтетические записи ready-view и fakeJobs.
// mediaReady подменён до первого View: поиск настоящих FFmpeg/ffprobe не выполняется.
func targetWorkflow(t *testing.T) (*Workflow, *fakeJobs, string, *View) {
	t.Helper()
	previousReady, previousUUID := mediaReady, montage.RandomUUID
	mediaReady = func() bool { return true }
	const id = "d0000000-0000-4000-8000-000000000001"
	montage.RandomUUID = func() string { return id }
	t.Cleanup(func() { mediaReady = previousReady; montage.RandomUUID = previousUUID })
	var input goldenFile
	if err := json.Unmarshal(golden.ReadFile(t, "derived-workflow", "cases.json"), &input); err != nil {
		t.Fatal(err)
	}
	base, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "project")
	copyProject(t, filepath.Join(base, "checks-base/project"), root)
	fake := &fakeJobs{}
	flow := New(fake)
	found := false
	back := func(value string) string {
		return strings.ReplaceAll(strings.ReplaceAll(value, "<uuid1>", id), "<project>", root)
	}
	for _, scenario := range input.Scenarios {
		if scenario.Name != "ready-view" {
			continue
		}
		found = true
		for _, step := range scenario.Steps {
			switch step.Op {
			case "write", "append", "remove", "rmtree", "copy":
				applyInput(t, root, step, back)
			case "build":
				if _, err := flow.Build(root, step.Shot, parseRecipe(t, step.Recipe)); err != nil {
					t.Fatal(err)
				}
			case "job":
				fake.stored[step.Index].Status = jobs.Status(step.Status)
			case "view":
			default:
				t.Fatalf("неожиданный вход helper: %s", step.Op)
			}
		}
	}
	if !found {
		t.Fatal("нет адресного синтетического входа")
	}
	view, err := flow.View(root, "M01")
	if err != nil || view.Preview == nil || !view.Preview.Fresh || view.Preview.Accepted {
		t.Fatalf("нет свежего непринятого кандидата: %+v %v", view, err)
	}
	return flow, fake, root, view
}

// targetNote изменяет только байты папки цели под действующей общей границей.
func targetNote(t *testing.T, root, text string) {
	t.Helper()
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	if err := projectfs.WriteFile(filepath.Join(root, "assets/shots/M01/user-note.txt"), []byte(text), 0); err != nil {
		t.Fatal(err)
	}
	lock.Changed()
}

// TestDerivedViewTargetRevision показывает одну согласованную версию всей цели и факт
// существования папки; HasAsset по-прежнему обозначает наличие manifest.json.
func TestDerivedViewTargetRevision(t *testing.T) {
	flow, _, root, shown := targetWorkflow(t)
	if !shown.TargetExists || !shown.HasAsset || shown.TargetVersion == "" || shown.TargetVersion == deriveshot.MissingTargetVersion {
		t.Fatalf("не показана существующая цель: %+v", shown)
	}
	targetNote(t, root, "цель после показа")
	before, err := golden.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	next, err := flow.View(root, "M01")
	if err != nil {
		t.Fatal(err)
	}
	if next.TargetVersion == shown.TargetVersion || next.Preview.ID != shown.Preview.ID || !next.Preview.Fresh {
		t.Fatal("ревизия цели не отделена от кандидата")
	}
	after, err := golden.TreeDigest(root)
	if err != nil || before != after {
		t.Fatalf("View изменил проект: %v", err)
	}
	if err := os.Remove(filepath.Join(root, "assets/shots/M01/manifest.json")); err != nil {
		t.Fatal(err)
	}
	next, err = flow.View(root, "M01")
	if err != nil || !next.TargetExists || next.HasAsset {
		t.Fatalf("папка без манифеста: %+v %v", next, err)
	}
	if err := os.RemoveAll(filepath.Join(root, "assets/shots/M01")); err != nil {
		t.Fatal(err)
	}
	next, err = flow.View(root, "M01")
	if err != nil || next.TargetExists || next.HasAsset || next.TargetVersion != deriveshot.MissingTargetVersion {
		t.Fatalf("цель исчезла: %+v %v", next, err)
	}
}

// TestDerivedAcceptBindsShownTarget отзывает старое согласие и передаёт свежую версию
// в CLI для того же непринятого кандидата; новый рендер не запускается.
func TestDerivedAcceptBindsShownTarget(t *testing.T) {
	for _, change := range []string{"changed", "disappeared", "appeared"} {
		t.Run(change, func(t *testing.T) {
			flow, fake, root, shown := targetWorkflow(t)
			if change == "appeared" {
				if err := os.RemoveAll(filepath.Join(root, "assets/shots/M01")); err != nil {
					t.Fatal(err)
				}
				var err error
				shown, err = flow.View(root, "M01")
				if err != nil {
					t.Fatal(err)
				}
			}
			if change == "disappeared" {
				if err := os.RemoveAll(filepath.Join(root, "assets/shots/M01")); err != nil {
					t.Fatal(err)
				}
			} else {
				targetNote(t, root, "изменённая цель")
			}
			count := len(fake.started)
			before, err := golden.TreeDigest(root)
			if err != nil {
				t.Fatal(err)
			}
			_, err = flow.Accept(root, "M01", shown.Preview.ID, shown.Preview.ResultToken, shown.TargetVersion, true)
			if err == nil || len(fake.started) != count {
				t.Fatal("устаревшее согласие запустило приёмку")
			}
			after, err := golden.TreeDigest(root)
			if err != nil || before != after {
				t.Fatalf("отказ изменил проект: %v", err)
			}
			current, err := flow.View(root, "M01")
			if err != nil {
				t.Fatal(err)
			}
			next, err := flow.Accept(root, "M01", shown.Preview.ID, shown.Preview.ResultToken, current.TargetVersion, current.TargetExists)
			if err != nil {
				t.Fatal(err)
			}
			if len(fake.started) != count+1 || next.Preview.ID != shown.Preview.ID || next.Preview.ResultToken != shown.Preview.ResultToken {
				t.Fatal("повторное согласие пересобрало кандидата")
			}
			args := fake.started[len(fake.started)-1]["steps"].([]map[string]any)[0]["args"].([]string)
			want := []string{"accept", "--work-dir", "plan/derived/M01/" + shown.Preview.ID, "--confirm", shown.Preview.ResultToken, "--target-version", current.TargetVersion}
			if current.TargetExists {
				want = append(want, "--replace")
			}
			want = append(want, "--json")
			if !reflect.DeepEqual(args, want) {
				t.Fatalf("версия потеряна в CLI: %v", args)
			}
		})
	}
}

// TestDerivedAcceptRequiresExplicitTargetVersion не допускает пустую строку или произвольный
// маркер как обход сравнения цели даже при свежем готовом кандидате.
func TestDerivedAcceptRequiresExplicitTargetVersion(t *testing.T) {
	for _, version := range []string{"", "нет версии", deriveshot.MissingTargetVersion, strings.Repeat("a", 64)} {
		t.Run(version, func(t *testing.T) {
			flow, fake, root, view := targetWorkflow(t)
			count := len(fake.started)
			if _, err := flow.Accept(root, "M01", view.Preview.ID, view.Preview.ResultToken, version, true); err == nil || len(fake.started) != count {
				t.Fatal("принята неподтверждённая цель")
			}
		})
	}
}
