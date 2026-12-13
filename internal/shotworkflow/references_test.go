package shotworkflow

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/mediaadapters"
	"songframe/internal/toolrt"
)

// referencesProject — копия проекта эталонов и путь пустой попытки M02 после init; окно плана M02
// — 4 с, правило длительности проекта — строго больше окна.
func referencesProject(t *testing.T) (root, directory string) {
	t.Helper()
	base, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(t.TempDir(), "project")
	if err := os.CopyFS(root, os.DirFS(filepath.Join(base, "checks-base", "project"))); err != nil {
		t.Fatal(err)
	}
	directory = filepath.Join(root, "plan", "batches", "M02-attempt-01")
	if out := Run(root, []string{"init", "M02", "--dir", directory, "--mode", "shot"}); out.Code != 0 {
		t.Fatalf("init: %s%s", out.Stdout, out.Stderr)
	}
	return root, directory
}

// Видео по референсам: plan-keyframes --no-frames оставляет план опор пустым и записывает только
// длительность запроса; правило длительности проверяется, а промежуточные опоры, одна опора и
// план из опор с этим режимом несовместимы.
func TestPlanKeyframesNoFrames(t *testing.T) {
	root, directory := referencesProject(t)
	for _, tc := range []struct {
		seconds        int64
		extra          []string
		middles        []middle
		single, static bool
		reason         refusalReason
	}{
		{seconds: 4, reason: requestNotLonger},
		{seconds: 9, extra: []string{"--middle", "2:состояние"}, middles: []middle{{2, "состояние"}}, reason: conflictingFrameModes},
		{seconds: 9, extra: []string{"--single"}, single: true, reason: conflictingFrameModes},
		{seconds: 9, extra: []string{"--static"}, static: true, reason: conflictingFrameModes},
	} {
		seconds := toolrt.NewInt(tc.seconds)
		message := requireRefusal(t, tc.reason, nil, func() error {
			result, err := (&workflowTool{root: root}).planKeyframes(directory, seconds, tc.middles, tc.single, tc.static, true)
			if result != nil {
				t.Fatal("получен план опор")
			}
			return err
		}, root)
		args := append([]string{"plan-keyframes", "--dir", directory, "--request-seconds", seconds.String(), "--no-frames"}, tc.extra...)
		checkCommand(t, root, "", message, args...)
	}
	if out := Run(root, []string{"plan-keyframes", "--dir", directory, "--request-seconds", "9", "--no-frames"}); out.Code != 0 {
		t.Fatalf("план без опор: %+v", out)
	}
	data, err := load(directory)
	if err != nil {
		t.Fatal(err)
	}
	if items, ok := data.Value("keyframes").([]any); !ok || len(items) != 0 || data.Value("current_keyframe") != nil {
		t.Fatalf("опоры: %v", items)
	}
	timing, _ := data.Value("timing").(*toolrt.Dict)
	if toolrt.Str(timing.Value("request_seconds")) != "9" {
		t.Fatalf("request_seconds: %v", timing.Value("request_seconds"))
	}
}

// promptLimitProbe позволяет отличить ранний отказ по референсам от перехода
// к проверке длины видеопромпта. У подставного провайдера ограничения нет.
type promptLimitProbe struct{ calls int }

func (p *promptLimitProbe) PromptWarningChars() int {
	p.calls++
	return 0
}

// У попытки по референсам промпт утверждается, только когда приняты все референсы: пока список
// пуст или в нём есть непринятый, approve-prompt отказывает с перечнем.
func TestApprovePromptWaitsForReferences(t *testing.T) {
	root, directory := referencesProject(t)
	if out := Run(root, []string{"plan-keyframes", "--dir", directory, "--request-seconds", "9", "--no-frames"}); out.Code != 0 {
		t.Fatalf("plan-keyframes: %+v", out)
	}
	file, text := "video-prompt.txt", "Герой смотрит на воду [#R01].\n"
	path := filepath.Join(directory, file)
	if err := os.WriteFile(path, []byte(text), 0o664); err != nil {
		t.Fatal(err)
	}
	setReferences := func(approved ...bool) {
		t.Helper()
		data, err := load(directory)
		if err != nil {
			t.Fatal(err)
		}
		items := []any{}
		for index, flag := range approved {
			item := toolrt.NewDict()
			item.Set("id", "R"+twoDigits(index+1))
			item.Set("approved", flag)
			items = append(items, item)
		}
		data.Set("generation_method", "references")
		data.Set("references", items)
		if _, err := save(directory, data); err != nil {
			t.Fatal(err)
		}
	}
	digest, err := sha(path)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"approve-prompt", "--dir", directory, "--file", file}
	probe := &promptLimitProbe{}
	t.Cleanup(mediaadapters.Register("test", probe))
	ids := regexp.MustCompile(`R[0-9]+`)
	for _, tc := range []struct {
		flags   []bool
		reason  refusalReason
		waiting []string
	}{
		{nil, noReferences, nil},
		{[]bool{true, false}, unapprovedReferences, []string{"R02"}},
		{[]bool{false, true, false}, unapprovedReferences, []string{"R01", "R03"}},
	} {
		setReferences(tc.flags...)
		message := requireRefusal(t, tc.reason, tc.waiting, func() error {
			result, err := (&workflowTool{root: root}).approvePrompt(directory, &file)
			if result != nil {
				t.Fatal("получен утверждённый промпт")
			}
			return err
		}, root)
		checkCommand(t, root, "", message, args...)
		if probe.calls != 0 {
			t.Fatal("до принятия референсов запрошен предел промпта")
		}
		// В самом сообщении важны все непринятые ID в порядке плана, без принятых.
		if got := ids.FindAllString(message, -1); !slices.Equal(got, tc.waiting) {
			t.Fatalf("перечень референсов %v, нужны %v", got, tc.waiting)
		}
	}
	setReferences(true, true)
	if out := Run(root, args); out.Code != 0 {
		t.Fatalf("все приняты: %+v", out)
	}
	if probe.calls != 1 {
		t.Fatalf("после принятия референсов проверок предела: %d", probe.calls)
	}
	data, err := load(directory)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != text {
		t.Fatalf("изменён файл промпта: %v", err)
	}
	if prompt, _ := data.Value("prompt").(*toolrt.Dict); prompt == nil || prompt.Value("approved") != true || prompt.Value("path") != file ||
		data.Value("approved_prompt_sha256") != digest || data.Value("stage") != "prompt_review" || data.Value("request_dir") != nil {
		t.Fatalf("промпт: %v", data.Value("prompt"))
	}
}
