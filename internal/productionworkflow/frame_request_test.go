package productionworkflow

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediaproviders"
	"songframe/internal/mediatest"
	"songframe/internal/providers"
)

// Платный запрос опоры получает утверждённые опоры пакета входами после референсов описания, а
// промпт называет их слоты. Сокращать набор ради модели нельзя.
func TestFrameImageRequestApprovedFrames(t *testing.T) {
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Тестовый сервис", Kinds: []string{mediaproviders.Image}, Paid: true, DefaultImageOutputs: 1}))
	project := t.TempDir()
	write := func(rel string) string {
		path := filepath.Join(project, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, mediatest.BuiltinPNG, 0o666); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("source/heroes/boat.png")
	k01 := write("plan/batches/M01-attempt-01/frames/K01.png")
	k02 := write("plan/batches/M01-attempt-01/frames/K02.png")
	paid := providers.Paid{ID: "test", Rules: mediaapi.RequestRules{Image: mediaapi.ImageRules{
		Command: func(references int) string {
			if references == 0 {
				return "text_to_image"
			}
			return "image_to_image"
		},
		ReferenceSlot: func(index int) string { return fmt.Sprintf("image_%d", index+1) },
	}}}
	model := func(command, slots string) mediaapi.Model {
		return mediaapi.Model{ID: "test-image", Command: command, Arguments: json.RawMessage(`{}`), Slots: json.RawMessage(slots), Limits: json.RawMessage(`{}`)}
	}
	// Модель принимает не больше двух входов изображений.
	caps := mediaapi.Capabilities{Provider: "test", Kind: mediaproviders.Image, Available: true, Models: []mediaapi.Model{
		model("text_to_image", `{}`),
		model("image_to_image", `{"image_1":{"required":true},"image_2":{"required":false}}`),
	}}
	settings, _ := dynvalue.Parse([]byte(`{"provider":"test"}`))
	draft := func(references []string, approved ...string) (providers.PaidInput, error) {
		frames := []mediaapi.ApprovedFrame{}
		for index, path := range approved {
			frames = append(frames, mediaapi.ApprovedFrame{ID: fmt.Sprintf("K%02d", index+1), Role: "first", Path: path})
		}
		input := mediaapi.ImagesInput{Project: project, Shot: "M01", PackageDir: filepath.Join(project, "plan", "batches", "M01-attempt-01"),
			Frames: []mediaapi.FramePrompt{{ID: "K03", Role: "last", Prompt: "Лодка у пристани", ReferencePaths: references}}, ApprovedFrames: &frames}
		return frameImageRequest(paid, input, settings, caps, func(string) bool { return true })
	}
	request := func(references []string, approved ...string) providers.PaidInput {
		t.Helper()
		result, err := draft(references, approved...)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	slots := func(input providers.PaidInput) string {
		items := []string{}
		for _, item := range input.Inputs {
			items = append(items, item.Slot+"="+filepath.Base(item.Path))
		}
		return strings.Join(items, " ")
	}

	both := request(nil, k01, k02)
	if got := slots(both); got != "image_1=K01.png image_2=K02.png" || both.Command != "image_to_image" {
		t.Fatalf("две опоры без референсов: %s %s", both.Command, got)
	}
	if !strings.HasSuffix(both.Prompt, "\n\nСогласованность: image_1, image_2 — уже утверждённые опоры этого плана; сохрани с них внешность героев, одежду, свет и расстановку.") {
		t.Fatalf("промпт: %q", both.Prompt)
	}
	refs := []string{"source/heroes/boat.png"}
	mixed := request(refs, k01)
	if got := slots(mixed); got != "image_1=boat.png image_2=K01.png" {
		t.Fatalf("порядок входов: %s", got)
	}
	if !strings.HasSuffix(mixed.Prompt, "\n\nСогласованность: image_2 — уже утверждённая опора этого плана; сохрани с неё внешность героев, одежду, свет и расстановку.") {
		t.Fatalf("промпт: %q", mixed.Prompt)
	}
	// Без картинок нужна команда генерации по тексту.
	plain := request(nil)
	if plain.Command != "text_to_image" || len(plain.Inputs) != 0 || plain.Prompt != "Лодка у пристани" {
		t.Fatalf("первая опора: %s %s %q", plain.Command, slots(plain), plain.Prompt)
	}
	if _, err := draft(refs, k01, k02); err == nil || err.Error() != textFrameInputsExceeded("", 3) {
		t.Fatalf("три картинки при двух местах: %v", err)
	}
	wide := model("image_to_image", `{"image_1":{},"image_2":{},"image_3":{}}`)
	wide.ID = "wide"
	caps.Models = append(caps.Models, wide)
	full := request(refs, k01, k02)
	if full.Model != "wide" || slots(full) != "image_1=boat.png image_2=K01.png image_3=K02.png" {
		t.Fatalf("автоматический подбор: %s %s", full.Model, slots(full))
	}
	settings, _ = dynvalue.Parse([]byte(`{"provider":"test","model":"test-image"}`))
	if _, err := draft(refs, k01, k02); err == nil || err.Error() != textFrameInputsExceeded("test-image", 3) {
		t.Fatalf("нельзя подменить выбранную модель на wide: %v", err)
	}
	settings, _ = dynvalue.Parse([]byte(`{"provider":"test","model":"wide"}`))
	if got := request(refs); got.Model != "wide" || slots(got) != "image_1=boat.png" {
		t.Fatalf("выбрана вторая совместимая модель: %s %s", got.Model, slots(got))
	}
	if _, err := draft(nil); err == nil || err.Error() != textFrameModelMissing("wide", false) {
		t.Fatalf("модель только для картинок при пустом входе: %v", err)
	}
	settings, _ = dynvalue.Parse([]byte(`{"provider":"test"}`))
	caps.Models = caps.Models[:1]
	if _, err := draft(nil, k01); err == nil || err.Error() != textFrameModelMissing("", true) {
		t.Fatalf("при наличии K01 генерация только по тексту недопустима: %v", err)
	}
	caps.Problems = []string{"image_to_image: нет ответа"}
	if _, err := draft(nil, k01); err == nil || !strings.Contains(err.Error(), "нет ответа") {
		t.Fatalf("неполный каталог: %v", err)
	}
}

// У K02 нет референсов в описании, но есть утверждённая K01. Модель из настроек
// объявлена только для текста. Даже при наличии другой модели заменять её нельзя.
func TestFrameImageModelRefusal(t *testing.T) {
	const text = `{"command":"text_to_image","models":{"test-image":{"arguments":{"resolution":{},"aspect_ratio":{}},"slots":{},"limits":{}}}}`
	const pictures = `{"command":"image_to_image","models":{"other":{"arguments":{"resolution":{},"aspect_ratio":{}},"slots":{"image_1":{"required":true}},"limits":{}}}}`
	for _, tc := range []struct{ name, reports string }{
		{"alternative", text + "," + pictures},
		{"text-only", text},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := framesScenario(t, "paid-options", 18)
			config := json.RawMessage(`{"reports":{"image":[` + tc.reports + `]}}`)
			if _, err := run.execute(t, framesStep{Op: "service", Config: config}); err != nil {
				t.Fatal(err)
			}
			before := treeBytes(t, run.project)
			service := mediatest.Service{Dir: run.service}
			start := len(service.Calls(""))
			dir := filepath.Join(run.project, "plan", "batches", "M01-attempt-01")
			_, err := run.workflow.GenerateFrames(t.Context(), run.project, "M01", dir)
			if err == nil || !strings.Contains(err.Error(), "test-image") || !strings.Contains(err.Error(), "не принимает") || !strings.Contains(err.Error(), "Автоматически по задаче") {
				t.Errorf("ожидалась причина отказа и способ сменить модель, получено %v", err)
			}
			if !reflect.DeepEqual(treeBytes(t, run.project), before) {
				request, _ := dynvalue.ReadJSONFile(filepath.Join(dir, "image-K02-2", "request.json"))
				t.Errorf("проект изменён, команда %v, модель %v", dynvalue.Get(request, "command"), dynvalue.Get(request, "model"))
			}
			if calls := service.Calls("")[start:]; len(calls) != 1 || calls[0].Value("action") != "capabilities" {
				t.Errorf("допустимо только чтение каталога, получено %v", calls)
			}
		})
	}
}
