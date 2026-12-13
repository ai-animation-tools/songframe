package kling

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	"songframe/internal/providers/kling/mcp"
	"songframe/internal/toolrt"
)

// TestFetch — скачивание оригинала по HTTPS на httptest: байты файла (сигнатура PNG) без
// изменений, обрыв тела до Content-Length и HTTP-ошибка не выдаются за успех, адрес не https
// отклоняется до запроса.
func TestFetch(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 4096)...)
	var requests atomic.Int32
	handler := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		if request.Method != http.MethodGet || request.Header.Get("Accept-Encoding") != "identity" {
			t.Errorf("запрос оригинала: %s, кодирование %q", request.Method, request.Header.Get("Accept-Encoding"))
		}
		switch request.URL.Path {
		case "/ok.png":
			_, _ = writer.Write(png)
		case "/short.png":
			writer.Header().Set("Content-Length", strconv.Itoa(len(png)))
			_, _ = writer.Write(png[:100])
		default:
			http.NotFound(writer, request)
		}
	})
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	plain := httptest.NewServer(handler)
	defer plain.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	adapter := &Adapter{Client: &mcp.Client{StateDir: t.TempDir(), TLSConfig: &tls.Config{RootCAs: roots}}}
	ctx := context.Background()
	dir := t.TempDir()
	original := filepath.Join(dir, "original.png")
	if err := adapter.Fetch(ctx, server.URL+"/ok.png", original); err != nil {
		t.Fatalf("скачивание: %v", err)
	}
	if data, err := os.ReadFile(original); err != nil || !bytes.Equal(data, png) || requests.Load() != 1 {
		t.Fatalf("скачанный файл отличается или запрос повторился: %v, запросов %d", err, requests.Load())
	}

	// Fetch получает рабочий путь от mediarequest.publish. При обрыве там
	// допустима часть тела. Ошибки до чтения тела не должны открывать файл на запись.
	partial := filepath.Join(dir, "next.png.part")
	for _, tc := range []struct {
		path, kind, message string
		calls               int32
		want                []byte
	}{
		{server.URL + "/short.png", toolrt.ValueError, textFetchIncomplete, 1, png[:100]},
		{server.URL + "/missing.png", toolrt.OSError, fmt.Sprintf(textFetchHTTP, 404, "Not Found"), 1, png},
		{plain.URL + "/ok.png", toolrt.ValueError, textFetchURL, 0, png},
	} {
		if err := os.WriteFile(partial, png, 0600); err != nil {
			t.Fatal(err)
		}
		requests.Store(0)
		err := adapter.Fetch(ctx, tc.path, partial)
		var exception *toolrt.Exception
		if !errors.As(err, &exception) {
			t.Fatalf("%s: нет исключения инструмента, получено %T %v", tc.path, err, err)
		}
		if exception.Type != tc.kind || requests.Load() != tc.calls {
			t.Fatalf("%s: тип %s, запросов %d, ожидались %s и %d", tc.path, exception.Type, requests.Load(), tc.kind, tc.calls)
		}
		if err.Error() != tc.message || tc.message == "" {
			t.Fatalf("%s: сообщение %q, ожидалось %q", tc.path, err, tc.message)
		}
		for path, want := range map[string][]byte{partial: tc.want, original: png} {
			if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, want) {
				t.Fatalf("%s: файл %s, получено %d байт, ожидалось %d, ошибка %v", tc.path, path, len(data), len(want), err)
			}
		}
	}
}
