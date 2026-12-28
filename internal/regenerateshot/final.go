package regenerateshot

import (
	"os"
	"path/filepath"

	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediafile"
	"songframe/internal/mediarequest"
	"songframe/internal/requestsnapshot"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// askInherited проводит попытку с уже утверждёнными материалами до нового вопроса.
// Согласие исходной попытки не переносится.
func askInherited(root, directory string) error {
	for _, stage := range []string{"keyframes_review", "prompt_review"} {
		if err := workflow(root, "set-stage", "--dir", directory, stage); err != nil {
			return err
		}
	}
	if err := workflow(root, "set-stage", "--dir", directory, "request_choice", "--request-dir", "request"); err != nil {
		return err
	}
	return workflow(root, "ask", "--dir", directory, "--stage", "request_choice")
}

// PrepareFinal создаёт самостоятельную попытку по выбранному оригиналу. Все файлы нужны
// для локальной сверки и приёмки. Сервис получает только ссылку из свежего опроса.
func PrepareFinal(root, shot, selected, directory string) error {
	spec, previous, workflowSource, err := savedSource(root, shot, "package", selected)
	if err != nil {
		return err
	}
	rules := mediarequest.DraftRules(spec)
	if rules == nil || rules.FinalCommand == "" {
		return lookup("Выбранный запрос не поддерживает перевод в финал.")
	}
	dir := filepath.Join(previous, toolrt.Str(workflowSource.Value("request_dir")))
	req, state, err := mediarequest.LoadAttempt(dir, true)
	if err != nil {
		return err
	}
	downloads, _ := state.Value("downloads").([]any)
	if req.Value("draft") != true || !toolrt.Equal(req.Value("outputs"), toolrt.NewInt(1)) || state.Value("status") != "downloaded" || len(downloads) != 1 || !nonEmpty(state.Value("generation_id")) || !nonEmpty(state.Value("order_owner")) {
		return lookup("Для перевода нужен один полученный черновик с номером заказа и исходным аккаунтом.")
	}
	original := dict(downloads[0])
	path, err := mediafile.LocalFile(dir, toolrt.Str(original.Value("path")))
	if err != nil {
		return err
	}
	if !nonEmpty(original.Value("sha256")) {
		return lookup("Не удалось подтвердить оригинал черновика.")
	}
	source := toolcli.Record("generation_id", state.Value("generation_id"), "order_owner", state.Value("order_owner"), "request_sha256", state.Value("request_sha256"))
	service, _ := mediaadapters.Get(req.Value("provider"))
	extra := toolrt.NewDict()
	if f, ok := service.(mediaapi.FrozenFielder); ok {
		extra = f.FrozenFields()
	}
	extra.Set("final_source", source)
	spec.Set("command", rules.FinalCommand)
	spec.Delete("model_selection")
	params := dict(spec.Value("parameters"))
	spec.Set("parameters", toolcli.Record("duration", params.Value("duration"), "resolution", "1080p"))
	inputs, _ := spec.Value("inputs").([]any)
	spec.Set("inputs", append(inputs, toolcli.Record("flag", "input", "slot", mediaapi.DraftSlot, "role", "Исходный черновик", "path", path, "sha256", original.Value("sha256"))))
	if err := workflow(root, "init", shot, "--dir", directory, "--retry-of", previous); err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(directory)
		}
	}()
	tmp, err := os.MkdirTemp("", "final-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	file := filepath.Join(tmp, "spec.json")
	if err := requestsnapshot.AtomicJSON(file, spec); err != nil {
		return err
	}
	frozen, err := requestsnapshot.Prepare(file, filepath.Join(directory, "request"), extra)
	if err != nil {
		return err
	}
	if err := inheritSource(root, directory, previous, workflowSource, nil, frozen); err != nil {
		return err
	}
	if err := askInherited(root, directory); err != nil {
		return err
	}
	complete = true
	return nil
}
