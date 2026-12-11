package covergen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/mediafile"
	"songframe/internal/mediarequest"
	"songframe/internal/projectfs"
	"songframe/internal/providers"
	"songframe/internal/sources"
	"songframe/internal/toolrt"
)

// ArchiveAttempt описывает существующий платный запрос; список ничего не подготавливает
// и не меняет. Problem запрещает продолжение без подмены его новой платной отправкой.
type ArchiveAttempt struct {
	SessionID string `json:"sessionId"`
	AttemptID string `json:"attemptId"`
	Prompt    string `json:"prompt"`
	Provider  string `json:"provider"`
	Status    string `json:"status"`
	Problem   string `json:"problem,omitempty"`
	Number    int    `json:"number"`
}

// archived хранит прочитанную квитанцию и ссылку на выбранный запрос без нового формата на диске.
type archived struct {
	session   Session
	root      string
	receipt   *dynvalue.Object
	reference providers.PreparedRequest
	status    string
}

// archiveComponent допускает только одно имя внутри существующего архива проекта.
func archiveComponent(value string) bool {
	return value != "" && value != "." && value != ".." && !strings.ContainsAny(value, "/\\\x00")
}

// archivedAttempt проверяет выбранный запрос и его опоры владельцем mediarequest; пути
// квитанции раскрываются относительно перенесённого архива, без миграции и записи при чтении.
func archivedAttempt(project, sessionID, attemptID string) (*archived, error) {
	if !archiveComponent(sessionID) || !archiveComponent(attemptID) {
		return nil, errors.New("Выберите сохранённую попытку изображения.")
	}
	root := filepath.Join(project, "plan", "reference-images", sessionID)
	directory := filepath.Join(root, "image-jobs", attemptID, "request")
	// Запрещены ссылки на каталоги за пределами выбранного проекта и подмена дерева архива.
	real, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return nil, err
	}
	if real != directory {
		return nil, errors.New("Папка архивной попытки не должна быть символической ссылкой.")
	}
	data, err := os.ReadFile(filepath.Join(root, "session.json"))
	if err != nil {
		return nil, err
	}
	var session Session
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, err
	}
	parsed, err := dynvalue.Parse(data)
	if err != nil {
		return nil, err
	}
	receipt, ok := parsed.(*dynvalue.Object)
	if !ok || session.ID != sessionID || session.ReferenceImages == nil || (session.View != "" && !sources.IsReferenceView(session.View)) {
		return nil, errors.New("Квитанция архивной попытки повреждена.")
	}
	request, state, err := mediarequest.LoadAttempt(directory, true)
	if err != nil {
		return nil, err
	}
	provider, _ := request.Value("provider").(string)
	sha, _ := state.Value("request_sha256").(string)
	if request.Value("kind") != "image" || provider == "" {
		return nil, errors.New("В архиве ожидается запрос изображения.")
	}
	status, _ := state.Value("status").(string)
	if state.Has("pending_originals") {
		return nil, errors.New("Завершите начатую ручную загрузку оригинала этой попытки.")
	}
	if status != "downloaded" {
		generationID, _ := state.Value("generation_id").(string)
		if generationID == "" {
			return nil, errors.New("Нет сохранённого номера задания. Продолжение не отправляет запрос заново; проверьте исход отправки у сервиса.")
		}
		if status != "submitted" && status != "failed" && status != "submission_unknown" && status != "submitting" {
			return nil, errors.New("Эту попытку нельзя продолжить по сохранённому номеру задания.")
		}
	}
	promptPath, _ := toolrt.Item(request.Value("prompt"), "path")
	path, err := mediafile.LocalFile(directory, toolrt.Str(promptPath))
	if err != nil {
		return nil, err
	}
	prompt, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// Промпт текущей сессии не подменяет выбранную более раннюю попытку.
	session.Prompt = string(prompt)
	session.Provider = provider
	if model, ok := request.Value("model").(string); ok {
		session.Model = &model
	}
	session.RequestSha, session.ApprovalToken, session.Parameters = nil, nil, nil
	session.Preparing = false
	session.Image = nil
	if session.View == "" {
		session.View = "other"
	}
	for index := range session.ReferenceImages {
		relative := strings.ReplaceAll(session.ReferenceImages[index].Path, "\\", "/")
		path, err := mediafile.LocalFile(root, filepath.FromSlash(relative))
		if err != nil {
			return nil, err
		}
		session.ReferenceImages[index].Path = path
	}
	return &archived{session: session, root: root, receipt: receipt, status: status, reference: providers.PreparedRequest{Provider: provider, Kind: "image", Project: project, RequestDir: directory, RequestSha: sha}}, nil
}

// List показывает все платные попытки, включая неотправленные и повреждённые, с причиной
// недоступности. Состояние читается из attempt.json, а не угадывается по последнему виду окна.
func (g *Generator) List(project string) ([]ArchiveAttempt, error) {
	canonical, err := filepath.EvalSymlinks(project)
	if err != nil {
		return nil, err
	}
	lock := projectfs.LockProject(canonical)
	defer lock.Unlock()
	result := []ArchiveAttempt{}
	sessions, err := os.ReadDir(filepath.Join(canonical, "plan", "reference-images"))
	if os.IsNotExist(err) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range sessions {
		if !entry.IsDir() {
			continue
		}
		root := filepath.Join(canonical, "plan", "reference-images", entry.Name())
		attempts, err := os.ReadDir(filepath.Join(root, "image-jobs"))
		if err != nil {
			continue
		}
		// Время создания попытки и имя дают повторяемый порядок без нового индексного файла.
		sort.SliceStable(attempts, func(i, j int) bool {
			a, _ := attempts[i].Info()
			b, _ := attempts[j].Info()
			if a != nil && b != nil && !a.ModTime().Equal(b.ModTime()) {
				return a.ModTime().Before(b.ModTime())
			}
			return attempts[i].Name() < attempts[j].Name()
		})
		for _, attempt := range attempts {
			if !attempt.IsDir() {
				continue
			}
			directory := filepath.Join(root, "image-jobs", attempt.Name(), "request")
			if _, err := os.Stat(filepath.Join(directory, "attempt.json")); os.IsNotExist(err) {
				continue
			}
			item := ArchiveAttempt{SessionID: entry.Name(), AttemptID: attempt.Name(), Number: len(result) + 1, Status: "invalid"}
			// Даже при отказе проверки список объясняет, какая сохранённая попытка недоступна.
			data, _ := os.ReadFile(filepath.Join(root, "session.json"))
			var session Session
			_ = json.Unmarshal(data, &session)
			item.Prompt, item.Provider = session.Prompt, session.Provider
			value, _ := toolrt.ReadJSON(filepath.Join(directory, "attempt.json"))
			if state, ok := value.(*toolrt.Dict); ok {
				item.Status, _ = state.Value("status").(string)
			}
			loaded, err := archivedAttempt(canonical, entry.Name(), attempt.Name())
			if err != nil {
				item.Problem = fmt.Sprintf("Не удалось открыть сохранённую попытку: %v", err)
			} else {
				item.Prompt, item.Provider, item.Status = loaded.session.Prompt, loaded.session.Provider, loaded.status
			}
			result = append(result, item)
		}
	}
	return result, nil
}

// Resume открывает явно выбранную попытку и запускает только получение. Повторный запуск
// той же живой сессии запрещён; закрытие и перезапуск оставляют запрос и оригинал на месте.
func (g *Generator) Resume(project, sessionID, attemptID string) (Session, error) {
	if !g.options.Reference || g.options.Resume == nil {
		return Session{}, errors.New("Продолжение получения изображений недоступно.")
	}
	canonical, err := filepath.EvalSymlinks(project)
	if err != nil {
		return Session{}, err
	}
	lock := projectfs.LockProject(canonical)
	loaded, err := archivedAttempt(canonical, sessionID, attemptID)
	lock.Unlock()
	if err != nil {
		return Session{}, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopping {
		return Session{}, errors.New(g.texts.applicationStopping)
	}
	if _, exists := g.sessions[sessionID]; exists {
		return Session{}, errors.New("Эта сессия изображения уже открыта. Закройте её перед продолжением.")
	}
	if g.options.AllowMedia != nil {
		_ = g.options.AllowMedia(loaded.root)
	}
	item := &record{session: loaded.session, project: canonical, root: loaded.root, receipt: loaded.receipt, attemptID: attemptID}
	item.session.Status = StatusGenerating
	item.session.Error = nil
	// Наличие платного запроса требует повторного сохранения расхода при приёмке, но не цены.
	if item.session.Quote == nil {
		item.session.Quote = &Quote{Verdict: VerdictCostOrBalanceUnknown}
	}
	attempt := &prepared{workDir: filepath.Dir(loaded.reference.RequestDir), resumed: true, candidate: &Candidate{Provider: loaded.reference.Provider, Generate: func(ctx context.Context, _ bool) (string, error) { return g.options.Resume(ctx, loaded.reference) }}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	item.cancel, item.done = cancel, done
	if err := g.archive(item); err != nil {
		cancel()
		close(done)
		return Session{}, err
	}
	g.sessions[sessionID] = item
	go func() { defer close(done); defer cancel(); g.run(ctx, item, attempt, false) }()
	return item.session.clone(), nil
}

// mergeArchiveObject обновляет известные значения, сохраняя расширения той же записи.
func mergeArchiveObject(previous, known *dynvalue.Object) *dynvalue.Object {
	result := dynvalue.DeepClone(previous).(*dynvalue.Object)
	for _, key := range known.Keys() {
		result.Set(key, known.Value(key))
	}
	return result
}

// mergeArchiveReceipt удерживает расширения опор и цены, а сведения изображения — только
// у того же оригинала. Отказ получения не уничтожает сведения уже сохранённого изображения.
func mergeArchiveReceipt(previous, known *dynvalue.Object) *dynvalue.Object {
	result := mergeArchiveObject(previous, known)
	for _, key := range []string{"quote", "image"} {
		old, oldOK := previous.Value(key).(*dynvalue.Object)
		next, nextOK := known.Value(key).(*dynvalue.Object)
		if key == "image" && known.Value(key) == nil && oldOK {
			result.Set(key, dynvalue.DeepClone(old))
			continue
		}
		same := true
		if oldOK && nextOK {
			fields := []string{"credits", "balance", "verdict", "message"}
			if key == "image" {
				fields = []string{"path", "width", "height"}
			}
			for _, field := range fields {
				if !dynvalue.StrictEqual(old.Value(field), next.Value(field)) {
					same = false
					break
				}
			}
		}
		if oldOK && nextOK && same {
			merged := mergeArchiveObject(old, next)
			if key == "quote" && !next.Has("message") {
				merged.Delete("message")
			}
			result.Set(key, merged)
		}
	}
	oldRefs, _ := previous.Value("referenceImages").(*dynvalue.Array)
	nextRefs, _ := known.Value("referenceImages").(*dynvalue.Array)
	if oldRefs != nil && nextRefs != nil {
		for index, raw := range nextRefs.Items {
			next, ok := raw.(*dynvalue.Object)
			if !ok {
				continue
			}
			for _, oldRaw := range oldRefs.Items {
				old, ok := oldRaw.(*dynvalue.Object)
				if ok && dynvalue.StrictEqual(old.Value("path"), next.Value("path")) {
					nextRefs.Items[index] = mergeArchiveObject(old, next)
					break
				}
			}
		}
	}
	if !known.Has("parameters") {
		result.Delete("parameters")
	}
	return result
}
