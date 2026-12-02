package shotworkflow

import (
	"os"
	"path/filepath"
	"testing"
)

// Замечание «и следующие» действует на свою опору и опоры после неё по порядку, но не на более
// ранние; «только эта» — только на свою; замечание без опоры — на все.
func TestNoteAppliesOnlyForward(t *testing.T) {
	order := []string{"K01", "K02", "K03"}
	cases := []struct {
		noteFrame, scope, frame string
		want                    bool
	}{
		{"K02", "following", "K01", false},
		{"K02", "following", "K02", true},
		{"K02", "following", "K03", true},
		{"K02", "frame", "K02", true},
		{"K02", "frame", "K03", false},
		{"", "following", "K01", true},
		{"K09", "following", "K03", false},
		{"K09", "following", "K09", true},
	}
	for _, item := range cases {
		if got := NoteApplies(item.noteFrame, item.scope, item.frame, order); got != item.want {
			t.Errorf("%s %s → %s: %v, нужно %v", item.noteFrame, item.scope, item.frame, got, item.want)
		}
	}
}

// У последней опоры попытки следующих нет: замечание к ней записывается с охватом frame.
func TestAddFrameNoteLastFrameScope(t *testing.T) {
	directory := t.TempDir()
	document := `{"schema_version":1,"shot":"M01","mode":"shot","stage":"keyframes_review","wait_reason":null,` +
		`"request_dir":null,"description_approved":true,"scene_sha256":"x","timing":{},` +
		`"keyframes":[{"id":"K01","role":"first","approved":false},{"id":"K02","role":"last","approved":false}],"approved_frames":{},` +
		`"keyframe_notes":[],"prompt":{"path":"video-prompt.txt","approved":false},"approved_prompt_sha256":null,` +
		`"retry_of":null,"frame_source":null,"model":null,"batch":null,"current_keyframe":"K01",` +
		`"pending_decision":null,"decision":null}`
	if err := os.WriteFile(filepath.Join(directory, "workflow.json"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AddFrameNote(directory, "K02", "свет слева", "following"); err != nil {
		t.Fatal(err)
	}
	if err := AddFrameNote(directory, "K01", "без шляпы", "following"); err != nil {
		t.Fatal(err)
	}
	data, err := load(directory)
	if err != nil {
		t.Fatal(err)
	}
	notes := data.Value("keyframe_notes").([]any)
	last, _ := get(notes[0], "scope", nil)
	first, _ := get(notes[1], "scope", nil)
	if last != "frame" || first != "following" {
		t.Fatalf("охваты %v и %v", last, first)
	}
}
