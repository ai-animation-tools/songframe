package cast

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/texttest"
)

// fixedNow — фиксированное время updated_at, записанное в эталонах.
var fixedNow = time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)

// castMessages связывает общие для просмотра и записи проблемы с шаблонами кастинга.
func castMessages() map[string]string {
	return map[string]string{
		"fileDamaged":            textFileDamaged,
		"structureRequired":      TextStructureRequired,
		"descriptionFromSources": textDescriptionFromSources([]string{"${ids}"}),
		"referencesMissing":      textReferencesMissing([]string{"${ids}"}),
		"entityCodeInvalid":      textEntityCodeInvalid("${label}"),
		"imagePathInvalid":       textImagePathInvalid("${label}", "${image}"),
		"propertyCodeInvalid":    textPropertyCodeInvalid("${label}", "${property}"),
		"propertyEmpty":          textPropertyEmpty("${label}", "${property}"),
		"entityCodeDuplicate":    textEntityCodeDuplicate("${id}"),
		"entityKindInvalid":      textEntityKindInvalid("${label}"),
		"entityNameMissing":      textEntityNameMissing("${id}"),
		"worldMustBeUnique":      textWorldMustBeUnique,
	}
}

// TestViewMatchesGolden сверяет проекцию, проблемы кастинга и отказ при непригодной описи.
func TestViewMatchesGolden(t *testing.T) {
	messages := castMessages()
	for _, item := range golden.Load(t, "cast-view") {
		t.Run(item.Name, func(t *testing.T) {
			path := item.ReadOnlyProject(t)
			var want struct {
				Throws *string `json:"throws"`
			}
			if err := json.Unmarshal(item.Expected(t), &want); err != nil {
				t.Fatal(err)
			}
			view, err := ViewProject(path)
			if want.Throws != nil {
				golden.AssertTypeError(t, *want.Throws, err)
				if !reflect.DeepEqual(view, View{}) {
					t.Fatalf("при отказе вернулась часть кастинга: %+v", view)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			item.AssertView(t, messages, view, path)
		})
	}
}

// TestViewTextsMatchFrontend сверяет роли двух подстановок. В эталоне имя свойства
// записано как property, потому что key уже занят ключом самого сообщения.
func TestViewTextsMatchFrontend(t *testing.T) {
	texttest.Check(t, texttest.Read(t, "cast.ts", "castTexts.main"), map[string]string{
		"imagePathInvalid":    textImagePathInvalid("${label}", "${image}"),
		"propertyCodeInvalid": textPropertyCodeInvalid("${label}", "${key}"),
		"propertyEmpty":       textPropertyEmpty("${label}", "${key}"),
		"propertyDuplicate":   textPropertyDuplicate("${key}", "${kind}"),
	})
}

// TestWriteMatchesGolden сверяет создание, запись и повтор, включая опись и карту сценария.
func TestWriteMatchesGolden(t *testing.T) {
	messages := castMessages()
	messages["initDamaged"] = textInitDamaged
	messages["manifestMissing"] = textManifestMissing
	messages["imageMissing"] = TextImageMissing("${name}", "${image}")
	messages["entityStructureInvalid"] = textEntityStructureInvalid
	messages["propertiesInvalid"] = textPropertiesInvalid
	messages["propertyDuplicate"] = textPropertyDuplicate("${property}", "${kind}")
	previous := now
	now = func() time.Time { return fixedNow }
	defer func() { now = previous }()
	for _, item := range golden.Load(t, "cast-write") {
		t.Run(item.Name, func(t *testing.T) {
			project := item.CopyProject(t)
			var input any
			if item.Call == "writeCast" {
				parsed, err := dynvalue.Parse(item.Read(t, "cast-input.json"))
				if err != nil {
					t.Fatal(err)
				}
				input = parsed
			}
			run := func(value any) (*dynvalue.Object, error) {
				if item.Call == "initCast" {
					return Init(project)
				}
				return Save(project, value)
			}
			item.AssertWrite(t, project, item.WriteExpectation(t), messages, input, run)
		})
	}
}

func assertSameTree(t *testing.T, before, after map[string][]byte) {
	t.Helper()
	golden.AssertFiles(t, nil, golden.Changes(before, after))
}
