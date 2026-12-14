package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

// checkSmokeOutcome запоминает дерево до вызова. Даже после неудачной записи
// повторный сигнал не должен создавать отчёт или менять итог для main.
func checkSmokeOutcome(t *testing.T, root string, result *SmokeResult, passed bool) func() {
	t.Helper()
	files, dirs := treeOf(t, root)
	return func() {
		t.Helper()
		if result.Passed() != passed {
			t.Fatalf("ожидался итог запуска passed=%t", passed)
		}
		after, folders := treeOf(t, root)
		if !maps.Equal(files, after) || !slices.Equal(dirs, folders) {
			t.Fatalf("изменились файлы или папки: %v %v → %v %v", files, dirs, after, folders)
		}
	}
}

// TestSmokeFirstResult проверяет обе очередности завершения. Таймер и закрытие
// передают разные пояснения, а готовность приходит через State и FrontendReady.
func TestSmokeFirstResult(t *testing.T) {
	const timeout = "таймаут"
	const closed = "окно закрыто"
	for _, tc := range []struct {
		name, failure string
		passed        bool
	}{
		{"timeout", timeout, false},
		{"closed", closed, false},
		{"ready", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "reports", "startup.json")
			result := NewSmokeResult(path)
			calls := 0
			service := NewAppService(fakeProfile{path: root}, nil, true, func(state AppState) error {
				calls++
				return result.Complete(&state, "")
			})
			state, err := service.State()
			if err != nil {
				t.Fatal(err)
			}
			if files, dirs := treeOf(t, root); result.Passed() || calls != 0 || len(files)+len(dirs) != 0 {
				t.Fatal("чтение состояния преждевременно завершило проверку")
			}
			want := map[string]any{"appId": AppID, "passed": tc.passed, "frontendReady": tc.passed}
			if tc.passed {
				want["state"] = state
				err = service.FrontendReady()
			} else {
				if tc.failure == "" {
					t.Fatal("нет входного пояснения отказа")
				}
				want["error"] = tc.failure
				err = result.Complete(nil, tc.failure)
			}
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			expected, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			assertContractJSON(t, json.RawMessage(raw), expected)
			// Скрипты smoke-host, smoke-deb и smoke-appimage ищут именно этот признак через grep.
			if bytes.Contains(raw, []byte(`"passed": true`)) != tc.passed || result.Passed() != tc.passed {
				t.Fatalf("итог запуска не согласован с отчётом: %s", raw)
			}
			// Старая метка выявляет и повторную запись тех же байтов без ожидания по таймеру.
			stamp := time.Unix(1_700_000_000, 0)
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			if files, dirs := treeOf(t, root); len(files) != 1 || !slices.Equal(dirs, []string{"reports"}) {
				t.Fatalf("лишние файлы или каталоги: %v, %v", files, dirs)
			}
			unchanged := checkSmokeOutcome(t, root, result, tc.passed)
			if !tc.passed {
				if err := service.FrontendReady(); err != nil {
					t.Fatal(err)
				}
				unchanged()
			}
			if calls != 1 {
				t.Fatalf("вызовов готовности: %d, ожидался один", calls)
			}
			for _, late := range []string{timeout, closed} {
				if err := result.Complete(nil, late); err != nil {
					t.Fatal(err)
				}
				unchanged()
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(stamp) {
				t.Fatal("позднее завершение перезаписало отчёт")
			}
		})
	}
}

// TestSmokeWriteFailureCannotPass различает отказ создания папки и открытия файла.
// После устранения препятствия поздний ответ не должен повторять запись.
func TestSmokeWriteFailureCannotPass(t *testing.T) {
	for _, tc := range []struct {
		op, report string
		want       error
	}{
		{"mkdir", "reports/startup.json", syscall.ENOTDIR},
		{"open", "reports", syscall.EISDIR},
	} {
		t.Run(tc.op, func(t *testing.T) {
			root := t.TempDir()
			blocker := filepath.Join(root, "reports")
			if tc.op == "mkdir" {
				writeFiles(t, root, map[string]string{"reports": "исходный файл"})
			} else {
				writeFiles(t, root, map[string]string{"reports/keep": "исходный файл"})
			}
			result := NewSmokeResult(filepath.Join(root, tc.report))
			unchanged := checkSmokeOutcome(t, root, result, false)
			err := result.Complete(&AppState{}, "")
			var cause *os.PathError
			if !errors.As(err, &cause) || cause.Path != blocker || cause.Op != tc.op || !errors.Is(cause, tc.want) {
				t.Fatalf("ожидалась ошибка %s для %s (%v), получено %v", tc.op, blocker, tc.want, err)
			}
			unchanged()
			if err := os.Rename(blocker, filepath.Join(root, "saved")); err != nil {
				t.Fatal(err)
			}
			unchanged = checkSmokeOutcome(t, root, result, false)
			// При неуспехе main ещё сообщает о закрытии окна после выхода из цикла GUI.
			if err := result.Complete(nil, "завершение проверки"); err != nil {
				t.Fatal(err)
			}
			unchanged()
			if err := result.Complete(&AppState{}, ""); err != nil {
				t.Fatal(err)
			}
			unchanged()
		})
	}
}
