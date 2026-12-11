package scenarioapply

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"songframe/internal/projectfs"
)

// DirectoryChange задаёт конечное состояние папки исходников или принятого комплекта. nil удаляет только пустую
// папку; указатель задаёт точные права, включая 0000. Прежнее состояние читает сам журнал.
type DirectoryChange struct {
	Path     string
	NextMode *uint32
}

// directoryEntry дополняет тот же pending.json наличием и правами затронутых папок.
// Для восстановления не нужен staging: прежнее состояние полностью описано здесь.
type directoryEntry struct {
	Path       string  `json:"path"`
	BeforeMode *uint32 `json:"beforeMode"`
	NextMode   *uint32 `json:"nextMode"`
}

// copyStream — отдельная точка отказа больших файлов; прежние байтовые fault hooks
// replaceFile/writeBackup остаются у публикаций документов.
var copyStream = func(target, temporary, source string, mode os.FileMode) error {
	file, err := os.Open(source)
	if err != nil {
		return err
	}
	defer file.Close()
	if temporary == "" {
		return projectfs.WriteFileFrom(target, file, mode)
	}
	return projectfs.WriteFileFromTemporary(target, temporary, file, mode)
}

// streamed сохраняет прежний байтовый путь документов и делает удаления медиа потоковыми:
// для отката удалённого трека также нельзя читать весь прежний файл в память.
func streamed(change Change) bool {
	return change.SourcePath != "" || change.NextMode != nil ||
		(change.Next == nil && (strings.HasPrefix(change.Path, "source/") || materialTarget(change.Path)))
}

// fileDigest читает содержимое ограниченным буфером; отсутствие отличается от пустого файла.
func fileDigest(name string) (*string, error) {
	file, err := os.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return nil, err
	}
	sum := hex.EncodeToString(hash.Sum(nil))
	return &sum, nil
}

// currentDigest проверяет обычный путь проекта до потокового чтения.
func currentDigest(project, relative string) (*string, error) {
	name, err := checkedPath(project, relative)
	if err != nil {
		return nil, err
	}
	return fileDigest(name)
}

// nextState вычисляет будущие байты и права, пока источник ещё находится в staging.
// Путь источника в pending.json не попадает: после сбоя восстанавливается резерв.
func nextState(change Change) (*string, *uint32, error) {
	if change.SourcePath == "" {
		return digest(change.Next), change.NextMode, nil
	}
	if change.Next != nil {
		return nil, nil, errors.New(textUnsupportedFile(change.Path))
	}
	info, err := os.Lstat(change.SourcePath)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New(textOrdinaryPathRequired(change.Path, false))
	}
	next, err := fileDigest(change.SourcePath)
	mode := change.NextMode
	if mode == nil {
		value := uint32(info.Mode().Perm())
		mode = &value
	}
	return next, mode, err
}

// sourceChanged отбрасывает одинаковые большие файлы без их загрузки в память.
// Явная смена прав считается изменением даже при тех же байтах.
func sourceChanged(project string, change Change) (bool, error) {
	before, err := currentDigest(project, change.Path)
	if err != nil {
		return false, err
	}
	next, mode, err := nextState(change)
	if err != nil || !sameDigest(before, next) {
		return err == nil, err
	}
	if next != nil && mode != nil {
		info, err := os.Stat(filepath.Join(project, filepath.FromSlash(change.Path)))
		if err != nil {
			return false, err
		}
		return uint32(info.Mode().Perm()) != *mode, nil
	}
	return false, nil
}

// prepareStream сохраняет прежний файл потоком и заранее выбирает собственный временный
// путь. Даже убийство процесса внутри io.Copy оставит обнаружимую запись для восстановления.
func prepareStream(project, directory string, index int, change Change) (entry, error) {
	before, err := currentDigest(project, change.Path)
	if err != nil {
		return entry{}, err
	}
	next, mode, err := nextState(change)
	if err != nil {
		return entry{}, err
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return entry{}, err
	}
	item := entry{Path: change.Path, Before: before, Next: next, NextMode: mode, Stream: true}
	item.Temporary = path.Join(path.Dir(change.Path), "."+path.Base(change.Path)+".songframe-"+hex.EncodeToString(nonce)+".tmp")
	temporary, err := checkedPath(project, item.Temporary)
	if err != nil {
		return entry{}, err
	}
	if info, err := lstat(temporary); err != nil || info != nil {
		if err == nil {
			err = fs.ErrExist
		}
		return entry{}, err
	}
	if before != nil {
		name := fmt.Sprintf("%d.bak", index)
		target := filepath.Join(project, filepath.FromSlash(change.Path))
		if err := copyStream(filepath.Join(directory, name), "", target, 0o600); err != nil {
			return entry{}, err
		}
		info, err := os.Stat(target)
		if err != nil {
			return entry{}, err
		}
		mode := uint32(info.Mode().Perm())
		item.Mode, item.Backup = &mode, &name
	}
	return item, nil
}

// validTemporary разрешает только соседний служебный файл с одноразовым именем этого
// писателя. Произвольный путь из повреждённого журнала не может стать целью удаления.
func validTemporary(target, temporary string) bool {
	if !relativePath(temporary) || path.Dir(target) != path.Dir(temporary) {
		return false
	}
	prefix := "." + path.Base(target) + ".songframe-"
	base := path.Base(temporary)
	if !strings.HasPrefix(base, prefix) || !strings.HasSuffix(base, ".tmp") {
		return false
	}
	nonce := strings.TrimSuffix(strings.TrimPrefix(base, prefix), ".tmp")
	data, err := hex.DecodeString(nonce)
	return err == nil && len(data) == 16 && strings.ToLower(nonce) == nonce
}

// applyTree — общий исполнитель: папки подготавливаются перед файлами и завершаются после
// них. Байтовые публикации по-прежнему проходят через apply и его прежние точки отказа.
func applyTree(project string, record journal, changes []Change) error {
	if err := createDirectories(project, record.Directories, true); err != nil {
		return err
	}
	for index, change := range changes {
		// Расход получает новую папку только после её переноса. При отказе любой из
		// двух операций общий pending.json возвращает весь пакет и прежние деньги.
		if record.Move != nil && change.Path == "plan/spend.json" {
			continue
		}
		item := record.Files[index]
		if !item.Stream {
			if err := apply(project, []Change{change}); err != nil {
				return err
			}
			continue
		}
		target, err := checkedPath(project, change.Path)
		if err != nil {
			return err
		}
		if item.Next == nil {
			err = removeFile(target)
		} else {
			temporary, checkErr := checkedPath(project, item.Temporary)
			if checkErr != nil {
				return checkErr
			}
			mode := os.FileMode(0o600)
			if item.NextMode != nil {
				mode = os.FileMode(*item.NextMode)
			}
			if change.SourcePath != "" {
				err = copyStream(target, temporary, change.SourcePath, mode)
			} else {
				err = projectfs.WriteFileFromTemporary(target, temporary, bytes.NewReader(change.Next), mode)
			}
		}
		if err != nil {
			return err
		}
	}
	if record.Move != nil {
		if err := renameDirectory(filepath.Join(project, filepath.FromSlash(record.Move.From)), filepath.Join(project, filepath.FromSlash(record.Move.To))); err != nil {
			return err
		}
		for _, change := range changes {
			if change.Path == "plan/spend.json" {
				if err := apply(project, []Change{change}); err != nil {
					return err
				}
			}
		}
	}
	return finishDirectories(project, record.Directories, true)
}

// restoreStream возвращает точные прежние права и байты, используя тот же собственный
// временный путь, который записан до первой замены. Отсутствовавший файл удаляется.
func restoreStream(project, directory string, item entry) error {
	target := filepath.Join(project, filepath.FromSlash(item.Path))
	if item.Backup == nil {
		return removeFile(target)
	}
	mode := os.FileMode(0o600)
	if item.Mode != nil {
		mode = os.FileMode(*item.Mode)
	}
	return copyStream(target, filepath.Join(project, filepath.FromSlash(item.Temporary)),
		filepath.Join(directory, *item.Backup), mode)
}

// removeOwnedTemporaries вызывается только после полной проверки конфликтов и резервов.
// Случайные временные файлы других операций и внешние файлы здесь не удаляются.
func removeOwnedTemporaries(project string, record journal) error {
	for _, item := range record.Files {
		if item.Temporary == "" {
			continue
		}
		name, err := checkedPath(project, item.Temporary)
		if err != nil {
			return err
		}
		if err := ignoreMissing(os.Remove(name)); err != nil {
			return err
		}
	}
	return nil
}

// sourceDirectory ограничивает явные операции каталогами исходников и принятых комплектов; у остальных областей
// допускаются только недостающие родители уже разрешённой файловой цели.
func sourceDirectory(name string) bool {
	return relativePath(name) && (name == "source" || strings.HasPrefix(name, "source/") || acceptedMaterialDirectory.MatchString(name))
}

// prepareDirectories дополняет явные изменения недостающими родителями новых файлов.
// Фактические права после umask определяются вне проекта, до записи pending.json.
func prepareDirectories(project string, files []Change, changes []DirectoryChange) ([]directoryEntry, error) {
	byPath := map[string]directoryEntry{}
	for _, change := range changes {
		if !sourceDirectory(change.Path) || change.NextMode != nil && *change.NextMode > 0o777 {
			return nil, errors.New(textUnsupportedFile(change.Path))
		}
		if _, duplicate := byPath[change.Path]; duplicate {
			return nil, errors.New(textDuplicateFile(change.Path))
		}
		name, err := checkedPathKind(project, change.Path, true)
		if err != nil {
			return nil, err
		}
		info, err := lstat(name)
		if err != nil {
			return nil, err
		}
		item := directoryEntry{Path: change.Path, NextMode: change.NextMode}
		if info != nil {
			mode := uint32(info.Mode().Perm())
			item.BeforeMode = &mode
		}
		byPath[change.Path] = item
	}
	var defaultMode *uint32
	parents := []string{}
	for _, file := range files {
		if file.SourcePath == "" && file.Next == nil {
			continue
		}
		parents = append(parents, file.Path)
	}
	for _, item := range changes {
		if item.NextMode != nil {
			parents = append(parents, item.Path)
		}
	}
	for _, target := range parents {
		for parent := path.Dir(target); parent != "."; parent = path.Dir(parent) {
			if item, explicit := byPath[parent]; explicit {
				if item.NextMode == nil {
					return nil, errors.New(textUnsupportedFile(parent))
				}
				continue
			}
			name, err := checkedPathKind(project, parent, true)
			if err != nil {
				return nil, err
			}
			info, err := lstat(name)
			if err != nil {
				return nil, err
			}
			if info != nil {
				continue
			}
			if defaultMode == nil {
				mode, err := newDirectoryMode()
				if err != nil {
					return nil, err
				}
				defaultMode = &mode
			}
			byPath[parent] = directoryEntry{Path: parent, NextMode: defaultMode}
		}
	}
	result := []directoryEntry{}
	for _, item := range byPath {
		if item.BeforeMode == nil && item.NextMode == nil || item.BeforeMode != nil && item.NextMode != nil && *item.BeforeMode == *item.NextMode {
			continue
		}
		result = append(result, item)
	}
	slices.SortFunc(result, func(left, right directoryEntry) int { return strings.Compare(left.Path, right.Path) })
	filePaths := map[string]bool{}
	for _, file := range files {
		filePaths[file.Path] = true
	}
	if err := validDirectoryEntries(result, filePaths); err != nil {
		return nil, err
	}
	return result, nil
}

// newDirectoryMode получает тот же результат 0777 с учётом umask, который даёт MkdirAll.
// Пробная папка лежит вне проекта и не участвует в публикации или восстановлении.
func newDirectoryMode() (uint32, error) {
	probe, err := os.MkdirTemp("", "songframe-directory-mode-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(probe)
	name := filepath.Join(probe, "directory")
	if err := os.Mkdir(name, 0o777); err != nil {
		return 0, err
	}
	info, err := os.Stat(name)
	if err != nil {
		return 0, err
	}
	return uint32(info.Mode().Perm()), nil
}

// validDirectoryEntries не даёт журналу объявить файлом и каталогом один путь либо
// удалить чужую папку. Вне исходников и выбранных комплектов разрешены только родители файлов этой же публикации.
func validDirectoryEntries(entries []directoryEntry, files map[string]bool) error {
	seen := map[string]bool{}
	for _, item := range entries {
		allowed := sourceDirectory(item.Path)
		for name := range files {
			allowed = allowed || relativePath(item.Path) && strings.HasPrefix(name, item.Path+"/")
		}
		// Архив из одних пустых папок не имеет файловых записей. Его недостающие
		// родители всё равно принадлежат публикации; менять существующие корни этим нельзя.
		if !allowed && item.BeforeMode == nil && item.NextMode != nil && relativePath(item.Path) {
			for _, child := range entries {
				if sourceDirectory(child.Path) && child.NextMode != nil && strings.HasPrefix(child.Path, item.Path+"/") {
					allowed = true
				}
			}
		}
		if !allowed || seen[item.Path] || files[item.Path] ||
			item.BeforeMode == nil && item.NextMode == nil ||
			item.BeforeMode != nil && *item.BeforeMode > 0o777 || item.NextMode != nil && *item.NextMode > 0o777 {
			return errors.New(textRecoveryFormatInvalid)
		}
		seen[item.Path] = true
	}
	return nil
}

// orderedDirectories задаёт порядок по глубине: создание идёт от родителей к детям,
// удаление — обратно. Равная глубина сортируется по пути для воспроизводимых отказов.
func orderedDirectories(entries []directoryEntry, deepest bool) []directoryEntry {
	result := append([]directoryEntry(nil), entries...)
	slices.SortFunc(result, func(left, right directoryEntry) int {
		diff := strings.Count(left.Path, "/") - strings.Count(right.Path, "/")
		if deepest {
			diff = -diff
		}
		if diff != 0 {
			return diff
		}
		return strings.Compare(left.Path, right.Path)
	})
	return result
}

// createDirectories оставляет владельцу доступ до окончания файловых замен. Окончательные
// права выставляются последним шагом; промежуточный режим также распознаёт восстановление.
func createDirectories(project string, entries []directoryEntry, next bool) error {
	for _, item := range orderedDirectories(entries, false) {
		mode := item.BeforeMode
		if next {
			mode = item.NextMode
		}
		if mode == nil {
			continue
		}
		name, err := checkedPathKind(project, item.Path, true)
		if err != nil {
			return err
		}
		info, err := lstat(name)
		if err != nil {
			return err
		}
		if info == nil {
			if err := os.Mkdir(name, os.FileMode(*mode)|0o700); err != nil {
				return err
			}
			if err := os.Chmod(name, os.FileMode(*mode)|0o700); err != nil {
				return err
			}
		}
	}
	return nil
}

// restoreDirectoriesBefore создаёт исчезнувшие прежние папки до возврата файлов.
func restoreDirectoriesBefore(project string, entries []directoryEntry) error {
	return createDirectories(project, entries, false)
}

// finishDirectories удаляет лишь пустые папки и восстанавливает точные права сохранившихся.
// Повтор после прерывания безопасен: отсутствующая удаляемая папка уже имеет нужное состояние.
func finishDirectories(project string, entries []directoryEntry, next bool) error {
	for _, item := range orderedDirectories(entries, true) {
		mode := item.BeforeMode
		if next {
			mode = item.NextMode
		}
		name, err := checkedPathKind(project, item.Path, true)
		if err != nil {
			return err
		}
		if mode == nil {
			err = ignoreMissing(os.Remove(name))
		} else {
			err = os.Chmod(name, os.FileMode(*mode))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// validateDirectories проверяет конфликты до первой операции отката. Каталог операции
// не может скрывать новый внешний файл: известны только файлы, папки и временные имена журнала.
func validateDirectories(project, directory string, record journal) error {
	known := map[string]bool{}
	if record.Move != nil {
		known[record.Move.To] = true
	}
	for _, item := range record.Files {
		known[item.Path] = true
		if item.Temporary != "" {
			if _, err := checkedPath(project, item.Temporary); err != nil {
				return err
			}
			known[item.Temporary] = true
		}
	}
	for _, item := range record.Directories {
		known[item.Path] = true
	}
	for _, item := range record.Directories {
		name, err := checkedPathKind(project, item.Path, true)
		if err != nil {
			return err
		}
		info, err := lstat(name)
		if err != nil {
			return err
		}
		if info == nil {
			if item.BeforeMode != nil && item.NextMode != nil {
				return errors.New(textRecoveryConflict(item.Path, directory))
			}
			continue
		}
		mode := uint32(info.Mode().Perm())
		matches := func(want *uint32) bool { return want != nil && (mode == *want || mode == *want|0o700) }
		if !matches(item.BeforeMode) && !matches(item.NextMode) {
			return errors.New(textRecoveryConflict(item.Path, directory))
		}
		if item.BeforeMode != nil && item.NextMode != nil {
			continue
		}
		children, err := os.ReadDir(name)
		if err != nil {
			return err
		}
		for _, child := range children {
			if !known[item.Path+"/"+child.Name()] {
				return errors.New(textRecoveryConflict(item.Path+"/"+child.Name(), directory))
			}
		}
	}
	return nil
}
