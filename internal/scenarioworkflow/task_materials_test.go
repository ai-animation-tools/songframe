package scenarioworkflow

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/mediafile"
	"songframe/internal/scenario"
)

// taskData разбирает фактическую выдачу сборщика, включая дополнительные поля.
func taskData(t *testing.T, task AgentStartInput) any {
	t.Helper()
	data, err := dynvalue.Parse([]byte(task.Context))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestTaskPast проверяет возврат из третьей части в первую. Оба проекта
// написаны вручную без привязок эпизодов, у них совпадают коды и имена.
// Финал M05 повторяет M02, а не наследует изменения из M03 и M04.
func TestTaskPast(t *testing.T) {
	w, root, first, _ := planProject(t)
	second := sampleProject(t)
	for i, path := range []string{first, second} {
		s := revisionScenes(t, path)
		revisionShot(s, "M01").Set("action", []string{"Смотритель прячет письмо.", "Смотритель ищет письмо."}[i])
		revisionShot(s, "M02").Set("continuity", "У самого борта")
		s.Set("orders", "Чужой черновик")
		writeRevisionScenes(t, path, s)
	}
	// Вторая часть уже ссылается на первую. Раскрывать этот список нельзя.
	if err := w.savePreviousFolders(second, []PreviousFolder{newPreviousFolder(first)}); err != nil {
		t.Fatal(err)
	}
	folders := []PreviousFolder{newPreviousFolder(first), newPreviousFolder(second)}
	if err := w.savePreviousFolders(root, folders); err != nil {
		t.Fatal(err)
	}
	saveOutline(t, w, root, "Прошло десять лет", "Вспоминает, как в первой части спрятали письмо.")
	for _, pass := range []string{"story", "cast", "scenes", "check", "revise"} {
		b, err := w.readProposalBasis(root, pass)
		if err != nil {
			t.Fatal(err)
		}
		history := b.historyParts()
		if len(history.Items) != 2 || strings.Contains(dynvalue.Stringify(history), "Чужой черновик") || strings.Contains(dynvalue.Stringify(history), "previousParts") {
			t.Fatal(pass, "вложенные источники или посторонние поля")
		}
		for i, part := range history.Items {
			get := func(keys ...string) any { return dynvalue.GetPath(part, keys...) }
			if get("id") != folders[i].Part.ID || get("cast", "entities", "2", "name") != "Лев" ||
				get("scenes", "scenes", "0", "action") != []string{"Смотритель прячет письмо.", "Смотритель ищет письмо."}[i] ||
				get("ending", "shot") != "M05" || get("ending", "after", "boat", "sink") != "у края причала" ||
				get("ending", "sources", "boat", "sink", "shot") != "M02" || get("ending", "sources", "boat", "sink", "phase") != "after" ||
				get("ending", "sources", "boat", "dirt", "shot") != "M01" {
				t.Fatal(pass, i, dynvalue.Stringify(get("ending")))
			}
			if (pass == "scenes" || pass == "check" || pass == "revise") && get("scenes", "scenes", "1", "continuity") != "У самого борта" {
				t.Fatal("утрачен стык первой сцены")
			}
			if digestText(scenario.Encode(b.story.previous[i].Materials)) != b.story.previous[i].Digest {
				t.Fatal("сборка изменила снимок")
			}
		}
	}
	cards := cast.Read(second).Value
	castEntities(cards)["lev"].Set("name", "Леонид")
	saveCastDraft(t, w, second, cards)
	if _, err := w.Start(StartInput{Project: root, Pass: "story"}); err != nil {
		t.Fatal(err)
	}
	task := w.options.Agents.(*fakeAgents).inputs[0]
	data := taskData(t, task)
	if dynvalue.GetPath(data, "previousParts", "1", "cast", "entities", "2", "name") != "Леонид" || len(task.Images) != 0 || strings.Contains(task.Context, "digest") {
		t.Fatal("утрачено новое имя или переданы лишние данные")
	}
	ready := completeProposal(t, w, root, nightStory)
	changePreviousShot(t, w, first)
	checkStaleEdition(t, w, root, ready, "материалы предыдущего клипа №1")
}

// TestTaskSelection проверяет обратный порядок двух конкретных видов.
// Отмена и снятие выбора не должны менять ни карточки, ни опись, ни заказы.
func TestTaskSelection(t *testing.T) {
	for _, pass := range []string{"cast", "scenes"} {
		t.Run(pass, func(t *testing.T) {
			w, root, _, _ := planProject(t)
			files := workflowFiles(t, root)
			f := w.options.Agents.(*fakeAgents)
			input := StartInput{Project: root, Pass: pass}
			paths := []string{"heroes/lev.png", "heroes/mira.png"}
			if _, err := w.StartWithImages(input, []string{"../other.png"}); err == nil || f.starts != 0 {
				t.Fatal("допущен чужой путь")
			}
			w.options.CheckImageBudget = func() int { return 1 }
			if _, err := w.StartWithImages(input, paths); err == nil || !strings.Contains(err.Error(), "не помещаются") || f.starts != 0 {
				t.Fatal("нельзя отправлять часть выбранных вложений", err)
			}
			w.options.CheckImageBudget = nil
			for i, selected := range [][]string{paths, nil} {
				if _, err := w.StartWithImages(input, selected); err != nil {
					t.Fatal(err)
				}
				task := f.inputs[i]
				data := taskData(t, task)
				if len(task.Images) != len(selected) || dynvalue.GetPath(data, "previousParts", "0", "castImages") != dynvalue.Undefined ||
					dynvalue.GetPath(data, "scenes", "story", "previousParts") != dynvalue.Undefined {
					t.Fatal("лишние вложения или служебные поля")
				}
				if pass == "scenes" && (!deepEqual(dynvalue.GetPath(data, "scenes", "story", "bindings"), friendBindings("lev")) || dynvalue.GetPath(data, "scenes", "sequences", "2", "occurrence") != 2.0) {
					t.Fatal("потеряны связи или повтор")
				}
				for j, path := range paths {
					item := dynvalue.GetPath(data, "castImages", fmt.Sprint(1-j))
					if dynvalue.Get(item, "path") != path || dynvalue.Get(item, "label") != []string{"Лев", "Мира"}[j] {
						t.Fatal("неверная подпись", dynvalue.Stringify(item))
					}
					if i == 1 {
						if dynvalue.Get(item, "attachment") != dynvalue.Undefined {
							t.Fatal("выбор остался после снятия")
						}
						continue
					}
					want, err := mediafile.ShrinkJPEG(filepath.Join(root, "source", path), checkImageSide, checkImageQuality)
					if err != nil {
						t.Fatal(err)
					}
					got, err := os.ReadFile(task.Images[j])
					if err != nil || !bytes.Equal(got, want) || dynvalue.Get(item, "attachment") != float64(j+1) || filepath.Base(task.Images[j]) != fmt.Sprintf("I%02d.jpg", j+1) {
						t.Fatal("подмена изображения", path, err)
					}
				}
				f.update(func(j *AgentJob) { j.Status = "cancelled" })
				if _, err := w.View(root); err != nil {
					t.Fatal(err)
				}
			}
			checkChanges(t, "выбор вложений", files, root, PendingPath)
		})
	}
}

// TestCheckCoverage сопоставляет вложения, пропуски и итог после открытия.
// Текст ответа подставной, правдивость формулировок реальной модели здесь не проверяется.
func TestCheckCoverage(t *testing.T) {
	for _, n := range []int{0, 1, 4} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			root := checkProject(t)
			f := &fakeAgents{}
			budget := 0
			for i, img := range castImageList(cast.Read(root).Value, nil) {
				if i >= n {
					break
				}
				data, err := shrinkImage(filepath.Join(root, "source", img.path))
				if err != nil {
					t.Fatal(err)
				}
				budget += len(data)
			}
			w := New(Options{Agents: f, LocalDir: t.TempDir(), CheckImageBudget: func() int { return budget }})
			if _, err := w.StartCheck(root); err != nil {
				t.Fatal(err)
			}
			task := f.inputs[0]
			ctx := taskData(t, task)
			views := arrayItems(dynvalue.Get(ctx, "castImages"))
			if len(views) != 4 || len(task.Images) != n || (dynvalue.Get(ctx, "castImagesProblem") != "") != (n < 4) || !strings.Contains(task.Prompt, "визуальной сверки не было") {
				t.Fatal(n, len(views), len(task.Images))
			}
			for i, img := range views {
				if dynvalue.Get(img, "attached") != (i < n) {
					t.Fatal("перепутан пропуск", i)
				}
			}
			summary := map[int]string{0: "Визуальной сверки не было.", 1: "Проверен только первый вид. Остальные три пропущены.", 4: "Проверены все четыре вида."}[n]
			f.update(func(j *AgentJob) {
				j.Status, j.ExitCode, j.Result = "completed", new(int), dynvalue.Stringify(agentCutObject("schemaVersion", 1.0, "summary", summary, "issues", stringArray(nil)))
			})
			v, err := New(w.options).CheckView(root)
			if err != nil || v.Report == nil || v.Report.Summary != summary || v.Stale {
				t.Fatal("утрачены сведения о проверке", err)
			}
		})
	}
}

// TestTaskImageLimits проверяет границы сборщика в байтах готовых JPEG.
func TestTaskImageLimits(t *testing.T) {
	for _, delta := range []int{-1, 0, 1} {
		if imageFits(checkImagesMax+delta-1, 1, 1) != (delta <= 0) ||
			imageFits(0, checkImageFileMax+delta, DefaultCheckImageBudget) != (delta <= 0) ||
			imageFits(1, 1024+delta, 1024) != (delta <= 0) {
			t.Fatal("граница вложений", delta)
		}
	}
}

// TestTaskTextOnly готовит задание до открытия кнопки в редакторе.
// Пустая карта файлов не исключает героев, эпизоды и их начальные состояния.
func TestTaskTextOnly(t *testing.T) {
	w, root := earlyShotsProject(t)
	for _, pass := range []string{"cast", "scenes"} {
		b, err := w.readProposalBasis(root, pass)
		if err != nil {
			t.Fatal(err)
		}
		task, err := w.proposalTask(b, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		data := taskData(t, task)
		get := func(keys ...string) any { return dynvalue.GetPath(data, keys...) }
		if len(task.Images) != 0 || len(arrayItems(get("castImages"))) != 0 || get("cast", "entities", "1", "id") != "bag" ||
			get("cast", "entities", "1", "initial_state") == dynvalue.Undefined ||
			get("scenes", "story", "outline", "episodes", "0", "id") != "A" ||
			!strings.Contains(task.Prompt, "Не выдумывай скрытые детали") {
			t.Fatal("неполное текстовое задание", pass)
		}
		if pass == "scenes" && (!strings.Contains(task.Prompt, "в том числе без изображений") || !strings.Contains(task.Prompt, "пустую строку") || get("timing", "lines") == dynvalue.Undefined) {
			t.Fatal("нет правил постановки без видов или разметки")
		}
		if _, err := os.Stat(filepath.Join(w.options.LocalDir, "scenario-"+pass)); !os.IsNotExist(err) {
			t.Fatal("создан каталог вложений", err)
		}
	}
}

// TestManualHistoryCheck проверяет ручной сценарий без outline. Доступные
// действия прошлой части нельзя терять из-за отсутствия связей эпизодов.
func TestManualHistoryCheck(t *testing.T) {
	root, part := checkProject(t), sampleProject(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(part)}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.StartCheck(root); err != nil {
		t.Fatal(err)
	}
	data := taskData(t, w.options.Agents.(*fakeAgents).inputs[0])
	if dynvalue.GetPath(data, "previousParts", "0", "scenes", "scenes", "0", "action") != revisionShot(revisionScenes(t, part), "M01").Value("action") ||
		dynvalue.GetPath(data, "scenes", "story", "outline") != dynvalue.Undefined {
		t.Fatal("пропали источники ручного сценария")
	}
}

// TestRevisionDependencies отличает соседа по монтажу от источника состояния,
// независимой временной линии и отдалённого повтора снятого материала.
func TestRevisionDependencies(t *testing.T) {
	doc := revisionScenes(t, sampleProject(t))
	revisionShot(doc, "M03").Set("state_from", nil)
	revisionShot(doc, "M04").Delete("state_from")
	for _, test := range []struct {
		id   string
		full string
	}{{"M02", "M01 M02 M03 M05"}, {"M05", "M01 M02 M04 M05"}, {"M04", "M03 M04 M05"}} {
		got := revisionContextScenes(doc, []string{test.id})
		for _, shot := range arrayItems(got.Value("scenes")) {
			id := optionalString(dynvalue.Get(shot, "id"))
			if (dynvalue.Get(shot, "action") != dynvalue.Undefined) != strings.Contains(test.full, id) {
				t.Fatal(test.id, id)
			}
		}
	}
}

// TestImagesWithApprovedParts проверяет создание планов по вручную
// утверждённым частям, для которых нет эпизодов и редактора сюжета.
func TestImagesWithApprovedParts(t *testing.T) {
	root := sampleProject(t)
	f := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: f})
	if _, err := w.ApproveCurrent(root); err != nil {
		t.Fatal(err)
	}
	if _, err := w.StartWithImages(StartInput{Project: root, Pass: "scenes"}, []string{"heroes/lev.png"}); err != nil {
		t.Fatal(err)
	}
	if len(f.inputs) != 1 || len(f.inputs[0].Images) != 1 {
		t.Fatal("не отправлен выбранный вид")
	}
	for _, row := range arrayItems(dynvalue.Get(taskData(t, f.inputs[0]), "castImages")) {
		if dynvalue.Get(row, "path") == "heroes/lev.png" && dynvalue.Get(row, "attachment") == 1.0 {
			return
		}
	}
	t.Fatal("не передан номер вложения")
}
