package projectfs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"songframe/internal/project"
	"sort"
	"strings"
	"sync"
)

// ProjectLock удерживает согласованное чтение или публикацию одного проекта в процессе.
// Журнал остаётся владельцем восстановления после сбоя; блокировка только исключает
// пересечение живых писателей. Вложенный вызов использует явный метод Locked владельца.
type ProjectLock struct{ state *projectState }

// projectState хранит замок и номер завершённой записи; путь раскрывает ссылки, как ключ проекта.
type projectState struct {
	mu       sync.Mutex
	revision uint64
}

var projectLocks = struct {
	sync.Mutex
	entries map[string]*projectState
}{entries: map[string]*projectState{}}

// LockProject берёт общую границу снимка/публикации. Подготовка медиа выполняется между
// двумя захватами; перед заменами Snapshot проверяется снова уже под тем же замком.
func LockProject(root string) *ProjectLock {
	key, _ := filepath.Abs(root)
	if real, err := filepath.EvalSymlinks(key); err == nil {
		key = real
	}
	projectLocks.Lock()
	state := projectLocks.entries[key]
	if state == nil {
		state = &projectState{}
		projectLocks.entries[key] = state
	}
	projectLocks.Unlock()
	state.mu.Lock()
	return &ProjectLock{state: state}
}

// Revision возвращает номер публикации под удерживаемой блокировкой.
func (l *ProjectLock) Revision() uint64 { return l.state.revision }

// Changed отмечает запись, в том числе частичную перед неудачным откатом.
func (l *ProjectLock) Changed() { l.state.revision++ }

// Unlock завершает согласованное чтение или публикацию; повторный вызов не нужен.
func (l *ProjectLock) Unlock() { l.state.mu.Unlock() }

// Snapshot — байтовый снимок входов и представлений: исчезновение, появление и замена
// файла одинаково отменяют публикацию старой копии. Из рабочих попыток входят workflow, опоры и происхождение кадров, но не журналы заданий и временное видео.
type Snapshot struct {
	files map[string][32]byte
	// include сохраняет отбор входов для повторной сверки того же снимка.
	include func(string) bool
}

// snapshotExcluded отделяет входы представлений от заданий и их staging; исключения
// привязаны к полному пути, поэтому одноимённый исходник пользователя не теряется.
func snapshotExcluded(name string) bool {
	parts := strings.Split(name, "/")
	if len(parts) == 4 && parts[0] == "assets" && parts[1] == "effects" && strings.HasPrefix(parts[3], "render-") && strings.HasSuffix(parts[3], ".tmp.mp4") {
		return true
	}
	for _, prefix := range []string{"plan/montage-history", "plan/derived-history", "plan/derived", "plan/montage", "plan/animatic/.cache", "assets/replaced"} {
		if name == prefix || strings.HasPrefix(name, prefix+"/") {
			return true
		}
	}
	if len(parts) >= 3 && parts[0] == "assets" && parts[1] == "shots" {
		return strings.HasPrefix(parts[2], ".accept-") || strings.HasPrefix(parts[len(parts)-1], ".recut-")
	}
	return filepath.Base(name) == ".git"
}

// snapshotFile исключает из рабочих попыток журналы заданий и видео: представления
// читают workflow, опорные изображения и происхождение кадров, включая появление нового кандидата.
func snapshotFile(name string) bool {
	if strings.HasPrefix(name, "plan/batches/") || strings.HasPrefix(name, "plan/awaiting/") {
		// Квитанция continuity участвует в том же снимке, что её PNG: представления
		// не публикуются по смеси старой связи с источником и нового изображения.
		if filepath.Base(name) == "workflow.json" || (filepath.Base(name) == "manifest.json" && filepath.Base(filepath.Dir(name)) == "continuity") {
			return true
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".avif", ".tif", ".tiff":
			return true
		}
		return false
	}
	return true
}

// SnapshotProject читает входы plan/assets/source и ROADMAP под LockProject.
// Хеши вычисляются по байтам: изменение медиа с прежним именем также обнаруживается.
func SnapshotProject(root string) (*Snapshot, error) {
	return snapshotProject(root, snapshotFile)
}

// SnapshotProjectExcluding сохраняет обычный состав снимка без выходов самого задания.
// Повторная сверка использует тот же отбор: staging экспорта не становится входом публикации.
func SnapshotProjectExcluding(root string, exclude func(string) bool) (*Snapshot, error) {
	return snapshotProject(root, func(name string) bool { return snapshotFile(name) && (exclude == nil || !exclude(name)) })
}

// SnapshotProjectSelected читает только входы конкретного решения. Оценка сохранения
// не должна перечитывать архивные медиа и производные представления ради своей версии.
func SnapshotProjectSelected(root string, include func(string) bool) (*Snapshot, error) {
	return snapshotProject(root, include)
}

// SnapshotProjectIncluding добавляет входы владельца к обычному снимку представлений.
// Сохранение сценария включает активные запросы производства, которые обычным представлениям
// не нужны; повторный Verify использует ровно тот же отбор.
func SnapshotProjectIncluding(root string, extra func(string) bool) (*Snapshot, error) {
	return snapshotProject(root, func(name string) bool { return snapshotFile(name) || extra != nil && extra(name) })
}

// snapshotProject читает общий набор корней с выбранными файлами; журналы и staging по-прежнему
// исключаются до отбора, чтобы незавершённая публикация не становилась своим собственным входом.
func snapshotProject(root string, include func(string) bool) (*Snapshot, error) {
	result := &Snapshot{files: map[string][32]byte{}, include: include}
	for _, folder := range []string{"plan", "assets", "source", "ROADMAP.md"} {
		err := filepath.WalkDir(filepath.Join(root, folder), func(path string, entry fs.DirEntry, err error) error {
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if snapshotExcluded(rel) {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.IsDir() || !include(rel) {
				return nil
			}
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			hash := sha256.New()
			_, err = io.Copy(hash, file)
			closeErr := file.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
			var sum [32]byte
			copy(sum[:], hash.Sum(nil))
			result.files[rel] = sum
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// ErrSnapshotChanged отличает расхождение снимков от ошибки чтения входов.
// Повтор публикации требует подготовки по текущим файлам проекта.
var ErrSnapshotChanged = errors.New("Проект изменился во время подготовки. Повторите действие по текущим данным.")

// Verify отказывает до первой замены, если общий снимок изменился во время подготовки.
// Вызывающий удерживает LockProject до фиксации журнала или полного отката.
func (s *Snapshot) Verify(root string) error {
	include := s.include
	if include == nil {
		include = snapshotFile
	}
	current, err := snapshotProject(root, include)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(s.files, current.files) {
		return ErrSnapshotChanged
	}
	return nil
}

// Digest связывает версию решения с выбранными путями и точными байтами снимка.
// Сортировка и разделители исключают зависимость от обхода map; появление и удаление файла
// меняют версию так же, как замена содержимого. Файлы повторно с диска не читаются.
func (s *Snapshot) Digest(include func(string) bool) string {
	paths := make([]string, 0, len(s.files))
	for name := range s.files {
		if include == nil || include(name) {
			paths = append(paths, name)
		}
	}
	sort.Strings(paths)
	hash := sha256.New()
	for _, name := range paths {
		_, _ = hash.Write([]byte(name + "\x00"))
		sum := s.files[name]
		_, _ = hash.Write(sum[:])
		_, _ = hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// CopyTo создаёт отдельную копию уже захваченного снимка для расчёта представлений.
// Медиа связываются с исходным inode: штатные писатели заменяют их атомарно; документы
// копируются, чтобы пересчёт в staging не менял исходный проект.
func (s *Snapshot) CopyTo(root, target string) error {
	for name := range s.files {
		source, dest := filepath.Join(root, filepath.FromSlash(name)), filepath.Join(target, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return err
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".mp4", ".mp3", ".wav", ".ogg", ".flac", ".m4a":
			if err := os.Link(source, dest); err == nil {
				continue
			}
		}
		data, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		if err := os.WriteFile(dest, data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// LockFileProject удерживает проект файла, если путь лежит в распознанной папке проекта.
// Внутренние писатели рабочих пакетов знают путь файла; локальное состояние вне проекта
// остаётся вне этой границы. Вызывать только без уже удерживаемого LockProject.
func LockFileProject(path string) *ProjectLock {
	root, found := project.RootForPath(path)
	if !found {
		return nil
	}
	return LockProject(root)
}
