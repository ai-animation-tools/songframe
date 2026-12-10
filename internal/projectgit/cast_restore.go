package projectgit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/filedigest"
	"songframe/internal/process"
	"songframe/internal/projectfs"
	"songframe/internal/referenceimage"
	"songframe/internal/scenarioapply"
	"songframe/internal/sources"
)

// localLFSObject спрашивает только путь уже имеющегося объекта. contentlocation учитывает
// lfs.storage и не запускает загрузку, в отличие от smudge, checkout или pull.
var localLFSObject = func(ctx context.Context, project, oid string) (string, error) {
	out, err := runCastLocalRead(ctx, project, "lfs", "contentlocation", oid)
	if err != nil {
		return "", err
	}
	name := strings.TrimSpace(string(out))
	if name == "" {
		return "", errors.New("Локальный объект Git LFS отсутствует.")
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(project, name)
	}
	return name, nil
}

// castLocalReadProcess позволяет проверить запрет lazy-fetch без настоящего remote.
// Подмена относится только к новым чтениям локальной точки, остальные Git-команды прежние.
var castLocalReadProcess = process.Run

// castLocalReadCommand запрещает Git запрашивать недостающие объекты partial clone.
// Запрет действует и на потоковое чтение изображения, и на локальный поиск объекта LFS.
func castLocalReadCommand(project string, args ...string) process.Command {
	return process.Command{
		Path: gitPath(), Args: append([]string{"-c", "core.quotepath=off"}, args...),
		Dir: project, Env: append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1"), Name: "git",
		Timeout: gitTimeout, StdoutLimit: 64 << 20, StderrLimit: 64 << 10,
	}
}

// runCastLocalRead читает локальные JSON и записи дерева с явным отказом при
// обрезанном stdout: хвост документа не должен стать неполной исторической версией.
func runCastLocalRead(ctx context.Context, project string, args ...string) ([]byte, error) {
	command := castLocalReadCommand(project, args...)
	if command.Path == "" {
		return nil, errors.New(textGitMissing)
	}
	result, err := castLocalReadProcess(ctx, command)
	if err != nil {
		reason := strings.TrimSpace(string(result.Stderr))
		if reason == "" {
			reason = err.Error()
		}
		return nil, fmt.Errorf(textGitFailed, args[0], reason)
	}
	if result.StdoutTruncated {
		return nil, errors.New("Документ локальной точки превышает допустимый размер чтения; возврат отменён.")
	}
	return result.Stdout, nil
}

// castRestore хранит подготовленные файлы до завершения журнальной публикации.
// В проекте до этого момента не создаются ни каталоги, ни изображения, ни канонические JSON.
type castRestore struct {
	stage       string
	changes     []scenarioapply.Change
	directories []scenarioapply.DirectoryChange
	point       string
	snapshot    *projectfs.Snapshot
	document    *dynvalue.Object
	historical  any
	missing     []string
}

// beforeCastRestorePublish проверяет окно между подготовкой медиа и повторной
// сверкой снимка; обычная работа в этом месте не удерживает ни project lock, ни Git-mutex.
var beforeCastRestorePublish = func(string) error { return nil }

// restoreCast захватывает входы короткой общей границей, готовит медиа вне неё и
// публикует только после проверки того же снимка. Git-mutex всегда берётся после project lock.
func (r Restorer) restoreCast(ctx context.Context, project, point string) (RestoreResult, error) {
	var prepared castRestore
	err := func() error {
		lock := projectfs.LockProject(project)
		defer lock.Unlock()
		mu.Lock()
		defer mu.Unlock()
		if !repository(ctx, project) {
			return errors.New(textNotRepository)
		}
		hash, err := resolvePoint(ctx, project, point)
		if err != nil {
			return err
		}
		if err := r.checkCastWrite(project); err != nil {
			return err
		}
		snapshot, err := projectfs.SnapshotProject(project)
		if err != nil {
			return err
		}
		prepared, err = captureCastRestore(ctx, project, hash)
		prepared.snapshot = snapshot
		prepared.point = hash
		return err
	}()
	if err != nil {
		return RestoreResult{}, err
	}
	defer prepared.close()
	if err := prepared.prepare(ctx, project); err != nil {
		return RestoreResult{}, err
	}
	if err := beforeCastRestorePublish(project); err != nil {
		return RestoreResult{}, err
	}
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	mu.Lock()
	defer mu.Unlock()
	if err := prepared.snapshot.Verify(project); err != nil {
		return RestoreResult{}, err
	}
	if err := r.checkCastWrite(project); err != nil {
		return RestoreResult{}, err
	}
	changes, err := r.Journal.Changes(project, prepared.changes)
	if err != nil {
		return RestoreResult{}, err
	}
	if err := checkpoint(ctx, project, operationTexts[OperationRestore]); err != nil {
		return RestoreResult{}, err
	}
	defer lock.Changed()
	if err := r.Journal.PublishTreeLocked(project, changes, prepared.directories); err != nil {
		return RestoreResult{}, err
	}
	return restoredResult(ctx, project)
}

// checkCastWrite повторяет шлюз и проверку своего журнала после ожидания публикации:
// новый незавершённый журнал не разрешает даже автоматическую точку возврата.
func (r Restorer) checkCastWrite(project string) error {
	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	if r.Journal.Pending(project) {
		return errors.New("Возврат кастинга заблокирован незавершённой публикацией проекта.")
	}
	return nil
}

// close удаляет только временную подготовку; резерв незавершённой публикации принадлежит журналу.
func (p castRestore) close() { _ = os.RemoveAll(p.stage) }

// captureCastRestore читает историческое намерение без проекции текущего описания и
// копирует нынешние входы под общей блокировкой. Git blob изображений здесь не извлекается.
func captureCastRestore(ctx context.Context, project, point string) (result castRestore, err error) {
	result.stage, err = os.MkdirTemp("", "songframe-cast-restore-")
	if err != nil {
		return result, err
	}
	defer func() {
		if err != nil {
			result.close()
		}
	}()
	for _, name := range []string{"source/manifest.json", "plan/scenes.json"} {
		data, readErr := scenarioapply.ReadFile(project, name)
		if readErr != nil {
			return result, readErr
		}
		if data != nil {
			if err = stageCastFile(result.stage, name, data); err != nil {
				return result, err
			}
		}
	}
	mode, err := castPointFileMode(ctx, project, point, "plan/cast.json")
	if err != nil {
		return result, err
	}
	if mode == "" {
		result.changes = []scenarioapply.Change{{Path: "plan/cast.json"}}
		data, readErr := scenarioapply.ReadFile(result.stage, "plan/scenes.json")
		if readErr != nil {
			return result, readErr
		}
		if data != nil {
			value, parseErr := dynvalue.Parse(data)
			if parseErr != nil {
				return result, fmt.Errorf("Не удалось очистить карту референсов сценария: %w", parseErr)
			}
			object, ok := dynvalue.AsObject(value)
			if !ok {
				return result, errors.New("Не удалось очистить карту референсов: plan/scenes.json должен быть объектом.")
			}
			object.Set("references", dynvalue.NewObject())
			result.changes = append(result.changes, scenarioapply.Change{Path: "plan/scenes.json", Next: []byte(dynvalue.StringifyIndent(object, "  ") + "\n")})
		}
		return result, nil
	}
	if mode != "100644" && mode != "100755" {
		return result, errors.New("Кастинг в точке не является обычным файлом.")
	}
	raw, err := runCastLocalRead(ctx, project, "show", point+":plan/cast.json")
	if err != nil {
		return result, err
	}
	value, err := dynvalue.Parse(raw)
	if err != nil {
		return result, fmt.Errorf("Кастинг в точке повреждён: %w", err)
	}
	normalized, err := cast.Normalize(value, cast.LoadDefaults())
	if err != nil {
		return result, fmt.Errorf("Кастинг в точке повреждён: %w", err)
	}
	result.document = normalized
	seen := map[string]bool{}
	entities, _ := dynvalue.AsArray(normalized.Value("entities"))
	for _, entity := range entities {
		images, _ := dynvalue.AsArray(dynvalue.Get(entity, "images"))
		for _, image := range images {
			name := "source/" + dynvalue.ToString(image)
			if seen[name] {
				continue
			}
			seen[name] = true
			missing, captureErr := captureCastImage(project, result.stage, name)
			if captureErr != nil {
				return result, captureErr
			}
			if missing {
				result.missing = append(result.missing, name)
			}
		}
	}
	if len(result.missing) > 0 {
		result.historical, err = castPointManifest(ctx, project, point)
		if err != nil {
			return result, err
		}
		if err = captureCastPrompts(project, filepath.Join(result.stage, "prompt-inputs"), result.historical, result.document, result.missing); err != nil {
			return result, err
		}
	}
	return result, nil
}

// castPointManifest читает только неизменяемые метаданные выбранной точки; отсутствие
// описи оставляет обычные значения добавления изображения у владельца referenceimage.
func castPointManifest(ctx context.Context, project, point string) (any, error) {
	mode, err := castPointFileMode(ctx, project, point, "source/manifest.json")
	if err != nil || mode == "" {
		return nil, err
	}
	if mode != "100644" && mode != "100755" {
		return nil, errors.New("Опись исходников в точке не является обычным файлом.")
	}
	raw, err := runCastLocalRead(ctx, project, "show", point+":source/manifest.json")
	if err != nil {
		return nil, err
	}
	value, err := dynvalue.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("Опись исходников в точке повреждена: %w", err)
	}
	return value, nil
}

// captureCastPrompts фиксирует доступность нужных исторических привязок отдельной
// копией: планирование не перечитывает live source и не принимает восстановленную
// картинку за промпт, которого на момент снимка в проекте не было.
func captureCastPrompts(project, stage string, historical, document any, missing []string) error {
	missingPaths := map[string]bool{}
	for _, name := range missing {
		missingPaths[strings.TrimPrefix(name, "source/")] = true
	}
	neededEntities := map[string]bool{}
	entities, _ := dynvalue.AsArray(dynvalue.Get(document, "entities"))
	for _, entity := range entities {
		images, _ := dynvalue.AsArray(dynvalue.Get(entity, "images"))
		for _, image := range images {
			if missingPaths[dynvalue.ToString(image)] {
				neededEntities[dynvalue.ToString(dynvalue.Get(entity, "id"))] = true
			}
		}
	}
	prompts := map[string]bool{}
	references, _ := dynvalue.AsArray(dynvalue.Get(historical, "references"))
	for _, ref := range references {
		if !neededEntities[dynvalue.ToString(dynvalue.Get(ref, "id"))] {
			continue
		}
		if prompt, ok := dynvalue.Get(ref, "prompt").(string); ok {
			prompts[prompt] = true
		}
		files, _ := dynvalue.AsArray(dynvalue.Get(ref, "files"))
		for _, file := range files {
			if missingPaths[dynvalue.ToString(dynvalue.Get(file, "path"))] {
				if prompt, ok := dynvalue.Get(file, "prompt").(string); ok {
					prompts[prompt] = true
				}
			}
		}
	}
	for prompt := range prompts {
		if !scenarioapply.RelativePath(prompt) {
			continue
		}
		data, err := scenarioapply.ReadFile(project, "source/"+prompt)
		if err != nil || data == nil {
			continue
		}
		if err := stageCastFile(stage, "source/"+prompt, data); err != nil {
			return err
		}
	}
	return nil
}

// prepare извлекает недостающие immutable Git blobs и согласует документы только по
// захваченным входам. Вне общей блокировки live-опись, сценарий и изображения не читаются.
func (result *castRestore) prepare(ctx context.Context, project string) error {
	if result.document == nil {
		return nil
	}
	for _, name := range result.missing {
		if err := stageCastImage(ctx, project, result.point, result.stage, name, &result.changes); err != nil {
			return err
		}
	}
	if len(result.missing) > 0 {
		current, readErr := sources.DescriptionManifest(result.stage)
		if readErr != nil {
			return readErr
		}
		images := make([]referenceimage.RestoredImage, 0, len(result.changes))
		for _, change := range result.changes {
			images = append(images, referenceimage.RestoredImage{Path: strings.TrimPrefix(change.Path, "source/"), File: change.SourcePath})
		}
		manifest, planErr := referenceimage.PlanRestoredImages(filepath.Join(result.stage, "prompt-inputs"), current, result.historical, result.document, images)
		if planErr != nil {
			return planErr
		}
		if err := stageCastFile(result.stage, "source/manifest.json", []byte(dynvalue.StringifyIndent(manifest, "  ")+"\n")); err != nil {
			return err
		}
	}
	if _, err := cast.Save(result.stage, result.document); err != nil {
		return err
	}
	for _, name := range []string{"source/manifest.json", "plan/cast.json", "plan/scenes.json"} {
		data, readErr := scenarioapply.ReadFile(result.stage, name)
		if readErr != nil {
			return readErr
		}
		if data != nil {
			result.changes = append(result.changes, scenarioapply.Change{Path: name, Next: data})
		}
	}
	// PublishTreeLocked сам добавляет недостающих родителей с обычными правами
	// после umask и включает удаление этих папок в откат того же журнала.
	return nil
}

// castPointFileMode отличает отсутствующий путь от сбоя Git и не разыменовывает
// исторические ссылки: только обычный файл пригоден для кастинга и изображения.
func castPointFileMode(ctx context.Context, project, point, name string) (string, error) {
	raw, err := runCastLocalRead(ctx, project, "ls-tree", "-z", point, "--", name)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 {
		return "", nil
	}
	fields := strings.SplitN(string(raw), " ", 2)
	if len(fields) != 2 {
		return "", fmt.Errorf("Git не прочитал тип файла %s в точке.", name)
	}
	return fields[0], nil
}

// stageCastFile записывает документ только в собственной временной копии.
func stageCastFile(stage, name string, data []byte) error {
	target := filepath.Join(stage, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o600)
}

// captureCastImage копирует только существующее выбранное изображение под общей
// границей. Отсутствие запоминается для извлечения Git blob вне блокировки проекта.
func captureCastImage(project, stage, name string) (bool, error) {
	if !scenarioapply.RelativePath(name) || !strings.HasPrefix(name, "source/") {
		return false, fmt.Errorf("Недопустимый путь изображения кастинга: %s", name)
	}
	for folder := path.Dir(name); folder != "."; folder = path.Dir(folder) {
		info, err := os.Lstat(filepath.Join(project, filepath.FromSlash(folder)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return false, fmt.Errorf("Путь изображения проходит не через обычную папку: %s", folder)
		}
	}
	current := filepath.Join(project, filepath.FromSlash(name))
	info, err := os.Lstat(current)
	target := filepath.Join(stage, filepath.FromSlash(name))
	if err == nil {
		if !info.Mode().IsRegular() || filedigest.IsLFSPointer(current) {
			return false, fmt.Errorf("Изображение %s не содержит обычный локальный файл; существующий файл не заменён.", name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return false, err
		}
		// Потоковая копия работает и при разных файловых системах проекта и /tmp.
		file, err := os.Open(current)
		if err != nil {
			return false, err
		}
		defer file.Close()
		return false, projectfs.WriteFileFrom(target, file, 0o600)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return true, nil
}

// stageCastImage извлекает только отсутствующий на момент снимка файл из immutable
// Git-точки. Рабочее дерево не читается, а полная сверка снимка предшествует публикации.
func stageCastImage(ctx context.Context, project, point, stage, name string, changes *[]scenarioapply.Change) error {
	target := filepath.Join(stage, filepath.FromSlash(name))
	mode, err := castPointFileMode(ctx, project, point, name)
	if err != nil {
		return err
	}
	if mode != "100644" && mode != "100755" {
		return fmt.Errorf("В локальной точке нет обычного файла изображения %s.", name)
	}
	if err := stageCastBlob(ctx, project, point, name, target); err != nil {
		return err
	}
	if filedigest.IsLFSPointer(target) {
		raw, err := os.ReadFile(target)
		if err != nil {
			return err
		}
		if err := materializeLocalLFS(ctx, project, name, target, raw); err != nil {
			return err
		}
	}
	permissions := uint32(0o644)
	if mode == "100755" {
		permissions = 0o755
	}
	*changes = append(*changes, scenarioapply.Change{Path: name, SourcePath: target, NextMode: &permissions})
	return nil
}

// stageCastBlob пишет Git blob потоком: обычный run сохраняет лишь хвост stdout,
// поэтому для изображения он мог бы незаметно отбросить начало большого оригинала.
func stageCastBlob(ctx context.Context, project, point, name, target string) error {
	command := castLocalReadCommand(project, "show", point+":"+name)
	if command.Path == "" {
		return errors.New(textGitMissing)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	file, err := os.Create(target)
	if err != nil {
		return err
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	var writeErr error
	command.StdoutLimit = 0
	command.OnOutput = func(data []byte, stderr bool) {
		if !stderr && writeErr == nil {
			_, writeErr = file.Write(data)
			if writeErr != nil {
				cancel()
			}
		}
	}
	result, runErr := castLocalReadProcess(child, command)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	if runErr != nil {
		return fmt.Errorf("В локальной точке нет содержимого изображения %s: %v %s", name, runErr, strings.TrimSpace(string(result.Stderr)))
	}
	return nil
}

// materializeLocalLFS разрешает указатель только через локальный объект и проверяет его
// размер и содержимое. Отсутствие Git LFS или объекта означает отказ без сетевого запроса.
func materializeLocalLFS(ctx context.Context, project, name, target string, pointer []byte) error {
	var oid string
	size := int64(-1)
	for _, line := range strings.Split(strings.ReplaceAll(string(pointer), "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "oid sha256:") {
			oid = strings.TrimPrefix(line, "oid sha256:")
		}
		if strings.HasPrefix(line, "size ") {
			value, err := strconv.ParseInt(strings.TrimPrefix(line, "size "), 10, 64)
			if err == nil {
				size = value
			}
		}
	}
	digest, err := hex.DecodeString(oid)
	if err != nil || len(digest) != sha256.Size || size < 0 {
		return fmt.Errorf("Некорректный локальный указатель Git LFS: %s", name)
	}
	object, err := localLFSObject(ctx, project, oid)
	if err != nil {
		return fmt.Errorf("Локальное содержимое Git LFS для %s недоступно; возврат отменён без загрузки.", name)
	}
	file, err := os.Open(object)
	if err != nil {
		return fmt.Errorf("Локальное содержимое Git LFS для %s отсутствует; возврат отменён без загрузки.", name)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return fmt.Errorf("Локальный объект Git LFS для %s повреждён.", name)
	}
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(out, hash), file)
	closeErr := out.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != oid {
		return fmt.Errorf("Локальный объект Git LFS для %s повреждён.", name)
	}
	return ctx.Err()
}
