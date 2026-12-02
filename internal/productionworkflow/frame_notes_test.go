package productionworkflow

import (
	"reflect"
	"testing"

	"songframe/internal/dynvalue"
)

// Задание опоры получает замечание «и следующие» только у опоры замечания и после неё по порядку:
// возврат K01 после замечания к K02 его не получает.
func TestFrameNotesFollowOrder(t *testing.T) {
	parsed, err := dynvalue.Parse([]byte(`{"keyframes":[{"id":"K01"},{"id":"K02"},{"id":"K03"}],` +
		`"keyframe_notes":[{"frame":"K02","note":"лампа справа","scope":"following","active":true},` +
		`{"frame":"K01","note":"без шляпы","scope":"frame","active":true},` +
		`{"frame":"K03","note":"снятое","scope":"frame","active":false}]}`))
	if err != nil {
		t.Fatal(err)
	}
	context := &Context{Workflow: parsed.(*dynvalue.Object)}
	cases := map[string][]string{
		"K01": {"без шляпы"},
		"K02": {"лампа справа"},
		"K03": {"лампа справа"},
	}
	for frame, want := range cases {
		if got := context.FrameNotes(frame); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, нужно %v", frame, got, want)
		}
	}
}
