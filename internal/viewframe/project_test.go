package viewframe

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/schemes"
)

// TestForProjectRejectsUnusableSchemeGeometry проходит вход фактов панели и подготовки плана
// на синтетическом файле. Даже синтаксически верный JSON может содержать неполную фигуру.
func TestForProjectRejectsUnusableSchemeGeometry(t *testing.T) {
	project := t.TempDir()
	path := schemes.Path(project)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"schema_version":1,"schemes":[
		{"id":"hall","title":"Зал","location":"hall","objects":[{"id":"table","name":"Стол","shape":{"type":"rect","center":[5,0]}}]},
		{"id":"yard","title":"Двор","location":"yard","objects":[]}
	]}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	viewpoint := Viewpoint{Location: "hall", Side: "west", Size: "wide", Camera: &Path{Start: Point{0, 0}}}
	frame, ok := ForProject(project, viewpoint, Cast{})
	if !ok || frame.Start != nil || frame.End != nil || !strings.Contains(frame.Note, "объект table: размеры") || frame.Camera.Side != viewpoint.Side {
		t.Fatalf("ожидались сведения о камере и причина отказа без фаз, получено %+v, ok=%t", frame, ok)
	}
	view, err := schemes.ViewProject(project)
	if err != nil || view.Damaged || len(view.Document.Schemes) != 2 || len(view.GeometryProblems) != 1 ||
		view.GeometryProblems["hall"] == "" || !strings.Contains(frame.Note, view.GeometryProblems["hall"]) {
		t.Fatalf("ожидался читаемый документ с проблемой только зала: %+v, %v", view, err)
	}
	if _, ok := schemes.AgentLocation(project, "hall"); ok {
		t.Fatal("неполная схема попала бы в контекст плана")
	}
	viewpoint.Location = "yard"
	if frame, ok := ForProject(project, viewpoint, Cast{}); !ok || frame.Note != "" || frame.Start == nil {
		t.Fatalf("соседняя схема пригодна к расчёту, получено %+v, ok=%t", frame, ok)
	}
	if _, ok := schemes.AgentLocation(project, "yard"); !ok {
		t.Fatal("пригодная схема двора потеряна из контекста плана")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, data) {
		t.Fatalf("расчёт изменил входной файл: %v", err)
	}
}
