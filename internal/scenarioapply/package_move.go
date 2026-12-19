package scenarioapply

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// DirectoryMove переносит один рабочий пакет внутри проекта без копирования медиа.
// Внешние временные пакеты сюда не входят: журнал восстановления владеет только проектом.
type DirectoryMove struct {
	From string
	To   string
}

// moveNode — точный состав перемещаемого дерева до публикации. Отпечатки файлов
// позволяют отказать при внешней правке, а наличие и права папок сохраняются rename.
type moveNode struct {
	Path      string  `json:"path"`
	Directory bool    `json:"directory"`
	Mode      uint32  `json:"mode"`
	Digest    *string `json:"digest,omitempty"`
}

// directoryMoveEntry — перенос в прежнем pending.json, без отдельного журнала.
type directoryMoveEntry struct {
	From  string     `json:"from"`
	To    string     `json:"to"`
	Nodes []moveNode `json:"nodes"`
}

// renameDirectory — точка отказа переименования; между файловыми системами операция
// отказывает до расхода. Копирование большого пакета под общей блокировкой не выполняется.
var renameDirectory = renamePackageDirectory

// renamePackageDirectory фиксирует rename перед удалением pending.json. Как у атомарной
// записи projectfs, Sync родителей — дополнительное усиление там, где ОС поддерживает его.
func renamePackageDirectory(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	for _, directory := range []string{filepath.Dir(from), filepath.Dir(to)} {
		if file, err := os.Open(directory); err == nil {
			_ = file.Sync()
			_ = file.Close()
		}
	}
	return nil
}

// packageDirectory разрешает только отдельную папку рабочего пакета; служебные предложения
// и корни batches/awaiting не перемещаются и не попадают в восстановление.
func packageDirectory(name string) bool {
	parts := strings.Split(name, "/")
	return relativePath(name) && len(parts) == 3 && parts[0] == "plan" &&
		(parts[1] == "batches" || parts[1] == "awaiting") && parts[2] != "proposals"
}

// movedFilePath находит файл в фактической папке пакета после незавершённого переноса.
func movedFilePath(record journal, name string, moved bool) string {
	if moved && record.Move != nil && strings.HasPrefix(name, record.Move.From+"/") {
		return record.Move.To + strings.TrimPrefix(name, record.Move.From)
	}
	return name
}

// Внутри пакета меняются только документы со ссылками на собственные кадры.
func moveDocument(from, name string) bool {
	return name == from+"/workflow.json" || name == from+"/keyframe-prompts.json" || name == "plan/spend.json"
}

// prepareMove фиксирует состав обычного дерева, не копируя оригиналы. Хеши читаются
// потоком под границей снимка; сама публикация выполняет только rename и запись документов.
func prepareMove(project string, move DirectoryMove, changes []Change) (*directoryMoveEntry, error) {
	if !packageDirectory(move.From) || !packageDirectory(move.To) || move.From == move.To {
		return nil, errors.New("Неверные папки переноса рабочего пакета.")
	}
	for _, change := range changes {
		if !moveDocument(move.From, change.Path) || change.SourcePath != "" || change.Next == nil ||
			change.Path == "plan/spend.json" && change.NextMode != nil {
			return nil, errors.New(textUnsupportedFile(change.Path))
		}
	}
	source, err := checkedPathKind(project, move.From, true)
	if err != nil {
		return nil, err
	}
	target, err := checkedPathKind(project, move.To, true)
	if err != nil {
		return nil, err
	}
	if info, err := lstat(target); err != nil || info != nil {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("Папка назначения рабочего пакета уже существует.")
	}
	record := &directoryMoveEntry{From: move.From, To: move.To, Nodes: []moveNode{}}
	err = filepath.WalkDir(source, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return errors.New(textOrdinaryPathRequired(move.From, info.IsDir()))
		}
		relative, err := filepath.Rel(source, name)
		if err != nil {
			return err
		}
		node := moveNode{Path: filepath.ToSlash(relative), Directory: info.IsDir(), Mode: uint32(info.Mode().Perm())}
		if !node.Directory {
			node.Digest, err = fileDigest(name)
			if err != nil {
				return err
			}
		}
		record.Nodes = append(record.Nodes, node)
		return nil
	})
	return record, err
}

// validMoveRecord проверяет адресную область переноса и полный состав дерева до
// восстановления: повреждённый pending.json не разрешает переименовать чужую папку.
func validMoveRecord(record journal) error {
	move := record.Move
	if move == nil {
		return nil
	}
	invalid := errors.New(textRecoveryFormatInvalid)
	if !packageDirectory(move.From) || !packageDirectory(move.To) || move.From == move.To || len(move.Nodes) == 0 {
		return invalid
	}
	seen, directories := map[string]bool{}, map[string]bool{}
	for index, node := range move.Nodes {
		if node.Mode > 0o777 || index == 0 && (node.Path != "." || !node.Directory) ||
			index > 0 && (!relativePath(node.Path) || !directories[path.Dir(node.Path)]) ||
			seen[node.Path] || node.Directory && node.Digest != nil || !node.Directory && (node.Digest == nil || !sha256Hex.MatchString(*node.Digest)) {
			return invalid
		}
		seen[node.Path] = true
		directories[node.Path] = node.Directory
	}
	for _, file := range record.Files {
		if !moveDocument(move.From, file.Path) || file.Next == nil ||
			file.Path == "plan/spend.json" && file.Stream {
			return invalid
		}
	}
	if !seen["workflow.json"] || directories["workflow.json"] {
		return invalid
	}
	return nil
}

// validateMove отличает исходное и перенесённое дерево до первого действия отката.
// Оба пути одновременно, неизвестный файл, иные байты либо права — внешний конфликт.
func validateMove(project, directory string, record journal) (bool, error) {
	move := record.Move
	if move == nil {
		return false, nil
	}
	source, err := checkedPathKind(project, move.From, true)
	if err != nil {
		return false, err
	}
	target, err := checkedPathKind(project, move.To, true)
	if err != nil {
		return false, err
	}
	sourceInfo, err := lstat(source)
	if err != nil {
		return false, err
	}
	targetInfo, err := lstat(target)
	if err != nil {
		return false, err
	}
	if (sourceInfo == nil) == (targetInfo == nil) {
		return false, errors.New(textRecoveryConflict(move.From, directory))
	}
	moved := targetInfo != nil
	base := source
	if moved {
		base = target
	}
	seen := map[string]bool{}
	nodes := make(map[string]moveNode, len(move.Nodes))
	for _, node := range move.Nodes {
		nodes[node.Path] = node
	}
	files, temporaries := map[string]entry{}, map[string]bool{}
	for _, file := range record.Files {
		files[file.Path] = file
		if file.Temporary != "" {
			temporaries[file.Temporary] = true
		}
	}
	err = filepath.WalkDir(base, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(base, name)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		originalPath := move.From + "/" + relative
		if temporaries[originalPath] && entry.Type().IsRegular() {
			return nil
		}
		node, known := nodes[relative]
		if !known {
			return errors.New(textRecoveryConflict(name, directory))
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		mode := uint32(info.Mode().Perm())
		if node.Directory != info.IsDir() || !info.IsDir() && !info.Mode().IsRegular() {
			return errors.New(textRecoveryConflict(name, directory))
		}
		seen[relative] = true
		if node.Directory {
			if mode != node.Mode {
				return errors.New(textRecoveryConflict(name, directory))
			}
			return nil
		}
		sum, err := fileDigest(name)
		if err != nil {
			return err
		}
		if file, changed := files[originalPath]; changed {
			before := sameDigest(sum, file.Before) && mode == node.Mode
			next := sameDigest(sum, file.Next) && (file.NextMode == nil && mode == node.Mode || file.NextMode != nil && mode == *file.NextMode)
			if before || next {
				return nil
			}
			return errors.New(textRecoveryConflict(name, directory))
		}
		if !sameDigest(sum, node.Digest) || mode != node.Mode {
			return errors.New(textRecoveryConflict(name, directory))
		}
		return nil
	})
	if err == nil && len(seen) != len(move.Nodes) {
		err = errors.New(textRecoveryConflict(move.From, directory))
	}
	return moved, err
}

// PublishMoveLocked публикует workflow, переименование пакета и расход одним журналом.
// Вызывающий удерживает LockProject от проверки пакета до завершения публикации или отката.
func (s Store) PublishMoveLocked(project string, move DirectoryMove, changes []Change) error {
	return s.publishMoveLocked(project, changes, nil, &move)
}
