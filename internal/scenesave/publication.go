package scenesave

import (
	"errors"
	"os"
	"path/filepath"
	"sort"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfile"
	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
)

// Saver публикует обычное сохранение страницы тем же журналом, что сценарные предложения.
// Каталог состояния передаёт оболочка: после аварии резерв найдёт уже существующий Recover.
// Функции пакета без Saver предназначены для подготовки результата в отдельной копии.
type Saver struct {
	Journal scenarioapply.Store
	// ViewApprovals добавляет к той же записи решения, проверенные до смены видов.
	ViewApprovals func(project, stage string) []scenarioapply.Change
	// PreviousDraft связывает выбор по планам с порядком и путями черновика.
	// Эти данные участвуют только в версии, в документ проекта не попадают.
	PreviousDraft string
	// PublishPrevious под блокировкой проекта оборачивает запись журнала
	// заменой привязок профиля с откатом при отказе.
	PublishPrevious func(publish func() error) error
	// castDecision сверяет источники вне блокировки текущего проекта и
	// добавляет решения к одной публикации карточек и переноса по планам.
	castDecision func() ([]scenarioapply.Change, error)
}

// beforeSavePublish позволяет проверить поздний отказ и изменение проекта после подготовки.
var beforeSavePublish = func(string) error { return nil }

// publish готовит перенос приёмки и канонические документы в копии полного снимка.
// До первой замены снимок проверяется повторно; отказ подготовки или публикации позволяет
// закрыть диалог без повтора, сохраняя согласованные прежние документы и пакеты.
func (s Saver) publish(project string, input any, kind, expectedVersion string, prepare func(string) (*dynvalue.Object, error)) (*dynvalue.Object, error) {
	stage, err := os.MkdirTemp("", "songframe-save-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	var snapshot *projectfs.Snapshot
	err = func() error {
		lock := projectfs.LockProject(project)
		defer lock.Unlock()
		if err := projectfs.CheckWrite(project); err != nil {
			return err
		}
		if s.Journal.Pending(project) {
			return errors.New("Не завершено предыдущее сохранение. Сначала восстановите проект.")
		}
		if expectedVersion == "" {
			return errSaveVersionChanged
		}
		var err error
		paths, err := saveVersionPaths(project, kind)
		if err != nil {
			return err
		}
		snapshot, err = projectfs.SnapshotProjectIncluding(project, paths.includes)
		if err != nil {
			return err
		}
		if expectedVersion != saveVersion(snapshot, paths, kind, s.versionInput(input)) {
			return errSaveVersionChanged
		}
		return snapshot.CopyTo(project, stage)
	}()
	if err != nil {
		return nil, err
	}
	result, err := prepare(stage)
	if err != nil {
		return nil, err
	}
	candidates, err := saveChanges(stage)
	if err != nil {
		return nil, err
	}
	if s.castDecision != nil {
		extra, err := s.castDecision()
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, extra...)
	}
	if err := beforeSavePublish(project); err != nil {
		return nil, err
	}
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if err := snapshot.Verify(project); err != nil {
		return nil, err
	}
	if kind == "cast" && s.castDecision == nil && s.ViewApprovals != nil {
		candidates = append(candidates, s.ViewApprovals(project, stage)...)
	}
	changes, err := s.Journal.Changes(project, candidates)
	if err != nil {
		return nil, err
	}
	if len(changes) > 0 {
		defer lock.Changed()
	}
	publish := func() error { return s.Journal.PublishLocked(project, changes) }
	if s.PublishPrevious != nil {
		err = s.PublishPrevious(publish)
	} else {
		err = publish()
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

// SceneChangesLocked готовит обычную правку постановки с автоматическим переносом
// приёмки и попыток. Вызывающий держит блокировку от чтения до публикации этих
// изменений и решения по предложению в одном журнале.
func (s Saver) SceneChangesLocked(project string, draft any) ([]scenarioapply.Change, error) {
	stage, err := os.MkdirTemp("", "songframe-save-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	paths, err := saveVersionPaths(project, "scenario")
	if err != nil {
		return nil, err
	}
	snapshot, err := projectfs.SnapshotProjectIncluding(project, paths.includes)
	if err != nil {
		return nil, err
	}
	if err = snapshot.CopyTo(project, stage); err != nil {
		return nil, err
	}
	if _, err = SaveScenesWithMode(stage, draft, ModeProduction); err != nil {
		return nil, err
	}
	candidates, err := saveChanges(stage)
	if err != nil {
		return nil, err
	}
	return s.Journal.Changes(project, candidates)
}

// saveChanges перечисляет только документы каноники и переноса keep; медиа остаются входами.
// Порядок стабилен, workflow читаются без пересериализации, сохраняя форматирование и поля.
func saveChanges(stage string) ([]scenarioapply.Change, error) {
	paths := []string{"plan/production-status.json", "source/manifest.json", "plan/cast.json", "plan/scenes.json"}
	for _, folder := range []string{"plan/batches", "plan/awaiting"} {
		entries, err := os.ReadDir(filepath.Join(stage, filepath.FromSlash(folder)))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			name := folder + "/" + entry.Name() + "/workflow.json"
			if entry.IsDir() && scenarioapply.AllowedTarget(name) {
				if _, err := os.Stat(filepath.Join(stage, filepath.FromSlash(name))); err == nil {
					paths = append(paths, name)
				} else if !os.IsNotExist(err) {
					return nil, err
				}
			}
		}
	}
	// Приёмка и пакеты первыми: отказ каноники проверяет откат уже перенесённого keep.
	sort.Strings(paths[4:])
	paths = append(append([]string{paths[0]}, paths[4:]...), paths[1:4]...)
	changes := make([]scenarioapply.Change, 0, len(paths))
	for _, name := range paths {
		data, err := scenarioapply.ReadFile(stage, name)
		if err != nil {
			return nil, err
		}
		changes = append(changes, scenarioapply.Change{Path: name, Next: data})
	}
	return changes, nil
}

// SaveScenesKeeping сохраняет выбор пользователя и сценарий одной восстанавливаемой публикацией.
func (s Saver) SaveScenesKeeping(project string, input any, keep []string, expectedVersion string) (*dynvalue.Object, error) {
	return s.publish(project, input, "scenario", expectedVersion, func(stage string) (*dynvalue.Object, error) { return SaveScenesKeeping(stage, input, keep) })
}

// SaveScenesWithMode применяет общий режим сохранения через ту же границу, что выбор по планам.
func (s Saver) SaveScenesWithMode(project string, input any, mode string, expectedVersion string) (*dynvalue.Object, error) {
	return s.publish(project, input, "scenario", expectedVersion, func(stage string) (*dynvalue.Object, error) { return SaveScenesWithMode(stage, input, mode) })
}

// SaveCastKeeping публикует кастинг, общие описания, references и перенос keep вместе.
func (s Saver) SaveCastKeeping(project string, input any, keep []string, expectedVersion string) (*dynvalue.Object, error) {
	return s.publish(project, input, "cast", expectedVersion, func(stage string) (*dynvalue.Object, error) { return SaveCastKeeping(stage, input, keep) })
}

// SaveWithPrevious проверяет версию исходного черновика. Подписи и снимки
// добавляются в копию только для записи и не влияют на отпечатки постановки.
func (s Saver) SaveWithPrevious(project string, input any, parts []scenario.PreviousPart, mode string, keep []string, expectedVersion string) (*dynvalue.Object, error) {
	return s.publish(project, input, "scenario", expectedVersion, func(stage string) (*dynvalue.Object, error) {
		next, err := scenario.WithPreviousParts(input, parts, 0)
		if err != nil {
			return nil, err
		}
		if mode == ModeProduction {
			return SaveScenesKeeping(stage, next, keep)
		}
		return SaveScenesWithMode(stage, next, mode)
	})
}

// PreviousPartsChange готовит единственную возможную замену по списку клипов.
// Вызывающий читает current и публикует результат под одной блокировкой.
// Полный PrepareScenes здесь изменил бы даже нетронутые направления и секунды.
func PreviousPartsChange(project string, current any, parts []scenario.PreviousPart) (*dynvalue.Object, []scenarioapply.Change, error) {
	var fps int
	if current == nil {
		var err error
		fps, err = projectfile.FrameRate(project)
		if err != nil {
			return nil, nil, err
		}
	}
	next, err := scenario.WithPreviousParts(current, parts, float64(fps))
	if err != nil {
		return nil, nil, err
	}
	// Повторная привязка перенесённой папки может изменить только профиль.
	// В этом случае сохраняем даже исходное форматирование документа.
	if dynvalue.DeepStrictEqual(dynvalue.GetPath(current, "story", "previousParts"),
		dynvalue.GetPath(next, "story", "previousParts")) {
		return next, nil, nil
	}
	return next, []scenarioapply.Change{{Path: "plan/scenes.json", Next: scenario.Encode(next)}}, nil
}

// SaveStoryCast сохраняет проверенные карточки и связи. Карта постановки
// и общие описания исходников в этом редакторе не меняются.
func (s Saver) SaveStoryCast(project string, input any, cards *dynvalue.Object, scenes any, keep []string, version string, decision func() ([]scenarioapply.Change, error)) error {
	s.castDecision = decision
	_, err := s.publish(project, input, "cast", version, func(stage string) (*dynvalue.Object, error) {
		if err := keepCast(stage, readRegistry(stage), projectCast(stage), cards, keep); err != nil {
			return nil, err
		}
		for path, value := range map[string]any{"plan/cast.json": cards, "plan/scenes.json": scenes} {
			if err := projectfs.WriteFile(filepath.Join(stage, path), scenario.Encode(value), 0600); err != nil {
				return nil, err
			}
		}
		return cards, nil
	})
	return err
}
