package scenarioworkflow

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
)

// Запись сценарного прохода — файл проекта StatePath. В ней утверждения
// сюжета (storyApproval), состава (castApproval), пары (approval) и сцен (scenesApproval), а также
// признак needsScenesReview с видами изменившихся входов reviewInputs.
// Пути в отпечатках отсчитываются от проекта, поэтому запись переезжает вместе с
// клипом: копия папки, `git pull` на другом компьютере и откат через Git видят те же утверждения,
// что и файлы. Сама запись в отпечатки и снимки предложений не входит.
//
// В pending общая основа хранится один раз в proposal.before. Для доработки
// добавляются revisions, selectedId, draft и request (revisions.go). Снимок
// sources отделён от файлов expectedHashes (proposal_basis.go).
// Ожидающее предложение (pending: proposal, expectedHashes, scaffold, duration и необязательный
// checkIssue — проблема проверки, из которой запущена доработка) — временное состояние до
// «Применить» или «Отклонить» с полными снимками сценария и кастинга. Оно лежит отдельно, в
// PendingPath среди записей предложений производства, вне Git (plan/batches/* в .gitignore
// шаблона): непринятый ответ агента не меняет отслеживаемых файлов и не попадает в коммиты. В
// памяти обе части держатся одним деревом с ключом pending; разделяют их readState и writeState.
//
// Запись держится деревом dynvalue и меняется на месте: порядок ключей (в том числе message,
// добавленного после status) и форма JSON зафиксированы эталоном testdata/golden/scenario-workflow.
// Повреждённая или чужая по форме запись не даёт утверждения: читается как пустая
// {schemaVersion: 1}, проект при этом не меняется. Повреждённое предложение читается как его
// отсутствие и утверждений не снимает.

var sha256Text = regexp.MustCompile(`^[a-f0-9]{64}$`)

// proposalStatuses — допустимые status предложения.
var proposalStatuses = []string{"running", "ready", "invalid", "failed", "cancelled", "interrupted", "applied"}

// timedPasses работают с кадровыми окнами. Только для них есть задания агента.
var timedPasses = []string{"treatment", "scenes", "revise", "bounds"}

// newPending связывает предложение с заданием перед запуском. До ответа
// снимки совпадают. Неизвестная длительность раннего прохода хранится как null.
func newPending(jobID, pass string, selected []string, before Documents, expected *hashes, scaffold any, duration *float64) *dynvalue.Object {
	proposal := dynvalue.NewObject()
	proposal.Set("id", randomUUID())
	proposal.Set("jobId", jobID)
	proposal.Set("pass", pass)
	proposal.Set("selectedIds", stringArray(selected))
	proposal.Set("status", "running")
	proposal.Set("warnings", stringArray(nil))
	proposal.Set("stale", false)
	proposal.Set("before", before.object())
	proposal.Set("after", before.object())
	proposal.Set("changedIds", stringArray(nil))
	stored := dynvalue.NewObject()
	stored.Set("proposal", proposal)
	stored.Set("expectedHashes", expected.object())
	stored.Set("scaffold", scaffold)
	stored.Set("duration", durationValue(duration))
	return stored
}

// StatePath — запись сценарного прохода относительно папки проекта.
const StatePath = "plan/scenario-workflow.json"

// PendingPath — ожидающее предложение сценарного прохода относительно папки проекта: рядом с
// записями предложений производства (sceneregistry.ProposalsDir), вне Git.
const PendingPath = "plan/batches/proposals/scenario.json"

// pendingPath — путь ожидающего предложения проекта (project — реальный путь).
func pendingPath(project string) string {
	return filepath.Join(project, filepath.FromSlash(PendingPath))
}

// statePath — путь записи проекта (project — реальный путь).
func statePath(project string) string {
	return filepath.Join(project, filepath.FromSlash(StatePath))
}

// emptyState — {schemaVersion: 1}.
func emptyState() *dynvalue.Object {
	state := dynvalue.NewObject()
	state.Set("schemaVersion", 1.0)
	return state
}

// readApprovals читает только решения автора. Отдельное утверждение сюжета
// не требует чтения и повторной записи ожидающего предложения.
func readApprovals(project string) *dynvalue.Object {
	value, _ := readJSONFile(statePath(project))
	record, ok := dynvalue.AsObject(value)
	if !ok {
		return emptyState()
	}
	record.Delete("pending")
	if checkApprovals(record) != nil {
		return emptyState()
	}
	return record
}

// readState — проверенная запись с ожидающим предложением под ключом pending. Ошибка чтения или
// формы записи даёт пустую запись, ошибка предложения — запись без него.
func readState(project string) *dynvalue.Object {
	state := readApprovals(project)
	if pending, ok := readJSONFile(pendingPath(project)); ok && checkPending(pending) == nil {
		state.Set("pending", pending)
	}
	return state
}

// readJSONFile — разобранный JSON файла; false — нет файла или он не JSON.
func readJSONFile(path string) (any, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	value, err := dynvalue.Parse([]byte(dynvalue.DecodeUTF8(data)))
	return value, err == nil
}

// writeState сохраняет утверждения и предложение при явном действии пользователя.
// Опрос задания использует writePending: прочитанная как пустая повреждённая запись
// утверждений не должна становиться побочным результатом завершения агента.
func writeState(project string, state *dynvalue.Object) error {
	return writeStateChanges(project, stateChanges(state))
}

// writePending сохраняет только временное предложение, не трогая утверждения проекта.
func writePending(project string, state *dynvalue.Object) error {
	if err := checkPending(state.Value("pending")); err != nil {
		return err
	}
	return writeStateChanges(project, []scenarioapply.Change{pendingChange(state)})
}

// writeStateChanges проводит выбранные записи через общую короткую границу проекта.
func writeStateChanges(project string, changes []scenarioapply.Change) error {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	defer lock.Changed()

	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	for _, change := range changes {
		path := filepath.Join(project, filepath.FromSlash(change.Path))
		if change.Next == nil {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
		} else if err := projectfs.WriteFile(path, change.Next, 0o666); err != nil {
			return err
		}
	}
	return nil
}

// stateChanges сериализует предложение и утверждения без записи. Публикация включает оба
// файла в один журнал; одиночные действия по-прежнему используют writeState.
func stateChanges(state *dynvalue.Object) []scenarioapply.Change {
	return []scenarioapply.Change{pendingChange(state), approvalChange(state)}
}

// pendingChange готовит запись предложения или удаление после отклонения.
func pendingChange(state *dynvalue.Object) scenarioapply.Change {
	change := scenarioapply.Change{Path: PendingPath}
	if pending := state.Value("pending"); pending != dynvalue.Undefined {
		change.Next = scenario.Encode(pending)
	}
	return change
}

// approvalChange отделяет решения автора от временного предложения.
func approvalChange(state *dynvalue.Object) scenarioapply.Change {
	record := state.Clone()
	record.Delete("pending")
	return scenarioapply.Change{Path: StatePath, Next: scenario.Encode(record)}
}

// validHashes проверяет отпечатки утверждений и предложений. Путь непустой,
// не абсолютный и без сегмента «..».
func validHashes(value any) bool {
	record, ok := dynvalue.AsObject(value)
	if !ok {
		return false
	}
	for _, path := range record.Keys() {
		if path == "" || strings.HasPrefix(path, "/") || slices.Contains(strings.Split(path, "/"), "..") {
			return false
		}
		hash := record.Value(path)
		if text, isText := hash.(string); hash != nil && (!isText || !sha256Text.MatchString(text)) {
			return false
		}
	}
	return true
}

// checkDocuments — снимок документов проходит те же
// нормализаторы, что и чтение проекта (части — черновиком, см. readDocuments).
func checkDocuments(value any) error {
	record, ok := dynvalue.AsObject(value)
	if !ok {
		return errors.New(textSnapshotInvalidDocuments)
	}
	if document := record.Value("cast"); document != nil {
		if _, err := cast.Normalize(document, cast.LoadDefaults()); err != nil {
			return err
		}
	}
	if document := record.Value("treatment"); document != nil {
		if _, err := scenario.NormalizeTreatmentDraft(document); err != nil {
			return err
		}
	}
	if document := record.Value("scenes"); document != nil {
		if err := checkScenesShape(document); err != nil {
			return err
		}
	}
	return nil
}

// checkApprovals — проверка формы решений автора.
func checkApprovals(value any) error {
	state, ok := dynvalue.AsObject(value)
	invalid := !ok || !dynvalue.StrictEqual(state.Value("schemaVersion"), 1.0)
	if !invalid {
		for _, key := range []string{"approval", "storyApproval", "castApproval"} {
			if approval := state.Value(key); approval != dynvalue.Undefined && !validHashes(approval) {
				invalid = true
			}
		}
		if scenes := state.Value("scenesApproval"); scenes != dynvalue.Undefined {
			record, isRecord := dynvalue.AsObject(scenes)
			if !isRecord || !validHashes(record.Value("hashes")) {
				invalid = true
			} else if hash := record.Value("sceneHash"); hash != dynvalue.Undefined && hash != nil {
				if text, isText := hash.(string); !isText || !sha256Text.MatchString(text) {
					invalid = true
				}
			}
		}
		if review := state.Value("needsScenesReview"); review != dynvalue.Undefined {
			if _, isBool := review.(bool); !isBool {
				invalid = true
			}
		}
		if reasons := state.Value("reviewInputs"); reasons != dynvalue.Undefined && !dynvalue.IsStringArray(reasons) {
			invalid = true
		}
	}
	if invalid {
		return errors.New(textWorkflowInvalidState)
	}
	return nil
}

// checkPending сверяет предложение независимо от утверждений. Готовая
// редакция должна содержать результат своего шага даже после переоткрытия.
func checkPending(value any) error {
	stored, ok := dynvalue.AsObject(value)
	if !ok || !validHashes(stored.Value("expectedHashes")) || (stored.Has("sources") && !validHashes(stored.Value("sources"))) {
		return errors.New(textWorkflowInvalidProposal)
	}
	proposal, ok := dynvalue.AsObject(stored.Value("proposal"))
	if !ok {
		return errors.New(textWorkflowInvalidProposal)
	}
	if scaffold := stored.Value("scaffold"); scaffold != nil {
		if err := checkScenesShape(scaffold); err != nil {
			return err
		}
	}
	if err := checkDocuments(proposal.Value("before")); err != nil {
		return err
	}
	if err := checkProposal(stored, proposal); err != nil {
		return err
	}
	return checkRevisions(stored, proposal)
}

// checkProposal проверяет одну редакцию. Основа и время общие для всех веток.
func checkProposal(stored, proposal *dynvalue.Object) error {
	text := func(key string) (string, bool) {
		value, ok := proposal.Value(key).(string)
		return value, ok
	}
	id, idOK := text("id")
	jobID, jobOK := text("jobId")
	pass, _ := text("pass")
	early := pass == "story" || pass == "cast"
	if early && !stored.Has("sources") {
		return errors.New(textWorkflowInvalidProposal)
	}
	if !early && !slices.Contains(timedPasses, pass) {
		return errors.New(textWorkflowInvalidMetadata)
	}
	duration := stored.Value("duration")
	withoutTime := early && dynvalue.IsNullish(duration)
	if !withoutTime && (!dynvalue.IsFinite(duration) || duration.(float64) <= 0) {
		return errors.New(textWorkflowInvalidProposal)
	}
	status, statusOK := text("status")
	_, staleOK := proposal.Value("stale").(bool)
	explanation := proposal.Value("explanation")
	if explanation != dynvalue.Undefined && !isString(explanation) {
		return errors.New(textWorkflowInvalidMetadata)
	}
	message := proposal.Value("message")
	_, messageOK := message.(string)
	if !idOK || id == "" || !jobOK || jobID == "" || !statusOK ||
		!slices.Contains(proposalStatuses, status) || !dynvalue.IsStringArray(proposal.Value("selectedIds")) ||
		!dynvalue.IsStringArray(proposal.Value("warnings")) || !dynvalue.IsStringArray(proposal.Value("changedIds")) || !staleOK ||
		(message != dynvalue.Undefined && !messageOK) {
		return errors.New(textWorkflowInvalidMetadata)
	}
	if err := checkDocuments(proposal.Value("after")); err != nil {
		return err
	}
	if early && (status == "ready" || status == "applied") {
		edition := pendingEdition(proposal)
		if _, err := scenario.StoryOf(edition.After.Scenes); err != nil {
			return err
		}
		_, err := edition.proposal()
		return err
	}
	return nil
}

// pendingEdition восстанавливает редакцию с заданием, которое дало
// ответ. Входы задания остаются в снимке предложения.
func pendingEdition(proposal *dynvalue.Object) proposalEdition {
	return proposalEdition{
		ID:       optionalString(proposal.Value("id")),
		ParentID: optionalString(proposal.Value("parentId")),
		Note:     optionalString(proposal.Value("note")),
		JobID:    optionalString(proposal.Value("jobId")),
		Pass:     optionalString(proposal.Value("pass")),
		After:    documentsFrom(proposal.Value("after")),
	}
}
