package lintregistry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/golden"
)

// diagnosticEntry проверяет внешний JSON-контракт инструмента, не обращаясь к внутренним
// коллекциям Report: ошибка данных должна оставаться доступна вызывающему и при коде 1.
type diagnosticEntry struct {
	Level   string `json:"level"`
	File    string `json:"file"`
	Where   string `json:"where"`
	Message string `json:"message"`
}

// diagnosticReport хранит обе независимые части ответа: дефект одного документа не должен
// уничтожать предупреждения, которые уже удалось установить по остальным данным.
type diagnosticReport struct {
	Errors   []diagnosticEntry `json:"errors"`
	Warnings []diagnosticEntry `json:"warnings"`
}

// diagnosticProject собирает только временную копию синтетического образца. Ожидаемые выводы
// эталонов здесь не читаются: новые требования проверяются отдельными утверждениями.
func diagnosticProject(t *testing.T, name string) string {
	t.Helper()
	for _, item := range golden.Load(t, "lint-registry") {
		if item.Name == name {
			return item.BuildProject(t)
		}
	}
	t.Fatalf("нет синтетического образца %s", name)
	return ""
}

// diagnosticObject читает подготовленный JSON стандартным декодером для независимого
// изменения входа; преобразования самого проверяемого пакета при подготовке не используются.
func diagnosticObject(t *testing.T, root, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

// diagnosticWrite меняет только временный вход теста, сохраняя исходные эталоны на диске.
func diagnosticWrite(t *testing.T, root, path string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// diagnosticRun вызывает только внутрипроцессный инструмент. Дерево проверяется даже при
// неразбираемом ответе: диагностическая операция никогда не исправляет проект сама.
func diagnosticRun(t *testing.T, root string, wantCode int, args ...string) diagnosticReport {
	t.Helper()
	before, err := golden.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		after, err := golden.TreeDigest(root)
		if err != nil || after != before {
			t.Errorf("проверка изменила дерево проекта: %v", err)
		}
	}()
	output := Run(root, append([]string{"--json"}, args...))
	if (wantCode >= 0 && output.Code != wantCode) || output.Stderr != "" {
		t.Errorf("ожидались код %d и структурированный отчёт; получено: %+v", wantCode, output)
	}
	var report diagnosticReport
	if err := json.Unmarshal([]byte(output.Stdout), &report); err != nil {
		t.Fatalf("инструмент потерял JSON-отчёт: %v; stdout=%q", err, output.Stdout)
	}
	if report.Errors == nil || report.Warnings == nil {
		t.Fatal("errors и warnings должны быть JSON-массивами, включая пустые")
	}
	if wantCode < 0 {
		// Здесь важен отказ от недостоверной подсказки, а не новый контракт валидации
		// неизвестной строковой локации. Код обязан соответствовать фактическому отчёту.
		consistent := 0
		if len(report.Errors) > 0 {
			consistent = 1
		}
		if output.Code != consistent {
			t.Errorf("код %d не соответствует errors: %+v", output.Code, report.Errors)
		}
	}
	for _, item := range append(append([]diagnosticEntry{}, report.Errors...), report.Warnings...) {
		if item.File == "" || item.Where == "" || item.Message == "" || (item.Level != "error" && item.Level != "warning") {
			t.Errorf("неадресная запись диагностики: %+v", item)
		}
	}
	return report
}

// diagnosticHas ищет смысловую часть находки без привязки к полному пользовательскому тексту.
func diagnosticHas(items []diagnosticEntry, file, where, message string) bool {
	for _, item := range items {
		if item.File == file && strings.Contains(item.Where, where) && strings.Contains(item.Message, message) {
			return true
		}
	}
	return false
}

// diagnosticWarning задаёт независимый ориентир непрерывности: он допустим в общей постановке
// и должен переживать повреждение любого другого проверяемого узла.
func diagnosticWarning(t *testing.T, root string) {
	t.Helper()
	scenes := diagnosticObject(t, root, "plan/scenes.json")
	scenes["visual_direction"] = "Мягкий свет; ориентир [монтаж](assets/example.mp4)."
	diagnosticWrite(t, root, "plan/scenes.json", scenes)
}

// TestDiagnosticsArchiveContext отличает место действия от технической хроники. Для обычного
// архива допустима осторожная подсказка, но сюжетное слово не блокирует сценарий.
func TestDiagnosticsArchiveContext(t *testing.T) {
	for _, field := range []string{"visual_direction", "sequence", "action", "continuity", "notes"} {
		for _, mode := range []string{"story", "story-manuscripts", "ambiguous", "technical", "story-before-technical"} {
			technical := mode == "technical" || mode == "story-before-technical"
			name := field + "/" + mode
			t.Run(name, func(t *testing.T) {
				root := diagnosticProject(t, "sample")
				scenes := diagnosticObject(t, root, "plan/scenes.json")
				text := "Курьер входит в городской архив за картой."
				if technical {
					text = "Архив принятой генерации: assets/shots/M01/manifest.json."
				}
				if mode == "story-before-technical" {
					text = "Курьер вошёл в архив. Архив дублей убран после съёмки."
				}
				if mode == "story-manuscripts" {
					text = "Курьер в архиве оригинальных рукописей ищет карту."
				}
				if mode == "ambiguous" {
					text = "Архив закрыт."
				}
				where := field
				switch field {
				case "visual_direction":
					scenes[field] = text
				case "sequence":
					scenes["sequences"].([]any)[0].(map[string]any)["direction"] = text
					where = "direction"
				default:
					scenes["scenes"].([]any)[0].(map[string]any)[field] = text
					where = "M01." + field
				}
				diagnosticWrite(t, root, "plan/scenes.json", scenes)
				wantCode := 0
				if technical && field != "visual_direction" {
					wantCode = 1
				}
				report := diagnosticRun(t, root, wantCode)
				if !technical && len(report.Errors) != 0 {
					t.Errorf("сюжетный архив заблокирован: %+v", report.Errors)
				}
				if technical && field != "visual_direction" && !diagnosticHas(report.Errors, "plan/scenes.json", where, "") {
					t.Errorf("явная техническая хроника не отмечена: %+v", report)
				}
				if mode == "ambiguous" && !diagnosticHas(report.Warnings, "plan/scenes.json", where, "архив") {
					t.Errorf("потеряна подсказка о неоднозначном архиве: %+v", report.Warnings)
				}
			})
		}
	}
}

// TestDiagnosticsDamagedNodesKeepIndependentFindings проверяет внешнюю гарантию накопления:
// неверная форма узла не превращает весь ответ в исключение и не стирает независимую подсказку.
func TestDiagnosticsDamagedNodesKeepIndependentFindings(t *testing.T) {
	cases := []struct {
		name, file string
		change     func(map[string]any) any
	}{
		{"scene-list", "plan/scenes.json", func(doc map[string]any) any { doc["scenes"] = map[string]any{"M01": "ошибка"}; return doc }},
		{"scene-item", "plan/scenes.json", func(doc map[string]any) any { doc["scenes"].([]any)[0] = "ошибка"; return doc }},
		{"action-type", "plan/scenes.json", func(doc map[string]any) any {
			doc["scenes"].([]any)[0].(map[string]any)["action"] = []any{"ошибка"}
			return doc
		}},
		{"references-type", "plan/scenes.json", func(doc map[string]any) any { doc["references"] = []any{"ошибка"}; return doc }},
		{"shot-references-type", "plan/scenes.json", func(doc map[string]any) any {
			doc["scenes"].([]any)[0].(map[string]any)["references"] = map[string]any{"ошибка": true}
			return doc
		}},
		{"card-type", "plan/scenes.json", func(doc map[string]any) any {
			doc["scenes"].([]any)[0].(map[string]any)["card"] = "ошибка"
			return doc
		}},
		{"shot-id-object", "plan/scenes.json", func(doc map[string]any) any {
			doc["scenes"].([]any)[0].(map[string]any)["id"] = map[string]any{"ошибка": true}
			return doc
		}},
		{"cast-item", "plan/cast.json", func(doc map[string]any) any { doc["entities"].([]any)[1] = "ошибка"; return doc }},
		{"cast-images-object", "plan/cast.json", func(doc map[string]any) any {
			doc["entities"].([]any)[1].(map[string]any)["images"] = map[string]any{"ошибка": true}
			return doc
		}},
		{"cast-id-object", "plan/cast.json", func(doc map[string]any) any {
			doc["entities"].([]any)[1].(map[string]any)["id"] = map[string]any{"ошибка": true}
			return doc
		}},
		{"snapshot-list", "assets/shots/M01/generation-request.json", func(map[string]any) any { return []any{"ошибка"} }},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			root := diagnosticProject(t, "sample")
			diagnosticWarning(t, root)
			diagnosticWrite(t, root, item.file, item.change(diagnosticObject(t, root, item.file)))
			report := diagnosticRun(t, root, 1)
			if !diagnosticHas(report.Errors, item.file, "", "") {
				t.Errorf("повреждённый документ не назван: %+v", report.Errors)
			}
			if !diagnosticHas(report.Warnings, "plan/scenes.json", "visual_direction", "непрерывности") {
				t.Errorf("потеряно независимое предупреждение: %+v", report.Warnings)
			}
		})
	}
}

// TestDiagnosticsProductionDamageScope отделяет проверку будущего сценария от проверки
// производственных комплектов. Полная диагностика при этом продолжает сообщать их дефекты.
func TestDiagnosticsProductionDamageScope(t *testing.T) {
	for _, damage := range []string{"generation-null", "request-path-type", "request-outside", "request-json"} {
		t.Run(damage, func(t *testing.T) {
			root := diagnosticProject(t, "sample")
			diagnosticWarning(t, root)
			path := "assets/shots/M01/manifest.json"
			manifest := diagnosticObject(t, root, path)
			switch damage {
			case "generation-null":
				manifest["generation"] = nil
				diagnosticWrite(t, root, path, manifest)
			case "request-path-type":
				manifest["generation"].(map[string]any)["request"].(map[string]any)["path"] = []any{"ошибка"}
				diagnosticWrite(t, root, path, manifest)
			case "request-outside":
				manifest["generation"].(map[string]any)["request"].(map[string]any)["path"] = filepath.Join(root, "..", "outside.json")
				diagnosticWrite(t, root, path, manifest)
				// Второй комплект идёт после повреждённого пути: ранний выход из
				// общего обхода не должен скрывать его независимую ошибку.
				secondPath := "assets/shots/M02/manifest.json"
				second := diagnosticObject(t, root, secondPath)
				second["generation"] = nil
				diagnosticWrite(t, root, secondPath, second)
			case "request-json":
				path = "assets/shots/M01/generation-request.json"
				if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), []byte("{не JSON"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			report := diagnosticRun(t, root, 1)
			if damage == "request-outside" && !diagnosticHas(report.Errors, "assets/shots/M02/manifest.json", "", "") {
				t.Errorf("повреждённый путь скрыл следующий комплект: %+v", report.Errors)
			}
			if !diagnosticHas(report.Errors, path, "", "") || !diagnosticHas(report.Warnings, "plan/scenes.json", "visual_direction", "непрерывности") {
				t.Errorf("полная проверка потеряла ошибку комплекта или предупреждение: %+v", report)
			}
			scoped := diagnosticRun(t, root, 0, "--scenario-only")
			if len(scoped.Errors) != 0 || !diagnosticHas(scoped.Warnings, "plan/scenes.json", "visual_direction", "непрерывности") {
				t.Errorf("чужой производственный дефект вмешался в проверку сценария: %+v", scoped)
			}
		})
	}
}

// TestDiagnosticsStateGraphErrors требует ошибку графа независимо от наличия кастинга.
// Неразрешённый граф не даёт оснований объявлять обстановку унаследованной из другого места.
func TestDiagnosticsStateGraphErrors(t *testing.T) {
	for _, withCast := range []bool{false, true} {
		for _, damage := range []string{"missing", "cycle", "phase"} {
			name := damage + "/without-cast"
			if withCast {
				name = damage + "/with-cast"
			}
			t.Run(name, func(t *testing.T) {
				root := diagnosticProject(t, "stale-state")
				scenes := diagnosticObject(t, root, "plan/scenes.json")
				first := scenes["scenes"].([]any)[0].(map[string]any)
				switch damage {
				case "missing":
					first["state_from"] = "M99"
				case "cycle":
					first["state_from"] = "M02"
				case "phase":
					first["state_from"] = map[string]any{"scene": nil, "phase": "invalid"}
				}
				diagnosticWrite(t, root, "plan/scenes.json", scenes)
				if !withCast {
					if err := os.Remove(filepath.Join(root, "plan", "cast.json")); err != nil {
						t.Fatal(err)
					}
				}
				report := diagnosticRun(t, root, 1)
				message := map[string]string{"missing": "неизвестный источник", "cycle": "Цикл", "phase": "фаза"}[damage]
				if !diagnosticHas(report.Errors, "plan/scenes.json", "state_from", message) {
					t.Errorf("ошибка графа потеряна: %+v", report.Errors)
				}
				if diagnosticHas(report.Warnings, "plan/scenes.json", " · ", "") {
					t.Errorf("неразрешённый граф породил предупреждение об обстановке: %+v", report.Warnings)
				}
			})
		}
	}
}

// TestDiagnosticsViewpointLocation проверяет место кадра, а не количество приложенных
// изображений: одинаковые refs могут сопровождать съёмку как в одном месте, так и в разных.
func TestDiagnosticsViewpointLocation(t *testing.T) {
	for _, mode := range []string{"different-viewpoints", "same-viewpoint", "references-only", "unknown-viewpoint", "nonstring-viewpoint"} {
		t.Run(mode, func(t *testing.T) {
			root := diagnosticProject(t, "stale-state")
			scenes := diagnosticObject(t, root, "plan/scenes.json")
			if mode != "references-only" {
				for index, value := range scenes["scenes"].([]any) {
					shot := value.(map[string]any)
					shot["references"] = []any{"mira", "lev", "boat", "pier", "garage"}
					var location any = "pier"
					if mode == "different-viewpoints" && index >= 4 {
						location = "garage"
					}
					if mode == "unknown-viewpoint" && index >= 4 {
						location = "unknown_location"
					}
					if mode == "nonstring-viewpoint" && index >= 4 {
						location = map[string]any{"ошибка": true}
					}
					shot["viewpoint"] = map[string]any{"location": location, "side": "south", "size": "wide"}
				}
			}
			diagnosticWrite(t, root, "plan/scenes.json", scenes)
			wantCode := 0
			if mode == "unknown-viewpoint" {
				wantCode = -1
			}
			if mode == "nonstring-viewpoint" {
				wantCode = 1
			}
			report := diagnosticRun(t, root, wantCode)
			found := diagnosticHas(report.Warnings, "plan/scenes.json", "M05 · Мира", "")
			if found != (mode == "different-viewpoints" || mode == "references-only") {
				t.Errorf("неверный результат определения места (%s): %+v", mode, report.Warnings)
			}
			if (mode == "unknown-viewpoint" || mode == "nonstring-viewpoint") && diagnosticHas(report.Warnings, "plan/scenes.json", " · ", "") {
				t.Errorf("неизвестное место породило недостоверную подсказку: %+v", report.Warnings)
			}
			if mode == "nonstring-viewpoint" && !diagnosticHas(report.Errors, "plan/scenes.json", "viewpoint.location", "") {
				t.Errorf("нестроковая локация не названа в ошибке: %+v", report.Errors)
			}
		})
	}
}

// TestDiagnosticsCastIndependentSemantics не позволяет неверному массиву картинок скрыть
// смысловую ошибку другой сущности. Проверяется исходный документ, а не только валидный сосед.
func TestDiagnosticsCastIndependentSemantics(t *testing.T) {
	root := diagnosticProject(t, "sample")
	doc := diagnosticObject(t, root, "plan/cast.json")
	entities := doc["entities"].([]any)
	entities[2].(map[string]any)["id"] = entities[1].(map[string]any)["id"]
	entities[3].(map[string]any)["images"] = 7
	diagnosticWrite(t, root, "plan/cast.json", doc)
	report := diagnosticRun(t, root, 1)
	if !diagnosticHas(report.Errors, "plan/cast.json", "images", "") || !diagnosticHas(report.Errors, "plan/cast.json", "", "id повторяется") {
		t.Fatalf("неверные images скрыли независимую ошибку кастинга: %+v", report.Errors)
	}
}

// TestScenarioStoryField разрешает только объект сюжета. Его содержимое
// проверяет scenario.StoryOf при чтении материалов сценарного прохода.
func TestScenarioStoryField(t *testing.T) {
	root := diagnosticProject(t, "sample")
	const path = "plan/scenes.json"
	doc := diagnosticObject(t, root, path)
	doc["story"] = map[string]any{"previousParts": []any{}}
	diagnosticWrite(t, root, path, doc)
	diagnosticRun(t, root, 0, "--scenario-only")
	doc["other"] = true
	doc["audio"].(map[string]any)["marker"] = nil
	doc["sequences"].([]any)[0].(map[string]any)["author"] = "Автор"
	shot := doc["scenes"].([]any)[0].(map[string]any)
	shot["extension"] = []any{}
	diagnosticWrite(t, root, path, doc)
	warnings := diagnosticRun(t, root, 0, "--scenario-only").Warnings
	for key, where := range map[string]string{"other": "$", "marker": "$.audio", "author": "$.sequences[0]", "extension": "$.scenes[0]"} {
		if !diagnosticHas(warnings, path, where, "неизвестное поле "+key) {
			t.Fatal(warnings)
		}
	}
	doc["story"] = nil
	shot["card"].(map[string]any)["typo"] = true
	diagnosticWrite(t, root, path, doc)
	report := diagnosticRun(t, root, 1, "--scenario-only")
	if !diagnosticHas(report.Errors, path, "$.story", "") || !diagnosticHas(report.Errors, path, "$.scenes[0].card", "неизвестное поле typo") {
		t.Fatal(report.Errors)
	}
}
