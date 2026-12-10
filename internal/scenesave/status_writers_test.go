package scenesave

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"songframe/internal/dynvalue"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolcli"
)

// TestKeepFingerprintsSerializesDecision задерживает перенос после чтения старого отпечатка.
// Новая приёмка этого же плана ждёт переноса и остаётся последним решением, а не теряется.
func TestKeepFingerprintsSerializesDecision(t *testing.T) {
	root := t.TempDir()
	previous, next := dynvalue.NewObject(), dynvalue.NewObject()
	previous.Set("M01", strings.Repeat("a", 64))
	next.Set("M01", strings.Repeat("b", 64))
	if err := writeAcceptedFingerprints(root, []string{"M01"}, map[string]string{"M01": strings.Repeat("a", 64)}, nil); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	registry := dynvalue.NewObject()
	registry.Set("scenes", []any{})
	transfer := make(chan error, 1)
	go func() {
		transfer <- keepFingerprints(root, registry, []affected{{id: "M01"}}, previous, next, func(string) bool {
			close(entered)
			<-release
			return true
		})
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("перенос не дошёл до решения")
	}
	accepted, started := make(chan error, 1), make(chan struct{})
	go func() {
		close(started)
		accepted <- sceneregistry.WriteAcceptedFingerprints(root, toolcli.Record("M01", strings.Repeat("c", 64)), true)
	}()
	<-started
	select {
	case err := <-accepted:
		t.Fatalf("приёмка пересекла решение о переносе: %v", err)
	case <-time.After(40 * time.Millisecond):
	}
	once.Do(func() { close(release) })
	for _, done := range []chan error{transfer, accepted} {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("запись не закончилась после решения")
		}
	}
	status, err := sceneregistry.ReadProductionStatus(root)
	if err != nil {
		t.Fatal(err)
	}
	fingerprints, err := sceneregistry.AcceptedFingerprints(status)
	if err != nil || fingerprints.Value("M01") != strings.Repeat("c", 64) {
		t.Fatalf("новая приёмка потеряна: %v, %v", status, err)
	}
}

// TestScenarioStatusWriterKeepsConcurrentAcceptance останавливает подготовленную замену
// статуса сценария: фоновая приёмка другого плана должна дождаться её и сохранить обе записи.
func TestScenarioStatusWriterKeepsConcurrentAcceptance(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, statusPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"current_animatic_status":"approved","extra":{"keep":true},"shots":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	originalWrite := writeFile
	writeFile = func(name string, data []byte) error {
		if name == path {
			close(entered)
			<-release
		}
		return originalWrite(name, data)
	}
	t.Cleanup(func() { writeFile = originalWrite })
	transfer := make(chan error, 1)
	go func() {
		transfer <- writeAcceptedFingerprints(root, []string{"M01"}, map[string]string{"M01": strings.Repeat("a", 64)}, nil)
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("перенос не подготовил замену статуса")
	}
	accepted, started := make(chan error, 1), make(chan struct{})
	go func() {
		close(started)
		accepted <- sceneregistry.WriteAcceptedFingerprints(root, toolcli.Record("M02", strings.Repeat("b", 64)), true)
	}()
	<-started
	select {
	case err := <-accepted:
		t.Fatalf("приёмка пересекла незавершённую замену: %v", err)
	case <-time.After(40 * time.Millisecond):
	}
	once.Do(func() { close(release) })
	for _, done := range []chan error{transfer, accepted} {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("писатель не завершился после снятия барьера")
		}
	}
	status, err := sceneregistry.ReadProductionStatus(root)
	if err != nil {
		t.Fatal(err)
	}
	fingerprints, err := sceneregistry.AcceptedFingerprints(status)
	if err != nil || fingerprints.Value("M01") != strings.Repeat("a", 64) || fingerprints.Value("M02") != strings.Repeat("b", 64) || status.Value("current_animatic_status") != "approved" || !status.Has("extra") {
		t.Fatalf("соседние решения или дополнительные поля потеряны: %v, %v", status, err)
	}
}
