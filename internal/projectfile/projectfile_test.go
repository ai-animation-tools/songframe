package projectfile

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/texttest"
)

// generationMessages оставляет выбор вида генерации, поля и списка правил в эталоне.
func generationMessages() map[string]string {
	const kind = "${kind}"
	return map[string]string{
		"generationObjectRequired":          fmt.Sprintf(generationObjectRequired, kind),
		"generationFieldRequired":           fmt.Sprintf(generationFieldRequired, kind, "${field}"),
		"generationStringRequired":          fmt.Sprintf(generationStringRequired, kind, "${field}"),
		"generationAspectRatioInvalid":      fmt.Sprintf(generationAspectRatioInvalid, kind),
		"generationWatermarkInvalid":        fmt.Sprintf(generationWatermarkInvalid, kind),
		"generationDurationRuleInvalid":     fmt.Sprintf(generationDurationRuleInvalid, kind, "${rules}"),
		"generationProviderSelectedInvalid": fmt.Sprintf(generationProviderSelectedInvalid, kind),
		"generationOptionsInvalid":          fmt.Sprintf(generationOptionsInvalid, kind),
		"generationOutputsInvalid":          fmt.Sprintf(generationOutputsInvalid, kind),
	}
}

// TestSettingsTextsMatchFrontend ловит перестановку параметров внутри шаблона.
func TestSettingsTextsMatchFrontend(t *testing.T) {
	messages := generationMessages()
	messages["generationDurationRuleInvalid"] = fmt.Sprintf(generationDurationRuleInvalid, "${kind}", "${rules.join(', ')}")
	messages["projectReadFailed"] = fmt.Sprintf(projectReadFailed, "${path}", "${error}")
	texttest.Check(t, texttest.Read(t, "checks.ts", "checksTexts"), messages)
}

// TestSettingsGolden проверяет чтение и запись настроек, полные причины отказов,
// точные байты маркера и отсутствие записи при чтении или ошибке.
func TestSettingsGolden(t *testing.T) {
	for _, item := range golden.Load(t, "project-settings") {
		t.Run(item.Name, func(t *testing.T) {
			project := item.CopyProject(t)
			var expected struct {
				Error         golden.Problems `json:"error"`
				Result        json.RawMessage `json:"result"`
				FileUnchanged bool            `json:"fileUnchanged"`
			}
			if err := json.Unmarshal(item.Expected(t), &expected); err != nil {
				t.Fatal(err)
			}
			if expected.Error != nil || expected.FileUnchanged {
				golden.ExpectUnchanged(t, project)
			}
			var got Settings
			var err error
			if item.Call == "writeProjectSettings" {
				var input struct {
					Settings struct {
						AgentInstructions *string         `json:"agentInstructions"`
						Name              string          `json:"name"`
						AnimaticVideo     string          `json:"animaticVideo"`
						Generation        json.RawMessage `json:"generation"`
					} `json:"settings"`
					Unset [][]string `json:"unset"`
				}
				if err := json.Unmarshal(item.Read(t, "input.json"), &input); err != nil {
					t.Fatal(err)
				}
				got, err = WriteSettings(project, SettingsInput{
					AgentInstructions: input.Settings.AgentInstructions, Name: input.Settings.Name,
					AnimaticVideo: input.Settings.AnimaticVideo, Generation: input.Settings.Generation, Unset: input.Unset,
				})
			} else {
				got, err = ReadSettings(project)
			}
			if expected.Error != nil {
				messages := generationMessages()
				messages["emptyName"] = TextEmptyName
				messages["animaticFilenameInvalid"] = animaticInvalid
				messages["instructionsInvalid"] = instructionsInvalid
				marker := filepath.Join("plan", "project.json")
				messages["projectObjectRequired"] = fmt.Sprintf(projectObjectRequired, marker)
				messages["missingFile"] = fmt.Sprintf(projectReadFailed, marker, dynvalue.FsError("open", "", os.ErrNotExist))
				if item.Name == "read-broken" {
					_, cause := dynvalue.Parse(item.Read(t, "project/plan/project.json"))
					if cause == nil {
						t.Fatal("ожидался повреждённый маркер")
					}
					messages["invalidJSON"] = fmt.Sprintf(projectReadFailed, marker, cause)
				}
				expected.Error.AssertError(t, messages, err)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			golden.AssertValue(t, expected.Result, got, project)
			if !expected.FileUnchanged {
				item.AssertProjectMarker(t, project)
			}
		})
	}
}

// TestSettingsReadDoesNotWrite — просмотр настроек не меняет файл и время изменения.
func TestSettingsReadDoesNotWrite(t *testing.T) {
	project := t.TempDir()
	file := File(project)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"name":"Клип","generation":{"video":{"provider":"test"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(file)
	if _, err := ReadSettings(project); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(file)
	entries, _ := os.ReadDir(filepath.Dir(file))
	if !after.ModTime().Equal(info.ModTime()) || len(entries) != 1 {
		t.Fatal("чтение настроек записало файлы")
	}
}
