package scenarioworkflow

import (
	"errors"
	"slices"

	"songframe/internal/dynvalue"
)

// proposalRows сохраняет порядок создания. Первое предложение уже содержит
// все поля редакции, поэтому открытие старого pending не требует записи.
func proposalRows(stored *dynvalue.Object) []*dynvalue.Object {
	first, _ := dynvalue.AsObject(stored.Value("proposal"))
	rows := []*dynvalue.Object{first}
	for _, item := range arrayItems(stored.Value("revisions")) {
		row, _ := dynvalue.AsObject(item)
		rows = append(rows, row)
	}
	return rows
}

// selectedProposal возвращает показанную автору редакцию. Без явного
// выбора это исходное предложение, в том числе ещё выполняющееся.
func selectedProposal(stored *dynvalue.Object) *dynvalue.Object {
	rows := proposalRows(stored)
	if !stored.Has("selectedId") {
		return rows[0]
	}
	for _, row := range rows {
		if row.Value("id") == stored.Value("selectedId") {
			return row
		}
	}
	return nil
}

// checkRevisions проверяет, что ветка ведёт к первой редакции того же
// прохода. Одна успешная работа не может дать два разных результата.
func checkRevisions(stored, first *dynvalue.Object) error {
	if !stored.Has("revisions") && !stored.Has("selectedId") && !stored.Has("draft") && !stored.Has("request") {
		return nil
	}
	invalid := errors.New(textWorkflowInvalidMetadata)
	pass := optionalString(first.Value("pass"))
	if editionFields[pass] == nil || (stored.Has("draft") && !isString(stored.Value("draft"))) ||
		(stored.Has("revisions") && !dynvalue.IsArray(stored.Value("revisions"))) {
		return invalid
	}
	ids, jobs := map[string]bool{}, map[string]bool{}
	for i, row := range proposalRows(stored) {
		if row == nil || row.Value("pass") != pass || (row.Value("status") != "ready" && row.Value("status") != "applied") {
			return invalid
		}
		if i > 0 {
			if !ids[optionalString(row.Value("parentId"))] || dynvalue.Trim(optionalString(row.Value("note"))) == "" {
				return invalid
			}
			if err := checkProposal(stored, row); err != nil {
				return err
			}
		}
		version := pendingEdition(row)
		if ids[version.ID] || jobs[version.JobID] {
			return invalid
		}
		ids[version.ID], jobs[version.JobID] = true, true
	}
	if selectedProposal(stored) == nil {
		return invalid
	}
	if stored.Has("request") {
		req, ok := dynvalue.AsObject(stored.Value("request"))
		if !ok || !slices.Contains([]string{"running", "failed", "cancelled", "interrupted", "invalid"}, optionalString(req.Value("status"))) ||
			(req.Has("message") && !isString(req.Value("message"))) {
			return invalid
		}
		job := optionalString(req.Value("jobId"))
		if jobs[job] || (job == "" && req.Value("status") != "failed") {
			return invalid
		}
	}
	return nil
}

// editableProposal вызывается под mu. Пока идёт запрос, его основа и
// замечание зафиксированы выбором и черновиком в том же файле.
func (w *Workflow) editableProposal(root, id string) (*dynvalue.Object, *dynvalue.Object, error) {
	state := readState(root)
	stored, row := pendingProposal(state)
	if row == nil || row.Value("id") != id || row.Value("status") != "ready" || editionFields[optionalString(row.Value("pass"))] == nil {
		return nil, nil, errProposalNotApplicable
	}
	if w.busy(root) || dynvalue.Get(stored.Value("request"), "status") == "running" {
		return nil, nil, errors.New(textCheckBusy)
	}
	return state, stored, nil
}

// saveRevisionDraft сохраняет выбор вместе с точным текстом до отправки.
// Сравнивать устаревшие редакции разрешено.
func (w *Workflow) saveRevisionDraft(root, id, selected, note string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, stored, err := w.editableProposal(root, id)
	if err != nil {
		return err
	}
	stored.Set("selectedId", selected)
	stored.Set("draft", note)
	stored.Delete("request")
	return writePending(root, state)
}

// startRevision получает построитель задания от конкретного прохода.
// BeforeStart фиксирует попытку отдельно от готового ответа. Отказ менеджера
// возможен как до выдачи ID, так и при записи задания в историю после неё.
func (w *Workflow) startRevision(root, id string, build func(revisionInput) (AgentStartInput, error)) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, stored, err := w.editableProposal(root, id)
	if err != nil {
		return err
	}
	pass := optionalString(dynvalue.GetPath(stored, "proposal", "pass"))
	var versions []proposalEdition
	for _, row := range proposalRows(stored) {
		versions = append(versions, pendingEdition(row))
	}
	revision, err := revisionFor(versions, pass, id, optionalString(stored.Value("draft")))
	if err != nil {
		return err
	}
	if stored.Has("sources") {
		revision.basis, err = w.checkedBasis(root, stored, true)
	} else {
		err = w.checkBasis(root, stored)
	}
	if err != nil {
		return err
	}
	if pass == "scenes" {
		row := selectedProposal(stored)
		revision.Previous.Set("questions", row.Value("questions"))
		revision.Previous.Set("explanation", optionalString(row.Value("explanation")))
		revision.Previous.Set("castRequired", optionalString(row.Value("castRequired")))
	}
	if pass == "cast" {
		// В замечании автор может сослаться на вопрос агента или его обоснование.
		row := selectedProposal(stored)
		revision.Previous.Set("problems", row.Value("warnings"))
		revision.Previous.Set("explanation", optionalString(row.Value("explanation")))
	}
	task, err := build(revision)
	if err != nil {
		return err
	}
	task.Project, task.Task = root, "ai-clip-scenario:"+pass
	request := dynvalue.NewObject()
	stored.Set("request", request)
	task.BeforeStart = func(jobID string) error {
		if err := w.checkBasis(root, stored); err != nil {
			return err
		}
		request.Set("jobId", jobID)
		request.Set("status", "running")
		return writePending(root, state)
	}
	if _, err = w.options.Agents.Start(task); err != nil {
		request.Set("status", "failed")
		request.Set("message", err.Error())
		return errors.Join(err, writePending(root, state))
	}
	return nil
}

// recordRevision добавляет только проверенный ответ. После отказа новая
// попытка использует тот же черновик, а выбор по-прежнему указывает на родителя.
func recordRevision(stored, parent, result *dynvalue.Object) {
	if result.Value("status") != "ready" {
		req, _ := dynvalue.AsObject(stored.Value("request"))
		req.Set("status", result.Value("status"))
		if result.Value("status") == "cancelled" {
			req.Set("message", textRevisionCancelled)
		} else {
			req.Set("message", result.Value("message"))
		}
		return
	}
	result.Set("parentId", parent.Value("id"))
	result.Set("note", stored.Value("draft"))
	result.Delete("before")
	stored.Set("revisions", &dynvalue.Array{Items: append(arrayItems(stored.Value("revisions")), result)})
	stored.Set("selectedId", result.Value("id"))
	stored.Delete("draft")
	stored.Delete("request")
}
