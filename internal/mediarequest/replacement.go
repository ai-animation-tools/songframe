package mediarequest

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/mediaadapters"
	"songframe/internal/projectfs"
	"songframe/internal/requestsnapshot"
	"songframe/internal/scenarioapply"
	"songframe/internal/shotworkflow"
	"songframe/internal/toolrt"
)

// ReplaceManual готовит замену штатным AttachManual в отдельной копии. Оригинал,
// сведения попытки, вопрос просмотра и удаление прежней сводки публикуются одним
// журналом: до его фиксации любая ошибка оставляет прежнее видео доступным.
func ReplaceManual(ctx context.Context, root, directory, file string, meta ManualMeta) (*toolrt.Dict, error) {
	return replaceManual(ctx, root, directory, file, meta, mediaadapters.StateDir)
}

// replaceManual получает профиль от вызывающего инструмента: журнал публикации
// должен оказаться там же, где приложение восстанавливает его при открытии проекта.
func replaceManual(ctx context.Context, root, directory, file string, meta ManualMeta, resolveLocalDir func() (string, error)) (*toolrt.Dict, error) {
	root = toolrt.ResolvePath(root)
	work, err := WorkPath(root, directory)
	if err != nil {
		return nil, err
	}
	relative, err := filepath.Rel(root, work)
	if err != nil || !scenarioapply.AllowedTarget(filepath.ToSlash(filepath.Join(relative, "original.mp4"))) {
		return nil, valueError(textNotManualResult)
	}
	lock := projectfs.LockProject(root)
	err = projectfs.CheckWrite(root)
	lock.Unlock()
	if err != nil {
		return nil, err
	}
	var result *toolrt.Dict
	err = withLock(work, func() error {
		stage, err := os.MkdirTemp("", "songframe-manual-replacement-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		packageDir := filepath.Dir(work)
		packageRelative := filepath.ToSlash(filepath.Dir(relative))
		stagedWork := filepath.Join(stage, relative)
		stagedPackage := filepath.Dir(stagedWork)
		var snapshot *projectfs.Snapshot
		var changes []scenarioapply.Change
		// Снимок включает оригинал и все входы попытки: обычный снимок представлений
		// исключает видео и attempt.json. Копируются только документы для AttachManual.
		err = func() error {
			lock := projectfs.LockProject(root)
			defer lock.Unlock()
			if err := projectfs.CheckWrite(root); err != nil {
				return err
			}
			if err := replaceableManual(root, packageDir, work, packageRelative); err != nil {
				return err
			}
			snapshot, err = projectfs.SnapshotProjectSelected(root, func(name string) bool {
				return strings.HasPrefix(name, packageRelative+"/") && filepath.Base(name) != ".lock" || name == "plan/production-status.json"
			})
			if err != nil {
				return err
			}
			for _, name := range []string{filepath.Join(relative, "request.json"), filepath.Join(relative, "attempt.json"), filepath.Join(filepath.Dir(relative), "workflow.json")} {
				checked, err := scenarioapply.CheckedPath(root, filepath.ToSlash(name))
				if err != nil {
					return err
				}
				if err := os.MkdirAll(filepath.Dir(filepath.Join(stage, name)), 0o700); err != nil {
					return err
				}
				if err := requestsnapshot.CopyFile(checked, filepath.Join(stage, name)); err != nil {
					return err
				}
			}
			return filepath.WalkDir(filepath.Join(packageDir, "preview"), func(name string, entry fs.DirEntry, err error) error {
				if errors.Is(err, os.ErrNotExist) {
					return nil
				}
				if err != nil {
					return err
				}
				if entry.IsDir() {
					return nil
				}
				relative, err := filepath.Rel(root, name)
				if err != nil {
					return err
				}
				if _, err := scenarioapply.CheckedPath(root, filepath.ToSlash(relative)); err != nil {
					return err
				}
				changes = append(changes, scenarioapply.Change{Path: filepath.ToSlash(relative)})
				return nil
			})
		}()
		if err != nil {
			return err
		}
		_, state, err := LoadAttempt(stagedWork, false)
		if err != nil {
			return err
		}
		// Сохраняем идентичность запроса и дополнительные поля состояния. Прежние
		// сведения результата снимаются только в копии, до штатной проверки нового файла.
		state.Set("status", "manual_pending")
		for _, key := range []string{"downloads", "manual_result", "manual_generation", "pending_originals"} {
			state.Delete(key)
		}
		if err := writeState(stagedWork, state); err != nil {
			return err
		}
		result, err = AttachManual(stage, stagedWork, file, meta)
		if err != nil {
			return err
		}
		for _, args := range [][]string{{"set-stage", "--dir", stagedPackage, "downloaded"}, {"ask", "--dir", stagedPackage, "--stage", "downloaded"}} {
			output := shotworkflow.Run(stage, args)
			if output.Code != 0 {
				return errors.New(strings.TrimSpace(output.Stderr))
			}
		}
		for _, name := range []string{filepath.Join(relative, "original.mp4"), filepath.Join(relative, "attempt.json"), filepath.Join(filepath.Dir(relative), "workflow.json")} {
			changes = append(changes, scenarioapply.Change{Path: filepath.ToSlash(name), SourcePath: filepath.Join(stage, name)})
		}
		local, err := resolveLocalDir()
		if err != nil {
			return err
		}
		lock := projectfs.LockProject(root)
		defer lock.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := projectfs.CheckWrite(root); err != nil {
			return err
		}
		if err := snapshot.Verify(root); err != nil {
			return err
		}
		// Черновики монтажа исключены из общего Snapshot: заново проверяем их
		// ссылки под границей публикации, включая созданные во время копирования.
		if err := replaceableManual(root, packageDir, work, packageRelative); err != nil {
			return err
		}
		defer lock.Changed()
		return scenarioapply.NewStore(local).PublishLocked(root, changes)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// replaceableManual повторяет ограничения замены в момент работы задания: после
// запуска попытка могла стать принятой либо попасть в сохранённый черновик монтажа.
func replaceableManual(root, packageDir, work, relative string) error {
	request, state, err := LoadAttempt(work, false)
	if err != nil {
		return err
	}
	if request.Value("mode") != "manual" || state.Value("status") != "downloaded" || !toolrt.Truthy(state.Value("manual_result")) || state.Has("pending_originals") {
		return valueError(textNotManualResult)
	}
	value, err := readJSON(filepath.Join(packageDir, "workflow.json"))
	if err != nil {
		return err
	}
	workflow, ok := value.(*toolrt.Dict)
	if !ok || workflow.Value("stage") == "accepted" || workflow.Value("request_dir") != filepath.Base(work) {
		return valueError(textNotManualResult)
	}
	entries, err := os.ReadDir(filepath.Join(root, "plan", "montage"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		draft, err := readJSON(filepath.Join(root, "plan", "montage", entry.Name()))
		if err != nil {
			return err
		}
		clips, _ := get(draft, "clips")
		items, _ := clips.([]any)
		for _, clip := range items {
			path, _ := get(clip, "path")
			name, _ := path.(string)
			if strings.HasPrefix(strings.ReplaceAll(name, `\`, "/"), relative+"/") {
				return valueError("Видео попытки используется сохранённым черновиком монтажа: " + entry.Name())
			}
		}
	}
	return nil
}
