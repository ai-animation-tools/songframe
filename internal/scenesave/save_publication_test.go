package scenesave

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
)

// publicationSave готовит правку, которая переносит принятие и пакет M02. Для кастинга
// добавляется неучаствующая сущность: автоматический keep тоже должен оставаться атомарным.
func publicationSave(t *testing.T, project, kind string, saver Saver) func() error {
	t.Helper()
	var input any
	if kind == "кастинг" {
		document := readCastDocument(t, project)
		addLamp(document, map[string]any{"condition": "горит"})
		const replacement = "heroes/mira-alternate.png"
		versionPut(t, project, "source/"+replacement, "другое изображение")
		for _, entity := range document["entities"].([]any) {
			if entity.(map[string]any)["id"] == "mira" {
				entity.(map[string]any)["appearance"] = "Новое общее описание."
				entity.(map[string]any)["images"] = []any{replacement}
			}
		}
		input = castInput(t, document)
	} else {
		registry := readScenes(t, project)
		for _, scene := range registry["scenes"].([]any) {
			if scene.(map[string]any)["id"] == "M02" {
				scene.(map[string]any)["action"] = "Поворачивается к берегу."
			}
		}
		input = castInput(t, registry)
	}
	return func() error {
		var err error
		switch kind {
		case "кастинг":
			_, err = saver.SaveCastKeeping(project, dynvalue.DeepClone(input), nil, testSaveVersion(t, project, input, "cast"))
		case "сценарий":
			_, err = saver.SaveScenesKeeping(project, dynvalue.DeepClone(input), []string{"M02"}, testSaveVersion(t, project, input, "scenario"))
		case "режим keep":
			_, err = saver.SaveScenesWithMode(project, dynvalue.DeepClone(input), ModeKeep, testSaveVersion(t, project, input, "scenario"))
		default:
			t.Fatalf("неизвестное сохранение %q", kind)
		}
		return err
	}
}

// assertPublicationTree сравнивает всё дерево: отказ не должен оставлять изменения даже
// в статусе или workflow, которые успели перенестись при подготовке в отдельной копии.
func assertPublicationTree(t *testing.T, project string, before map[string][]byte) {
	t.Helper()
	if diff := golden.Changes(before, golden.TreeFiles(t, project)); len(diff) != 0 {
		t.Fatalf("отказ изменил дерево проекта: %v", diff)
	}
}

// checkRefusedSave следит за одной попыткой записи. До публикации в живом проекте
// допустима только входная проверка записи. Поздняя правка должна остаться целиком.
func checkRefusedSave(t *testing.T, project string, saver Saver, late func(), save func() error) error {
	t.Helper()
	before := golden.TreeFiles(t, project)
	original := beforeSavePublish
	defer func() { beforeSavePublish = original }()
	reached, checks := 0, 0
	const owner = "test-save-refusal"
	projectfs.SetWriteCheck(owner, func(root string) []string {
		if root == project {
			checks++
		}
		return nil
	})
	defer projectfs.SetWriteCheck(owner, nil)
	beforeSavePublish = func(root string) error {
		reached++
		if late == nil || reached != 1 || root != project {
			t.Fatal("лишний вызов перед публикацией")
		}
		assertPublicationTree(t, project, before)
		lock := projectfs.LockProject(root)
		defer lock.Unlock()
		late()
		lock.Changed()
		before = golden.TreeFiles(t, project)
		return nil
	}
	err := save()
	if checks != 1 || (late != nil && reached != 1) || saver.Journal.Pending(project) {
		t.Fatalf("проверок записи %d, вызовов перед публикацией %d, журнал %t, ошибка %v", checks, reached, saver.Journal.Pending(project), err)
	}
	assertPublicationTree(t, project, before)
	return err
}

// TestSavePublicationPreparationFailure допускает отказ диалога без повторного сохранения:
// сбой пакета после расчёта переноса не вправе оставить частично перенесённую приёмку.
func TestSavePublicationPreparationFailure(t *testing.T) {
	for _, kind := range []string{"кастинг", "сценарий", "режим keep"} {
		t.Run(kind, func(t *testing.T) {
			project := castCase(t)
			saver := versionSaver(t)
			save := publicationSave(t, project, kind, saver)
			failure := failPackageWrites(t)
			err := checkRefusedSave(t, project, saver, nil, save)
			if !errors.Is(err, failure.cause) || err.Error() != failure.cause.Error() || failure.calls != 1 {
				t.Fatalf("записей пакета %d, отказ подготовки: %v", failure.calls, err)
			}
		})
	}
}

// TestSavePublicationCancelledBeforePublish имитирует поздний отказ после успешного
// переноса в копии. Пользователь закрывает диалог, поэтому повтор не маскирует потерю атомарности.
func TestSavePublicationCancelledBeforePublish(t *testing.T) {
	for _, kind := range []string{"кастинг", "сценарий", "режим keep"} {
		t.Run(kind, func(t *testing.T) {
			project := castCase(t)
			journal := scenarioapply.NewStore(t.TempDir())
			save := publicationSave(t, project, kind, Saver{Journal: journal})
			before := golden.TreeFiles(t, project)
			original := beforeSavePublish
			t.Cleanup(func() { beforeSavePublish = original })
			cancelled := errors.New("сохранение отменено перед публикацией")
			called := false
			beforeSavePublish = func(string) error { called = true; return cancelled }
			if err := save(); !errors.Is(err, cancelled) || !called {
				t.Fatalf("не достигнута граница публикации: %v", err)
			}
			assertPublicationTree(t, project, before)
			if journal.Pending(project) {
				t.Fatal("отменённое сохранение оставило журнал")
			}
		})
	}
}

// TestSavePublicationKeepsTogether проверяет успешный перенос приёмки и пакета вместе
// с каноническими документами; медиа остаются теми же байтами, журнал завершён.
func TestSavePublicationKeepsTogether(t *testing.T) {
	for _, kind := range []string{"кастинг", "сценарий", "режим keep"} {
		t.Run(kind, func(t *testing.T) {
			project := castCase(t)
			journal := scenarioapply.NewStore(t.TempDir())
			before := golden.TreeFiles(t, project)
			accepted := acceptedFingerprints(project)
			if err := publicationSave(t, project, kind, Saver{Journal: journal})(); err != nil {
				t.Fatal(err)
			}
			ids := []string{"M02"}
			if kind == "кастинг" {
				ids = append(ids, "M01")
			}
			assertKeptAccepted(t, project, accepted, ids...)
			if kind == "кастинг" {
				manifest, ok := dynvalue.ReadJSONFile(filepath.Join(project, "source", "manifest.json"))
				if !ok {
					t.Fatal("опись не читается после публикации")
				}
				references, _ := dynvalue.AsArray(dynvalue.Get(manifest, "references"))
				found := false
				for _, reference := range references {
					if dynvalue.Get(reference, "id") == "mira" {
						found = dynvalue.Get(reference, "description") == "Новое общее описание."
					}
				}
				if !found {
					t.Fatal("общее описание не опубликовано вместе с кастингом")
				}
				value := cast.Read(project)
				if value.Missing || value.Damaged {
					t.Fatal("кастинг не читается после публикации")
				}
				want, err := cast.References(value.Value)
				if err != nil {
					t.Fatal(err)
				}
				registry, ok := dynvalue.ReadJSONFile(filepath.Join(project, "plan", "scenes.json"))
				if !ok || dynvalue.Stringify(dynvalue.Get(registry, "references")) != dynvalue.Stringify(want) {
					t.Fatal("карта references не опубликована вместе с кастингом")
				}
			}
			for path, data := range before {
				if strings.HasPrefix(path, "assets/") || strings.HasSuffix(path, ".png") {
					if !bytes.Equal(data, readBytes(t, project, path)) {
						t.Fatalf("изменились защищённые материалы %s", path)
					}
				}
			}
			if journal.Pending(project) {
				t.Fatal("успешная публикация оставила журнал")
			}
		})
	}
}

// TestSavePublicationRejectsChangedProject публикует чужую правку после подготовки.
// Устаревший снимок отклоняется целиком, сохраняя именно новое дерево, включая чужой текст.
func TestSavePublicationRejectsChangedProject(t *testing.T) {
	for _, kind := range []string{"кастинг", "сценарий", "режим keep"} {
		t.Run(kind, func(t *testing.T) {
			project := castCase(t)
			saver := versionSaver(t)
			save := publicationSave(t, project, kind, saver)
			err := checkRefusedSave(t, project, saver, func() {
				versionPut(t, project, "source/description.md", "Чужая новая идея клипа.")
			}, save)
			if !errors.Is(err, projectfs.ErrSnapshotChanged) || err.Error() != projectfs.ErrSnapshotChanged.Error() {
				t.Fatalf("ожидался отказ устаревшего снимка: %v", err)
			}
		})
	}
}

// TestSavePublicationKeepsDerived переносит source_review вместе с источником:
// успешное сохранение не меняет квитанцию готового производного комплекта.
func TestSavePublicationKeepsDerived(t *testing.T) {
	for _, kind := range []string{"кастинг", "сценарий", "режим keep"} {
		t.Run(kind, func(t *testing.T) {
			project := derivedCase(t, "mini-derived-review-ok")
			journal := scenarioapply.NewStore(t.TempDir())
			saver := Saver{Journal: journal}
			manifest := readBytes(t, project, "assets/shots/M03/manifest.json")
			var err error
			if kind == "кастинг" {
				document := readCastDocument(t, project)
				setInitialState(t, document, "world", map[string]any{"time_of_day": "ночь"})
				_, err = saver.SaveCastKeeping(project, castInput(t, document), []string{"M01", "M03"}, testSaveVersion(t, project, castInput(t, document), "cast"))
			} else if kind == "сценарий" {
				_, err = saver.SaveScenesKeeping(project, editSourceAction(t, project), []string{"M01", "M03"}, testSaveVersion(t, project, editSourceAction(t, project), "scenario"))
			} else {
				_, err = saver.SaveScenesWithMode(project, editSourceAction(t, project), ModeKeep, testSaveVersion(t, project, editSourceAction(t, project), "scenario"))
			}
			if err != nil {
				t.Fatal(err)
			}
			result := acceptanceOf(t, project)
			if result.Accepted["M01"] != acceptance.Completed || result.Accepted["M03"] != acceptance.Completed {
				t.Fatalf("не сохранена приёмка источника и производного: %v", result.Accepted)
			}
			review := sourceReview(t, project, "M03")
			if review == nil || review.Value("source_scene_sha256") != current(t, project, "M01") {
				t.Fatal("source_review не перенесён на текущий источник")
			}
			if !bytes.Equal(manifest, readBytes(t, project, "assets/shots/M03/manifest.json")) {
				t.Fatal("квитанция производного комплекта изменилась")
			}
			if journal.Pending(project) {
				t.Fatal("перенос производного оставил журнал")
			}
		})
	}
}

// TestKeepDerivedRetryAfterFailure проверяет повтор из диалога после отказа публикации:
// пользователь добавляет к прежнему выбору производный план, исходные материалы сохраняются.
func TestKeepDerivedRetryAfterFailure(t *testing.T) {
	for _, name := range []string{"mini-complete", "mini-derived-review-ok"} {
		t.Run(name, func(t *testing.T) {
			project := derivedCase(t, name)
			saver := Saver{Journal: scenarioapply.NewStore(t.TempDir())}
			draft := editSourceAction(t, project)
			impact, err := saver.SaveImpact(project, draft)
			if err != nil {
				t.Fatal(err)
			}
			before := golden.TreeFiles(t, project)
			oldSource := current(t, project, "M01")
			const owner = "test-derived-retry"
			const reason = "Запись проекта заблокирована после подготовки."
			original := beforeSavePublish
			t.Cleanup(func() {
				beforeSavePublish = original
				projectfs.SetWriteCheck(owner, nil)
			})
			beforeSavePublish = func(root string) error {
				projectfs.SetWriteCheck(owner, func(project string) []string {
					if project == root {
						return []string{reason}
					}
					return nil
				})
				return nil
			}
			_, err = saver.SaveScenesKeeping(project, draft, []string{"M01"}, impact.ProductionVersion)
			var blocked *projectfs.BlockedError
			if !errors.As(err, &blocked) || !strings.Contains(err.Error(), reason) || saver.Journal.Pending(project) {
				t.Fatalf("ожидался отказ шлюза публикации без журнала: %v", err)
			}
			assertPublicationTree(t, project, before)

			beforeSavePublish = original
			projectfs.SetWriteCheck(owner, nil)
			again, err := saver.SaveImpact(project, draft)
			if err != nil {
				t.Fatal(err)
			}
			var offered []string
			for _, shot := range again.Shots {
				if (shot.ID == "M01" || shot.ID == "M03") && !shot.NothingToKeep && !shot.AcceptanceLost {
					offered = append(offered, shot.ID)
				}
			}
			if !slices.Equal(offered, []string{"M01", "M03"}) || again.ProductionVersion != impact.ProductionVersion {
				t.Fatalf("после отказа изменилась оценка сохранения: %v", again.Shots)
			}
			if _, err := saver.SaveScenesKeeping(project, draft, []string{"M01", "M03"}, again.ProductionVersion); err != nil {
				t.Fatal(err)
			}
			result := acceptanceOf(t, project)
			if result.Accepted["M01"] != acceptance.Completed || result.Accepted["M03"] != acceptance.Completed {
				t.Fatalf("после повтора M01 = %q, M03 = %q (%q)", result.Accepted["M01"], result.Accepted["M03"], result.Reasons["M03"])
			}
			review := sourceReview(t, project, "M03")
			newSource := current(t, project, "M01")
			if newSource == oldSource || review == nil || review.Value("source_scene_sha256") != newSource {
				t.Fatal("принятый производный план не связан с новой постановкой источника")
			}
			changes := golden.Changes(before, golden.TreeFiles(t, project))
			if len(changes) != 2 || changes["plan/scenes.json"] != "changed" || changes["plan/production-status.json"] != "changed" || saver.Journal.Pending(project) {
				t.Fatalf("после повтора ожидалась запись сценария и статуса без журнала: %v", changes)
			}
		})
	}
}

// TestPreviousPartsChangePreservesStaging проверяет договор чтения существующего
// документа с ручными секундами и расширениями. Обычный редактор при полной
// записи частей округляет такие границы и обрезает пробелы.
func TestPreviousPartsChangePreservesStaging(t *testing.T) {
	project := stateKeepProject(t)
	current, ok := dynvalue.ReadJSONFile(filepath.Join(project, "plan/scenes.json"))
	if !ok {
		t.Fatal("нет сценария")
	}
	part := dynvalue.GetPath(current, "sequences", "0").(*dynvalue.Object)
	part.Set("direction", "  Свет у окна.  ")
	part.Set("end", 5.99997)
	part.Set("extra", nil)
	dynvalue.GetPath(current, "sequences", "1").(*dynvalue.Object).Set("start", 5.99997)
	doc := current.(*dynvalue.Object)
	existing, err := dynvalue.Parse([]byte(`{"outline":{"summary":"Утро","episodes":[],"questions":[]},"bindings":{},"extra":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	doc.Set("story", existing)
	before := dynvalue.Stringify(doc)
	_, changes, err := PreviousPartsChange(project, doc, []scenario.PreviousPart{{ID: "a", Title: "Маяк"}})
	if err != nil || len(changes) != 1 {
		t.Fatal(err)
	}
	raw, err := dynvalue.Parse(changes[0].Next)
	if err != nil {
		t.Fatal(err)
	}
	shots, old, next, err := affectedShots(project, current, raw)
	if err != nil || len(shots) != 0 || old == nil || !dynvalue.DeepStrictEqual(old, next) {
		t.Fatal(shots, err)
	}
	if impact, err := impactOf(project, shots, raw, old, next); err != nil || len(impact.Shots) != 0 {
		t.Fatal(impact, err)
	}
	story := dynvalue.Get(raw, "story").(*dynvalue.Object)
	story.Delete("previousParts")
	if dynvalue.Stringify(raw) != before || dynvalue.Stringify(doc) != before {
		t.Fatal("изменены соседние поля или исходный документ")
	}
}
