package productionworkflow

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/sceneregistry"
)

// Узкий журнал замены рабочего пакета. Перед Apply
// изменяемая часть пакета копируется в каталог состояния, а намерение отката записывается в
// pending.json; после успеха журнал удаляется, после ошибки или обрыва процесса пакет
// возвращается к резерву. Платные попытки никогда не откатываются и не заменяются: пакет с
// отправленным видео или неопознанной оплатой Apply не трогает, а проверенные image-попытки
// (ImageRoots) остаются на месте — ни в резерв, ни поверх них ничего не копируется.
//
// Владение: каталог <LocalDir>/production-apply/<SHA-256 «проект\0пакет»>/ принадлежит одному
// применению; параллельные Apply одного плана исключает Workflow (busy), разные пакеты не
// пересекаются по каталогу. Шлюз отличает живое применение от оставшегося отката; восстановление
// при старте и открытии не трогает живое применение и использует общую границу projectfs.

// ApplyFolder — каталог журналов замены пакета внутри каталога состояния приложения.
const ApplyFolder = "production-apply"

// pendingSchema — версия pending.json: пишется и читается только v2 (с защищёнными
// image-попытками и необязательным участником предложения), другие версии отклоняются.
const pendingSchema = 2

var journalName = regexp.MustCompile(`^[a-f0-9]{64}$`)

// protectedImage — снимок проверенной image-попытки на момент начала Apply: папка от пакета,
// SHA-256 запроса, опора и отпечатки всех её файлов (nil у папки: даже пустые каталоги
// попытки сохраняются). Сравнение с текущим деревом доказывает, что оригиналы не тронуты.
type protectedImage struct {
	ImageRoot
	Files *dynvalue.Object
}

// tree — запись защищённой попытки в pending.json в порядке ключей { requestDir, requestSha256,
// frameId, files }.
func (p protectedImage) tree() *dynvalue.Object {
	object := dynvalue.NewObject()
	object.Set("requestDir", p.RequestDir)
	object.Set("requestSha256", p.RequestSha256)
	object.Set("frameId", p.FrameID)
	object.Set("files", p.Files)
	return object
}

// pending — намерение отката: проект (реальный путь), пакет от проекта, существовал ли пакет до
// Apply и защищённые image-попытки.
type pending struct {
	Project    string
	PackageDir string
	Existed    bool
	Protected  []protectedImage
	// Proposal и PackageBackupFiles появляются только при совместной публикации предложения.
	Proposal           *pendingProposal
	PackageBackupFiles *dynvalue.Object
}

// proposalPublication — один файл предложения, публикуемый вместе с рабочим пакетом.
// Before и Next — точные сохраняемые байты; Mode — права исходника (0 — прочитать их с диска).
// Проверки снимка выполняются под projectfs, но в устойчивый журнал не записываются.
type proposalPublication struct {
	Path                    string
	Before, Next            []byte
	Mode                    fs.FileMode
	CheckBefore, CheckAfter func() error
}

// pendingProposal — устойчивый участник существующего журнала. Резерв имеет фиксированное имя
// proposal.bak в том же каталоге, что пакет; произвольные имена резервов журнал не принимает.
type pendingProposal struct {
	Path, Before, Next string
	Mode               fs.FileMode
}

// tree сохраняет только путь, отпечатки байтов и права; функции проверки живут в текущем Apply.
func (p pendingProposal) tree() *dynvalue.Object {
	object := dynvalue.NewObject()
	object.Set("path", p.Path)
	object.Set("before", p.Before)
	object.Set("next", p.Next)
	object.Set("mode", float64(p.Mode.Perm()))
	return object
}

// journalIO позволяет адресно проверить отказ публикации и снятия журнала без настоящего диска
// с ошибками. afterProposalWrite отмечает границу обрыва между двумя участниками и фиксацией.
var journalIO = struct {
	writeProposal      func(string, []byte, fs.FileMode) error
	removePending      func(string) error
	afterProposalWrite func()
}{projectfs.WriteFile, os.Remove, func() {}}

// validProposalPath ограничивает участника одним файлом каталога предложений. Проверка формы
// журнала не читает проект: фактический путь проверяется уже под границей восстановления.
func validProposalPath(path string) bool {
	return !dynvalue.IsAbs(path) && !strings.Contains(path, "\\") && path == filepath.ToSlash(filepath.Clean(path)) &&
		filepath.ToSlash(filepath.Dir(path)) == sceneregistry.ProposalsDir && filepath.Ext(path) == ".json"
}

// proposalPath допускает один файл предложений, а не произвольный документ проекта.
// Чтение требует обычного файла: резерв и восстановление не следуют файловым ссылкам.
func proposalPath(project, path string) (string, error) {
	if !validProposalPath(path) {
		return "", errors.New("Недопустимый путь предложения в журнале применения")
	}
	target, err := ProductionPath(project, path)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(target)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("Файл предложения должен быть обычным файлом")
	}
	return target, nil
}

// checkProposalBefore проверяет неизменность файла до замены пакета и на последней границе.
func checkProposalBefore(project string, publication *proposalPublication) (*pendingProposal, error) {
	target, err := proposalPath(project, publication.Path)
	if err != nil {
		return nil, err
	}
	current, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	if publication.Before == nil || publication.Next == nil || digestHex(current) != digestHex(publication.Before) {
		return nil, errors.New("Предложение изменилось до публикации пакета")
	}
	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	if publication.Mode > 0o777 || publication.Mode != 0 && publication.Mode != info.Mode().Perm() {
		return nil, errors.New("Права файла предложения изменились до публикации пакета")
	}
	return &pendingProposal{Path: publication.Path, Before: digestHex(current), Next: digestHex(publication.Next), Mode: info.Mode().Perm()}, nil
}

// validateProposalRecovery читает и проверяет резерв и текущее предложение до любых замен.
// Чужая правка не считается результатом Apply и оставляет обоих участников нетронутыми.
func validateProposalRecovery(directory string, record pending) ([]byte, error) {
	if record.Proposal == nil {
		return nil, nil
	}
	target, err := proposalPath(record.Project, record.Proposal.Path)
	if err != nil {
		return nil, err
	}
	backup := filepath.Join(directory, "proposal.bak")
	info, err := os.Lstat(backup)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("Резерв предложения не является обычным файлом")
	}
	before, err := os.ReadFile(backup)
	if err != nil {
		return nil, err
	}
	if digestHex(before) != record.Proposal.Before || info.Mode().Perm() != record.Proposal.Mode {
		return nil, errors.New("Повреждён резерв предложения")
	}
	current, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	if hash := digestHex(current); hash != record.Proposal.Before && hash != record.Proposal.Next {
		return nil, errors.New("Предложение изменено вне применения; восстановление остановлено")
	}
	return before, nil
}

// tree — pending.json в зафиксированном порядке ключей (байты журнала сверяет эталон).
func (p pending) tree() *dynvalue.Object {
	images := make([]any, len(p.Protected))
	for index, image := range p.Protected {
		images[index] = image.tree()
	}
	object := dynvalue.NewObject()
	object.Set("schemaVersion", float64(pendingSchema))
	object.Set("project", p.Project)
	object.Set("packageDir", p.PackageDir)
	object.Set("existed", p.Existed)
	object.Set("protectedImages", &dynvalue.Array{Items: images})
	if p.Proposal != nil {
		object.Set("proposal", p.Proposal.tree())
		if p.PackageBackupFiles != nil {
			object.Set("packageBackupFiles", p.PackageBackupFiles)
		}
	}
	return object
}

// journalDirectory — каталог журнала пакета packageDir проекта project.
func journalDirectory(localDir, project, packageDir string) string {
	return filepath.Join(localDir, ApplyFolder, digestHex([]byte(project+"\x00"+packageDir)))
}

// applyPackagePath — путь пакета для журнала замены: путь внутри проекта, указывающий ровно на отдельный
// пакет. Текст отказа у журнала свой (productionTexts.main.apply.packageFolderRequired).
func applyPackagePath(project, path string) (string, error) {
	full, err := ProductionPath(project, path)
	if err != nil {
		return "", err
	}
	if !packageFolder.MatchString(rel(project, full)) {
		return "", errors.New(textApplyPackageFolderRequired)
	}
	return full, nil
}

// videoStage — этап пакета после отправки видео.
func videoStage(workflow *dynvalue.Object) bool {
	return slices.Contains(videoStages, dynvalue.ToString(workflow.Value("stage")))
}

// packagePaid сообщает, что пакет есть и уже отправлял видео либо содержит
// любую оплату, включая проверенные image-попытки. Резерв с такой оплатой не восстанавливается.
func packagePaid(directory string) (bool, error) {
	if !dynvalue.Exists(directory) {
		return false, nil
	}
	workflow, err := packageWorkflow(directory)
	if err != nil {
		return false, err
	}
	if videoStage(workflow) {
		return true, nil
	}
	return attemptsPaid(directory, nil)
}

// imageFiles — отпечатки всех файлов и папок image-попытки directory (ключ —
// путь от неё с разделителем ОС). Ссылка или особый файл — отказ: их байты нельзя доказать.
// Ключи упорядочены по кодовым единицам UTF-16, без учёта локали: порядок влияет только на
// байты pending.json, сравнение снимков от порядка не зависит.
func imageFiles(directory string) (*dynvalue.Object, error) {
	entries := map[string]any{}
	var visit func(folder string) error
	visit = func(folder string) error {
		items, err := dynvalue.ReadDir(folder)
		if err != nil {
			return err
		}
		for _, item := range items {
			path := filepath.Join(folder, item.Name())
			info, err := os.Lstat(path)
			if err != nil {
				return dynvalue.FsError("lstat", path, err)
			}
			local := dynvalue.Relative(directory, path)
			switch {
			case info.Mode()&os.ModeSymlink != 0:
				return errors.New(textImageContainsLink)
			case info.IsDir():
				entries[local] = nil
				if err := visit(path); err != nil {
					return err
				}
			case info.Mode().IsRegular():
				data, err := os.ReadFile(path)
				if err != nil {
					return dynvalue.FsError("open", path, err)
				}
				entries[local] = digestHex(data)
			default:
				return errors.New(textImageFileTypeUnknown)
			}
		}
		return nil
	}
	if err := visit(directory); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, compareUTF16)
	result := dynvalue.NewObject()
	for _, key := range keys {
		result.Set(key, entries[key])
	}
	return result, nil
}

// protectImages — снимок проверенных image-попыток пакета directory перед Apply.
func protectImages(directory string) ([]protectedImage, error) {
	roots, err := ImageRoots(directory, nil)
	if err != nil {
		return nil, err
	}
	images := make([]protectedImage, 0, len(roots))
	for _, root := range roots {
		files, err := imageFiles(dynvalue.Resolve(directory, root.RequestDir))
		if err != nil {
			return nil, err
		}
		images = append(images, protectedImage{ImageRoot: root, Files: files})
	}
	return images, nil
}

// roots — абсолютные папки защищённых попыток внутри пакета target.
func roots(target string, images []protectedImage) []string {
	result := make([]string, len(images))
	for index, image := range images {
		result[index] = dynvalue.Resolve(target, image.RequestDir)
	}
	return result
}

// verifyImages проверяет, что история image-попыток пакета target (workflow — его
// workflow.json или доказательство из резерва) совпадает со снимком, файлы попыток не изменились,
// а нового видео или неизвестной оплаты в пакете нет. Снимки сравниваются как множества путей.
func verifyImages(target string, images []protectedImage, workflow *dynvalue.Object) error {
	if workflow == nil {
		var err error
		if workflow, err = packageWorkflow(target); err != nil {
			return err
		}
	}
	current, err := ImageRoots(target, workflow)
	if err != nil {
		return err
	}
	if len(current) != len(images) {
		return errors.New(textProtectedImageHistoryChanged)
	}
	for _, image := range images {
		index := slices.IndexFunc(current, func(root ImageRoot) bool { return root.RequestDir == image.RequestDir })
		if index < 0 || current[index].RequestSha256 != image.RequestSha256 || current[index].FrameID != image.FrameID {
			return errors.New(textProtectedImageChanged)
		}
		files, err := imageFiles(dynvalue.Resolve(target, image.RequestDir))
		if err != nil {
			return err
		}
		if !dynvalue.DeepStrictEqual(files, image.Files) {
			return errors.New(textProtectedImageChanged)
		}
	}
	excluded := make([]string, len(current))
	for index, root := range current {
		excluded[index] = dynvalue.Resolve(target, root.RequestDir)
	}
	paid, err := attemptsPaid(target, excluded)
	if err != nil {
		return err
	}
	if videoStage(workflow) || paid {
		return errors.New(textPackageContainsPaidRequest)
	}
	return nil
}

// copyMutable рекурсивно копирует изменяемую часть пакета source в target без защищённых
// image-попыток. Папки создаются (в том числе пустые), файлы перезаписываются с
// правами источника. Ссылок в пакете нет: снимок предложения их отклоняет, резерв их не содержит.
func copyMutable(source, target string, images []protectedImage) error {
	excluded := roots(source, images)
	var copyTree func(from, to string) error
	copyTree = func(from, to string) error {
		if slices.ContainsFunc(excluded, func(root string) bool { return nested(from, root) }) {
			return nil
		}
		info, err := os.Lstat(from)
		if err != nil {
			return dynvalue.FsError("lstat", from, err)
		}
		switch {
		case info.IsDir():
			if err := os.MkdirAll(to, info.Mode().Perm()); err != nil {
				return err
			}
			entries, err := dynvalue.ReadDir(from)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				if err := copyTree(filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())); err != nil {
					return err
				}
			}
			return nil
		case info.Mode().IsRegular():
			return copyFile(from, to, info.Mode().Perm())
		}
		return fmt.Errorf("%s: %s", textPackageLink(from), info.Mode().Type())
	}
	return copyTree(source, target)
}

// copyFile копирует байты файла с правами perm; существующий файл перезаписывается.
func copyFile(from, to string, perm fs.FileMode) error {
	source, err := os.Open(from)
	if err != nil {
		return dynvalue.FsError("open", from, err)
	}
	defer source.Close()
	target, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return dynvalue.FsError("open", to, err)
	}
	if _, err := io.Copy(target, source); err != nil {
		_ = target.Close()
		return err
	}
	if err := target.Close(); err != nil {
		return err
	}
	return os.Chmod(to, perm)
}

// removeMutable удаляет только изменяемую часть пакета; ни пакет
// целиком, ни папки защищённых image-попыток не заменяются (папки-предки попыток остаются).
func removeMutable(target string, images []protectedImage) error {
	if !dynvalue.Exists(target) {
		return nil
	}
	protected := roots(target, images)
	var visit func(directory string) error
	visit = func(directory string) error {
		entries, err := dynvalue.ReadDir(directory)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			path := filepath.Join(directory, entry.Name())
			if slices.Contains(protected, path) {
				continue
			}
			if entry.IsDir() && slices.ContainsFunc(protected, func(root string) bool { return nested(root, path) }) {
				if err := visit(path); err != nil {
					return err
				}
			} else if err := os.RemoveAll(path); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(target)
}

// restore возвращает пакет к резерву журнала directory. Отказывает, сохраняя
// журнал, если проект недоступен, резерва нет, защищённые попытки изменились или в пакете
// (резерве) появилась оплата.
func restore(directory string, record pending) error {
	if !dynvalue.Exists(filepath.Join(record.Project, "plan", "project.json")) {
		return errors.New(textApplyProjectUnavailable)
	}
	target, err := applyPackagePath(record.Project, record.PackageDir)
	if err != nil {
		return err
	}
	backup := filepath.Join(directory, "package")
	if record.Existed {
		info, err := os.Lstat(backup)
		if err != nil {
			return errors.New(textApplyBackupMissing)
		}
		if !info.IsDir() {
			return errors.New("Резерв рабочего пакета должен быть обычным каталогом")
		}
	}
	// Обрыв после удаления изменяемых файлов оставляет оригиналы на месте, но временно убирает
	// workflow.json. Только в этом случае его резерв доказывает прежнюю историю; существующий
	// чужой workflow.json резервом не подменяется.
	proofDir := target
	if record.Existed && !dynvalue.Exists(filepath.Join(target, "workflow.json")) {
		proofDir = backup
	}
	proof, err := packageWorkflow(proofDir)
	if err != nil {
		return err
	}
	if err := verifyImages(target, record.Protected, proof); err != nil {
		return err
	}
	if record.Existed {
		paid, err := packagePaid(backup)
		if err != nil {
			return err
		}
		if paid {
			return errors.New(textApplyPaidBackupBlocksRecovery)
		}
	}
	proposalBefore, err := validateProposalRecovery(directory, record)
	if err != nil {
		return err
	}
	if record.PackageBackupFiles != nil {
		files, err := imageFiles(backup)
		if err != nil {
			return err
		}
		if !dynvalue.DeepStrictEqual(files, record.PackageBackupFiles) {
			return errors.New("Повреждён резерв рабочего пакета")
		}
	}
	if err := removeMutable(target, record.Protected); err != nil {
		return err
	}
	if record.Existed {
		if err := copyMutable(backup, target, record.Protected); err != nil {
			return err
		}
	} else if dynvalue.Exists(target) {
		if err := os.Remove(target); err != nil {
			return err
		}
	}
	if record.Proposal != nil {
		target, err := proposalPath(record.Project, record.Proposal.Path)
		if err != nil {
			return err
		}
		return journalIO.writeProposal(target, proposalBefore, record.Proposal.Mode)
	}
	return nil
}

// applyPackage выполняет apply над пакетом target проекта
// project (реальный путь) под журналом замены. Пакет с отправленным видео или неизвестной
// оплатой и пакет, ждущий решения по image-попытке, не меняются. Ошибка apply или проверки
// защищённых попыток откатывает пакет и необязательное предложение к резервам; если откат не удался, журнал остаётся для
// восстановления при следующем запуске. Предложение записывается только после финальной проверки;
// отказ его записи или снятия pending откатывает обоих участников. Обрыв процесса оставляет pending.json.
// pending.json пишется атомарно: обрыв посреди записи не оставляет нечитаемый журнал, который
// блокировал бы восстановление и следующие Apply пакета.
func applyPackage(localDir, project, target string, apply func() error, publications ...*proposalPublication) error {
	lock := projectfs.LockProject(project)
	locked := true
	defer func() {
		if locked {
			lock.Unlock()
		}
	}()
	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	if len(publications) > 1 {
		return errors.New("Журнал применения принимает только одно предложение")
	}
	var publication *proposalPublication
	var proposal *pendingProposal
	if len(publications) == 1 {
		publication = publications[0]
	}
	if publication != nil {
		if publication.CheckBefore != nil {
			if err := publication.CheckBefore(); err != nil {
				return err
			}
		}
		var err error
		proposal, err = checkProposalBefore(project, publication)
		if err != nil {
			return err
		}
	}

	packageDir, err := applyPackagePath(project, target)
	if err != nil {
		return err
	}
	if PackageVideoPaid(packageDir) {
		return errors.New(textApplyPaidVideoRequiresRetry)
	}
	workflow, err := packageWorkflow(packageDir)
	if err != nil {
		return err
	}
	if slices.Contains([]string{"image_request_choice", "image_submitted", "image_downloaded"}, dynvalue.ToString(workflow.Value("stage"))) {
		return errors.New(textApplyResolveImageAttemptFirst)
	}
	directory := journalDirectory(localDir, project, packageDir)
	pendingPath := filepath.Join(directory, "pending.json")
	if dynvalue.Exists(pendingPath) {
		return errors.New(textApplyPreviousUnrecovered)
	}
	images, err := protectImages(packageDir)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(directory); err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0o777); err != nil {
		return err
	}
	record := pending{Project: project, PackageDir: dynvalue.Relative(project, packageDir), Existed: dynvalue.Exists(packageDir), Protected: images, Proposal: proposal}
	if record.Existed {
		if err := copyMutable(packageDir, filepath.Join(directory, "package"), images); err != nil {
			return err
		}
	}
	if proposal != nil {
		backup := filepath.Join(directory, "proposal.bak")
		if err := os.WriteFile(backup, publication.Before, proposal.Mode); err != nil {
			return err
		}
		if err := os.Chmod(backup, proposal.Mode); err != nil {
			return err
		}
		if record.Existed {
			record.PackageBackupFiles, err = imageFiles(filepath.Join(directory, "package"))
			if err != nil {
				return err
			}
		}
	}
	if err := projectfs.WriteFile(pendingPath, []byte(dynvalue.Stringify(record.tree())), 0o666); err != nil {
		return err
	}
	// Внутренние писатели пакета сами берут короткую границу projectfs. Живой журнал
	// не считается незавершённым откатом; после выхода он снова закрывает шлюз при любом сбое.
	liveApplies.Lock()
	liveApplies.paths[pendingPath] = true
	liveApplies.Unlock()
	defer func() { liveApplies.Lock(); delete(liveApplies.paths, pendingPath); liveApplies.Unlock() }()
	lock.Changed()
	lock.Unlock()
	locked = false
	applyErr := apply()
	lock = projectfs.LockProject(project)
	locked = true
	defer lock.Changed()
	if err := applyErr; err == nil {
		err = verifyImages(packageDir, images, nil)
		if err != nil {
			return rollback(directory, record, err)
		}
	} else {
		return rollback(directory, record, err)
	}
	if publication != nil {
		if publication.CheckAfter != nil {
			if err := publication.CheckAfter(); err != nil {
				return rollback(directory, record, err)
			}
		}
		if _, err := checkProposalBefore(project, publication); err != nil {
			return rollback(directory, record, err)
		}
		proposalPath := filepath.Join(project, filepath.FromSlash(proposal.Path))
		if err := journalIO.writeProposal(proposalPath, publication.Next, proposal.Mode); err != nil {
			return rollback(directory, record, err)
		}
		journalIO.afterProposalWrite()
	}
	// Снятие намерения отката фиксирует обоих участников. Его отказ откатывает и applied.
	if err := journalIO.removePending(pendingPath); err != nil {
		return rollback(directory, record, err)
	}
	_ = os.RemoveAll(directory)
	return nil
}

// rollback — откат applyPackage после ошибки: откат к резерву и исходная ошибка, либо ошибка
// с обоими текстами, если откат не удался (журнал тогда остаётся).
func rollback(directory string, record pending, cause error) error {
	if err := restore(directory, record); err != nil {
		return errors.New(textApplyRecoveryFailed(cause.Error(), err.Error()))
	}
	if err := journalIO.removePending(filepath.Join(directory, "pending.json")); err != nil {
		return errors.New(textApplyRecoveryFailed(cause.Error(), err.Error()))
	}
	_ = os.RemoveAll(directory)
	return cause
}

// readPending — разбор pending.json с проверками: только v2, абсолютный проект,
// относительный пакет, снимки защищённых попыток без выхода за их папку.
func readPending(path string) (pending, error) {
	value, err := readJSON(path)
	if err != nil {
		return pending{}, err
	}
	object, ok := value.(*dynvalue.Object)
	project, projectOK := dynvalue.Get(value, "project").(string)
	packageDir, packageOK := dynvalue.Get(value, "packageDir").(string)
	existed, existedOK := dynvalue.Get(value, "existed").(bool)
	if !ok || object.Value("schemaVersion") != float64(pendingSchema) || !projectOK || !dynvalue.IsAbs(project) || !packageOK ||
		dynvalue.IsAbs(packageDir) || !existedOK {
		return pending{}, errors.New(textRecoveryRecordInvalid)
	}
	items, ok := dynvalue.AsArray(object.Value("protectedImages"))
	if !ok {
		return pending{}, errors.New(textProtectedImagesSnapshotInvalid)
	}
	record := pending{Project: project, PackageDir: packageDir, Existed: existed, Protected: []protectedImage{}}
	for _, item := range items {
		requestDir, dirOK := dynvalue.Get(item, "requestDir").(string)
		sha, shaOK := dynvalue.Get(item, "requestSha256").(string)
		frame, frameOK := dynvalue.Get(item, "frameId").(string)
		files, filesOK := dynvalue.Get(item, "files").(*dynvalue.Object)
		if !dynvalue.IsRecord(item) || !dirOK || requestDir == "" || dynvalue.IsAbs(requestDir) ||
			slices.Contains(strings.Split(filepath.Clean(requestDir), string(os.PathSeparator)), "..") ||
			!shaOK || !sha256Pattern.MatchString(sha) || !frameOK || !frameIDPattern.MatchString(frame) || !filesOK {
			return pending{}, errors.New(textProtectedImagesSnapshotInvalid)
		}
		for _, key := range files.Keys() {
			hash := files.Value(key)
			if text, isString := hash.(string); hash != nil && (!isString || !sha256Pattern.MatchString(text)) {
				return pending{}, errors.New(textProtectedImagesSnapshotInvalid)
			}
		}
		record.Protected = append(record.Protected, protectedImage{ImageRoot: ImageRoot{RequestDir: requestDir, RequestSha256: sha, FrameID: frame}, Files: files})
	}
	if value := object.Value("proposal"); value != dynvalue.Undefined {
		path, pathOK := dynvalue.Get(value, "path").(string)
		before, beforeOK := dynvalue.Get(value, "before").(string)
		next, nextOK := dynvalue.Get(value, "next").(string)
		mode, modeOK := dynvalue.Get(value, "mode").(float64)
		if !dynvalue.IsRecord(value) || !pathOK || !beforeOK || !nextOK || !sha256Pattern.MatchString(before) ||
			!sha256Pattern.MatchString(next) || !modeOK || mode < 0 || mode > 0o777 || float64(fs.FileMode(mode)) != mode {
			return pending{}, errors.New(textRecoveryRecordInvalid)
		}
		if !validProposalPath(path) {
			return pending{}, errors.New(textRecoveryRecordInvalid)
		}
		record.Proposal = &pendingProposal{Path: path, Before: before, Next: next, Mode: fs.FileMode(mode)}
		if record.Existed {
			files, ok := object.Value("packageBackupFiles").(*dynvalue.Object)
			if !ok {
				return pending{}, errors.New(textRecoveryRecordInvalid)
			}
			for _, key := range files.Keys() {
				value := files.Value(key)
				hash, isString := value.(string)
				if outside(key) || key == "." || value != nil && (!isString || !sha256Pattern.MatchString(hash)) {
					return pending{}, errors.New(textRecoveryRecordInvalid)
				}
			}
			record.PackageBackupFiles = files
		}
	}
	return record, nil
}

// RecoverInterrupted до открытия проектов
// восстанавливает только явно записанные незавершённые замены пакетов (каталоги с pending.json)
// в каталоге состояния localDir. Сбой одного журнала не мешает остальным; журнал с ошибкой
// остаётся для разбора, а итоговая ошибка перечисляет причины. Каталоги без pending.json — резерв
// уже завершённого Apply — не трогаются: следующий Apply того же пакета их заменит.
func RecoverInterrupted(localDir string) error { return recoverApplies(localDir, "") }

// RecoverProject повторяет восстановление только выбранного проекта при открытии.
// Журнал другого проекта не меняет ни его файлы, ни результат открытия выбранного.
func RecoverProject(localDir, project string) error {
	absolute, err := filepath.Abs(project)
	if err != nil {
		return err
	}
	return recoverApplies(localDir, absolute)
}

// recoverApplies перебирает существующий формат журналов; пустой project означает все проекты.
func recoverApplies(localDir, project string) error {
	base := filepath.Join(localDir, ApplyFolder)
	entries, err := os.ReadDir(base)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	failures := []string{}
	for _, entry := range entries {
		if !journalName.MatchString(entry.Name()) {
			continue
		}
		directory := filepath.Join(base, entry.Name())
		path := filepath.Join(directory, "pending.json")
		if !dynvalue.Exists(path) {
			continue
		}
		if project != "" {
			record, err := readPending(path)
			if err != nil {
				// Повреждённая запись с читаемым владельцем остаётся адресной.
				if owner := pendingOwner(path); owner != project {
					continue
				}
			} else if filepath.Clean(record.Project) != project {
				continue
			}
		}
		if err := recoverOne(directory, path); err != nil {
			failures = append(failures, err.Error())
		}
	}
	if len(failures) > 0 {
		return errors.New(textApplyRecoveryAllFailed(strings.Join(failures, " ")))
	}
	return nil
}

// recoverOne — восстановление одного журнала directory.
func recoverOne(directory, path string) error {
	record, err := readPending(path)
	if err != nil {
		return err
	}
	lock := projectfs.LockProject(record.Project)
	defer lock.Unlock()
	if applyIsLive(path) {
		return nil
	}
	// Повторное чтение под общей границей не восстанавливает уже завершённое применение.
	record, err = readPending(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Changed()
	target, err := applyPackagePath(record.Project, record.PackageDir)
	if err != nil {
		return err
	}
	if digestHex([]byte(dynvalue.Resolve(record.Project)+"\x00"+target)) != filepath.Base(directory) {
		return errors.New(textRecoveryPathMismatch)
	}
	if err := restore(directory, record); err != nil {
		return err
	}
	if err := journalIO.removePending(path); err != nil {
		return err
	}
	_ = os.RemoveAll(directory)
	return nil
}

// liveApplies отличает живую публикацию от оставшегося намерения отката. Она не отменяет
// общую границу projectfs: резерв, финальная проверка и восстановление удерживают её.
var liveApplies = struct {
	sync.RWMutex
	paths map[string]bool
}{paths: map[string]bool{}}

// applyIsLive читается шлюзом без захвата projectfs, который вызывающий уже может удерживать.
func applyIsLive(path string) bool {
	liveApplies.RLock()
	defer liveApplies.RUnlock()
	return liveApplies.paths[path]
}

// pendingOwner извлекает владельца даже при непригодной остальной форме журнала.
func pendingOwner(path string) string {
	value, err := readJSON(path)
	if err != nil {
		return ""
	}
	owner, _ := dynvalue.Get(value, "project").(string)
	if !filepath.IsAbs(owner) {
		return ""
	}
	return filepath.Clean(owner)
}

// ApplyWriteProblems подключает оставшиеся журналы production-apply к общему шлюзу.
// Неопознаваемый владелец требует диагностики, а читаемый журнал блокирует только свой проект.
// Проверка ничего не восстанавливает и не удаляет; завершённый Recover сразу снимает запрет.
func ApplyWriteProblems(localDir, project string) []string {
	base := filepath.Join(localDir, ApplyFolder)
	entries, err := os.ReadDir(base)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return []string{fmt.Sprintf("Не удалось прочитать журналы применения: %v", err)}
	}
	absolute, _ := filepath.Abs(project)
	problems := []string{}
	for _, entry := range entries {
		if !journalName.MatchString(entry.Name()) {
			continue
		}
		path := filepath.Join(base, entry.Name(), "pending.json")
		if applyIsLive(path) {
			continue
		}
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			continue
		}
		owner := pendingOwner(path)
		if owner != "" && owner != absolute {
			continue
		}
		problems = append(problems, fmt.Sprintf("Не завершено восстановление применения предложения (%s). Откройте проект повторно для восстановления.", path))
	}
	return problems
}

// RegisterApplyWriteCheck регистрирует журналы рабочего пакета рядом с журналом сценария.
func RegisterApplyWriteCheck(localDir string) {
	projectfs.SetWriteCheck("production-apply", func(project string) []string { return ApplyWriteProblems(localDir, project) })
}
