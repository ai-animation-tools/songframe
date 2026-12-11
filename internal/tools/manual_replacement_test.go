package tools_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/mediaadapters"
	"songframe/internal/mediarequest"
	"songframe/internal/requestsnapshot"
	"songframe/internal/tools"
)

// TestManualReplacementUsesToolProfile проводит своё видео без промпта и входов
// через настоящий dispatcher. Профиль tools должен владеть журналом замены, даже
// если глобальный профиль адаптеров недоступен.
func TestManualReplacementUsesToolProfile(t *testing.T) {
	root, local := t.TempDir(), t.TempDir()
	pkg := filepath.Join(root, "plan", "batches", "M15-attempt-01")
	work := filepath.Join(pkg, "request-01")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	workflow := `{"schema_version":1,"shot":"M15","mode":"shot","own_video":true,"stage":"downloaded","request_dir":"request-01","keyframes":[],"approved_frames":{},"keyframe_notes":[],"pending_decision":null,"decision":null}`
	if err := os.WriteFile(filepath.Join(pkg, "workflow.json"), []byte(workflow), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := requestsnapshot.PrepareManual(work, requestsnapshot.ManualSpec{Shot: "M15", Provider: "manual", OwnVideo: true}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "own.mp4")
	if err := os.WriteFile(file, []byte("\x00\x00\x00\x18ftypisomпрежнее видео"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := mediarequest.AttachManual(root, work, file, mediarequest.ManualMeta{Source: "Старое видео"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("\x00\x00\x00\x18ftypisomновое видео"), 0o644); err != nil {
		t.Fatal(err)
	}
	previousLocal, previousState := tools.LocalDir, mediaadapters.StateDir
	t.Cleanup(func() { tools.LocalDir, mediaadapters.StateDir = previousLocal, previousState })
	toolProfileCalls, adapterProfileCalls := 0, 0
	tools.LocalDir = func() (string, error) { toolProfileCalls++; return local, nil }
	mediaadapters.StateDir = func() (string, error) {
		adapterProfileCalls++
		return "", errors.New("глобальный профиль адаптеров недоступен")
	}
	result, err := tools.Run(root, "media_request", []string{"attach-manual", "--replace", "--work-dir", work, "--file", file, "--source", "Новое видео"})
	if err != nil || result.Code == nil || *result.Code != 0 || toolProfileCalls != 1 || adapterProfileCalls != 0 {
		t.Fatalf("замена через dispatcher: code=%v stderr=%q err=%v; профиль tools=%d, профиль адаптеров=%d", result.Code, result.Stderr, err, toolProfileCalls, adapterProfileCalls)
	}
	data, err := os.ReadFile(filepath.Join(work, "original.mp4"))
	if err != nil || string(data) != "\x00\x00\x00\x18ftypisomновое видео" {
		t.Fatalf("новый оригинал: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(local, "scenario-apply")); err != nil || len(entries) != 0 {
		t.Fatalf("журнал использовал другой профиль: %v", err)
	}
}
