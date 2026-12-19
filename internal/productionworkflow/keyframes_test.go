package productionworkflow

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"songframe/internal/agents"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/mediaapi"
	"songframe/internal/mediaproviders"
	"songframe/internal/providers"
	"songframe/internal/providers/agentexec"
	"songframe/internal/providers/codex"
)

// tinyPNG — PNG 1×1 RGB, декодируемый целиком.
var tinyPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
	0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xcf, 0xc0, 0x00,
	0x00, 0x03, 0x01, 0x01, 0x00, 0xc9, 0xfe, 0x92, 0xef, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
	0x44, 0xae, 0x42, 0x60, 0x82,
}

// keyframesFixture — проект с одним референсом и KeyframeImages, у которого каталог состояния
// задан через символическую ссылку.
func keyframesFixture(t *testing.T) (*KeyframeImages, *imageAgents, mediaapi.ImagesInput) {
	t.Helper()
	t.Cleanup(mediaproviders.Register("test-agent", mediaproviders.Info{Title: "Тестовый агент изображений", Kinds: []string{mediaproviders.Image}, Executor: "codex"}))
	work, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(work, "project")
	if err := os.MkdirAll(filepath.Join(project, "source"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "source", "boat.png"), tinyPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(work, "state")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(work, "state-link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	manager := &imageAgents{fakeAgents: &fakeAgents{}}
	images := &KeyframeImages{LocalDir: link, Agents: manager}
	input := mediaapi.ImagesInput{
		Project: project, Shot: "M01",
		Frames: []mediaapi.FramePrompt{{ID: "K01", Role: "first", Prompt: "Лодка", ReferencePaths: []string{"source/boat.png"}}},
	}
	return images, manager, input
}

// finishJob завершает последнее задание ответом answer и, если file не пуст, пишет кандидата.
func finishJob(t *testing.T, manager *imageAgents, file, answer string) agents.Job {
	t.Helper()
	if file != "" {
		if err := os.WriteFile(filepath.Join(manager.images[len(manager.images)-1].workDir, file), tinyPNG, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	job := manager.last(t)
	code := 0
	job.Status, job.ExitCode, job.Result = "completed", &code, answer
	return *job
}

func TestKeyframeImagesSymlinkedStateDir(t *testing.T) {
	images, manager, input := keyframesFixture(t)
	job, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}})
	if err != nil {
		t.Fatal(err)
	}
	if dir := manager.images[0].workDir; filepath.Dir(filepath.Dir(dir)) == images.LocalDir {
		t.Fatalf("рабочая папка не разыменована: %s", dir)
	}
	job = finishJob(t, manager, "K01.png", `{"schemaVersion":1,"stage":"frames","images":[{"id":"K01","path":"K01.png"}]}`)
	candidates, err := images.Collect(job)
	if err != nil {
		t.Fatalf("кандидат в каталоге состояния через ссылку отклонён: %v", err)
	}
	if len(candidates) != 1 || candidates[0].ID != "K01" || filepath.Base(candidates[0].Path) != "K01.png" {
		t.Fatalf("кандидаты %+v", candidates)
	}
}

// Доработка опоры по замечанию: прежний вариант копируется в рабочую папку, называется в
// контексте задания, а инструкция велит править его, а не рисовать кадр заново.
func TestKeyframeImagesPreviousFrame(t *testing.T) {
	images, manager, input := keyframesFixture(t)
	previous := filepath.Join(input.Project, "plan", "batches", "M01-attempt-01", "frames", "K01.png")
	if err := os.MkdirAll(filepath.Dir(previous), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(previous, tinyPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	notes := []string{"Исправь только часы на запястье."}
	input.Notes = &notes
	input.PreviousFrames = []mediaapi.ApprovedFrame{{ID: "K01", Role: "first", Path: previous}}
	if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err != nil {
		t.Fatal(err)
	}
	start := manager.images[0]
	if _, err := os.Stat(filepath.Join(start.workDir, "previous-K01.png")); err != nil {
		t.Fatalf("прежний вариант не скопирован: %v", err)
	}
	context, _ := dynvalue.Parse([]byte(start.input.Context))
	items, _ := dynvalue.AsArray(dynvalue.Get(context, "previousFrames"))
	if len(items) != 1 || dynvalue.Get(items[0], "id") != "K01" || dynvalue.Get(items[0], "path") != "previous-K01.png" {
		t.Fatalf("previousFrames в контексте: %s", start.input.Context)
	}
	if !strings.Contains(start.input.Prompt, "previousFrames") {
		t.Fatalf("инструкция не говорит о прежнем варианте: %s", start.input.Prompt)
	}
}

// TestKeyframeImagesComposition — снимок вида из камеры копируется в задание как composition-Kxx, закрепляется
// SHA в job.json, попадает в контекст и включает абзац о схеме композиции; без снимка абзаца нет.
func TestKeyframeImagesComposition(t *testing.T) {
	images, manager, input := keyframesFixture(t)
	if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(manager.images[0].input.Prompt, "composition") || strings.Contains(manager.images[0].input.Context, "composition") {
		t.Fatalf("без снимка: %s", manager.images[0].input.Prompt)
	}
	snapshot := filepath.Join(input.Project, "plan", "batches", "M01-attempt-01", "composition-start.png")
	if err := os.MkdirAll(filepath.Dir(snapshot), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshot, tinyPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	input.Composition = &mediaapi.CompositionSnapshot{ApprovedFrame: mediaapi.ApprovedFrame{ID: "K01", Role: "start", Path: snapshot}, Characters: 1}
	if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err != nil {
		t.Fatal(err)
	}
	start := manager.images[1]
	if _, err := os.Stat(filepath.Join(start.workDir, "composition-K01.png")); err != nil {
		t.Fatalf("снимок не скопирован: %v", err)
	}
	context, _ := dynvalue.Parse([]byte(start.input.Context))
	if dynvalue.Get(dynvalue.Get(context, "composition"), "path") != "composition-K01.png" {
		t.Fatalf("composition в контексте: %s", start.input.Context)
	}
	if !strings.Contains(start.input.Prompt, "схема композиции создаваемой опоры") || !strings.Contains(start.input.Prompt, "а не стилем") {
		t.Fatalf("инструкция без схемы композиции: %s", start.input.Prompt)
	}
	if !strings.Contains(start.input.Prompt, "цилиндр — персонаж") || strings.Contains(start.input.Prompt, "транспорт") {
		t.Fatalf("легенда снимка с одним персонажем: %s", start.input.Prompt)
	}
	record, err := os.ReadFile(filepath.Join(start.workDir, "job.json"))
	if err != nil || !strings.Contains(string(record), "composition-K01.png") {
		t.Fatalf("снимок не закреплён в job.json: %s %v", record, err)
	}
}

func TestKeyframeImagesCollectRefusals(t *testing.T) {
	for _, test := range []struct{ name, file, answer, want string }{
		// Ответ не JSON и отсутствующий файл кандидата дают понятные отказы.
		{"не JSON", "", "Не могу нарисовать", "Тестовый агент изображений не вернул список файлов опор. Сообщение агента: «Не могу нарисовать»"},
		{"нет файла", "", `{"schemaVersion":1,"stage":"frames","images":[{"id":"K01","path":"K01.png"}]}`, "Опора K01: нужен настоящий файл изображения в папке кандидатов."},
		// Промпт генератора необязателен, но если он есть — строка.
		{"промпт не строка", "K01.png", `{"schemaVersion":1,"stage":"frames","images":[{"id":"K01","path":"K01.png","prompt":1}]}`, textImagesFramePathInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			images, manager, input := keyframesFixture(t)
			if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err != nil {
				t.Fatal(err)
			}
			job := finishJob(t, manager, test.file, test.answer)
			if _, err := images.Collect(job); err == nil || err.Error() != test.want {
				t.Fatalf("ошибка %v, ожидалась %q", err, test.want)
			}
		})
	}
}

// Пустой или неполный ответ исполнителя опор показывает причину из ответа или текст агента, а явная
// модерация генератора — отдельный отказ с советом переформулировать опору.
func TestKeyframeImagesCollectReason(t *testing.T) {
	const general = "Тестовый агент изображений вернул не все согласованные опоры."
	const moderated = "Тестовый агент изображений сообщил, что генератор изображений отклонил опору по правилам содержания. " +
		"Переформулируйте опору нейтрально: опишите, что видно в кадре, без угрозы."
	for _, test := range []struct{ name, answer, want string }{
		// Без причины текст прежний: общая фраза.
		{"пусто без причины", `{"schemaVersion":1,"stage":"frames","images":[]}`, general},
		{"пусто с причиной", `{"schemaVersion":1,"stage":"frames","images":[],"reason":"Генератор не ответил."}`, general + " Сообщение агента: «Генератор не ответил.»"},
		{"модерация полем", `{"schemaVersion":1,"stage":"frames","images":[],"moderation":true,"reason":"Request was rejected."}`, moderated + " Сообщение агента: «Request was rejected.»"},
		{"модерация без причины", `{"schemaVersion":1,"stage":"frames","images":[],"moderation":true}`, moderated},
		{"модерация словами причины", `{"schemaVersion":1,"stage":"frames","images":[],"reason":"Blocked by the content policy."}`, moderated + " Сообщение агента: «Blocked by the content policy.»"},
		{"модерация в тексте агента", "Генератор отклонил запрос: moderation_blocked.", moderated + " Сообщение агента: «Генератор отклонил запрос: moderation_blocked.»"},
		{"причина не строка", `{"schemaVersion":1,"stage":"frames","images":[],"reason":1}`, textImagesResultInvalid},
		{"moderation не флаг", `{"schemaVersion":1,"stage":"frames","images":[],"moderation":"да"}`, textImagesResultInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			images, manager, input := keyframesFixture(t)
			if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err != nil {
				t.Fatal(err)
			}
			job := finishJob(t, manager, "", test.answer)
			if _, err := images.Collect(job); err == nil || err.Error() != test.want {
				t.Fatalf("ошибка %v, ожидалась %q", err, test.want)
			}
		})
	}
}

// failingImageAgents — менеджер, который не запускает задание опор.
type failingImageAgents struct{}

func (failingImageAgents) StartImages(agents.StartInput, string, agents.Settings) (agents.Job, error) {
	return agents.Job{}, errors.New("программа не запустилась")
}

// jobFolderNames — имена рабочих папок заданий опор каталога состояния local.
func jobFolderNames(t *testing.T, local string) []string {
	t.Helper()
	names, err := readDirNames(filepath.Join(local, ImageJobsFolder))
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// Ошибка Start — неверный референс или отказ менеджера агентов — не оставляет рабочую папку:
// без job.json задание всё равно не собрать.
func TestKeyframeImagesStartFailureRemovesFolder(t *testing.T) {
	images, _, input := keyframesFixture(t)
	missing := input
	missing.Frames = []mediaapi.FramePrompt{{ID: "K01", Role: "first", Prompt: "Лодка", ReferencePaths: []string{"source/boat.png", "source/нет.png"}}}
	if _, err := images.Start(missing, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err == nil {
		t.Fatal("референс вне проекта принят")
	}
	if names := jobFolderNames(t, images.LocalDir); len(names) != 0 {
		t.Fatalf("после ошибки референса остались папки %v", names)
	}
	failing := &KeyframeImages{LocalDir: images.LocalDir, Agents: failingImageAgents{}}
	if _, err := failing.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err == nil {
		t.Fatal("ошибка запуска не возвращена")
	}
	if names := jobFolderNames(t, images.LocalDir); len(names) != 0 {
		t.Fatalf("после ошибки запуска остались папки %v", names)
	}
}

// Уборка при первом обращении удаляет папки, которые уже не соберут, и сохраняет папку задания,
// которое ждёт запись предложения running, и папки не своего вида. Уборка однократна.
func TestKeyframeImagesSweepKeepsPendingJobs(t *testing.T) {
	work := t.TempDir()
	local, project := filepath.Join(work, "state"), filepath.Join(work, "project")
	base := filepath.Join(local, ImageJobsFolder)
	folder := func(name string, record map[string]any) string {
		t.Helper()
		directory := filepath.Join(base, name)
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
		// Закреплённая копия только для чтения не мешает удалению.
		if err := os.WriteFile(filepath.Join(directory, "reference-01.png"), tinyPNG, 0o444); err != nil {
			t.Fatal(err)
		}
		if record != nil {
			data, _ := json.Marshal(record)
			if err := os.WriteFile(filepath.Join(directory, "job.json"), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return name
	}
	proposal := func(shot, jobID, status string, imageJob bool) {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"imageJob": imageJob, "proposal": map[string]any{"id": "p-" + shot, "jobId": jobID, "status": status}})
		path := Store{}.Path(project, shot)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	job := func(id, owner string) map[string]any {
		return map[string]any{"schemaVersion": 1, "jobId": id, "project": owner}
	}
	proposal("M01", "job-pending", "running", true)
	proposal("M02", "job-ready", "ready", true)
	proposal("M03", "job-text", "running", false)
	pending := folder("11111111-1111-4111-8111-111111111111", job("job-pending", project))
	// Удаляются: запись уже ready, запись не опор, записи нет, нет job.json.
	folder("22222222-2222-4222-8222-222222222222", job("job-ready", project))
	folder("33333333-3333-4333-8333-333333333333", job("job-text", project))
	folder("44444444-4444-4444-8444-444444444444", job("job-unknown", project))
	folder("55555555-5555-4555-8555-555555555555", nil)
	offline := folder("66666666-6666-4666-8666-666666666666", job("job-pending", filepath.Join(work, "нет-проекта")))
	foreign := folder("не-задание", nil)

	images := &KeyframeImages{LocalDir: local}
	if _, err := images.RequestSha(agents.Job{ID: "job-pending", Project: project}); err == nil {
		t.Fatal("RequestSha записи без requestSha")
	}
	names := jobFolderNames(t, local)
	if !slices.Equal(names, []string{pending, offline, foreign}) {
		t.Fatalf("после уборки %v", names)
	}
	// Второе обращение того же значения папки не трогает: уборка только при первом.
	later := folder("77777777-7777-4777-8777-777777777777", nil)
	if _, err := images.Collect(agents.Job{ID: "job-pending"}); err == nil {
		t.Fatal("незавершённое задание собрано")
	}
	if names := jobFolderNames(t, local); len(names) != 4 || names[2] != later {
		t.Fatalf("повторная уборка: %v", names)
	}
}

// framesScenario — первые count шагов сценария name эталона production-frames, выполненные без
// сверки, и прогон с зависимостями как в приложении.
func framesScenario(t *testing.T, name string, count int) *framesRun {
	t.Helper()
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Тестовый сервис", Kinds: []string{mediaproviders.Image, mediaproviders.Video},
		Paid: true, DefaultImageResolution: "2k", DefaultImageAspectRatio: "16:9", DefaultImageOutputs: 1, LipSync: &mediaproviders.LipSync{Min: 5, Max: 30}}))
	t.Cleanup(mediaproviders.Register("test-agent", mediaproviders.Info{Title: "Тестовый агент изображений", Kinds: []string{mediaproviders.Image}, Executor: "codex"}))
	t.Cleanup(providers.RegisterAgent(providers.AgentAdapter{ID: "test-agent", Images: func(deps agentexec.Deps) agentexec.Executor { return codex.NewImages(deps) }}))
	var file struct {
		Blobs     map[string]string `json:"blobs"`
		Scenarios []struct {
			Name  string       `json:"name"`
			Steps []framesStep `json:"steps"`
		} `json:"scenarios"`
	}
	if err := json.Unmarshal(golden.ReadFile(t, "production-frames", "cases.json"), &file); err != nil {
		t.Fatal(err)
	}
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range file.Scenarios {
		if scenario.Name != name {
			continue
		}
		if len(scenario.Steps) < count {
			t.Fatalf("сценарий %s эталона изменился", name)
		}
		run := newFramesRun(t, filepath.Join(root, "checks-base", "project"), file.Blobs)
		for _, step := range scenario.Steps[:count] {
			if _, err := run.execute(t, step); err != nil && step.Error == nil {
				t.Fatal(err)
			}
		}
		return run
	}
	t.Fatalf("нет сценария %s", name)
	return nil
}

// proposalStatus — статус записи предложения плана M01.
func proposalStatus(t *testing.T, run *framesRun) string {
	t.Helper()
	value, ok := dynvalue.ReadJSONFile(Store{}.Path(run.project, "M01"))
	if !ok {
		t.Fatal("нет записи предложения")
	}
	return dynvalue.ToString(dynvalue.GetPath(value, "proposal", "status"))
}

// Рабочая папка задания опор удаляется, как только запись предложения получила итоговый статус:
// кандидаты скопированы в проект (ready) или исполнитель упал; invalid сохраняет исходник.
func TestKeyframeJobFolderReleasedAfterRefresh(t *testing.T) {
	for _, test := range []struct {
		name, scenario string
		steps          int
		status         string
	}{
		// Шаги 0–10 agent-generate: подготовка, запуск, кандидат K01 и успешное завершение.
		{"принято", "agent-generate", 11, "ready"},
		// Шаги 0–6 agent-collect-errors: ответ не JSON.
		{"ответ не JSON", "agent-collect-errors", 7, "invalid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := framesScenario(t, test.scenario, test.steps)
			if names := jobFolderNames(t, run.local); len(names) != 1 {
				t.Fatalf("до показа плана папки %v", names)
			}
			if _, err := run.workflow.View(run.project, "M01", filepath.Join(run.project, "plan", "batches", "M01-attempt-01")); err != nil {
				t.Fatal(err)
			}
			if status := proposalStatus(t, run); status != test.status {
				t.Fatalf("статус %s, ожидался %s", status, test.status)
			}
			want := 0
			if test.status == "invalid" {
				want = 1
			}
			if names := jobFolderNames(t, run.local); len(names) != want {
				t.Fatalf("рабочие папки %v, ожидалось %d", names, want)
			}
			if test.status == "ready" && !dynvalue.Exists(filepath.Join(Store{}.CopiesDir(run.project, "M01"), "K01.png")) {
				t.Fatal("кандидат не скопирован в проект")
			}
		})
	}
	t.Run("ошибка задания", func(t *testing.T) {
		run := framesScenario(t, "agent-generate", 10)
		job := run.agents.last(t)
		code := 1
		job.Status, job.ExitCode, job.Message = "failed", &code, "сбой"
		if _, err := run.workflow.View(run.project, "M01", filepath.Join(run.project, "plan", "batches", "M01-attempt-01")); err != nil {
			t.Fatal(err)
		}
		if status := proposalStatus(t, run); status != "failed" {
			t.Fatalf("статус %s", status)
		}
		if names := jobFolderNames(t, run.local); len(names) != 0 {
			t.Fatalf("рабочая папка осталась: %v", names)
		}
	})
}

// Задание, завершившееся до перезапуска, собирается после него: уборка нового значения
// KeyframeImages сохраняет папку, которую ждёт запись running, и удаляет брошенную.
func TestKeyframeJobCollectedAfterRestart(t *testing.T) {
	run := framesScenario(t, "agent-generate", 11)
	orphan := filepath.Join(run.local, ImageJobsFolder, "99999999-9999-4999-8999-999999999999")
	if err := os.MkdirAll(orphan, 0o755); err != nil {
		t.Fatal(err)
	}
	run.workflow = run.create()
	if _, err := run.workflow.View(run.project, "M01", filepath.Join(run.project, "plan", "batches", "M01-attempt-01")); err != nil {
		t.Fatal(err)
	}
	if status := proposalStatus(t, run); status != "ready" {
		t.Fatalf("после перезапуска статус %s", status)
	}
	if names := jobFolderNames(t, run.local); len(names) != 0 {
		t.Fatalf("после сбора остались папки %v", names)
	}
}

// План с точкой съёмки: задание опор получает факты кадра и схему места, а инструкция велит передать
// генератору ракурс видимыми признаками и сверить результат; без точки съёмки ни ключей, ни абзаца нет.
func TestKeyframeImagesLayout(t *testing.T) {
	images, manager, input := keyframesFixture(t)
	if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err != nil {
		t.Fatal(err)
	}
	plain := manager.images[0]
	if strings.Contains(plain.input.Context, `"frame"`) || strings.Contains(plain.input.Context, `"scheme"`) || strings.Contains(plain.input.Prompt, "scheme") {
		t.Fatalf("без точки съёмки: %s\n%s", plain.input.Context, plain.input.Prompt)
	}
	frame, _ := dynvalue.Parse([]byte(`{"camera":{"side":"south","size":"detail","fov":30},"start":{"looks":"на север","camera_height":1.6,"tilt":33,"subjects":[],"objects":[]}}`))
	scheme, _ := dynvalue.Parse([]byte(`{"id":"s1","location":"pier","objects":[{"id":"o1","name":"Ограждение","shape":{"type":"line","points":[[0,0],[0,10]]},"height":1}]}`))
	input.Frame, input.Scheme = frame, scheme
	if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err != nil {
		t.Fatal(err)
	}
	start := manager.images[1]
	context, _ := dynvalue.Parse([]byte(start.input.Context))
	if dynvalue.Get(dynvalue.Get(context, "frame"), "start") == nil || dynvalue.Get(dynvalue.Get(context, "scheme"), "location") != "pier" {
		t.Fatalf("frame и scheme в контексте: %s", start.input.Context)
	}
	if !strings.Contains(start.input.Prompt, "видимыми признаками") || !strings.Contains(start.input.Prompt, "не больше одного повтора") {
		t.Fatalf("инструкция без ракурса и проверки: %s", start.input.Prompt)
	}
}

// TestImagesPromptApprovedBase проверяет, что утверждённые опоры задаются основой кадра, а правка
// «взять за основу утверждённую опору» по замечанию появляется только вместе с замечаниями.
func TestImagesPromptApprovedBase(t *testing.T) {
	withNotes := textImagesPrompt(imagesPrompt{approved: true, notes: true, previous: true})
	for _, want := range []string{"основа создаваемой опоры", "всё, что он прямо не меняет", "взять за основу утверждённую опору, передай её генератору первым входом", "важнее промпта опоры", "если notes не велят взять за основу"} {
		if !strings.Contains(withNotes, want) {
			t.Fatalf("нет %q: %s", want, withNotes)
		}
	}
	if plain := textImagesPrompt(imagesPrompt{approved: true}); strings.Contains(plain, "взять за основу") {
		t.Fatalf("правка по замечанию без замечаний: %s", plain)
	}
}

// TestImagesPromptMovingCamera — при движущейся камере утверждённые опоры дают облик, а не фон и ракурс; у
// неподвижной камеры и у опоры-состояния плана из опор они остаются основой кадра.
func TestImagesPromptMovingCamera(t *testing.T) {
	moving := textImagesPrompt(imagesPrompt{approved: true, layout: true, cameraMoves: true, composition: &compositionLegend{characters: 2}})
	for _, want := range []string{"сняты с другой точки и не основа кадра", "нарисуй заново с точки этой опоры по frame и схеме композиции composition", "Не переноси фон утверждённых кадров"} {
		if !strings.Contains(moving, want) {
			t.Fatalf("нет %q: %s", want, moving)
		}
	}
	if strings.Contains(moving, "основа создаваемой опоры") {
		t.Fatalf("утверждённые опоры остались основой при движении камеры: %s", moving)
	}
	if plain := textImagesPrompt(imagesPrompt{approved: true, layout: true, cameraMoves: true}); strings.Contains(plain, "схеме композиции composition") {
		t.Fatalf("ссылка на схему композиции без снимка: %s", plain)
	}
	for name, in := range map[string]imagesPrompt{
		"неподвижная камера": {approved: true, layout: true},
		"опора-состояние":    {approved: true, layout: true, cameraMoves: true, stateBase: true},
	} {
		if text := textImagesPrompt(in); !strings.Contains(text, "основа создаваемой опоры") || strings.Contains(text, "с другой точки") {
			t.Fatalf("%s: %s", name, text)
		}
	}
}

// TestImagesPromptStillCamera — при неподвижной камере с основой editBase опора — правка этой основы первым
// входом, а схема композиции задаёт только места изменившихся фигур; у опоры-состояния плана из опор и без
// основы текст прежний.
func TestImagesPromptStillCamera(t *testing.T) {
	still := textImagesPrompt(imagesPrompt{approved: true, layout: true, editBase: true, composition: &compositionLegend{characters: 2}})
	for _, want := range []string{"Камера плана неподвижна", "editBase — ближайшая по времени", "если previousFrames нет, передай её генератору первым входом и редактируй её",
		"сохрани как на editBase", "повтор после проверки — тоже правка editBase", "с frame и scheme сверяй только места изменившихся", "Ракурс, горизонт и фон уже заданы editBase", "фон по ней не перестраивай", "Оранжевая фигура — главная"} {
		if !strings.Contains(still, want) {
			t.Fatalf("нет %q: %s", want, still)
		}
	}
	for _, absent := range []string{"основа создаваемой опоры: передай их", "возьми из неё ракурс", "с другой точки"} {
		if strings.Contains(still, absent) {
			t.Fatalf("лишнее %q: %s", absent, still)
		}
	}
	for name, in := range map[string]imagesPrompt{
		"без основы":      {approved: true, layout: true, composition: &compositionLegend{characters: 1}},
		"опора-состояние": {approved: true, layout: true, editBase: true, stateBase: true, composition: &compositionLegend{}},
	} {
		if text := textImagesPrompt(in); strings.Contains(text, "editBase") || !strings.Contains(text, "возьми из неё ракурс") {
			t.Fatalf("%s: %s", name, text)
		}
	}
}

// TestNearestApproved — основа правки — утверждённая опора, ближайшая по времени к создаваемой; при равенстве —
// более ранняя; опора без строки в плане опор не выбирается.
func TestNearestApproved(t *testing.T) {
	value, err := dynvalue.Parse([]byte(`[{"id":"K01","timeSeconds":0},{"id":"K02","timeSeconds":2},{"id":"K03","timeSeconds":4},{"id":"K04","timeSeconds":5}]`))
	if err != nil {
		t.Fatal(err)
	}
	items, _ := dynvalue.AsArray(value)
	c := &Context{FramePrompts: &dynvalue.Array{Items: items}}
	approved := []mediaapi.ApprovedFrame{{ID: "K03", Role: "middle", Path: "K03.png"}, {ID: "K01", Role: "first", Path: "K01.png"}}
	for _, test := range []struct {
		frame string
		at    float64
		want  string
	}{{"K02", 2, "K01"}, {"K04", 5, "K03"}} {
		if base := nearestApproved(c, mediaapi.FramePrompt{ID: test.frame, TimeSeconds: test.at}, approved); base == nil || base.ID != test.want {
			t.Fatalf("%s: основа %v, ожидалась %s", test.frame, base, test.want)
		}
	}
	if base := nearestApproved(c, mediaapi.FramePrompt{ID: "K02", TimeSeconds: 2}, []mediaapi.ApprovedFrame{{ID: "K09", Path: "K09.png"}}); base != nil {
		t.Fatalf("опора без плана выбрана основой: %v", base)
	}
}

// TestKeyframeImagesEditBase — основа правки называет в контексте копию утверждённой опоры, а не новую копию;
// основа не из утверждённых в контекст не попадает.
func TestKeyframeImagesEditBase(t *testing.T) {
	images, manager, input := keyframesFixture(t)
	approvedPath := filepath.Join(input.Project, "plan", "batches", "M01-attempt-01", "frames", "K01.png")
	if err := os.MkdirAll(filepath.Dir(approvedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(approvedPath, tinyPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	input.Frames = []mediaapi.FramePrompt{{ID: "K02", Role: "last", TimeSeconds: 3, Prompt: "Лодка отошла", ReferencePaths: []string{"source/boat.png"}}}
	input.ApprovedFrames = &[]mediaapi.ApprovedFrame{{ID: "K01", Role: "first", Path: approvedPath}}
	input.EditBase = &mediaapi.ApprovedFrame{ID: "K01", Role: "first", Path: approvedPath}
	if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err != nil {
		t.Fatal(err)
	}
	start := manager.images[0]
	context, _ := dynvalue.Parse([]byte(start.input.Context))
	if base := dynvalue.Get(context, "editBase"); dynvalue.Get(base, "id") != "K01" || dynvalue.Get(base, "path") != "approved-K01.png" {
		t.Fatalf("editBase в контексте: %s", start.input.Context)
	}
	if !strings.Contains(start.input.Prompt, "editBase — ближайшая по времени") {
		t.Fatalf("инструкция не говорит об основе правки: %s", start.input.Prompt)
	}
	input.EditBase = &mediaapi.ApprovedFrame{ID: "K05", Role: "last", Path: approvedPath}
	if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha2", Agent: agents.Settings{Provider: "codex"}}); err != nil {
		t.Fatal(err)
	}
	if other := manager.images[1]; strings.Contains(other.input.Context, "editBase") || strings.Contains(other.input.Prompt, "editBase") {
		t.Fatalf("основа не из утверждённых: %s", other.input.Context)
	}
}

// У плана со сменой изображений K01 нужна в двух ролях, но занимает одно место.
// Сверяем предупреждение карточки с файлами и контекстом, которые получает агент.
func TestKeyframeImagesStateBase(t *testing.T) {
	for _, test := range []struct{ name, extra string }{
		{"создание", ""},
		{"замечание", "previous-K02.png"},
		{"схема", "composition-K02.png"},
		{"другая утверждённая опора", "approved-K03.png"},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager := &imageAgents{fakeAgents: &fakeAgents{}}
			images := &KeyframeImages{LocalDir: t.TempDir(), Agents: manager}
			t.Cleanup(mediaproviders.Register("test-agent", mediaproviders.Info{Title: "Тестовый агент изображений", Kinds: []string{mediaproviders.Image}, Executor: "codex"}))
			generation, _ := dynvalue.Parse([]byte(`{"image":{"provider":"test-agent"}}`))
			refs := []string{"a.png", "b.png", "c.png", "d.png"}
			c := frameReferencesContext(t, refs...)
			c.StaticShot = true
			prompt := c.FramePrompts.Items[1].(*dynvalue.Object)
			prompt.Set("role", "middle")
			write := func(path string) {
				t.Helper()
				if err := os.WriteFile(path, tinyPNG, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range refs {
				write(filepath.Join(c.Project, name))
			}
			var composition *CompositionView
			switch test.extra {
			case "previous-K02.png":
				write(filepath.Join(c.PackageDir, "frames", "K02.png"))
			case "composition-K02.png":
				path := filepath.Join(c.Project, "composition.png")
				write(path)
				composition = &CompositionView{Enabled: true, Frames: []CompositionFrame{{Path: path}}}
			case "approved-K03.png":
				// После возврата K02 на доработку другая опора остаётся самостоятельным входом.
				next, _ := dynvalue.Parse([]byte(`{"id":"K03","role":"middle","timeSeconds":6,"prompt":"Лампа погасла."}`))
				c.FramePrompts.Items = append(c.FramePrompts.Items, next)
				write(filepath.Join(c.PackageDir, "frames", "K03.png"))
				other, _ := dynvalue.Parse([]byte(`{"id":"K03","role":"middle","path":"frames/K03.png","approved":true}`))
				c.Workflow.Set("keyframes", &dynvalue.Array{Items: append(keyframes(c.Workflow), other)})
			}
			view, reason := frameReferences(c, generation, composition)
			if reason != nil {
				t.Fatal(*reason)
			}
			wantRefs := []string{"reference-01.png", "reference-02.png", "reference-03.png", "reference-04.png"}
			if test.extra == "" {
				if view != nil {
					t.Errorf("все четыре референса входят, карточка предупреждает: %+v", view)
				}
			} else {
				wantRefs = wantRefs[:3]
				if view == nil || view.Mandatory != 2 || len(view.Dropped) != 1 || view.Dropped[0].Path != refs[3] {
					t.Errorf("карточка должна исключить только последний референс: %+v", view)
				}
			}

			approved, err := approvedFrames(c)
			if err != nil {
				t.Fatal(err)
			}
			input := agentFrameInput(c, framePrompt(prompt), approved)
			input.Shot = "M01"
			if test.extra == "previous-K02.png" {
				input.Notes = &[]string{"Измени только цвет лампы."}
			}
			if composition != nil {
				input.Composition = &mediaapi.CompositionSnapshot{ApprovedFrame: mediaapi.ApprovedFrame{ID: "K02", Path: composition.Frames[0].Path}}
			}
			if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", Agent: agents.Settings{Provider: "codex"}}); err != nil {
				t.Fatal(err)
			}
			start := manager.images[0]
			if test.extra == "previous-K02.png" && !strings.Contains(start.input.Prompt, "передай его генератору первым входом и редактируй его, если notes не велят взять за основу утверждённую опору") {
				t.Errorf("потерян приоритет прежнего варианта: %s", start.input.Prompt)
			}
			wantFiles := append([]string{"approved-K01.png", "job.json"}, wantRefs...)
			if test.extra != "" {
				wantFiles = append(wantFiles, test.extra)
			}
			slices.Sort(wantFiles)
			if files, err := readDirNames(start.workDir); err != nil || !slices.Equal(files, wantFiles) {
				t.Errorf("в папке %v, нужны %v, ошибка %v", files, wantFiles, err)
			}
			context, _ := dynvalue.Parse([]byte(start.input.Context))
			base := dynvalue.Get(context, "stateBase")
			first := dynvalue.Get(dynvalue.Get(context, "approvedFrames"), "0")
			frame := dynvalue.Get(dynvalue.Get(context, "frames"), "0")
			if dynvalue.Get(base, "id") != "K01" || dynvalue.Get(base, "path") != "approved-K01.png" ||
				dynvalue.Get(first, "path") != dynvalue.Get(base, "path") ||
				dynvalue.Stringify(dynvalue.Get(frame, "referencePaths")) != dynvalue.Stringify(stringsArray(wantRefs)) {
				t.Errorf("неверные входы задания: %s", start.input.Context)
			}
		})
	}
}

// TestImagesPromptStateBase — абзац о базовой опоре плана из опор есть только у опоры-состояния.
func TestImagesPromptStateBase(t *testing.T) {
	state := textImagesPrompt(imagesPrompt{approved: true, stateBase: true})
	for _, want := range []string{"stateBase — базовая опора плана из опор", "из approvedFrames", "только один раз", "Если previousFrames нет, передай stateBase генератору первым входом", "Композицию, ракурс"} {
		if !strings.Contains(state, want) {
			t.Fatalf("нет %q: %s", want, state)
		}
	}
	if plain := textImagesPrompt(imagesPrompt{approved: true}); strings.Contains(plain, "stateBase") {
		t.Fatalf("абзац о базовой опоре у обычной опоры: %s", plain)
	}
}

// Промпт, который программа передала генератору, приходит необязательным полем prompt элемента
// ответа: сбор его принимает, generatorPrompts отдаёт по ID опоры без пустых.
func TestKeyframeImagesGeneratorPrompt(t *testing.T) {
	images, manager, input := keyframesFixture(t)
	if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err != nil {
		t.Fatal(err)
	}
	answer := `{"schemaVersion":1,"stage":"frames","images":[{"id":"K01","path":"K01.png","prompt":"Лодка у причала, вид с берега"}]}`
	job := finishJob(t, manager, "K01.png", answer)
	if candidates, err := images.Collect(job); err != nil || len(candidates) != 1 {
		t.Fatalf("ответ с промптом генератора отклонён: %v %v", candidates, err)
	}
	prompts := generatorPrompts(answer)
	if prompts == nil || prompts.Value("K01") != "Лодка у причала, вид с берега" {
		t.Fatalf("промпты генератора: %v", dynvalue.Stringify(prompts))
	}
	if got := generatorPrompts(`{"schemaVersion":1,"stage":"frames","images":[{"id":"K01","path":"K01.png","prompt":"  "}]}`); got != nil {
		t.Fatalf("пустой промпт сохранён: %v", dynvalue.Stringify(got))
	}
	if !strings.Contains(textImagesPrompt(imagesPrompt{}), `"prompt":"промпт генератора"`) {
		t.Fatal("задание не просит вернуть промпт генератора")
	}
}

// Пометки агента в лишних полях ответа и записи опоры результат не отменяют: годная опора принимается.
func TestKeyframeImagesCollectIgnoresExtraFields(t *testing.T) {
	images, manager, input := keyframesFixture(t)
	if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err != nil {
		t.Fatal(err)
	}
	answer := `{"schemaVersion":1,"stage":"frames","images":[{"id":"K01","path":"K01.png","prompt":"Лодка","note":"x"}],"notes":"Сохранён результат повтора."}`
	job := finishJob(t, manager, "K01.png", answer)
	candidates, err := images.Collect(job)
	if err != nil || len(candidates) != 1 || candidates[0].ID != "K01" {
		t.Fatalf("кандидаты %v, ошибка %v", candidates, err)
	}
}

// TestCompositionPromptLegend — легенда болванки называет только то, что на снимке есть.
func TestCompositionPromptLegend(t *testing.T) {
	for _, test := range []struct {
		name         string
		legend       compositionLegend
		want, absent []string
	}{
		{"без героев", compositionLegend{}, []string{"место и размер объектов в кадре", "На болванке плоскости и объёмы — объекты scheme"},
			[]string{"персонаж", "транспорт", "Оранжевая"}},
		{"один персонаж", compositionLegend{characters: 1}, []string{"персонажей и объектов", "цилиндр — персонаж, остальные плоскости"},
			[]string{"транспорт", "Оранжевая"}},
		{"несколько персонажей", compositionLegend{characters: 2}, []string{"персонажей и объектов", "цилиндры — персонажи, остальные плоскости",
			"Оранжевая фигура — главная"}, []string{"транспорт", "коробк"}},
		{"только транспорт", compositionLegend{vehicles: 1}, []string{"транспорта и объектов", "коробка — транспорт", "(форма коробки условная)"},
			[]string{"персонаж", "Оранжевая"}},
		{"персонажи и транспорт", compositionLegend{characters: 2, vehicles: 2}, []string{"персонажей, транспорта и объектов", "цилиндры — персонажи, коробки — транспорт",
			"Оранжевая фигура — главная"}, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			prompt := textCompositionPrompt(test.legend, false)
			for _, want := range test.want {
				if !strings.Contains(prompt, want) {
					t.Errorf("нет %q: %s", want, prompt)
				}
			}
			for _, absent := range append(test.absent, "неб", "люд", "машин", "реалист") {
				if strings.Contains(prompt, absent) {
					t.Errorf("лишнее %q: %s", absent, prompt)
				}
			}
		})
	}
}

// limitFixture — правка K02: три референса кадра, утверждённая K01, прежний вариант K02 и болванка
// композиции; возвращает вход и число файлов, которые обязательно уходят в задание.
func limitFixture(t *testing.T) (*KeyframeImages, *imageAgents, mediaapi.ImagesInput) {
	t.Helper()
	images, manager, input := keyframesFixture(t)
	write := func(path string) string {
		full := filepath.Join(input.Project, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, tinyPNG, 0o644); err != nil {
			t.Fatal(err)
		}
		return full
	}
	input.Frames = []mediaapi.FramePrompt{{ID: "K02", Role: "last", Prompt: "Лодка у причала", ReferencePaths: []string{
		write("source/a.png"), write("source/b.png"), write("source/c.png")}}}
	frames := "plan/batches/M01-attempt-01/frames/"
	input.ApprovedFrames = &[]mediaapi.ApprovedFrame{{ID: "K01", Role: "first", Path: write(frames + "K01.png")}}
	input.PreviousFrames = []mediaapi.ApprovedFrame{{ID: "K02", Role: "last", Path: write(frames + "K02.png")}}
	input.Composition = &mediaapi.CompositionSnapshot{ApprovedFrame: mediaapi.ApprovedFrame{ID: "K02", Path: write("composition.png")}}
	return images, manager, input
}

// Предел входных картинок генератора Codex (пять): обязательные — прежний вариант, утверждённая
// опора и болванка — занимают три места, из трёх референсов остаются два, последний отброшен и назван
// в названии задания.
func TestKeyframeImagesInputLimit(t *testing.T) {
	images, manager, input := limitFixture(t)
	if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}}); err != nil {
		t.Fatal(err)
	}
	start := manager.images[0]
	entries, err := os.ReadDir(start.workDir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range entries {
		if entry.Name() != "job.json" {
			count++
		}
	}
	if count != 5 {
		t.Fatalf("картинок в задании %d, ждали 5 (предел Codex)", count)
	}
	for _, name := range []string{"reference-01.png", "reference-02.png", "approved-K01.png", "previous-K02.png", "composition-K02.png"} {
		if _, err := os.Stat(filepath.Join(start.workDir, name)); err != nil {
			t.Fatalf("нет %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(start.workDir, "reference-03.png")); err == nil {
		t.Fatal("лишний референс попал в задание")
	}
	context, _ := dynvalue.Parse([]byte(start.input.Context))
	frames, _ := dynvalue.AsArray(dynvalue.Get(context, "frames"))
	if references, _ := dynvalue.AsArray(dynvalue.Get(frames[0], "referencePaths")); len(references) != 2 {
		t.Fatalf("referencePaths в контексте: %s", start.input.Context)
	}
	if !strings.Contains(start.input.Task, "K02: без референсов") || !strings.Contains(start.input.Task, "c.png") || strings.Contains(start.input.Task, "b.png") {
		t.Fatalf("название задания: %q", start.input.Task)
	}
}

// Агент без известного предела получает все референсы, как раньше.
func TestKeyframeImagesNoLimit(t *testing.T) {
	images, manager, input := limitFixture(t)
	if _, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "claude"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(manager.images[0].workDir, "reference-03.png")); err != nil {
		t.Fatalf("референс отброшен без предела: %v", err)
	}
	if strings.Contains(manager.images[0].input.Task, "без референсов") {
		t.Fatalf("название задания: %q", manager.images[0].input.Task)
	}
}

// Обязательных картинок больше предела — понятная ошибка до запуска агента и без рабочей папки.
func TestKeyframeImagesMandatoryOverLimit(t *testing.T) {
	images, manager, input := limitFixture(t)
	approved := *input.ApprovedFrames
	input.StateBase = &approved[0]
	for _, id := range []string{"K03", "K04", "K05"} {
		approved = append(approved, mediaapi.ApprovedFrame{ID: id, Role: "middle", Path: approved[0].Path})
	}
	input.ApprovedFrames = &approved
	_, err := images.Start(input, agentexec.ImagesRequest{Provider: "test-agent", RequestSha: "sha", Agent: agents.Settings{Provider: "codex"}})
	var limit *frameImageLimitError
	// База состояния уже входит в четыре утверждённые опоры. Без схемы остаётся ровно пять входов.
	if !errors.As(err, &limit) || limit.frame != "K02" || !limit.canDisableComposition ||
		limit.budget != (frameImageBudget{limit: 5, previous: 1, approved: 4, composition: 1}) || limit.budget.mandatory() != 6 {
		t.Fatalf("неверный отказ при создании K02: %v", err)
	}
	if len(manager.images) != 0 {
		t.Fatal("агент запущен несмотря на превышение предела")
	}
	if entries, _ := os.ReadDir(filepath.Join(images.LocalDir, ImageJobsFolder)); len(entries) != 0 {
		t.Fatalf("осталась рабочая папка: %v", entries)
	}
}

// TestInvalidFrameOriginalSurvivesRefreshAndRestart проходит настоящий refresh с подставным
// агентом. Изображение с неверным расширением, сбой контракта и смена опор не удаляют байты.
func TestInvalidFrameOriginalSurvivesRefreshAndRestart(t *testing.T) {
	// Сначала изолируем причины. Проверяем и приоритет отказов, когда
	// ответ не называет полученный файл или нарушено сразу два условия.
	for _, test := range []struct {
		name, file, answer, message string
		changed                     bool
	}{
		{"расширение", "received.jpg", `{"schemaVersion":1,"stage":"frames","images":[{"id":"K01","path":"received.jpg"}]}`, textImagesFrameExtensionMismatch("K01"), false},
		{"контракт", "received.png", `{"schemaVersion":9,"stage":"frames","images":[{"id":"K01","path":"received.png"}]}`, textImagesResultInvalid, false},
		{"опоры", "received.png", `{"schemaVersion":1,"stage":"frames","images":[{"id":"K01","path":"received.png"}]}`, textImagesReferencesChanged, true},
		{"контракт без списка файлов", "received.jpg", `{"schemaVersion":9,"stage":"frames","images":[]}`, textImagesResultInvalid, false},
		{"опоры и расширение", "received.jpg", `{"schemaVersion":1,"stage":"frames","images":[{"id":"K01","path":"received.jpg"}]}`, textImagesReferencesChanged, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := framesScenario(t, "agent-generate", 11)
			names := jobFolderNames(t, run.local)
			if len(names) != 1 {
				t.Fatal(names)
			}
			directory := filepath.Join(run.local, ImageJobsFolder, names[0])
			original := filepath.Join(directory, test.file)
			if err := os.WriteFile(original, tinyPNG, 0644); err != nil {
				t.Fatal(err)
			}
			job := run.agents.last(t)
			job.Result = test.answer
			if test.changed {
				raw, err := readJSON(filepath.Join(directory, "job.json"))
				if err != nil {
					t.Fatal(err)
				}
				inputs, _ := dynvalue.AsArray(dynvalue.Get(raw, "inputs"))
				if len(inputs) == 0 {
					t.Fatal("нет опор в задании")
				}
				path, _ := dynvalue.Get(inputs[0], "path").(string)
				if err := os.WriteFile(path, []byte("изменённый исходник"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			before := treeBytes(t, run.project)
			proposalPath := rel(run.project, (Store{}).Path(run.project, "M01"))
			delete(before, proposalPath)
			calls := len(run.calls)
			for pass := 0; pass < 2; pass++ {
				if pass == 1 {
					run.workflow = run.create()
					// Первое обращение после перезапуска может быть в другом проекте,
					// пока внешний диск недоступен или запись предложения повреждена.
					for _, path := range []string{run.project, (Store{}).Path(run.project, "M01")} {
						away := path + ".away"
						if err := os.Rename(path, away); err != nil {
							t.Fatal(err)
						}
						if path != run.project {
							if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
								t.Fatal(err)
							}
						}
						_, _ = (&KeyframeImages{LocalDir: run.local}).RequestSha(agents.Job{ID: "other", Project: t.TempDir()})
						if err := os.Rename(away, path); err != nil {
							t.Fatal(err)
						}
						if data, err := os.ReadFile(original); err != nil || string(data) != string(tinyPNG) {
							t.Fatalf("потерян оригинал при недоступности %s: %v", path, err)
						}
					}
					(&KeyframeImages{LocalDir: run.local}).sweepOnce()
				}
				if _, err := run.workflow.View(run.project, "M01", filepath.Join(run.project, "plan", "batches", "M01-attempt-01")); err != nil {
					t.Fatal(err)
				}
				stored := (Store{}).Read(run.project, "M01")
				if stored == nil || stored.Status() != "invalid" || stored.JobID() != job.ID || stored.active() || len(stored.images()) != 0 {
					t.Fatalf("предложение после просмотра %d: %s", pass, proposalStatus(t, run))
				}
				if message := stored.Proposal().Value("message"); message != test.message {
					t.Fatalf("причина после просмотра %d: %v, ожидалась %s", pass, message, test.message)
				}
				after := treeBytes(t, run.project)
				delete(after, proposalPath)
				if !reflect.DeepEqual(before, after) || len(run.calls) != calls || len(run.agents.images) != 1 || len(run.agents.starts) != 0 {
					t.Fatal("просмотр изменил материалы или повторил запуск")
				}
				data, err := os.ReadFile(original)
				if err != nil || string(data) != string(tinyPNG) {
					t.Fatalf("исходник потерян: %v", err)
				}
			}
			stored := (Store{}).Read(run.project, "M01")
			if err := (Store{}).WriteDiscarded(run.project, "M01", stored.Proposal().Value("id").(string)); err != nil {
				t.Fatal(err)
			}
			(&KeyframeImages{LocalDir: run.local}).sweepOnce()
			if _, err := os.Stat(directory); !os.IsNotExist(err) {
				t.Fatalf("отклонённое задание не убрано: %v", err)
			}
		})
	}
}
