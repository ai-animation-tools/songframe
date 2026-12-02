package shotworkflow

import "songframe/internal/toolrt"

// NoteApplies решает, уходит ли замечание пользователя к опоре noteFrame с охватом scope агенту
// при создании опоры frame. order — ID опор попытки в порядке workflow.json (keyframes).
//
// Своё замечание опоры действует всегда. Охват following («эта и следующие») действует на опору
// замечания и опоры после неё по порядку плана, но не на более ранние: возврат K01 на доработку не
// получает указание, данное к K02. Замечание без опоры (доработка всего набора кандидатов) с
// охватом following действует на все опоры. Опора замечания, которой нет в order, — только своя.
// Тот же отбор нужен заданию опор (productionworkflow) и подготовке приёмки (acceptshot).
func NoteApplies(noteFrame, scope, frame string, order []string) bool {
	if noteFrame != "" && noteFrame == frame {
		return true
	}
	if scope != "following" {
		return false
	}
	if noteFrame == "" {
		return true
	}
	noteIndex, frameIndex := -1, -1
	for index, id := range order {
		if id == noteFrame {
			noteIndex = index
		}
		if id == frame {
			frameIndex = index
		}
	}
	return noteIndex >= 0 && frameIndex >= 0 && noteIndex <= frameIndex
}

// isLastFrame — опора frame — последняя опора попытки (role last в keyframes workflow.json). После
// неё опор нет, поэтому её замечание записывается с охватом только этой опоры.
func isLastFrame(data *toolrt.Dict, frame any) bool {
	if frame == nil {
		return false
	}
	items, err := keyframes(data)
	if err != nil {
		return false
	}
	for _, entry := range items {
		keyframe, ok := entry.(*toolrt.Dict)
		if ok && toolrt.Equal(keyframe.Value("id"), frame) {
			return toolrt.Equal(keyframe.Value("role"), "last")
		}
	}
	return false
}
