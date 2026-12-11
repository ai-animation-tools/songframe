package production

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLocalRetrySnapshotOrigin различает созданное вне приложения видео и оригинал,
// вручную полученный после неизвестного исхода штатного запроса. Чтение снимка не пишет проект.
func TestLocalRetrySnapshotOrigin(t *testing.T) {
	for _, tc := range []struct {
		name, snapshot string
		manual         bool
	}{
		{"ручная генерация", `{"provider":"test","command":null,"model":null,"manual_generation":{"source":"внешняя программа"}}`, true},
		{"своё видео", `{"provider":"test","command":null,"model":null,"manual_generation":{"source":"мой монтаж","note":"сохранить"}}`, true},
		{"полученный оригинал", `{"provider":"test","command":"image_to_video","model":"test-video","provenance":"оригинал загружен из истории"}`, false},
		{"штатный запрос", `{"provider":"test","command":"image_to_video","model":"test-video"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			name := filepath.Join(root, "assets/shots/M08/generation-request.json")
			if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(name, []byte(tc.snapshot), 0644); err != nil {
				t.Fatal(err)
			}
			want := ""
			if tc.manual {
				want = textRetryManualAttempt("M08")
			}
			for range 2 {
				if got := regenerateProblem(root, "M08", nil, "test"); got != want {
					t.Fatalf("причина: %q, нужно %q", got, want)
				}
			}
			if data, err := os.ReadFile(name); err != nil || string(data) != tc.snapshot {
				t.Fatalf("чтение изменило снимок: %v", err)
			}
		})
	}
}
