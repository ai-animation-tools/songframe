package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"

	fd "github.com/ai-animation-tools/frameduet/project"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/status"
	"songframe/internal/wire"
)

// SheetWorkspace передаёт документ FrameDuet без преобразования в формат клипа.
// Адреса рабочих копий живут только до открытия следующего документа.
type SheetWorkspace struct {
	Document   string          `json:"document"`
	Originals  []SheetOriginal `json:"originals"`
	HasDraft   bool            `json:"hasDraft"`
	Generation int             `json:"generation"`
}

// SheetOriginal связывает идентификатор оригинала с копией в рабочей библиотеке.
type SheetOriginal struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Fingerprint string `json:"fingerprint"`
}

// SheetImport дополняет данные просмотра записью для документа редактора.
type SheetImport struct {
	SheetOriginal
	Name   string  `json:"name"`
	Path   string  `json:"path"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// SheetsService держит одну библиотеку для открытого редактора. После открытия
// другого документа запоздавшие записи прежнего поколения не должны попасть в него.
type SheetsService struct {
	mu       sync.Mutex
	media    MediaRegistry
	localDir string
	library  *fd.WorkingLibrary
	session  *fd.Session
	root     string
	revision int
	exports  string
}

// NewSheetsService создаёт библиотеку без записи в проект и профиль.
func NewSheetsService(media MediaRegistry, localDir string) *SheetsService {
	return &SheetsService{media: media, localDir: localDir, library: fd.NewWorkingLibrary(filepath.Join(localDir, "frameduet", "cache"))}
}

func sheetPath(root string) string {
	return filepath.Join(root, "frameduet", "project.frameduet")
}

// Open выдаёт сохранённую версию без удаления черновика. Только явный выбор
// recover или discard открывает восстановленную версию или снимает черновик.
func (s *SheetsService) Open(ctx context.Context, project, mode string) (SheetWorkspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := dynvalue.Realpath(project)
	if err != nil {
		return SheetWorkspace{}, err
	}
	if status.ReadMarker(root) == nil {
		return SheetWorkspace{}, &missingMarkerError{root}
	}
	draft := filepath.Join(s.localDir, "frameduet", fmt.Sprintf("%x", sha256.Sum256([]byte(root))))
	session := fd.NewSession(s.library, draft)
	hasDraft, err := session.HasDraft()
	if err != nil {
		return SheetWorkspace{}, err
	}
	var snapshot fd.Snapshot
	switch mode {
	case "open", "discard":
		path := sheetPath(root)
		_, err = os.Lstat(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			snapshot, err = s.library.Reset()
		case err == nil:
			snapshot, err = s.library.ReadSnapshot(ctx, path)
		}
		// В основной библиотеке мог пропасть оригинал, который уцелел
		// в черновике. До выбора версии окно не использует документ.
		// Повторное чтение с discard покажет ошибку и сохранит черновик.
		if err != nil && mode == "open" && hasDraft && ctx.Err() == nil {
			return wire.Done(SheetWorkspace{HasDraft: true}, nil)
		}
		if err == nil && mode == "discard" {
			err = session.DiscardDraft(snapshot.Generation, 0)
			hasDraft = false
		}
	case "recover":
		snapshot, err = session.Recover(ctx)
		hasDraft = false
	default:
		return SheetWorkspace{}, errors.New("Неизвестный способ открытия проекта FrameDuet.")
	}
	if err != nil {
		return SheetWorkspace{}, err
	}
	s.root, s.session, s.revision = root, session, 0
	data, err := fd.EncodeDocument(snapshot.Document)
	if err != nil {
		return SheetWorkspace{}, err
	}
	result := SheetWorkspace{Document: string(data), Generation: snapshot.Generation, HasDraft: hasDraft}
	for _, item := range snapshot.Originals {
		view, err := s.original(item)
		if err != nil {
			return SheetWorkspace{}, err
		}
		result.Originals = append(result.Originals, view)
	}
	return wire.Done(result, nil)
}

func (s *SheetsService) original(item fd.ImportedOriginal) (SheetOriginal, error) {
	result := SheetOriginal{ID: item.ID, Fingerprint: item.Fingerprint}
	err := s.library.ReadOriginal(item.ID, func(_ fd.ImportedOriginal, file *os.File) error {
		url, err := s.media.Register(file.Name())
		result.URL = url
		return err
	})
	return result, err
}

func (s *SheetsService) current(project string, generation int) error {
	root, err := dynvalue.Realpath(project)
	if err != nil {
		return err
	}
	if root != s.root || generation != s.library.Generation() {
		return fd.ErrDocumentReplaced
	}
	return nil
}

// Import принимает пути формы исходников относительно клипа или выбранные на диске файлы.
// Только ручное сохранение переносит рабочие копии в папку редактора в клипе.
func (s *SheetsService) Import(ctx context.Context, project string, generation int, paths []string) ([]SheetImport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.current(project, generation); err != nil {
		return nil, err
	}
	var result []SheetImport
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			path = filepath.Clean(filepath.FromSlash(path))
			if !filepath.IsLocal(path) || !strings.HasPrefix(filepath.ToSlash(path), "source/") {
				return nil, errors.New("Выберите изображение в исходниках клипа или укажите полный путь к файлу.")
			}
			path = filepath.Join(s.root, path)
		}
		item, err := s.library.ImportInto(ctx, path, generation)
		if err != nil {
			return nil, err
		}
		view, err := s.original(item)
		if err != nil {
			return nil, err
		}
		result = append(result, SheetImport{SheetOriginal: view, Name: item.Name, Path: item.Path, Width: item.Width, Height: item.Height})
	}
	return wire.Done(result, nil)
}

// Save хранит черновик с собственными оригиналами в профиле. У пустого черновика
// особый смысл — пользователь отменил изменения до сохранённой редакции.
func (s *SheetsService) Save(ctx context.Context, project string, generation, revision int, document string, draft bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.current(project, generation); err != nil {
		return err
	}
	if revision < s.revision {
		if draft {
			return nil
		}
		return fd.ErrDocumentReplaced
	}
	s.revision = revision
	if draft && document == "" {
		return s.session.DiscardDraft(generation, revision)
	}
	doc, err := fd.DecodeDocument([]byte(document))
	if err != nil {
		return err
	}
	if draft {
		return s.session.WriteDraft(ctx, generation, revision, doc)
	}

	lock := projectfs.LockProject(s.root)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(s.root); err != nil {
		return err
	}
	path := sheetPath(s.root)
	dir := filepath.Dir(path)
	if err := os.Mkdir(dir, 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return errors.New("Для проекта FrameDuet нужна отдельная папка frameduet внутри клипа.")
	}
	// Recover открывает документ без пути. У клипа одно постоянное назначение,
	// поэтому пишем снимок и при первом сохранении, и поверх основной версии.
	if err := s.library.WriteSnapshot(ctx, path, *doc); err != nil {
		return err
	}
	lock.Changed()
	if err := s.session.DiscardDraft(generation, revision); err != nil {
		return fmt.Errorf("Проект FrameDuet сохранён, но не удалось снять черновик: %w", err)
	}
	return nil
}

// Export готовит файл для формы. У каждой выдачи своя папка, чтобы
// одинаковые имена в ещё не сохранённом наборе не затирали друг друга.
func (s *SheetsService) Export(project, name, data string, video bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.current(project, s.library.Generation()); err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", fmt.Errorf("Прочитать PNG из редактора: %w", err)
	}
	if video {
		raw, err = videoSheetPNG(raw)
		if err != nil {
			return "", err
		}
	}
	if s.exports == "" {
		s.exports, err = os.MkdirTemp("", "songframe-sheets-")
		if err != nil {
			return "", err
		}
	}
	dir, err := os.MkdirTemp(s.exports, "image-")
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(name), ".png") {
		name += ".png"
	}
	if !filepath.IsLocal(name) || filepath.Base(name) != name || name == ".png" {
		name = "sheet.png"
	}
	path := filepath.Join(dir, name)
	if err := s.library.WritePNG(path, raw); err != nil {
		return "", err
	}
	if _, err := s.media.Register(path); err != nil {
		return "", err
	}
	return path, nil
}

// Canvas может кодировать непрозрачный лист в RGBA. PNG-кодер Go запишет
// его в RGB, сохранив цвета. Реальную прозрачность оставляем на проверку провайдера.
func videoSheetPNG(data []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	// В типе цвета IHDR маска 4 означает наличие отдельного альфа-канала.
	if data[25]&4 == 0 {
		return data, nil
	}
	if opaque, ok := img.(interface{ Opaque() bool }); !ok || !opaque.Opaque() {
		return data, nil
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// ServiceShutdown освобождает рабочие копии и временные экспорты после закрытия форм.
func (s *SheetsService) ServiceShutdown() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return errors.Join(s.library.Close(), os.RemoveAll(s.exports))
}
