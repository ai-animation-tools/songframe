package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"songframe/internal/desktop"
)

// shellFileBase подставляет только адрес, поэтому тест не запускает медиасервер.
type shellFileBase struct{ FileServer }

func (shellFileBase) BaseURL() string { return "http://synthetic.invalid" }

func TestShellFileBasePathRules(t *testing.T) {
	service := NewShellService(shellFileBase{}, nil, nil, nil)
	want := FileBaseInfo{URL: "http://synthetic.invalid", Windows: runtime.GOOS == "windows"}
	if got, err := service.FileBase(); err != nil || got != want {
		t.Fatalf("параметры адреса: %+v, %v", got, err)
	}
	if _, err := NewShellService(nil, nil, nil, nil).FileBase(); err == nil {
		t.Fatal("адрес без медиасервера")
	}
}

// shellFiles учитывает только разрешения от чтения, без выбора файла в диалоге.
type shellFiles struct {
	FileServer
	allowed []string
}

func (s *shellFiles) AllowFile(path string) { s.allowed = append(s.allowed, path) }

// TestShellReadText проверяет передачу текста без правок и разрешение ровно
// одного пути после успеха. Ни чтение, ни отказ не должны менять исходники.
func TestShellReadText(t *testing.T) {
	const lyrics = "  Куплет\r\nПрипев\n"
	input := map[string]string{
		"песня.txt": lyrics,
		"идея.txt":  strings.Repeat("x", desktop.TextLimit+1),
	}
	for _, tc := range []struct {
		name, want string
		wantErr    error
	}{
		{"песня.txt", lyrics, nil},
		{"идея.txt", "", desktop.ErrTextTooLarge},
		{"нет.txt", "", os.ErrNotExist},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, input)
			files, dirs := treeOf(t, dir)
			server := &shellFiles{}
			service := NewShellService(server, nil, nil, nil)
			path := filepath.Join(dir, tc.name)
			text, err := service.ReadText(path)
			if text != tc.want || !errors.Is(err, tc.wantErr) {
				t.Fatalf("получено %d байт, ошибка %v", len(text), err)
			}
			if tc.wantErr == desktop.ErrTextTooLarge && err.Error() != tc.wantErr.Error() {
				t.Fatalf("изменилось сообщение о размере: %v", err)
			}
			var pathErr *os.PathError
			if tc.wantErr == os.ErrNotExist && (!errors.As(err, &pathErr) || pathErr.Path != path) {
				t.Fatalf("ошибка другого пути: %v", err)
			}
			var want []string
			if tc.wantErr == nil {
				want = []string{path}
			}
			if !slices.Equal(server.allowed, want) {
				t.Fatalf("разрешены пути %q, ожидались %q", server.allowed, want)
			}
			after, folders := treeOf(t, dir)
			if !maps.Equal(files, after) || !slices.Equal(dirs, folders) {
				t.Fatal("изменилось содержимое папки")
			}
		})
	}
}

// TestOpenExternal — браузер ОС получает только веб-адреса: пути, file: и javascript: отклоняются.
func TestOpenExternal(t *testing.T) {
	opened := []string{}
	service := NewShellService(nil, nil, func(address string) error {
		opened = append(opened, address)
		return nil
	}, nil)
	for _, address := range []string{"https://example.test/app?a=1", "http://example.test"} {
		if err := service.OpenExternal(address); err != nil {
			t.Fatalf("%s: %v", address, err)
		}
	}
	for _, address := range []string{"", "/clip/source", "file:///etc/passwd", "javascript:alert(1)", "https://"} {
		if err := service.OpenExternal(address); err == nil {
			t.Fatalf("%q открыт", address)
		}
	}
	if len(opened) != 2 {
		t.Fatalf("открыто %v", opened)
	}
	if err := NewShellService(nil, nil, nil, nil).OpenExternal("https://example.test"); err == nil {
		t.Fatal("без браузера ОС ошибки нет")
	}
}

// TestClipboardText — текст буфера отдаётся как есть, отказ Wails и отсутствие буфера — ошибкой.
func TestClipboardText(t *testing.T) {
	service := NewShellService(nil, nil, nil, func() (string, bool) { return "строка\nвторая", true })
	if text, err := service.ClipboardText(); err != nil || text != "строка\nвторая" {
		t.Fatalf("%q, %v", text, err)
	}
	if _, err := NewShellService(nil, nil, nil, func() (string, bool) { return "", false }).ClipboardText(); err == nil {
		t.Fatal("отказ буфера без ошибки")
	}
	if _, err := NewShellService(nil, nil, nil, nil).ClipboardText(); err == nil {
		t.Fatal("без буфера ошибки нет")
	}
}

// fakeFullscreen — окно, запоминающее последний запрошенный режим.
type fakeFullscreen struct{ calls []bool }

func (w *fakeFullscreen) Fullscreen() application.Window { w.calls = append(w.calls, true); return nil }
func (w *fakeFullscreen) UnFullscreen()                  { w.calls = append(w.calls, false) }

// TestSetFullscreen — режим меняется у вызвавшего окна; вызов не из окна отклоняется.
func TestSetFullscreen(t *testing.T) {
	service := NewShellService(nil, nil, nil, nil)
	window := &fakeFullscreen{}
	ctx := context.WithValue(context.Background(), application.WindowKey, window)
	if err := service.SetFullscreen(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := service.SetFullscreen(ctx, false); err != nil {
		t.Fatal(err)
	}
	if len(window.calls) != 2 || !window.calls[0] || window.calls[1] {
		t.Fatalf("вызовы %v", window.calls)
	}
	if err := service.SetFullscreen(context.Background(), true); err == nil {
		t.Fatal("вызов не из окна без ошибки")
	}
}
