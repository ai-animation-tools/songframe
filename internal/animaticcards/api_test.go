package animaticcards

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/toolrt"
)

// goldenInput — вход случая эталона по имени и корень его проекта.
func goldenInput(t *testing.T, name string) (*toolrt.Dict, string) {
	t.Helper()
	base, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range golden.ValueFile(t, "animatic-cards", "cases.json").([]any) {
		if entry := value.(*toolrt.Dict); entry.Value("name") == name {
			return entry, filepath.Join(base, "animatic-cards", "project")
		}
	}
	t.Fatalf("нет случая %s", name)
	return nil, ""
}

// decodeCardPNG проверяет формат и размер независимо от содержимого карточки.
func decodeCardPNG(t *testing.T, data []byte) image.Image {
	t.Helper()
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds() != image.Rect(0, 0, cardWidth, cardHeight) {
		t.Fatalf("размер %v", decoded.Bounds())
	}
	return decoded
}

// decodeCard дополнительно сверяет все пиксели PNG с ожидаемым холстом.
func decodeCard(t *testing.T, data []byte, want rgbImage) {
	t.Helper()
	if got := toRGB(decodeCardPNG(t, data)); !bytes.Equal(got.pix, want.pix) {
		t.Fatal("PNG не совпадает с холстом")
	}
}

// TestRenderCardAPI — публичный RenderCard кодирует тот же холст, что внутренний рендер.
func TestRenderCardAPI(t *testing.T) {
	entry, root := goldenInput(t, "basic")
	shot, project := entry.Value("shot").(*toolrt.Dict), entry.Value("project").(*toolrt.Dict)
	references := entry.Value("references").(*toolrt.Dict)
	data, err := RenderCard(shot, project, references, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	canvas, _, err := renderCard(shot, project, references, root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	decodeCard(t, data, canvas.img)
	if _, err := RenderCard(shot, toolrt.NewDict(), references, root, nil); !toolrt.Is(err, toolrt.KeyError) {
		t.Fatalf("без name — KeyError, получено %v", err)
	}
}

// TestRenderKeyframeCardAPI проверяет границы выдачи обоих PNG. При пустом
// списке отрисовка должна остановиться до первой вставки или подписи.
func TestRenderKeyframeCardAPI(t *testing.T) {
	entry, source := goldenInput(t, "keyframes-three")
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	before, err := golden.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	shot, project := entry.Value("shot").(*toolrt.Dict), entry.Value("project").(*toolrt.Dict)
	keyframes := []*toolrt.Dict{}
	for _, item := range entry.Value("keyframes").([]any) {
		keyframes = append(keyframes, item.(*toolrt.Dict))
	}
	for _, item := range []struct {
		name     string
		count    int
		withLast bool
		wantLast string
	}{
		{"одна опора", 1, true, ""},
		{"две опоры", 2, true, "K02.png"},
		{"три опоры", 3, true, "K03.png"},
		{"без последнего кадра", 3, false, ""},
	} {
		t.Run(item.name, func(t *testing.T) {
			card, last, err := RenderKeyframeCard(shot, project, keyframes[:item.count], root, item.withLast)
			if err != nil {
				t.Fatal(err)
			}
			decodeCardPNG(t, card)
			if item.wantLast == "" {
				if last != nil {
					t.Fatal("лишний PNG последней опоры")
				}
				return
			}
			want, err := fitCanvas(filepath.Join(root, "frames", item.wantLast), nil)
			if err != nil {
				t.Fatal(err)
			}
			decodeCard(t, last, want)
		})
	}
	t.Run("нет опор", func(t *testing.T) {
		for _, frames := range [][]*toolrt.Dict{nil, {}} {
			for _, withLast := range []bool{false, true} {
				card, last, err := RenderKeyframeCard(shot, project, frames, root, withLast)
				var failure *toolrt.Exception
				if !errors.As(err, &failure) || failure.Type != toolrt.ValueError || card != nil || last != nil {
					t.Errorf("nil=%t withLast=%t: ожидался ValueError без PNG, получено %#v, card=%t last=%t",
						frames == nil, withLast, err, card != nil, last != nil)
				}
			}
		}
	})
	t.Run("отказ до отрисовки", func(t *testing.T) {
		tr := &trace{}
		first, last, cause := renderKeyframeCard(shot, project, nil, root, true, tr)
		if first != nil || last != nil || len(tr.Texts) != 0 || len(tr.Pastes) != 0 {
			t.Fatal("начата отрисовка без опор")
		}
		// Формулировку фиксирует TestGoldenCards в случае keyframes-empty.
		// Здесь проверяем, что обёртка передаёт объяснение целиком.
		_, _, err := RenderKeyframeCard(shot, project, nil, root, true)
		if cause == nil || strings.TrimSpace(cause.Error()) == "" || err == nil || err.Error() != cause.Error() {
			t.Fatalf("причина у источника %v, в API %v", cause, err)
		}
	})
	if after, err := golden.TreeDigest(root); err != nil || after != before {
		t.Fatalf("файлы проекта после отрисовки не совпали с исходными: %v", err)
	}
}

// TestFormatG — формат «g» и ошибки formatG на краевых значениях.
func TestFormatG(t *testing.T) {
	big, _ := toolrt.ParseInt("1" + string(bytes.Repeat([]byte("0"), 400)))
	for _, item := range []struct {
		value any
		want  string
		kind  string
	}{
		{0.0, "0", ""}, {math.Copysign(0, -1), "-0", ""}, {2.5, "2.5", ""}, {toolrt.NewInt(5), "5", ""}, {true, "1", ""},
		{1234567.0, "1.23457e+06", ""}, {100000.0, "100000", ""}, {0.0001, "0.0001", ""}, {1e-05, "1e-05", ""},
		{1e16, "1e+16", ""}, {"0", "", toolrt.ValueError}, {nil, "", toolrt.TypeError}, {big, "", toolrt.OverflowError},
	} {
		got, err := formatG(item.value)
		if item.kind != "" {
			if !toolrt.Is(err, item.kind) {
				t.Errorf("formatG(%s): ошибка %v, ожидалась %s", toolrt.Repr(item.value), err, item.kind)
			}
			continue
		}
		if err != nil || got != item.want {
			t.Errorf("formatG(%s) = %q, %v; ожидалось %q", toolrt.Repr(item.value), got, err, item.want)
		}
	}
}

// TestToUpper — прописные с безусловными правилами SpecialCasing.
func TestToUpper(t *testing.T) {
	for text, want := range map[string]string{"ёлка": "ЁЛКА", "straße": "STRASSE", "ﬁlm": "FILM", "ᾳ": "ΑΙ", "Огород M03": "ОГОРОД M03"} {
		if got := toUpper(text); got != want {
			t.Errorf("upper(%q) = %q, ожидалось %q", text, got, want)
		}
	}
}

// TestCardParticipants проверяет текст, основное изображение и миниатюры
// при неполном наборе видов и отдельном назначении объекта вне кадра.
func TestCardParticipants(t *testing.T) {
	entry, root := goldenInput(t, "basic")
	shot, project := entry.Value("shot").(*toolrt.Dict), entry.Value("project").(*toolrt.Dict)
	files := entry.Value("references").(*toolrt.Dict)
	cast := files.Clone()
	person := toolrt.NewDict()
	person.Set("name", "Лев")
	cast.Set("lev", person)
	for _, tc := range []struct {
		name, primary string
		refs          []any
		label         string
		main, thumb   int
	}{
		{"нет участников", "", []any{}, "Без участников", 0, 0},
		{"главный объект вне кадра", "wide", []any{}, "Без участников", 0, 0},
		{"главный объект без вида", "lev", []any{"lev", "wide"}, "Лев, Широкий", 0, 1},
		{"нет главного объекта", "", []any{"wide", "lev"}, "Широкий, Лев", 0, 1},
		{"второй участник без вида", "wide", []any{"wide", "lev", "tall"}, "Без изображения • Лев", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shot.Set("refs", tc.refs)
			shot.Value("card").(*toolrt.Dict).Set("primary_reference", tc.primary)
			var tr trace
			_, result, err := renderCard(shot, project, files, root, cast, &tr)
			if err != nil {
				t.Fatal(err)
			}
			var labels []string
			for _, box := range tr.Texts {
				labels = append(labels, box.Text)
			}
			for _, want := range []string{tc.label, shot.Value("action").(string), shot.Value("camera").(string), shot.Value("duration").(string) + " с"} {
				if !strings.Contains(strings.Join(labels, "\n"), want) {
					t.Fatalf("нет %q в %v", want, labels)
				}
			}
			main, thumbs := 0, 0
			for _, image := range tr.Pastes {
				if image.Y >= 582 {
					thumbs++
				} else {
					main++
				}
			}
			if (result.PrimaryImage != nil) != (tc.main == 1) || main != tc.main || thumbs != tc.thumb {
				t.Fatalf("основных %d, миниатюр %d", main, thumbs)
			}
		})
	}
}
