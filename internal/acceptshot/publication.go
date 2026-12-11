package acceptshot

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"songframe/internal/assetpackage"
	"songframe/internal/mediaadapters"
	"songframe/internal/projectfs"
	"songframe/internal/scenarioapply"
	"songframe/internal/sceneregistry"
	"songframe/internal/sceneviews"
	"songframe/internal/toolcli"
)

// beforeKitPublication — барьер проверки поздних изменений после подготовки копии.
// Штатный путь ничего не добавляет; тесты подставляют независимого писателя архива.
var beforeKitPublication = func(string) error { return nil }

// CopyKit копирует все файлы комплекта отдельными потоками. Старая история и исходники
// остаются самостоятельными байтами: подготовка новой версии не пишет в inode принятого видео.
func CopyKit(source, target string) error {
	directories := []struct {
		name string
		mode os.FileMode
	}{}
	err := filepath.WalkDir(source, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, name)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, relative)
		if entry.IsDir() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			directories = append(directories, struct {
				name string
				mode os.FileMode
			}{destination, info.Mode().Perm()})
			return os.MkdirAll(destination, 0o700)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return valueError("Комплект должен содержать обычные файлы: " + relative)
		}
		file, err := os.Open(name)
		if err != nil {
			return err
		}
		err = projectfs.WriteFileFrom(destination, file, info.Mode().Perm())
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		return err
	})
	if err != nil {
		return err
	}
	// Закрытые или доступные только для чтения папки получают исходные права после
	// копирования детей: подготовка не зависит от возможности записывать в их конечный режим.
	for index := len(directories) - 1; index >= 0; index-- {
		if err := os.Chmod(directories[index].name, directories[index].mode); err != nil {
			return err
		}
	}
	return nil
}

// kitDirectoryModes сохраняет также пустые папки и их права. Файлового списка
// недостаточно: после замены в новом комплекте иначе оставались бы старые пустые каталоги.
func kitDirectoryModes(root, prefix string, modes map[string]uint32) error {
	return filepath.WalkDir(filepath.Join(root, filepath.FromSlash(prefix)), func(name string, entry fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if entry.IsDir() {
			relative, err := filepath.Rel(root, name)
			if err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			modes[filepath.ToSlash(relative)] = uint32(info.Mode().Perm())
		}
		return nil
	})
}

// kitFiles добавляет относительные имена существующих файлов под одним корнем.
// Удаления берутся из объединения прежнего и нового дерева, поэтому лишняя старая опора не остаётся.
func kitFiles(root, prefix string, names map[string]bool) error {
	return filepath.WalkDir(filepath.Join(root, filepath.FromSlash(prefix)), func(name string, entry fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			relative, err := filepath.Rel(root, name)
			if err != nil {
				return err
			}
			names[filepath.ToSlash(relative)] = true
		}
		return nil
	})
}

// PublishKit публикует подготовленный комплект, отпечаток и представления существующим
// журналом. Снимок/копия и конечная сверка удерживают projectfs раздельно; расчёт карточек
// идёт между ними. replace сохраняет прежний комплект в принятом assets/replaced, а Recut
// передаёт false, поскольку его кандидат уже содержит все источники и историю ревизий.
func PublishKit(ctx context.Context, root, shot, candidate, fingerprint string, views, replace bool, baseline *projectfs.Snapshot) (string, error) {
	stage, err := os.MkdirTemp("", "songframe-accepted-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	local, err := mediaadapters.StateDir()
	if err != nil {
		return "", err
	}
	journal := scenarioapply.NewStore(local)
	prefix := "assets/shots/" + shot
	archive := ""
	names := map[string]bool{}
	viewNames := map[string]bool{}
	beforeDirectories := map[string]uint32{}
	err = func() error {
		lock := projectfs.LockProject(root)
		defer lock.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := projectfs.CheckWrite(root); err != nil {
			return err
		}
		if err := baseline.Verify(root); err != nil {
			return err
		}
		if err := baseline.CopyTo(root, stage); err != nil {
			return err
		}
		if err := kitFiles(root, prefix, names); err != nil {
			return err
		}
		if err := kitDirectoryModes(root, prefix, beforeDirectories); err != nil {
			return err
		}
		if replace {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(prefix))); err == nil {
				archive = "assets/replaced/" + shot + "/" + Now().Format("20060102T150405Z")
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(archive))); !os.IsNotExist(err) {
					return valueError("Папка прежнего комплекта уже существует: " + archive)
				}
				if err := CopyKit(filepath.Join(root, filepath.FromSlash(prefix)), filepath.Join(stage, filepath.FromSlash(archive))); err != nil {
					return err
				}
				if err := kitFiles(stage, archive, names); err != nil {
					return err
				}
			} else if !os.IsNotExist(err) {
				return err
			}
		}
		return nil
	}()
	if err != nil {
		return "", err
	}
	kit := filepath.Join(stage, filepath.FromSlash(prefix))
	if err := os.RemoveAll(kit); err != nil {
		return "", err
	}
	if err := CopyKit(candidate, kit); err != nil {
		return "", err
	}
	if _, err := assetpackage.ValidatePackage(filepath.Join(kit, "manifest.json"), shot, stage); err != nil {
		return "", err
	}
	if fingerprint != "" {
		if err := sceneregistry.WriteAcceptedFingerprintsLocked(stage, toolcli.Record(shot, fingerprint), true); err != nil {
			return "", err
		}
		names["plan/production-status.json"] = true
	}
	if views {
		changed, err := sceneviews.UpdateLocked(stage, false)
		if err != nil {
			return "", err
		}
		for _, name := range changed {
			names[filepath.ToSlash(name)] = true
			viewNames[filepath.ToSlash(name)] = true
		}
	}
	if err := kitFiles(stage, prefix, names); err != nil {
		return "", err
	}
	afterDirectories := map[string]uint32{}
	if err := kitDirectoryModes(stage, prefix, afterDirectories); err != nil {
		return "", err
	}
	if archive != "" {
		if err := kitDirectoryModes(stage, archive, afterDirectories); err != nil {
			return "", err
		}
	}
	directories := []scenarioapply.DirectoryChange{}
	for name, mode := range afterDirectories {
		value := mode
		directories = append(directories, scenarioapply.DirectoryChange{Path: name, NextMode: &value})
	}
	for name := range beforeDirectories {
		if _, present := afterDirectories[name]; !present {
			directories = append(directories, scenarioapply.DirectoryChange{Path: name})
		}
	}
	paths := make([]string, 0, len(names))
	for name := range names {
		paths = append(paths, name)
	}
	sort.Strings(paths)
	changes := make([]scenarioapply.Change, 0, len(paths))
	for _, name := range paths {
		change := scenarioapply.Change{Path: name}
		source := filepath.Join(stage, filepath.FromSlash(name))
		if _, err := os.Stat(source); err == nil {
			change.SourcePath = source
		} else if !os.IsNotExist(err) {
			return "", err
		}
		changes = append(changes, change)
	}
	if err := beforeKitPublication(root); err != nil {
		return "", err
	}
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := projectfs.CheckWrite(root); err != nil {
		return "", err
	}
	if err := baseline.Verify(root); err != nil {
		return "", err
	}
	// Архивы исключены из снимка текущего проекта: свободное назначение надо
	// повторно проверить под конечной границей, чтобы не заменить чужой прежний оригинал.
	if archive != "" {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(archive))); !os.IsNotExist(err) {
			if err != nil {
				return "", err
			}
			return "", valueError("Папка прежнего комплекта уже существует: " + archive)
		}
	}
	// CopyTo создаёт документы staging с закрытыми правами. Виды должны сохранить
	// права существующих файлов проекта, как при обычном sceneviews.UpdateLocked.
	for index := range changes {
		if !viewNames[changes[index].Path] || changes[index].SourcePath == "" {
			continue
		}
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(changes[index].Path)))
		if err == nil {
			mode := uint32(info.Mode().Perm())
			changes[index].NextMode = &mode
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	lock.Changed()
	changes, err = journal.Changes(root, changes)
	if err != nil {
		return "", err
	}
	if err := journal.PublishTreeLocked(root, changes, directories); err != nil {
		return "", err
	}
	if archive == "" {
		return "", nil
	}
	return filepath.Join(root, filepath.FromSlash(archive)), nil
}
