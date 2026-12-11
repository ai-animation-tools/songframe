package media

import (
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"songframe/internal/projectfs"
)

// expectedSHA отличает обычный URL от запроса выбранной версии. Пустое, повторное или
// повреждённое значение не может незаметно отключить проверку и открыть текущие байты.
func expectedSHA(query url.Values) (string, error) {
	values, exists := query["sha256"]
	if !exists {
		return "", nil
	}
	if len(values) != 1 || len(values[0]) != 64 || strings.ToLower(values[0]) != values[0] {
		return "", fmt.Errorf("Неверная версия материала. Выберите его заново.")
	}
	data, err := hex.DecodeString(values[0])
	if err != nil || len(data) != 32 {
		return "", fmt.Errorf("Неверная версия материала. Выберите его заново.")
	}
	return values[0], nil
}

// serveVersioned отдаёт только проверенную отдельную копию выбранного материала.
// Каждый Range проверяет текущий источник заново; замена пути или запись в прежний inode
// после закрепления не меняет байты ответа. Временная копия живёт только до конца запроса
// вне дерева проекта и удаляется при успехе, отказе и отмене клиента.
func (s *Server) serveVersioned(w http.ResponseWriter, r *http.Request, path, expected string) {
	if r.Context().Err() != nil {
		return
	}
	work, err := os.MkdirTemp("", "songframe-media-version-")
	if err != nil {
		http.Error(w, "Не удалось подготовить выбранный материал.", http.StatusInternalServerError)
		return
	}
	defer os.RemoveAll(work)
	pinned := filepath.Join(work, "material")
	copyErr := func() error {
		lock := projectfs.LockFileProject(path)
		if lock != nil {
			defer lock.Unlock()
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("Материал недоступен.")
		}
		return projectfs.CopyVerifiedFile(path, pinned, expected)
	}()
	if copyErr != nil {
		http.Error(w, "Материал изменился или недоступен. Выберите его заново.", http.StatusConflict)
		return
	}
	if r.Context().Err() != nil {
		return
	}
	file, err := os.Open(pinned)
	if err != nil {
		http.Error(w, "Не удалось открыть выбранный материал.", http.StatusInternalServerError)
		return
	}
	defer file.Close()
	if contentType := mediaType(path); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("ETag", `"`+expected+`"`)
	// Нулевая дата не подменяет версию временем временной копии: условные запросы опираются на ETag.
	http.ServeContent(w, r, filepath.Base(path), time.Time{}, file)
}
