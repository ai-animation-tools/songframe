package store

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
)

// previousDocument связывает ключи из сценария с папками на этой машине.
// Порядок и подписи принадлежат сценарию и здесь не дублируются.
type previousDocument struct {
	Version int               `json:"schema_version"`
	Folders map[string]string `json:"folders"`
}

// previousPath разделяет привязки разных проектов с одинаковыми ключами частей.
// Открытие через символическую ссылку использует тот же профиль проекта.
func (s *LocalState) previousPath(project string) (string, error) {
	if project == "" || s.Dir == "" {
		return "", errors.New("Не задана папка проекта или профиля")
	}
	root, err := dynvalue.Realpath(project)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.Dir, "previous-parts", fmt.Sprintf("%x.json", sha256.Sum256([]byte(root)))), nil
}

// validate проверяет форму, но не доступность папок. После переноса
// пользователь должен иметь возможность заменить устаревший путь.
func (d previousDocument) validate(path string) error {
	invalid := &FormatError{path, "Неверный формат %s. Файл сохранён. Проверьте привязки предыдущих клипов."}
	if d.Version != 1 || d.Folders == nil {
		return invalid
	}
	for id, folder := range d.Folders {
		if strings.TrimSpace(id) == "" || !filepath.IsAbs(folder) {
			return invalid
		}
	}
	return nil
}

// PreviousFolders читает привязки текущего проекта без создания профиля.
func (s *LocalState) PreviousFolders(project string) (map[string]string, error) {
	path, err := s.previousPath(project)
	if err != nil {
		return nil, err
	}
	return readPreviousFolders(path)
}

// readPreviousFolders проверяет тот же файл, который будет заменён при записи.
func readPreviousFolders(path string) (map[string]string, error) {
	var doc previousDocument
	found, err := projectfs.ReadJSON(path, &doc)
	if err != nil {
		return nil, err
	}
	if !found {
		return map[string]string{}, nil
	}
	if err := doc.validate(path); err != nil {
		return nil, err
	}
	return doc.Folders, nil
}

// PublishPreviousFolders под блокировкой вызывающего сначала заменяет привязки.
// При отказе публикации сценария возвращает прежний файл профиля побайтно.
// Журнал проекта восстанавливает только документы внутри проекта.
func (s *LocalState) PublishPreviousFolders(project string, folders map[string]string, publish func() error) error {
	path, err := s.previousPath(project)
	if err != nil {
		return err
	}
	current, err := readPreviousFolders(path)
	if err != nil {
		return err
	}
	doc := previousDocument{Version: 1, Folders: folders}
	if err := doc.validate(path); err != nil {
		return err
	}
	if maps.Equal(current, folders) {
		return publish()
	}
	before, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := projectfs.WriteJSON(path, doc); err != nil {
		return err
	}
	if err := publish(); err != nil {
		var restore error
		if before == nil {
			restore = os.Remove(path)
		} else {
			restore = projectfs.WriteFile(path, before, 0)
		}
		if restore != nil {
			return errors.Join(err, fmt.Errorf("Не удалось восстановить привязки предыдущих клипов: %w", restore))
		}
		return err
	}
	return nil
}
