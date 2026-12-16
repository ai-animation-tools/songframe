package scenarioworkflow

import (
	"errors"
	"fmt"
	"slices"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
)

// proposalEdition — готовый результат одной итерации. Note породило эту
// редакцию из ParentID. JobID нужен для повторной проверки ответа при применении.
// Идущий запрос и неотправленный текст не входят в список готовых редакций.
type proposalEdition struct {
	ID, ParentID, JobID string
	Pass, Note          string
	After               Documents
}

// revisionInput добавляется к актуальным входам прохода. В нём только
// выбранное предложение и замечания его ветки, без остальных версий.
type revisionInput struct {
	// Снимок нужен сборщику. В JSON идут только поля предложения и замечания.
	basis         *proposalBasis
	Previous      *dynvalue.Object `json:"previous"`
	PreviousNotes []string         `json:"previousNotes"`
	Note          string           `json:"note"`
}

// revisionFor идёт от выбранной версии назад в порядке создания. При возврате
// и новой правке замечания из других веток не попадают в запрос.
func revisionFor(versions []proposalEdition, pass, selected, note string) (revisionInput, error) {
	if dynvalue.Trim(note) == "" {
		return revisionInput{}, errors.New("Введите замечание к предложению")
	}
	result := revisionInput{Note: note, PreviousNotes: []string{}}
	want := selected
	for i := len(versions) - 1; i >= 0; i-- {
		version := versions[i]
		if version.ID != want {
			continue
		}
		if want == "" || version.Pass != pass {
			break
		}
		if result.Previous == nil {
			previous, err := version.proposal()
			if err != nil {
				return revisionInput{}, err
			}
			result.Previous = previous
		}
		if version.ParentID == "" {
			slices.Reverse(result.PreviousNotes)
			return result, nil
		}
		result.PreviousNotes = append(result.PreviousNotes, version.Note)
		want = version.ParentID
	}
	return revisionInput{}, errors.New("Не найдена выбранная редакция или её исходное предложение")
}

// editionFields задаёт поля результата для доработки и для проверки прав
// ответа. Версия формата и пояснения относятся к оболочке ответа.
var editionFields = map[string][]string{
	"story":  {"logline", "outline"},
	"cast":   {"cast", "bindings"},
	"scenes": {"sequences", "visual_direction", "scenes"},
}

// checkEdition проверяет границы прав до содержательной проверки конкретного
// прохода. Присланный pass не может расширить права исходного задания.
func checkEdition(pass string, result *dynvalue.Object) error {
	fields, ok := editionFields[pass]
	if !ok {
		return fmt.Errorf("Проход %q не поддерживает доработку предложения", pass)
	}
	if result.Value("pass") != pass {
		return errors.New("Ответ относится к другому шагу сценария")
	}
	for _, key := range result.Keys() {
		if key != "pass" && !slices.Contains(fields, key) {
			return fmt.Errorf("Проход %q не может менять поле %q", pass, key)
		}
	}
	for _, key := range fields {
		if dynvalue.IsNullish(result.Value(key)) {
			return fmt.Errorf("В предложении %q отсутствует поле %q", pass, key)
		}
	}
	return nil
}

// proposal выделяет из проверенного результата редактируемую часть.
// Остальные документы, включая идею и предыдущие клипы, даёт основа задания.
func (v proposalEdition) proposal() (*dynvalue.Object, error) {
	result := dynvalue.NewObject()
	result.Set("pass", v.Pass)
	scenes := v.After.Scenes
	for _, key := range editionFields[v.Pass] {
		switch key {
		case "cast":
			result.Set(key, v.After.Cast)
		case "outline", "bindings":
			result.Set(key, dynvalue.GetPath(scenes, "story", key))
		default:
			result.Set(key, dynvalue.Get(scenes, key))
		}
	}
	if err := checkEdition(v.Pass, result); err != nil {
		return nil, err
	}
	return result, nil
}

// earlyDocuments восстанавливает предпросмотр из ответа и сохранённой
// основы. Временная шкала и утверждение результата здесь не требуются.
func earlyDocuments(value *dynvalue.Object, pass string, before Documents, fps float64) (Documents, error) {
	if err := checkEdition(pass, value); err != nil {
		return Documents{}, err
	}
	after := before
	var err error
	if pass == "story" {
		line, ok := value.Value("logline").(string)
		if !ok {
			return Documents{}, errors.New(textProposalInvalidDocument)
		}
		if err := checkStoryEdit(line, value.Value("outline")); err != nil {
			return Documents{}, err
		}
		after.Scenes, err = scenario.WithOutline(before.Scenes, line, value.Value("outline"), fps)
	} else {
		after.Cast, err = cast.Normalize(value.Value("cast"), cast.LoadDefaults())
		if err != nil {
			return Documents{}, err
		}
		after.Scenes, err = scenario.WithBindings(before.Scenes, value.Value("bindings"))
	}
	if err != nil {
		return Documents{}, err
	}
	after.Treatment = scenario.TreatmentOf(after.Scenes)
	return after, nil
}
