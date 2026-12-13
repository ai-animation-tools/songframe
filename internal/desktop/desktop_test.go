package desktop

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"songframe/internal/process"
)

// TestOpenPathLinuxFolder проверяет адрес папки и единственный резервный запуск.
// Совпадающие объяснения двух команд не должны скрыть подмену причины отказа.
func TestOpenPathLinuxFolder(t *testing.T) {
	first, last := errors.New("отказ"), errors.New("отказ")
	for _, tc := range []struct {
		name              string
		primary, fallback error
	}{
		{"show", nil, nil},
		{"fallback", first, nil},
		{"failed", first, last},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var calls []string
			d := Desktop{
				Platform: "linux",
				Open:     func(string) error { t.Fatal("нативное открытие папки"); return nil },
				Run: func(command string, args ...string) error {
					calls = append(calls, command)
					switch command {
					case "gdbus":
						uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(dir)}).String()
						want := []string{"call", "--session", "--dest", "org.freedesktop.FileManager1",
							"--object-path", "/org/freedesktop/FileManager1", "--method", "org.freedesktop.FileManager1.ShowFolders",
							`["` + uri + `"]`, ""}
						if !strings.HasPrefix(uri, "file:///") || !slices.Equal(args, want) {
							t.Fatalf("ShowFolders: %q", args)
						}
						return tc.primary
					case "xdg-open":
						if !slices.Equal(args, []string{dir}) {
							t.Fatalf("xdg-open: %q", args)
						}
						return tc.fallback
					default:
						t.Fatalf("лишняя команда %q", command)
						return nil
					}
				},
			}
			err := d.OpenPath(dir)
			want := []string{"gdbus"}
			if tc.primary != nil {
				want = append(want, "xdg-open")
			}
			if !slices.Equal(calls, want) || !errors.Is(err, tc.fallback) {
				t.Fatalf("команды %v, итог %v", calls, err)
			}
			if tc.fallback != nil && err.Error() != fmt.Sprintf(textOpenFailed, dir, tc.fallback.Error()) {
				t.Fatalf("сообщение о папке: %v", err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatalf("содержимое папки: %v %v", entries, err)
			}
		})
	}
}

// TestOpenPathErrorsAndFiles различает отказ до запуска и ошибку самого приложения.
// После каждого действия сверяем число вызовов, аргумент и исходный файл.
func TestOpenPathErrorsAndFiles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "текст.txt")
	if err := os.WriteFile(file, []byte("строка"), 0o600); err != nil {
		t.Fatal(err)
	}
	var opened []string
	var failure error
	d := Desktop{
		Platform: "linux",
		Run: func(string, ...string) error {
			t.Fatal("системная команда для файла")
			return nil
		},
		Open: func(path string) error { opened = append(opened, path); return failure },
	}
	check := func(want ...string) {
		t.Helper()
		if !slices.Equal(opened, want) {
			t.Fatalf("открыты %q, ожидались %q", opened, want)
		}
		opened = nil
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(file) {
			t.Fatalf("состав папки: %v %v", entries, err)
		}
		if data, err := os.ReadFile(file); err != nil || string(data) != "строка" {
			t.Fatalf("исходный файл: %q %v", data, err)
		}
	}
	if err := d.OpenPath(file); err != nil {
		t.Fatal(err)
	}
	check(file)

	missing := file + "-нет"
	err := d.OpenPath(missing)
	var pathErr *os.PathError
	if !errors.Is(err, os.ErrNotExist) || !errors.As(err, &pathErr) || pathErr.Path != missing {
		t.Fatalf("отсутствующий путь: %v", err)
	}
	check()
	if !strings.Contains(err.Error(), missing) || err.Error() != fmt.Sprintf(textPathUnavailable, missing) {
		t.Fatalf("сообщение о пути: %v", err)
	}

	failure = errors.New("нет приложения")
	err = d.OpenPath(file)
	if !errors.Is(err, failure) {
		t.Fatalf("ошибка открытия: %v", err)
	}
	check(file)
	if !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), failure.Error()) ||
		err.Error() != fmt.Sprintf(textOpenFailed, file, failure.Error()) {
		t.Fatalf("сообщение приложения: %v", err)
	}
}

// TestReadText задаёт границу в байтах независимо от константы приложения.
// Даже при одинаковом объяснении отличаем сбой чтения от отказа до него.
func TestReadText(t *testing.T) {
	limit := strings.Repeat("я", 1<<20)
	failure := errors.New(ErrTextTooLarge.Error())
	for _, tc := range []struct {
		name, input string
		reads       int
		wantErr     error
	}{
		{"small", "строка", 1, nil},
		{"limit", limit, 1, nil},
		{"over", limit + "!", 0, ErrTextTooLarge},
		{"missing", "", 0, os.ErrNotExist},
		{"failed", "строка", 1, failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "текст.txt")
			if tc.wantErr != os.ErrNotExist {
				if err := os.WriteFile(file, []byte(tc.input), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			reads := 0
			text, err := readText(file, func(path string) ([]byte, error) {
				reads++
				if path != file {
					t.Fatalf("чтение чужого файла %q", path)
				}
				if tc.wantErr == failure {
					return []byte("часть"), failure
				}
				return os.ReadFile(path)
			})
			want := tc.input
			if tc.wantErr != nil {
				want = ""
			}
			if reads != tc.reads || !errors.Is(err, tc.wantErr) || text != want {
				t.Fatalf("чтений %d, получено %d байт, ошибка %v", reads, len(text), err)
			}
		})
	}
}

// TestReadTextLimitMessage проверяет видимый размер отдельно от решения о чтении.
func TestReadTextLimitMessage(t *testing.T) {
	if ErrTextTooLarge.Error() != fmt.Sprintf(textTooLarge, 2, textMegabytes) {
		t.Fatalf("сообщение о пределе: %v", ErrTextTooLarge)
	}
}

// TestRunCommandMessages отличает отсутствие команды от её ненулевого выхода.
// Текст stderr принадлежит внешней программе и должен дойти без подмены.
func TestRunCommandMessages(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("сценарии используют POSIX sh")
	}
	const missing = "songframe-нет-такой-команды"
	err := RunCommand(missing)
	var start *process.StartError
	if !errors.As(err, &start) || start.Path != missing || !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("отсутствующая команда: %v", err)
	}
	if !strings.Contains(err.Error(), missing) || err.Error() != fmt.Sprintf(textCommandMissing, missing) {
		t.Fatalf("сообщение о команде: %v", err)
	}

	const detail = "причина"
	err = RunCommand("sh", "-c", `echo "$1" >&2; exit 3`, "sh", detail)
	var exit *process.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("код выхода: %v", err)
	}
	if err.Error() != detail {
		t.Fatalf("stderr: %v", err)
	}
	if err := RunCommand("sh", "-c", "exit 0"); err != nil {
		t.Fatal(err)
	}
}
