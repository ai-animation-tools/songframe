package productionworkflow

import (
	"errors"
	"os"
	"slices"
	"strings"

	"path/filepath"
	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/filedigest"
	"songframe/internal/projectfs"
	"songframe/internal/schemes"
	"songframe/internal/sourceinputs"
	"songframe/internal/viewframe"
)

// snapshotBase — входы, которые есть в снимке любого предложения: настройки, реестр, кастинг,
// и опись исходников.
var snapshotBase = []string{"plan/project.json", "plan/scenes.json", "plan/cast.json", sourceinputs.ManifestPath}

const schemesSnapshotKey = "plan/schemes.json"

// Ключ с ID плана фиксирует новую область сверки и позволяет перечитать её после
// перезапуска. У прежних предложений в снимке остался ключ всего файла.
const descriptionGeometryPrefix = schemesSnapshotKey + "#description:"

// requiredFileDigest — SHA-256 файла через общий кэш filedigest; недоступный файл — ошибка, а не
// «нет файла»: устаревание тогда определяется явно.
func requiredFileDigest(path string) (string, error) {
	hash, ok := filedigest.File(path)
	if !ok {
		return "", errors.New(textFileUnreadable(path))
	}
	return hash, nil
}

// Snapshot — отпечатки входов предложения в порядке сортировки путей по кодовым единицам UTF-16.
// Ключ — путь от проекта (каталог — с завершающим «/»), значение — SHA-256 файла, SHA-256
// JSON отсортированного списка имён каталога, отпечаток описи исходников без обложки или null,
// если пути нет. Обходит packageDir и target целиком; ссылка внутри пакета — ошибка packageLink.
// packageDir "" — пакета нет.
func Snapshot(project, packageDir, target string, allowed []string) (*dynvalue.Object, error) {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	return snapshotLocked(project, packageDir, target, allowed, schemesSnapshotKey)
}

// snapshotLocked читает согласованный снимок под уже удерживаемой границей проекта.
func snapshotLocked(project, packageDir, target string, allowed []string, schemeKey string) (*dynvalue.Object, error) {
	paths := map[string]bool{schemeKey: true}
	for _, path := range snapshotBase {
		paths[path] = true
	}
	for _, path := range allowed {
		paths[path] = true
	}
	var walk func(path string) error
	walk = func(path string) error {
		local := rel(project, path)
		if !dynvalue.Exists(path) {
			paths[local] = true
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil {
			return dynvalue.FsError("lstat", path, err)
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			return errors.New(textPackageLink(local))
		case info.IsDir():
			paths[local+"/"] = true
			names, err := sortedNames(path)
			if err != nil {
				return err
			}
			for _, name := range names {
				if err := walk(path + string(os.PathSeparator) + name); err != nil {
					return err
				}
			}
		case info.Mode().IsRegular():
			paths[local] = true
		}
		return nil
	}
	if packageDir != "" {
		if err := walk(packageDir); err != nil {
			return nil, err
		}
	}
	if target != packageDir {
		if err := walk(target); err != nil {
			return nil, err
		}
	}
	keys := make([]string, 0, len(paths))
	for path := range paths {
		keys = append(keys, path)
	}
	slices.SortFunc(keys, compareUTF16)
	result := dynvalue.NewObject()
	for _, path := range keys {
		value, err := snapshotValue(project, path)
		if err != nil {
			return nil, err
		}
		result.Set(path, value)
	}
	return result, nil
}

// snapshotValue — значение одного пути снимка (string или nil).
func snapshotValue(project, path string) (any, error) {
	if path == schemesSnapshotKey {
		value, ok := schemes.AgentView(project)
		if !ok {
			return nil, nil
		}
		return digestHex([]byte(dynvalue.Stringify(value))), nil
	}
	if shot, ok := strings.CutPrefix(path, descriptionGeometryPrefix); ok {
		scene, _, err := readPlanScene(project, shot)
		if err != nil {
			return nil, err
		}
		viewpoint := scene.Value("viewpoint")
		if viewpoint == dynvalue.Undefined {
			return nil, nil
		}
		frame, scheme, err := agentGeometry(project, viewpoint, viewframe.ReadCast(cast.Read(project).Value))
		if err != nil || frame == nil && scheme == nil {
			return nil, err
		}
		return digestHex([]byte(dynvalue.Stringify(&dynvalue.Array{Items: []any{frame, scheme}}))), nil
	}
	if path == sourceinputs.ManifestPath {
		// Обложка оформляет проект и не меняет входы уже подготовленного предложения.
		value, ok, err := sourceinputs.Digest(project)
		if err != nil || !ok {
			return nil, err
		}
		return value, nil
	}
	full, err := ProductionPath(project, path)
	if err != nil {
		return nil, err
	}
	if !dynvalue.Exists(full) {
		return nil, nil
	}
	if strings.HasSuffix(path, "/") {
		names, err := sortedNames(full)
		if err != nil {
			return nil, err
		}
		items := make([]any, len(names))
		for index, name := range names {
			items[index] = name
		}
		return digestHex([]byte(dynvalue.Stringify(&dynvalue.Array{Items: items}))), nil
	}
	return requiredFileDigest(full)
}

// sortedNames — имена записей каталога в порядке кодовых единиц UTF-16.
func sortedNames(path string) ([]string, error) {
	entries, err := dynvalue.ReadDir(path)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(entries))
	for index, entry := range entries {
		names[index] = entry.Name()
	}
	slices.SortFunc(names, compareUTF16)
	return names, nil
}

// compareUTF16 — сравнение строк по кодовым единицам UTF-16 (порядок сортировки dynvalue).
func compareUTF16(left, right string) int {
	switch {
	case left == right:
		return 0
	case dynvalue.LessUTF16(left, right):
		return -1
	}
	return 1
}

// SameSnapshot сверяет файловую часть снимка (включая значимые проекции документов).
// Полная сверка Workflow дополнительно читает локальные данные моделей и образов у их владельцев;
// ошибка чтения не считается совпадением. Порядок ключей карты сохраняется.
func SameSnapshot(project string, stored *Stored) (bool, error) {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	return sameFilesLocked(project, stored)
}

// sameFilesLocked сверяет файловую часть под общей границей проекта.
func sameFilesLocked(project string, stored *Stored) (bool, error) {
	rules := stored.Rules()
	schemeKey := schemesSnapshotKey
	for _, key := range stored.Hashes().Keys() {
		if strings.HasPrefix(key, descriptionGeometryPrefix) {
			schemeKey = key
			break
		}
	}
	current, err := snapshotLocked(project, stored.PackageDir(), stored.Target(), rules.AllowedPaths, schemeKey)
	if err != nil {
		return false, err
	}
	// Дополнительные зависимости описания не становятся разрешёнными референсами:
	// их пути хранятся только в снимке и повторно читаются перед запуском/применением.
	for _, key := range stored.Hashes().Keys() {
		if key == looksSnapshotKey || key == capabilitiesSnapshotKey {
			continue
		}
		if current.Value(key) == dynvalue.Undefined {
			value, err := snapshotValue(project, key)
			if err != nil {
				return false, err
			}
			current.Set(key, value)
		}
	}
	expected := dynvalue.NewObject()
	for _, key := range stored.Hashes().Keys() {
		if key != looksSnapshotKey && key != capabilitiesSnapshotKey {
			expected.Set(key, stored.Hashes().Value(key))
		}
	}
	return dynvalue.Stringify(current) == dynvalue.Stringify(expected), nil
}

// imagesChanged — изображение готового предложения опор пропало или изменилось.
func imagesChanged(stored *Stored) bool {
	hashes := stored.ImageHashes()
	if hashes == nil {
		return false
	}
	for _, path := range hashes.Keys() {
		hash, ok := filedigest.File(path)
		if !dynvalue.Exists(path) || !ok || hash != hashes.Value(path) {
			return true
		}
	}
	return false
}

// snapshotShotFrames дополняет снимок источниками показанных кадров и отсутствующих
// связанных планов. Первая приёмка соседа меняет контекст так же, как замена его видео.
func snapshotShotFrames(project string, hashes *dynvalue.Object, set shotFrameSet) error {
	shots := append([]string{}, set.Missing...)
	for _, frame := range set.Frames {
		if !slices.Contains(shots, frame.Shot) {
			shots = append(shots, frame.Shot)
		}
	}
	slices.Sort(shots)
	for _, shot := range shots {
		folder := filepath.Join("assets", "shots", shot)
		video := filepath.ToSlash(filepath.Join(folder, "video.mp4"))
		if selected := set.videos[shot]; selected != "" {
			video = rel(project, selected)
		}
		for _, path := range []string{filepath.ToSlash(filepath.Join(folder, "manifest.json")), video} {
			value, err := snapshotValue(project, path)
			if err != nil {
				return err
			}
			hashes.Set(path, value)
		}
	}
	return nil
}

// sameSnapshot дополняет файловую проверку текущим локальным состоянием образов.
// Сохранённый снимок не используется как доказательство актуальности самого себя.
func (w *Workflow) sameSnapshot(project, shot string, stored *Stored) (bool, error) {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	return w.sameSnapshotLocked(project, shot, stored)
}

// sameSnapshotLocked сверяет файл и локальные привязки под удерживаемой границей.
func (w *Workflow) sameSnapshotLocked(project, shot string, stored *Stored) (bool, error) {
	same, err := sameFilesLocked(project, stored)
	if err != nil || !same {
		return same, err
	}
	if stored.Hashes().Value(looksSnapshotKey) == dynvalue.Undefined && stored.Hashes().Value(capabilitiesSnapshotKey) == dynvalue.Undefined {
		return true, nil
	}
	c, err := ReadContext(project, shot, stored.PackageDir())
	if err != nil {
		return false, err
	}
	c = proposalInputContext(c, stored)
	if expected := stored.Hashes().Value(looksSnapshotKey); expected != dynvalue.Undefined {
		value, err := w.localLookHash(c, stored.Stage())
		if err != nil || value != expected {
			return false, err
		}
	}
	if expected := stored.Hashes().Value(capabilitiesSnapshotKey); expected != dynvalue.Undefined {
		value, err := w.capabilitiesSnapshot(c)
		if err != nil || value != expected {
			return false, err
		}
	}
	return true, nil
}

// verifyExternalInputsLocked повторно сверяет входы, которые применение не меняет само.
// Сравнение прежнего дерева целевого пакета здесь запрещено: в нём уже новый результат.
func (w *Workflow) verifyExternalInputsLocked(c *Context, stored *Stored) error {
	c = proposalInputContext(c, stored)
	for _, key := range stored.Hashes().Keys() {
		internal := false
		for _, directory := range []string{stored.PackageDir(), stored.Target()} {
			if directory == "" {
				continue
			}
			local := strings.TrimSuffix(rel(c.Project, directory), "/")
			if key == local || strings.HasPrefix(key, local+"/") {
				internal = true
			}
		}
		if internal {
			continue
		}
		var value any
		var err error
		switch key {
		case looksSnapshotKey:
			value, err = w.localLookHash(c, stored.Stage())
		case capabilitiesSnapshotKey:
			value, err = w.capabilitiesSnapshot(c)
		default:
			value, err = snapshotValue(c.Project, key)
		}
		if err != nil {
			return err
		}
		if value != stored.Hashes().Value(key) {
			return errors.New(textProposalStale)
		}
	}
	return nil
}

// capabilitiesSnapshotKey хранит проекцию объявлений, реально переданных агенту, без
// времени запроса; изменения локального каталога учитываются и у проекта без образов.
const capabilitiesSnapshotKey = "plan/project.json#capabilities"

// proposalInputContext восстанавливает выбранный способ предложения без чтения уже
// изменённого пакета. Обе границы сравнивают одну модель, а исходный контекст Apply не меняется.
func proposalInputContext(original *Context, stored *Stored) *Context {
	c := *original
	c.SheetMethod = stored.Rules().Sheet != nil
	c.ReferencesMethod = stored.Rules().References
	if stored.Stage() == "description" {
		c.EditMethod = false
		c.ShootingModel = stored.Rules().ShootingModel
	}
	if c.SheetMethod || c.ReferencesMethod || c.EditMethod {
		c.Manual = false
	}
	return &c
}
