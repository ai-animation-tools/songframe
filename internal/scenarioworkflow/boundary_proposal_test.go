package scenarioworkflow

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/tools"
)

// boundaryAnswer предлагает сдвиг единственного внутреннего стыка куплета.
// Состав задаётся полным списком кодов; ответу не передаётся право менять постановку.
func boundaryAnswer(t *testing.T, before Documents, fps float64) map[string]any {
	t.Helper()
	boundaries := []any{}
	for _, item := range arrayItems(dynvalue.Get(before.Scenes, "scenes")) {
		shot := item.(*dynvalue.Object)
		from, to := dynvalue.ToNumber(shot.Value("start_frame")), dynvalue.ToNumber(shot.Value("end_frame_exclusive"))
		switch shot.Value("id") {
		case "M02":
			to += fps
		case "M03":
			from += fps
		}
		boundaries = append(boundaries, map[string]any{"id": shot.Value("id"), "start_frame": from, "end_frame_exclusive": to, "original": shot.Value("original")})
	}
	return map[string]any{"schemaVersion": 1, "pass": "bounds", "boundaries": boundaries, "explanation": "Стык внутри куплета подогнан к новой разметке; состав и постановка сохранены."}
}

// TestBoundaryProposalPreservesScenario проверяет ограниченный договор предложения границ.
// Поля вне окон и подписи строки сохраняются целиком, включая неизвестные расширения.
func TestBoundaryProposalPreservesScenario(t *testing.T) {
	for _, fps := range []float64{24, 25, 30} {
		t.Run(fmt.Sprint(fps), func(t *testing.T) {
			_, before := agentCutDocuments(t, fps)
			doc := before.Scenes.(*dynvalue.Object)
			doc.Set("extra", agentCutObject("reason", "Авторская заметка"))
			for _, item := range arrayItems(doc.Value("scenes")) {
				shot := item.(*dynvalue.Object)
				shot.Set("extra", agentCutObject("flag", false))
				shot.Set("static_shot", false)
			}
			initial := dynvalue.Stringify(before.object())
			answer := boundaryAnswer(t, before, fps)
			after, err := proposalDocuments(agentCutJSON(t, answer), "bounds", before, nil, nil, 30, fps)
			if err != nil {
				t.Fatal(err)
			}
			if dynvalue.Stringify(before.object()) != initial {
				t.Fatal("разбор изменил исходные данные")
			}
			result := after.Scenes.(*dynvalue.Object)
			if !deepEqual(result.Value("sequences"), doc.Value("sequences")) || !deepEqual(result.Value("extra"), doc.Value("extra")) {
				t.Fatal("исчезли части, прежний шаг или расширение корня")
			}
			expected := dynvalue.DeepClone(doc).(*dynvalue.Object)
			for _, item := range arrayItems(expected.Value("scenes")) {
				shot := item.(*dynvalue.Object)
				switch shot.Value("id") {
				case "M02":
					shot.Set("end_frame_exclusive", 13*fps)
				case "M03":
					shot.Set("start_frame", 13*fps)
				}
			}
			if !deepEqual(expected, result) {
				t.Fatal("предложение границ изменило поля вне разрешённого окна")
			}
		})
	}
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"удаление плана", func(answer map[string]any) { answer["boundaries"] = answer["boundaries"].([]any)[1:] }},
		{"добавление плана", func(answer map[string]any) {
			list := answer["boundaries"].([]any)
			answer["boundaries"] = append(list, map[string]any{"id": "M06", "start_frame": 900, "end_frame_exclusive": 930, "original": "Новый эпизод"})
		}},
		{"перестановка", func(answer map[string]any) { list := answer["boundaries"].([]any); list[0], list[1] = list[1], list[0] }},
		{"другой код", func(answer map[string]any) { answer["boundaries"].([]any)[0].(map[string]any)["id"] = "M07" }},
		{"постановка", func(answer map[string]any) {
			answer["boundaries"].([]any)[0].(map[string]any)["action"] = "Подменённое действие"
		}},
		{"состояние", func(answer map[string]any) {
			answer["boundaries"].([]any)[0].(map[string]any)["state_changes"] = map[string]any{}
		}},
		{"часть", func(answer map[string]any) { answer["boundaries"].([]any)[0].(map[string]any)["sequence"] = "verse" }},
		{"разрыв", func(answer map[string]any) { answer["boundaries"].([]any)[2].(map[string]any)["start_frame"] = 391 }},
		{"дробное окно", func(answer map[string]any) {
			answer["boundaries"].([]any)[1].(map[string]any)["end_frame_exclusive"] = 390.5
		}},
		{"подмена корня", func(answer map[string]any) { answer["scenes"] = map[string]any{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, before := agentCutDocuments(t, 30)
			original := dynvalue.Stringify(before.object())
			answer := boundaryAnswer(t, before, 30)
			tc.change(answer)
			if _, err := proposalDocuments(agentCutJSON(t, answer), "bounds", before, nil, nil, 30, 30); err == nil {
				t.Fatal("ответ за пределами договора принят")
			}
			if dynvalue.Stringify(before.object()) != original {
				t.Fatal("отказ изменил исходные данные")
			}
		})
	}
}

// readyBoundary запускает настоящее состояние workflow с подставным агентом.
// Выполняется только синтетическое чтение; каркас не должен вызываться ни для одного прохода.
func readyBoundary(t *testing.T) prepared {
	t.Helper()
	project, docs := agentCutDocuments(t, 30)
	// Расширения проверяются также после публикации, а не только на объекте предпросмотра.
	doc := docs.Scenes.(*dynvalue.Object)
	doc.Set("extra", agentCutObject("note", "Сохранить при публикации"))
	for _, item := range arrayItems(doc.Value("scenes")) {
		item.(*dynvalue.Object).Set("extra", agentCutObject("flag", true))
	}
	if err := os.WriteFile(filepath.Join(project, "plan", "scenes.json"), scenario.Encode(doc), 0644); err != nil {
		t.Fatal(err)
	}
	// Расширения — часть синтетической сохранённой основы. Приёмки фиксируются по
	// её текущим отпечаткам, чтобы дальнейшая проверка касалась только сдвига окна.
	status, ok := readJSONFile(filepath.Join(project, "plan", "production-status.json"))
	if !ok {
		t.Fatal("нет статуса синтетической приёмки")
	}
	current := fingerprints(t, project)
	for _, id := range []string{"M01", "M02"} {
		dynvalue.GetPath(status, "shots", id).(*dynvalue.Object).Set("scene_sha256", current.Value(id))
	}
	if err := os.WriteFile(filepath.Join(project, "plan", "production-status.json"), jsonBytes(status), 0644); err != nil {
		t.Fatal(err)
	}
	initialAcceptance, err := acceptance.Compute(project, doc)
	if err != nil {
		t.Fatal(err)
	}
	if initialAcceptance.Accepted["M01"] != acceptance.Completed || initialAcceptance.Accepted["M02"] != acceptance.Completed {
		t.Fatalf("непригодна начальная приёмка синтетического проекта: %v", initialAcceptance.Accepted)
	}
	agents := &fakeAgents{}
	options := Options{LocalDir: t.TempDir(), Agents: agents}
	workflow := New(options)
	if _, err := workflow.ApproveCurrent(project); err != nil {
		t.Fatal(err)
	}
	canonical := treeDigest(t, project)
	if _, err := workflow.Start(StartInput{Project: project, Pass: "bounds"}); err != nil {
		t.Fatal(err)
	}
	answer := agentCutJSON(t, boundaryAnswer(t, docs, 30))
	agents.update(func(job *AgentJob) { job.Status, job.ExitCode, job.Result = "completed", new(int), answer })
	view, err := workflow.View(project)
	if err != nil || view.Proposal == nil || view.Proposal.Status != "ready" {
		t.Fatalf("нет готового предложения: %+v %v", view.Proposal, err)
	}
	if treeDigest(t, project) != canonical {
		t.Fatal("готовое предложение изменило канонику до применения")
	}
	if view.Proposal.Explanation != "Стык внутри куплета подогнан к новой разметке; состав и постановка сохранены." {
		t.Fatalf("потеряно объяснение: %q", view.Proposal.Explanation)
	}
	// Производный M05 использует M02: сравнение показывает и последствия для его материала.
	if strings.Join(view.Proposal.ChangedIDs, ",") != "M02,M03,M05" {
		t.Fatalf("неверный список изменённых планов: %v", view.Proposal.ChangedIDs)
	}
	return prepared{project: project, localDir: options.LocalDir, agents: agents, workflow: workflow, id: view.Proposal.ID}
}

// boundaryTools подставляет только внутрипроцессные исполнители проверки staging.
// Любой неизвестный вызов запрещён, чтобы публикация не захватила настоящий медиаконтур.
func boundaryTools(t *testing.T) {
	t.Helper()
	previous := runTool
	t.Cleanup(func() { runTool = previous })
	runTool = func(_ string, name string, _ []string) (tools.Result, error) {
		switch name {
		case "lint_registry", "continuity_brief", "update_scene_views":
			zero := 0
			return tools.Result{Code: &zero}, nil
		default:
			return tools.Result{}, fmt.Errorf("неожиданный исполнитель: %s", name)
		}
	}
}

// TestBoundaryProposalPublication проводит границы через существующую атомарную публикацию.
// Отказ финализации не трогает канонику; повтор сохраняет весь комплект ровно один раз.
func TestBoundaryProposalPublication(t *testing.T) {
	boundaryTools(t)
	p := readyBoundary(t)
	media := map[string][]byte{}
	for path, data := range treeFiles(t, p.project) {
		if strings.HasPrefix(path, "assets/shots/") && (strings.HasSuffix(path, ".mp4") || strings.HasSuffix(path, ".wav")) {
			media[path] = data
		}
	}
	if len(media) == 0 {
		t.Fatal("нет синтетических исходных материалов для проверки сохранности")
	}
	before := treeDigest(t, p.project)
	publish := p.workflow.options.Publish
	seen := false
	p.workflow.options.Publish = func(input Publication) error {
		finalize := input.Finalize
		if finalize == nil {
			t.Fatal("отсутствует общая финализация")
		}
		input.Finalize = func(stage string) ([]scenarioapply.Change, error) {
			changes, err := finalize(stage)
			if err != nil {
				return nil, err
			}
			paths := map[string]bool{}
			for _, change := range changes {
				paths[change.Path] = true
			}
			if !paths[StatePath] || !paths[PendingPath] {
				t.Fatal("утверждение и предложение не включены в публикацию")
			}
			seen = true
			return nil, errors.New("подставной отказ финализации границ")
		}
		return publish(input)
	}
	if _, err := p.workflow.Apply(p.project, p.id); err == nil || !seen {
		t.Fatalf("не проверен отказ: %v", err)
	}
	if treeDigest(t, p.project) != before {
		t.Fatal("отказ изменил канонические файлы")
	}
	if scenarioapply.NewStore(p.localDir).Pending(p.project) {
		t.Fatal("отказ оставил незавершённый журнал")
	}
	p.workflow.options.Publish = publish
	view, err := p.workflow.View(p.project)
	if err != nil || view.Proposal == nil || view.Proposal.Status != "ready" || view.Proposal.Stale {
		t.Fatalf("предложение потеряно: %+v %v", view.Proposal, err)
	}
	after, err := p.workflow.Apply(p.project, p.id)
	if err != nil || after.Proposal == nil || after.Proposal.Status != "applied" {
		t.Fatalf("повтор не применился: %+v %v", after.Proposal, err)
	}
	saved, err := os.ReadFile(filepath.Join(p.project, "plan", "scenes.json"))
	if err != nil {
		t.Fatal(err)
	}
	value, err := dynvalue.Parse(saved)
	if err != nil {
		t.Fatal(err)
	}
	if dynvalue.GetPath(value, "extra", "note") != "Сохранить при публикации" {
		t.Fatal("публикация потеряла расширение сценария")
	}
	for _, item := range arrayItems(dynvalue.Get(value, "scenes")) {
		if dynvalue.GetPath(item, "extra", "flag") != true {
			t.Fatal("публикация потеряла расширение плана")
		}
	}
	for path, want := range media {
		got, err := os.ReadFile(filepath.Join(p.project, filepath.FromSlash(path)))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("исходный материал изменён при сдвиге окна: %s (%v)", path, err)
		}
	}
	accepted, err := acceptance.Compute(p.project, value)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Accepted["M02"] == acceptance.Completed {
		t.Fatal("изменённое по длине принятое видео осталось принятым")
	}
	if accepted.Accepted["M01"] != acceptance.Completed {
		t.Fatal("сдвиг соседнего окна снял принятие нетронутого плана")
	}
	applied := treeDigest(t, p.project)
	if _, err := p.workflow.Apply(p.project, p.id); err == nil {
		t.Fatal("второе применение разрешено")
	}
	if treeDigest(t, p.project) != applied {
		t.Fatal("повторное применение изменило канонику")
	}
}

// TestBoundaryProposalRefusals проверяет отмену, сбой, устаревание и повторную проверку ответа.
// Изменение метаданных предложения не считается правом менять действующий сценарий.
func TestBoundaryProposalRefusals(t *testing.T) {
	for _, cause := range []string{"отмена", "ошибка", "поздняя правка входа", "подменённый ответ"} {
		t.Run(cause, func(t *testing.T) {
			p := readyBoundary(t)
			switch cause {
			case "отмена", "ошибка":
				// Возвращаем running, чтобы следующий опрос обработал окончательный статус задания.
				state := readState(p.project)
				_, proposal := pendingProposal(state)
				proposal.Set("status", "running")
				if err := writeState(p.project, state); err != nil {
					t.Fatal(err)
				}
				p.agents.update(func(job *AgentJob) {
					if cause == "отмена" {
						job.Status = "cancelled"
					} else {
						job.Status = "failed"
						code := 1
						job.ExitCode = &code
					}
				})
			case "поздняя правка входа":
				if err := os.WriteFile(filepath.Join(p.project, "source", "description.md"), []byte("Новая авторская идея.\n"), 0644); err != nil {
					t.Fatal(err)
				}
			case "подменённый ответ":
				p.agents.update(func(job *AgentJob) { job.Result = strings.Replace(job.Result, `"id":"M01"`, `"id":"M07"`, 1) })
			}
			before := treeDigest(t, p.project)
			if _, err := p.workflow.Apply(p.project, p.id); err == nil {
				t.Fatal("отказ не остановил применение")
			}
			if treeDigest(t, p.project) != before {
				t.Fatal("отказ изменил сценарий или материалы")
			}
		})
	}
}

// TestAgentSceneStartWithoutScaffold проверяет действительную подготовку задания создания.
// Каркас не вызывается, а текстовый контекст содержит утверждённые части и частоту проекта.
func TestAgentSceneStartWithoutScaffold(t *testing.T) {
	project := sampleProject(t)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	if _, err := w.ApproveCurrent(project); err != nil {
		t.Fatal(err)
	}
	before := treeDigest(t, project)
	if _, err := w.Start(StartInput{Project: project, Pass: "scenes"}); err != nil {
		t.Fatal(err)
	}
	if len(agents.inputs) != 1 {
		t.Fatal("нет единственного задания")
	}
	context, err := dynvalue.Parse([]byte(agents.inputs[0].Context))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := dynvalue.AsArray(dynvalue.GetPath(context, "scenes", "scenes")); !ok {
		t.Fatal("нет основы сценария с пустым списком планов")
	}
	if len(arrayItems(dynvalue.GetPath(context, "scenes", "scenes"))) != 0 {
		t.Fatal("контекст заранее навязал окна планов")
	}
	if dynvalue.Get(context, "fps") != 30.0 {
		t.Fatal("контекст потерял частоту проекта")
	}
	if treeDigest(t, project) != before {
		t.Fatal("подготовка задания изменила канонику")
	}
}

// TestBoundaryRepeatedLyrics отклоняет неоднозначный перенос повторяющейся строки,
// но позволяет оставить её окно прежним. Настоящая запись сценария до Apply запрещена.
func TestBoundaryRepeatedLyrics(t *testing.T) {
	for _, shift := range []bool{false, true} {
		t.Run(fmt.Sprint(shift), func(t *testing.T) {
			project, docs := agentCutDocuments(t, 30)
			text := "Повторяющаяся строка"
			if err := os.WriteFile(filepath.Join(project, "source", "text.md"), []byte("[Куплет]\n"+text+"\n"+text+"\nПоследняя строка\n"), 0644); err != nil {
				t.Fatal(err)
			}
			textBytes, err := os.ReadFile(filepath.Join(project, "source", "text.md"))
			if err != nil {
				t.Fatal(err)
			}
			manifest, ok := readJSONFile(filepath.Join(project, "source", "manifest.json"))
			if !ok {
				t.Fatal("нет описи синтетических исходников")
			}
			lyrics := dynvalue.Get(manifest, "lyrics").(*dynvalue.Object)
			lyrics.Set("sha256", digestText(textBytes))
			lyrics.Set("bytes", float64(len(textBytes)))
			if err := os.WriteFile(filepath.Join(project, "source", "manifest.json"), jsonBytes(manifest), 0644); err != nil {
				t.Fatal(err)
			}
			shots := arrayItems(dynvalue.Get(docs.Scenes, "scenes"))
			shots[1].(*dynvalue.Object).Set("original", text)
			shots[2].(*dynvalue.Object).Set("original", text)
			if err := os.WriteFile(filepath.Join(project, "plan", "scenes.json"), scenario.Encode(docs.Scenes), 0644); err != nil {
				t.Fatal(err)
			}
			agents := &fakeAgents{}
			w := New(Options{LocalDir: t.TempDir(), Agents: agents})
			if _, err := w.ApproveCurrent(project); err != nil {
				t.Fatal(err)
			}
			before := treeDigest(t, project)
			if _, err := w.Start(StartInput{Project: project, Pass: "bounds"}); err != nil {
				t.Fatal(err)
			}
			answer := boundaryAnswer(t, docs, 30)
			if !shift {
				list := answer["boundaries"].([]any)
				list[1].(map[string]any)["end_frame_exclusive"] = 360
				list[2].(map[string]any)["start_frame"] = 360
			}
			agents.update(func(job *AgentJob) {
				job.Status, job.ExitCode, job.Result = "completed", new(int), agentCutJSON(t, answer)
			})
			view, err := w.View(project)
			if err != nil || view.Proposal == nil {
				t.Fatalf("нет предложения: %+v %v", view.Proposal, err)
			}
			expected := "ready"
			if shift {
				expected = "invalid"
			}
			if view.Proposal.Status != expected {
				t.Fatalf("неверный исход неоднозначной привязки: %+v", view.Proposal)
			}
			if shift && !strings.Contains(view.Proposal.Message, "Повторяющуюся строку") {
				t.Fatal("нет причины отказа неоднозначной строки")
			}
			if treeDigest(t, project) != before {
				t.Fatal("сравнение изменило действующий сценарий")
			}
		})
	}
}

// TestBoundaryProposalAudioDuration оставляет видео на целых кадрах сценария,
// а фактическую длину звука берёт из актуальной длительности, не из старого документа.
func TestBoundaryProposalAudioDuration(t *testing.T) {
	_, before := agentCutDocuments(t, 30)
	after, err := proposalDocuments(agentCutJSON(t, boundaryAnswer(t, before, 30)), "bounds", before, nil, nil, 30.02, 30)
	if err != nil {
		t.Fatal(err)
	}
	if dynvalue.GetPath(after.Scenes, "audio", "end_seconds") != "30.02" {
		t.Fatal("не передана актуальная длительность звука")
	}
	shots := arrayItems(dynvalue.Get(after.Scenes, "scenes"))
	if dynvalue.Get(shots[len(shots)-1], "end_frame_exclusive") != 900.0 {
		t.Fatal("дробный конец звука изменил кадровую границу")
	}
}
