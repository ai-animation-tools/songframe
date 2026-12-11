package media

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// versionServer не открывает listener: синтетический HTTP-запрос исполняется прямо обработчиком.
func versionServer(t *testing.T, data string) (*Server, string, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "источник.mp4")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(data))
	server := &Server{roots: map[string]struct{}{sameKey(root): {}}, files: map[string]struct{}{}, baseURL: "http://synthetic.invalid"}
	return server, path, hex.EncodeToString(sum[:])
}

// versionRequest позволяет подменить исходник после закрепления, в момент начала ответа.
// Поток ServeContent при этом обязан читать выбранные байты, а не изменённый живой файл.
type versionResponse struct {
	*httptest.ResponseRecorder
	before func()
}

func (w *versionResponse) WriteHeader(code int) {
	if w.before != nil {
		f := w.before
		w.before = nil
		f()
	}
	w.ResponseRecorder.WriteHeader(code)
}

// TestVersionedMediaRejectsChangedBytes проверяет замену с теми же размером и временем:
// повторный Range не может воспользоваться прошлой проверкой или вернуть новый материал.
func TestVersionedMediaRejectsChangedBytes(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		t.Run(method, func(t *testing.T) {
			s, path, digest := versionServer(t, "old-video")
			address := FileURL(s.baseURL, path) + "?sha256=" + digest
			request := httptest.NewRequest(method, address, nil)
			request.Header.Set("Range", "bytes=0-2")
			good := httptest.NewRecorder()
			s.ServeHTTP(good, request)
			if good.Code != http.StatusPartialContent || method == http.MethodGet && good.Body.String() != "old" {
				t.Fatalf("выбранный Range не прочитан: %d %q", good.Code, good.Body.String())
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("new-video"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			changed := httptest.NewRecorder()
			s.ServeHTTP(changed, request)
			if changed.Code != http.StatusConflict || strings.Contains(changed.Body.String(), "new-video") {
				t.Fatalf("подменённый материал выдан: %d %q", changed.Code, changed.Body.String())
			}
		})
	}
}

// TestVersionedMediaPinsResponse проверяет и inplace-запись после начала ответа,
// и прежнюю выдачу без версии: проверяемый режим не меняет обычные URL приложения.
func TestVersionedMediaPinsResponse(t *testing.T) {
	s, path, digest := versionServer(t, "old-video")
	response := &versionResponse{ResponseRecorder: httptest.NewRecorder(), before: func() {
		if err := os.WriteFile(path, []byte("new-video"), 0600); err != nil {
			t.Fatal(err)
		}
	}}
	s.ServeHTTP(response, httptest.NewRequest(http.MethodGet, FileURL(s.baseURL, path)+"?sha256="+digest, nil))
	if response.Code != http.StatusOK || response.Body.String() != "old-video" {
		t.Fatalf("ответ прочитал изменённый inode: %d %q", response.Code, response.Body.String())
	}
	plain := httptest.NewRecorder()
	s.ServeHTTP(plain, httptest.NewRequest(http.MethodGet, FileURL(s.baseURL, path)+"?v=cache", nil))
	if plain.Body.String() != "new-video" {
		t.Fatal("обычный URL перестал читать текущий файл")
	}
}

// TestVersionedMediaRequiresExactToken не даёт пустой/повторной версии отключить защиту
// и сохраняет ограничение разрешённых файлов для отдельного окна.
func TestVersionedMediaRequiresExactToken(t *testing.T) {
	s, path, digest := versionServer(t, "old-video")
	for _, query := range []string{"sha256=", "sha256=unknown", "sha256=" + digest + "&sha256=" + digest, "sha256=" + strings.ToUpper(digest)} {
		t.Run(query, func(t *testing.T) {
			address := FileURL(s.baseURL, path) + "?" + query
			response := httptest.NewRecorder()
			s.ServeHTTP(response, httptest.NewRequest(http.MethodGet, address, nil))
			if response.Code != http.StatusBadRequest || s.ContainsURL(address) {
				t.Fatalf("некорректная версия разрешена: %d", response.Code)
			}
		})
	}
	address := FileURL(s.baseURL, path) + "?sha256=" + digest
	if !s.ContainsURL(address) || s.ContainsURL(address+"&unrelated=1") || s.ContainsURL(address+"#other") {
		t.Fatal("границы URL отдельного окна изменились")
	}
	delete(s.roots, sameKey(filepath.Dir(path)))
	response := httptest.NewRecorder()
	s.ServeHTTP(response, httptest.NewRequest(http.MethodGet, address, nil))
	if response.Code != http.StatusNotFound || s.ContainsURL(address) {
		t.Fatal("проверка версии разрешила чужой путь")
	}
}
