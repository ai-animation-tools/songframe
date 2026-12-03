package derivedworkflow

import (
	"testing"

	"songframe/internal/dynvalue"
)

// smooth допустим только у fit и только со значением true; без него рецепт прежний.
func TestCheckedRecipeSmooth(t *testing.T) {
	for text, valid := range map[string]bool{
		`{"mode":"fit","start_frame":0,"end_frame_exclusive":10,"smooth":true}`:    true,
		`{"mode":"fit","start_frame":0,"end_frame_exclusive":10}`:                  true,
		`{"mode":"fit","start_frame":0,"end_frame_exclusive":10,"smooth":false}`:   false,
		`{"mode":"fit","start_frame":0,"end_frame_exclusive":10,"smooth":1}`:       false,
		`{"mode":"repeat","start_frame":0,"end_frame_exclusive":10,"smooth":true}`: false,
		`{"mode":"trim","start_frame":0,"smooth":true}`:                            false,
	} {
		value, err := dynvalue.Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := CheckedRecipe(value); (err == nil) != valid {
			t.Errorf("%s: %v", text, err)
		}
	}
}
