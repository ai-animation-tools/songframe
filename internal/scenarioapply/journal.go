// Package scenarioapply — хранилище многофайловой публикации семейства «сценарий» (кастинг,
// сценарий, исходники, производные виды, полный аниматик, принятые комплекты и ручные результаты попыток) с журналом и
// восстановлением после сбоя. Медиа копируются потоком, каталогам сохраняются наличие и права.
// Перенос рабочего пакета в очередь публикует его workflow, переименование папки и расход
// тем же журналом: оригиналы остаются внутри пакета, его точный состав проверяется при откате.
// Предложения агента проверяет в копии и применяет штатными
// инструментами internal/scenarioworkflow, затем публикует через Store.Publish.
//
// Устройство. Журнал живёт в каталоге состояния приложения, вне проекта:
// scenario-apply/<sha256(абсолютный путь проекта)>/pending.json и резервы <i>.bak. До первой
// замены сохраняются прежние байты каждого файла (или факт его отсутствия), права и SHA-256
// прежнего и нового содержимого. Изменяемые папки сохраняют наличие и точные права в том же
// журнале; потоковые записи также называют собственные временные файлы. Пока pending.json существует, шлюз записи projectfs запрещает
// любую запись в проект (Store.WriteProblems), а восстановление выполняется при старте приложения
// (RecoverAll) и при открытии проекта (Recover) до снятия запрета.
//
// Перед откатом каждый файл сверяется с журналом. Допустимы только прежнее и опубликованное
// содержимое; всё иное — внешняя правка после сбоя, её восстановление не перезаписывает: ничего
// не трогается, журнал и резервы остаются, запись в проект запрещена до ручного разрешения.
package scenarioapply

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
)

// fixedViews — производные виды с постоянными путями.
var fixedViews = []string{
	"ROADMAP.md",
	"plan/edit-list.md",
	"plan/storyboard.md",
	"plan/context/characters.md",
	"plan/audio/timing.md",
	"assets/shots/manifest.json",
	"plan/animatic/cards/manifest.json",
}

// canonical — документы сценария и точные пути состояния его публикации: предложение,
// утверждения и отчёты меняются тем же журналом, что сцены и их производные виды.
var canonical = []string{
	"plan/cast.json", "plan/scenes.json", "source/manifest.json",
	"plan/scenario-workflow.json", "plan/batches/proposals/scenario.json",
	"plan/scenario-check.json", "plan/production-status.json", "plan/spend.json",
}

var (
	shotReadme   = regexp.MustCompile(`^assets/shots/M\d{2}(?:\.\d+)?/README\.md$`)
	animaticCard = regexp.MustCompile(`^plan/animatic/cards/[^/]+\.png$`)
	// productionRefusal — файл предложения одного плана, закрываемый вместе с правкой сценария.
	productionRefusal = regexp.MustCompile(`^plan/batches/proposals/M\d{2}(?:\.\d+)?\.json$`)
	// packageWorkflow — только workflow отдельного рабочего пакета; служебные proposals исключены в AllowedTarget.
	packageWorkflow = regexp.MustCompile(`^plan/(batches|awaiting)/[^/]+/workflow\.json$`)
	sha256Hex       = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// relativePath — безопасный относительный путь с прямыми слешами: без абсолютного начала,
// обратных слешей, NUL, двоеточия (диск Windows) и сегментов «.»/«..».
func relativePath(path string) bool {
	if path == "" || filepath.IsAbs(path) || strings.HasPrefix(path, "/") || strings.ContainsAny(path, "\\\x00:") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// RelativePath — путь файла относительно проекта с прямыми слешами; общий для пакетов сценария.
func RelativePath(path string) bool { return relativePath(path) }

// animaticOutput ограничивает общий журнал готовым комплектом полной сборки.
var animaticOutput = regexp.MustCompile(`^plan/animatic/latest/(?:[^/]+\.mp4|manifest\.json|README\.md|index\.html)$`)

// acceptedMaterial ограничивает публикацию готовым комплектом, его прежней копией
// и ручным результатом попытки. Правила относительного пути по-прежнему проверяются отдельно.
var acceptedMaterial = regexp.MustCompile(`^(?:assets/(?:shots/M\d{2}(?:\.\d+)?|replaced/M\d{2}(?:\.\d+)?/\d{8}T\d{6}Z)/.+|plan/(?:batches|awaiting)/[^/]+/(?:request-\d+/(?:attempt\.json|original\.mp4)|preview/.+))$`)

// acceptedMaterialDirectory сохраняет пустые папки и права именно выбранных комплектов,
// не разрешая явное удаление корней assets или чужих рабочих каталогов.
var acceptedMaterialDirectory = regexp.MustCompile(`^assets/(?:shots/M\d{2}(?:\.\d+)?|replaced/M\d{2}(?:\.\d+)?/\d{8}T\d{6}Z)(?:/.+)?$`)

// Переписывать план опор можно только вместе с переносом его папки.
func (record journal) allows(name string) bool {
	return AllowedTarget(name) || record.Move != nil && name == record.Move.From+"/keyframe-prompts.json"
}

// AllowedTarget — может ли публикация сценария менять этот файл проекта.
func AllowedTarget(path string) bool {
	return relativePath(path) && (slices.Contains(canonical, path) || slices.Contains(fixedViews, path) ||
		strings.HasPrefix(path, "source/") || animaticOutput.MatchString(path) || materialTarget(path) ||
		shotReadme.MatchString(path) || animaticCard.MatchString(path) || productionRefusal.MatchString(path) ||
		(packageWorkflow.MatchString(path) && !strings.Contains(path, "/proposals/")))
}

// materialTarget исключает служебный каталог предложений из области ручных результатов.
func materialTarget(path string) bool {
	return acceptedMaterial.MatchString(path) && !strings.HasPrefix(path, "plan/batches/proposals/") && !strings.HasPrefix(path, "plan/awaiting/proposals/")
}

// lstat — lstat без ошибки для отсутствующего пути.
func lstat(path string) (fs.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return info, err
}

// checkedPath — путь файла проекта, по которому копирование и восстановление не пойдут по
// ссылкам: каждый существующий сегмент — обычный каталог, последний — обычный файл.
func checkedPath(project, relative string) (string, error) {
	return checkedPathKind(project, relative, false)
}

// checkedPathKind применяет одинаковые правила сегментов к файлам и папкам журнала.
func checkedPathKind(project, relative string, finalDirectory bool) (string, error) {
	if !relativePath(relative) {
		return "", errors.New(textInvalidRelativePath(relative))
	}
	parts := strings.Split(relative, "/")
	for index := 1; index <= len(parts); index++ {
		name := strings.Join(parts[:index], "/")
		info, err := lstat(filepath.Join(project, filepath.FromSlash(name)))
		if err != nil {
			return "", err
		}
		if info == nil {
			continue
		}
		directory := index < len(parts) || finalDirectory
		if info.Mode()&fs.ModeSymlink != 0 || (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
			return "", errors.New(textOrdinaryPathRequired(name, directory))
		}
	}
	return filepath.Join(project, filepath.FromSlash(relative)), nil
}

// CheckedPath — путь файла проекта для применения сценария без перехода по ссылкам; его
// использует и проверка в копии internal/scenarioworkflow.
func CheckedPath(project, relative string) (string, error) { return checkedPath(project, relative) }

// ReadFile — байты файла проекта по CheckedPath или nil, если файла нет.
func ReadFile(project, relative string) ([]byte, error) { return readCurrent(project, relative) }

// readCurrent — байты файла проекта или nil, если его нет.
func readCurrent(project, relative string) ([]byte, error) {
	path, err := checkedPath(project, relative)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// digest — SHA-256 содержимого; nil (файла нет) даёт nil.
func digest(data []byte) *string {
	if data == nil {
		return nil
	}
	sum := sha256.Sum256(data)
	text := hex.EncodeToString(sum[:])
	return &text
}

func sameDigest(left, right *string) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

// Change — замена одного файла публикации: Next — новые байты, SourcePath — готовый файл
// из отдельного staging, не меняемого публикацией. Без обоих источников файл удаляется. NextMode задаёт точные права;
// nil у байтовой записи сохраняет обычные правила projectfs.WriteFile.
type Change struct {
	Path       string
	Next       []byte
	SourcePath string
	NextMode   *uint32
}

// entry — запись журнала о файле публикации.
type entry struct {
	// Path — путь внутри проекта с прямыми слешами.
	Path string `json:"path"`
	// Backup — имя резерва «<i>.bak» в каталоге журнала или null, если файла до публикации не было.
	Backup *string `json:"backup"`
	// Mode — права прежнего файла (0..0o777); отсутствует вместе с файлом.
	Mode *uint32 `json:"mode,omitempty"`
	// NextMode и Stream относятся к потоковой записи; Temporary принадлежит только этой
	// публикации и позволяет убрать недописанный файл после завершения процесса.
	NextMode  *uint32 `json:"nextMode,omitempty"`
	Stream    bool    `json:"stream,omitempty"`
	Temporary string  `json:"temporary,omitempty"`
	// Before и Next — SHA-256 прежнего и опубликованного содержимого (null — файла нет).
	// По ним восстановление отличает свою незавершённую замену от внешней правки.
	Before *string `json:"before"`
	Next   *string `json:"next"`
}

// journal — pending.json в каталоге состояния приложения.
type journal struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Project       string              `json:"project"`
	Files         []entry             `json:"files"`
	Directories   []directoryEntry    `json:"directories,omitempty"`
	Move          *directoryMoveEntry `json:"move,omitempty"`
}

// Store — журнал публикаций сценария в каталоге состояния приложения. Нулевое значение не
// используется; создаётся NewStore. Публикации и восстановление одного проекта
// упорядочены общей границей projectfs, в том числе между экземплярами Store.
type Store struct {
	localDir string
}

// NewStore — хранилище в каталоге состояния localDir.
func NewStore(localDir string) Store { return Store{localDir: localDir} }

// directory — каталог журнала проекта: sha256 абсолютного пути.
func (s Store) directory(project string) string {
	sum := sha256.Sum256([]byte(project))
	return filepath.Join(s.localDir, "scenario-apply", hex.EncodeToString(sum[:]))
}

// absolute — абсолютный нормализованный путь проекта.
func absolute(project string) (string, error) {
	if project == "" {
		return "", fmt.Errorf("не задана папка проекта")
	}
	return filepath.Abs(project)
}

// Pending — есть ли у проекта незавершённая публикация.
func (s Store) Pending(project string) bool {
	path, err := absolute(project)
	if err != nil {
		return false
	}
	_, err = os.Lstat(filepath.Join(s.directory(path), "pending.json"))
	return err == nil
}

// WriteProblems — проверка для шлюза записи projectfs: при незавершённой публикации запись в
// проект запрещена, пока восстановление не вернёт согласованное состояние файлов.
func (s Store) WriteProblems(project string) []string {
	if s.Pending(project) {
		return []string{textRecoveryPending}
	}
	return nil
}

// Точки подмены для проверок сбоя: запись резерва, замена или удаление файла проекта и
// удаление журнала после публикации.
var (
	writeBackup   = func(path string, data []byte) error { return projectfs.WriteFile(path, data, 0o600) }
	replaceFile   = func(path string, data []byte, mode os.FileMode) error { return projectfs.WriteFile(path, data, mode) }
	removeFile    = func(path string) error { return ignoreMissing(os.Remove(path)) }
	removeJournal = os.Remove
)

func ignoreMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Changes — из кандидатов остаются только файлы, чьё содержимое
// действительно меняется (удаление отсутствующего и запись тех же байтов отбрасываются).
func (s Store) Changes(project string, candidates []Change) ([]Change, error) {
	result := []Change{}
	for _, candidate := range candidates {
		if streamed(candidate) {
			changed, err := sourceChanged(project, candidate)
			if err != nil {
				return nil, err
			}
			if changed {
				result = append(result, candidate)
			}
			continue
		}
		previous, err := readCurrent(project, candidate.Path)
		if err != nil {
			return nil, err
		}
		if (previous == nil && candidate.Next == nil) || (previous != nil && candidate.Next != nil && bytes.Equal(previous, candidate.Next)) {
			continue
		}
		result = append(result, candidate)
	}
	return result, nil
}

// begin сохраняет резервы и журнал до первой замены. Сбой здесь не трогает проект и не оставляет
// журнала (остатки резервов без pending.json убираются следующей публикацией).
func (s Store) begin(project string, changes []Change) (string, journal, error) {
	return s.beginTree(project, changes, nil)
}

// beginTree дополняет прежний файловый журнал потоковыми резервами и состоянием папок.
// В проекте по-прежнему ничего не меняется до успешной записи pending.json.
func (s Store) beginTree(project string, changes []Change, directories []DirectoryChange) (string, journal, error) {
	return s.beginMove(project, changes, directories, nil)
}

// beginMove сохраняет перенос рабочего пакета в том же журнале, что документы и расход.
// До pending.json исходная папка и все файлы проекта остаются нетронутыми.
func (s Store) beginMove(project string, changes []Change, directories []DirectoryChange, move *DirectoryMove) (string, journal, error) {
	directory := s.directory(project)
	pendingPath := filepath.Join(directory, "pending.json")
	if _, err := os.Lstat(pendingPath); err == nil {
		return "", journal{}, errors.New(textRecoveryPending)
	}
	clearBackups(directory)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", journal{}, err
	}
	record := journal{SchemaVersion: 1, Project: project, Files: []entry{}}
	var err error
	parentFiles := changes
	if move != nil {
		record.Move, err = prepareMove(project, *move, changes)
		if err != nil {
			return "", journal{}, err
		}
		parentFiles = append(slices.Clone(changes), Change{Path: move.To, Next: []byte{}})
	}
	record.Directories, err = prepareDirectories(project, parentFiles, directories)
	if err != nil {
		return "", journal{}, err
	}
	seen := map[string]bool{}
	for index, change := range changes {
		if !record.allows(change.Path) {
			return "", journal{}, errors.New(textUnsupportedFile(change.Path))
		}
		if seen[change.Path] {
			return "", journal{}, errors.New(textDuplicateFile(change.Path))
		}
		seen[change.Path] = true
		if change.SourcePath != "" && change.Next != nil || change.NextMode != nil && *change.NextMode > 0o777 {
			return "", journal{}, errors.New(textUnsupportedFile(change.Path))
		}
		path, err := checkedPath(project, change.Path)
		if err != nil {
			return "", journal{}, err
		}
		if streamed(change) {
			item, err := prepareStream(project, directory, index, change)
			if err != nil {
				return "", journal{}, err
			}
			record.Files = append(record.Files, item)
			continue
		}
		previous, err := readCurrent(project, change.Path)
		if err != nil {
			return "", journal{}, err
		}
		item := entry{Path: change.Path, Before: digest(previous), Next: digest(change.Next)}
		if previous != nil {
			name := fmt.Sprintf("%d.bak", index)
			if err := writeBackup(filepath.Join(directory, name), previous); err != nil {
				return "", journal{}, err
			}
			item.Backup = &name
			if info, err := os.Stat(path); err == nil {
				mode := uint32(info.Mode().Perm())
				item.Mode = &mode
			}
		}
		record.Files = append(record.Files, item)
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return "", journal{}, err
	}
	if err := projectfs.WriteFile(pendingPath, append(data, '\n'), 0o600); err != nil {
		return "", journal{}, err
	}
	return directory, record, nil
}

// apply заменяет файлы проекта по порядку публикации.
func apply(project string, changes []Change) error {
	for _, change := range changes {
		target, err := checkedPath(project, change.Path)
		if err != nil {
			return err
		}
		if change.Next == nil {
			err = removeFile(target)
		} else {
			err = replaceFile(target, change.Next, 0)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Publish — резервы и журнал, затем замены. Сбой замены сразу
// откатывает уже заменённые файлы и возвращает исходную ошибку; если откат не удался, журнал
// остаётся (запись в проект запрещена до восстановления) и ошибка объясняет обе причины. Пустой
// список ничего не делает. Запись проверяет шлюз projectfs (журналы других областей).
func (s Store) Publish(project string, changes []Change) error {
	return s.PublishTree(project, changes, nil)
}

// PublishTree публикует файлы и изменения папок одним журналом. При удалении последнего
// файла и откате первого сохранения исходников или комплекта сохраняется точный состав дерева.
func (s Store) PublishTree(project string, changes []Change, directories []DirectoryChange) error {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if len(changes) > 0 || len(directories) > 0 {
		defer lock.Changed()
	}
	return s.PublishTreeLocked(project, changes, directories)
}

// PublishLocked публикует набор при уже удерживаемой общей границе проекта.
// Вызывающий сохраняет блокировку от последней сверки снимка до конца отката.
func (s Store) PublishLocked(project string, changes []Change) error {
	return s.PublishTreeLocked(project, changes, nil)
}

// PublishTreeLocked использует удерживаемую вызывающим границу проекта и тот же журнал,
// что PublishLocked. Временная копия остаётся доступной до конца публикации или отката.
func (s Store) PublishTreeLocked(project string, changes []Change, directories []DirectoryChange) error {
	return s.publishMoveLocked(project, changes, directories, nil)
}

// publishMoveLocked — общий путь публикации: прежние замены и перенос пакета пользуются
// одинаковыми резервами, блокировкой записи, откатом и восстановлением при открытии.
func (s Store) publishMoveLocked(project string, changes []Change, directories []DirectoryChange, move *DirectoryMove) error {
	if len(changes) == 0 && len(directories) == 0 && move == nil {
		return nil
	}
	project, err := absolute(project)
	if err != nil {
		return err
	}
	if s.Pending(project) {
		return errors.New(textRecoveryPending)
	}
	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	directory, record, err := s.beginMove(project, changes, directories, move)
	if err != nil {
		return err
	}
	pendingPath := filepath.Join(directory, "pending.json")
	err = applyTree(project, record, changes)
	if err == nil {
		err = removeJournal(pendingPath)
	}
	if err != nil {
		if restoreErr := restore(directory, record); restoreErr != nil {
			return &incompleteRollback{err, restoreErr}
		}
		if removeErr := removeJournal(pendingPath); removeErr != nil {
			return &incompleteRollback{err, removeErr}
		}
		clearBackups(directory)
		return err
	}
	clearBackups(directory)
	return nil
}

// clearBackups убирает каталог журнала; ошибка не важна — остатки без pending.json безопасны.
func clearBackups(directory string) { _ = os.RemoveAll(directory) }

// restore — откат по журналу. Сначала проверяются проект и пути, читаются все резервы и
// сверяется текущее состояние каждого файла: только «прежнее» или «опубликованное». Любой иной
// файл — внешняя правка: ничего не меняется, ошибка-конфликт. Затем файлы, отличные от прежних,
// получают байты и права резерва либо удаляются, если до публикации их не было.
func restore(directory string, record journal) error {
	project := record.Project
	// Восстановлению нужен лишь маркер принадлежности проекта; вычисление полного
	// статуса подтянуло бы исполнители инструментов обратно в владельца их публикаций.
	marker, markerOK := dynvalue.ReadJSONFile(filepath.Join(project, "plan", "project.json"))
	name, nameOK := dynvalue.Get(marker, "name").(string)
	if info, err := os.Stat(project); err != nil || !info.IsDir() || !markerOK || !nameOK || name == "" {
		return projectUnavailable{project}
	}
	if _, err := checkedPath(project, "plan/project.json"); err != nil {
		return err
	}
	if err := validateDirectories(project, directory, record); err != nil {
		return err
	}
	moved, err := validateMove(project, directory, record)
	if err != nil {
		return err
	}
	originals := make([][]byte, len(record.Files))
	for index, item := range record.Files {
		if item.Backup == nil {
			continue
		}
		if item.Stream {
			sum, err := fileDigest(filepath.Join(directory, *item.Backup))
			if err != nil {
				return err
			}
			if !sameDigest(sum, item.Before) {
				return backupDamaged{item.Path}
			}
			continue
		}
		data, err := os.ReadFile(filepath.Join(directory, *item.Backup))
		if err != nil {
			return err
		}
		if !sameDigest(digest(data), item.Before) {
			return backupDamaged{item.Path}
		}
		originals[index] = data
	}
	pending := []int{}
	for index, item := range record.Files {
		currentPath := movedFilePath(record, item.Path, moved)
		current, err := currentDigest(project, currentPath)
		if err != nil {
			return err
		}
		state := current
		if item.Stream && state != nil {
			info, err := os.Stat(filepath.Join(project, filepath.FromSlash(currentPath)))
			if err != nil {
				return err
			}
			mode := uint32(info.Mode().Perm())
			beforeMode := sameDigest(state, item.Before) && item.Mode != nil && mode == *item.Mode
			nextMode := sameDigest(state, item.Next) && item.NextMode != nil && mode == *item.NextMode
			if !beforeMode && !nextMode {
				return &FileConflictError{Path: item.Path, Directory: directory}
			}
		}
		switch {
		case sameDigest(state, item.Before):
			// Права могут отличаться при прежних байтах: такая замена также откатывается.
			if item.Stream && item.Mode != nil && state != nil {
				info, err := os.Stat(filepath.Join(project, filepath.FromSlash(currentPath)))
				if err != nil {
					return err
				}
				if uint32(info.Mode().Perm()) != *item.Mode {
					pending = append(pending, index)
				}
			}
		case sameDigest(state, item.Next):
			pending = append(pending, index)
		default:
			return &FileConflictError{Path: item.Path, Directory: directory}
		}
	}
	if moved {
		if err := renameDirectory(filepath.Join(project, filepath.FromSlash(record.Move.To)), filepath.Join(project, filepath.FromSlash(record.Move.From))); err != nil {
			return err
		}
	}
	if err := removeOwnedTemporaries(project, record); err != nil {
		return err
	}
	if err := restoreDirectoriesBefore(project, record.Directories); err != nil {
		return err
	}
	var problems restoreFailures
	for _, index := range pending {
		item := record.Files[index]
		target, err := checkedPath(project, item.Path)
		if err == nil {
			if item.Stream {
				err = restoreStream(project, directory, item)
			} else if originals[index] == nil {
				err = removeFile(target)
			} else {
				mode := os.FileMode(0)
				if item.Mode != nil {
					mode = os.FileMode(*item.Mode)
				}
				err = replaceFile(target, originals[index], mode)
			}
		}
		if err != nil {
			problems.files = append(problems.files, fileFailure{item.Path, err})
		}
	}
	if len(problems.files) > 0 {
		return &problems
	}
	return finishDirectories(project, record.Directories, false)
}

// readJournal читает и проверяет pending.json каталога: формат, принадлежность каталогу,
// допустимые пути без повторов, имена резервов, права и отпечатки.
func (s Store) readJournal(directory string) (journal, error) {
	data, err := os.ReadFile(filepath.Join(directory, "pending.json"))
	if err != nil {
		return journal{}, err
	}
	var record journal
	invalid := errors.New(textRecoveryFormatInvalid)
	if json.Unmarshal(data, &record) != nil || record.SchemaVersion != 1 || !filepath.IsAbs(record.Project) ||
		s.directory(filepath.Clean(record.Project)) != directory || len(record.Files) == 0 && len(record.Directories) == 0 && record.Move == nil {
		return journal{}, invalid
	}
	seen := map[string]bool{}
	temporaries := map[string]bool{}
	for index, item := range record.Files {
		validDigest := func(value *string) bool { return value == nil || sha256Hex.MatchString(*value) }
		if !record.allows(item.Path) || seen[item.Path] || !validDigest(item.Before) || !validDigest(item.Next) ||
			(item.Backup != nil && *item.Backup != fmt.Sprintf("%d.bak", index)) || (item.Backup == nil) != (item.Before == nil) ||
			(item.Mode != nil && *item.Mode > 0o777) || (item.NextMode != nil && *item.NextMode > 0o777) ||
			(item.Stream && (!validTemporary(item.Path, item.Temporary) || item.Before != nil && item.Mode == nil || item.Next != nil && item.NextMode == nil)) ||
			(!item.Stream && (item.Temporary != "" || item.NextMode != nil)) || temporaries[item.Temporary] {
			return journal{}, invalid
		}
		seen[item.Path] = true
		if item.Temporary != "" {
			temporaries[item.Temporary] = true
		}
	}
	for temporary := range temporaries {
		if seen[temporary] {
			return journal{}, invalid
		}
	}
	if err := validMoveRecord(record); err != nil {
		return journal{}, invalid
	}
	if record.Move != nil {
		seen[record.Move.To] = true
	}
	if err := validDirectoryEntries(record.Directories, seen); err != nil {
		return journal{}, invalid
	}
	for _, item := range record.Directories {
		if temporaries[item.Path] {
			return journal{}, invalid
		}
	}
	return record, nil
}

// recoverDirectory восстанавливает одну незавершённую публикацию; без pending.json — ничего.
func (s Store) recoverDirectory(directory string) error {
	pendingPath := filepath.Join(directory, "pending.json")
	if _, err := os.Lstat(pendingPath); err != nil {
		return nil
	}
	record, err := s.readJournal(directory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	lock := projectfs.LockProject(record.Project)
	defer lock.Unlock()
	// Пока ожидали живого писателя, он мог завершить и удалить журнал.
	record, err = s.readJournal(directory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Changed()
	if err := restore(directory, record); err != nil {
		return err
	}
	if err := removeJournal(pendingPath); err != nil {
		return err
	}
	clearBackups(directory)
	return nil
}

// FileConflictError указывает запись журнала, с которой разошёлся файл проекта.
// Path отсчитывается от проекта, Directory содержит журнал и резервы.
type FileConflictError struct {
	Path, Directory string
}

func (e *FileConflictError) Error() string { return textRecoveryConflict(e.Path, e.Directory) }

// recoveryFailure сохраняет причины для errors.As при открытии и при общем восстановлении.
// Через Wails передаётся прежнее сообщение без дополнительных полей.
type recoveryFailure struct {
	failures []error
}

func (e *recoveryFailure) Unwrap() []error { return e.failures }

func (e *recoveryFailure) Error() string {
	details := make([]string, len(e.failures))
	for i, failure := range e.failures {
		details[i] = failure.Error()
	}
	return textRecoveryFailed(strings.Join(details, " "))
}

// Recover — восстановление публикации одного проекта; вызывается при открытии проекта до того,
// как он станет текущим. Ошибка в формате recoveryFailed; журнал и резервы при ней сохраняются.
func (s Store) Recover(project string) error {
	path, err := absolute(project)
	if err != nil {
		return err
	}
	directory := s.directory(path)
	if err := s.recoverDirectory(directory); err != nil {
		return &recoveryFailure{failures: []error{fmt.Errorf("%s: %w", filepath.Base(directory), err)}}
	}
	return nil
}

// RecoverAll — при старте приложения восстанавливает все
// незавершённые публикации каталога состояния. Сбой одной не мешает остальным; ошибки собираются
// в одно сообщение recoveryFailed.
func (s Store) RecoverAll() error {
	base := filepath.Join(s.localDir, "scenario-apply")
	entries, err := os.ReadDir(base)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	names := []string{}
	for _, item := range entries {
		if item.IsDir() && sha256Hex.MatchString(item.Name()) {
			names = append(names, item.Name())
		}
	}
	sort.Strings(names)
	failures := []error{}
	for _, name := range names {
		if err := s.recoverDirectory(filepath.Join(base, name)); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", name, err))
		}
	}
	if len(failures) > 0 {
		return &recoveryFailure{failures: failures}
	}
	return nil
}

// RegisterWriteCheck подключает Store к шлюзу записи projectfs под именем «scenario-apply»:
// пока у проекта есть pending.json, любая запись в него запрещена.
func (s Store) RegisterWriteCheck() { projectfs.SetWriteCheck("scenario-apply", s.WriteProblems) }
