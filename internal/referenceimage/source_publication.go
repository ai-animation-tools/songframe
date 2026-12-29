package referenceimage

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"songframe/internal/filedigest"
	"songframe/internal/projectfs"
	"songframe/internal/scenarioapply"
	"songframe/internal/sourceedit"
)

// SourceSaver владеет публикацией формы исходников в журнале приложения.
// Общая граница удерживает снимок и финальную публикацию; подготовка медиа выполняется
// между ними на отдельном дереве и одинаково безопасна с кастингом и без него.
type SourceSaver struct {
	Journal scenarioapply.Store
	// ViewApprovals добавляет к той же записи решения, проверенные до смены видов.
	ViewApprovals func(project, stage string) []scenarioapply.Change
}

// beforeSourcePublish — точка позднего отказа после подготовки, до первой замены проекта.
var beforeSourcePublish = func(string) error { return nil }

// SaveSources готовит файлы, опись, кастинг и карту references вне рабочего проекта.
// Существующий журнал учитывает также удалённые файлы, пустые каталоги и права: перезапуск
// восстанавливает весь набор, даже если пользователь отказался повторять сохранение.
func (s SourceSaver) SaveSources(ctx context.Context, project string, input sourceedit.Input, probe sourceedit.DurationProbe) (json.RawMessage, error) {
	stage, err := os.MkdirTemp("", "songframe-source-save-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	var snapshot *projectfs.Snapshot
	var before map[string]sourceEntry
	var pinned map[string]bool
	var retained map[string]bool
	err = func() error {
		lock := projectfs.LockProject(project)
		defer lock.Unlock()
		for _, name := range []string{"source", "plan/project.json", "plan/cast.json", "plan/scenes.json"} {
			from := filepath.Join(project, filepath.FromSlash(name))
			info, err := os.Lstat(from)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if name == "source" {
				// Ссылка в копии всё ещё указывала бы в живую папку. Проверяем общую границу
				// обычных путей журнала до подготовки, чтобы staging не мог записать наружу.
				if err := ordinarySourceTree(from); err != nil {
					return err
				}
			}
			to := filepath.Join(stage, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
				return err
			}
			if err := place(from, to, info); err != nil {
				return err
			}
		}

		var err error
		snapshot, err = projectfs.SnapshotProjectIncluding(project, func(name string) bool {
			return (strings.HasPrefix(name, "plan/batches/") || strings.HasPrefix(name, "plan/awaiting/")) && strings.HasSuffix(name, ".json")
		})
		if err != nil {
			return err
		}
		before, err = sourceTree(project)
		if err != nil {
			return err
		}
		pinned = pinnedSet(project)
		retained, err = sourceDependencies(project)
		return err
	}()
	if err != nil {
		return nil, err
	}
	result, err := prepareSources(ctx, stage, input, probe, pinned, retained, func() error { return projectfs.CheckWrite(project) })
	if err != nil {
		return nil, err
	}
	prepared, err := sourceTree(stage)
	if err != nil {
		return nil, err
	}
	// Удержание адреса не разрешает заменить байты новым промптом или другим входом.
	// Проверяем подготовленную копию до публикации; отказ сохраняет весь живой комплект.
	for name := range retained {
		old, exists := before["source/"+name]
		next, kept := prepared["source/"+name]
		if !exists || !kept || old.sum != next.sum || old.mode != next.mode {
			return nil, fmt.Errorf("Исходник source/%s используется готовыми материалами или попыткой и должен сохраниться без изменений.", name)
		}
	}
	if err := beforeSourcePublish(project); err != nil {
		return nil, err
	}
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if err := snapshot.Verify(project); err != nil {
		return nil, err
	}
	current, err := sourceTree(project)
	if err != nil {
		return nil, err
	}
	currentRetained, err := sourceDependencies(project)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(before, current) || !reflect.DeepEqual(pinned, pinnedSet(project)) || !reflect.DeepEqual(retained, currentRetained) {
		return nil, fmt.Errorf("Исходники или их использование изменились во время подготовки. Повторите сохранение.")
	}
	files, directories, err := sourceChanges(project, stage, s.Journal)
	if err != nil {
		return nil, err
	}
	if len(files)+len(directories) > 0 {
		if s.ViewApprovals != nil {
			files = append(files, s.ViewApprovals(project, stage)...)
		}
		defer lock.Changed()
	}
	if err := s.Journal.PublishTreeLocked(project, files, directories); err != nil {
		return nil, err
	}
	return result, nil
}

// ordinarySourceTree проверяет исходники до клонирования: копия не должна сохранять ссылки,
// через которые штатный sourceedit записал бы файлы рабочего проекта до публикации журнала.
func ordinarySourceTree(root string) error {
	return filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			relative, _ := filepath.Rel(filepath.Dir(root), name)
			return fmt.Errorf("Путь исходников %s должен быть обычным файлом или папкой; ссылка сохранена без изменений.", filepath.ToSlash(relative))
		}
		return nil
	})
}

// sourceEntry хранит состояние готового файла или папки без загрузки медиа в память.
type sourceEntry struct {
	path string
	mode os.FileMode
	sum  string
}

// sourceTree читает собственные файлы формы и состав каталогов; совпадающие медиа сравниваются
// потоковым отпечатком. Тип записи проверяется публикацией, ссылки не становятся её целями.
func sourceTree(root string) (map[string]sourceEntry, error) {
	result := map[string]sourceEntry{}
	err := filepath.WalkDir(filepath.Join(root, "source"), func(full string, entry fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		item := sourceEntry{path: full, mode: info.Mode()}
		if info.Mode().IsRegular() {
			var ok bool
			item.sum, ok = filedigest.File(full)
			if !ok {
				return fmt.Errorf("Не удалось прочитать исходник %s.", filepath.ToSlash(relative))
			}
		} else if !info.IsDir() {
			return fmt.Errorf("Исходник %s должен быть обычным файлом или папкой.", filepath.ToSlash(relative))
		}
		result[filepath.ToSlash(relative)] = item
		return nil
	})
	return result, err
}

// sourceChanges перечисляет только отличия подготовленного дерева, затем согласованные JSON.
// Права берутся из готового файла после штатного sourceedit, а не вычисляются повторно по umask.
func sourceChanges(project, stage string, journal scenarioapply.Store) ([]scenarioapply.Change, []scenarioapply.DirectoryChange, error) {
	before, err := sourceTree(project)
	if err != nil {
		return nil, nil, err
	}
	after, err := sourceTree(stage)
	if err != nil {
		return nil, nil, err
	}
	names := map[string]bool{}
	for name := range before {
		names[name] = true
	}
	for name := range after {
		names[name] = true
	}
	ordered := make([]string, 0, len(names))
	for name := range names {
		ordered = append(ordered, name)
	}
	sort.Strings(ordered)
	files := []scenarioapply.Change{}
	directories := []scenarioapply.DirectoryChange{}
	for _, name := range ordered {
		old, had := before[name]
		next, has := after[name]
		if had && has && old.mode == next.mode && old.sum == next.sum {
			continue
		}
		if had && has && old.mode.IsDir() != next.mode.IsDir() {
			return nil, nil, fmt.Errorf("Путь %s меняет тип записи.", name)
		}
		directory := had && old.mode.IsDir() || has && next.mode.IsDir()
		var mode *uint32
		if has {
			value := uint32(next.mode.Perm())
			mode = &value
		}
		if directory {
			directories = append(directories, scenarioapply.DirectoryChange{Path: name, NextMode: mode})
			continue
		}
		change := scenarioapply.Change{Path: name, NextMode: mode}
		if has {
			change.SourcePath = next.path
		}
		files = append(files, change)
	}
	for _, name := range []string{"plan/cast.json", "plan/scenes.json"} {
		data, err := scenarioapply.ReadFile(stage, name)
		if err != nil {
			return nil, nil, err
		}
		candidates, err := journal.Changes(project, []scenarioapply.Change{{Path: name, Next: data}})
		if err != nil {
			return nil, nil, err
		}
		files = append(files, candidates...)
	}
	return files, directories, nil
}
