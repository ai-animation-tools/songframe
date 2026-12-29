package productionworkflow

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
)

// shotFramesProject — проект с реестром scenes и принятыми планами accepted (video.mp4 и
// manifest.json в assets/shots).
func shotFramesProject(t *testing.T, scenes string, accepted ...string) string {
	t.Helper()
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, "plan"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "plan", "scenes.json"), []byte(`{"fps":30,"scenes":[`+scenes+`]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, shot := range accepted {
		folder := filepath.Join(project, "assets", "shots", shot)
		if err := os.MkdirAll(folder, 0o777); err != nil {
			t.Fatal(err)
		}
		data := []byte("монтаж " + shot)
		if err := os.WriteFile(filepath.Join(folder, "video.mp4"), data, 0600); err != nil {
			t.Fatal(err)
		}
		manifest := `{"schema_version":1,"shot":"` + shot + `","accepted_edit":{"video":{"path":"video.mp4","sha256":"` + digestHex(data) + `"}}}`
		if err := os.WriteFile(filepath.Join(folder, "manifest.json"), []byte(manifest), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return project
}

// TestShotFramesRules — кандидаты кадров: предшественник state_from по фазе, более ранние планы
// из continuity (ссылки вперёд и сам план не берутся), непринятые — в missing, без повторов.
func TestShotFramesRules(t *testing.T) {
	scenes := `{"id":"M01","start_frame":0,"continuity":"Начало."},` +
		`{"id":"M02","start_frame":100,"continuity":"Как в M01."},` +
		`{"id":"M03","start_frame":200,"state_from":null,"continuity":"Жёсткая склейка после M02; в M05 продолжится; M030 не план."},` +
		`{"id":"M04","start_frame":300,"state_from":{"scene":"M01","phase":"before"},"continuity":"Планировка как в M01 и M03, сам M04."},` +
		`{"id":"M05","start_frame":400,"state_from":{"scene":"M02","phase":"same"},"continuity":"Повтор M02."}`
	project := shotFramesProject(t, scenes, "M01", "M02", "M05")
	cases := map[string]struct {
		frames  []ShotFrame
		missing []string
	}{
		// Без state_from — предыдущий план реестра; M01 назван ещё и в тексте.
		"M02": {[]ShotFrame{{"M01", "last", "state_from"}, {"M01", "first", "continuity"}}, []string{}},
		// state_from: null — предшественника нет; упоминание M02 раньше, M05 — ссылка вперёд.
		"M03": {[]ShotFrame{{"M02", "first", "continuity"}, {"M02", "last", "continuity"}}, []string{}},
		// before — первый кадр источника; M03 не принят.
		"M04": {[]ShotFrame{{"M01", "first", "state_from"}, {"M01", "last", "continuity"}}, []string{"M03"}},
		// same — оба кадра источника, повторное упоминание их не дублирует.
		"M05": {[]ShotFrame{{"M02", "first", "state_from"}, {"M02", "last", "state_from"}}, []string{}},
		"M01": {[]ShotFrame{}, []string{}},
	}
	for shot, want := range cases {
		set, err := shotFrames(project, shot)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(set.Frames, want.frames) || !reflect.DeepEqual(set.Missing, want.missing) || len(set.Dropped) != 0 {
			t.Errorf("%s: кадры %v, нет %v, сверх предела %v; ожидалось %v, %v", shot, set.Frames, set.Missing, set.Dropped, want.frames, want.missing)
		}
	}
}

// TestShotFramesLimit — не больше shotFramesLimit референсов, предшественник первым; кадры сверх предела
// не теряются молча: они в Dropped по порядку упоминания, без повторов, и в ключе dropped задания.
func TestShotFramesLimit(t *testing.T) {
	scenes := `{"id":"M01","start_frame":0},{"id":"M02","start_frame":10},{"id":"M03","start_frame":20},{"id":"M04","start_frame":30},` +
		`{"id":"M05","start_frame":40,"continuity":"M01, M02, M03 и M04; снова M03."}`
	project := shotFramesProject(t, scenes, "M01", "M02", "M03", "M04")
	set, err := shotFrames(project, "M05")
	if err != nil {
		t.Fatal(err)
	}
	want := []ShotFrame{
		{"M04", "last", "state_from"}, {"M01", "first", "continuity"}, {"M01", "last", "continuity"},
		{"M02", "first", "continuity"}, {"M02", "last", "continuity"}, {"M03", "first", "continuity"},
	}
	if !reflect.DeepEqual(set.Frames, want) {
		t.Fatalf("кадры %v", set.Frames)
	}
	// M04 last уже передан предшественником: сверх предела только его первый кадр и последний M03.
	dropped := []ShotFrame{{"M03", "last", "continuity"}, {"M04", "first", "continuity"}}
	if !reflect.DeepEqual(set.Dropped, dropped) {
		t.Fatalf("сверх предела %v", set.Dropped)
	}
	w := New(Options{ProbeVideo: fakeShotProbe, ExtractFrame: fakeExtractFrame})
	images, entries, problem := w.relatedAttachments(t.Context(), t.TempDir(), nil, project, filepath.Join(project, "attempt"), set)
	if len(images) != 9 || problem != "" {
		t.Fatalf("четыре фазы и пять соседних кадров: %v %s", images, problem)
	}
	var paths []string
	for _, item := range entries.Items {
		if path, ok := dynvalue.Get(item, "path").(string); ok {
			paths = append(paths, path)
		}
	}
	for i, frame := range want {
		if len(paths) != 6 || paths[i] != frame.path(project, filepath.Join(project, "attempt")) {
			t.Fatalf("изменились разрешённые кадры %v", paths)
		}
	}
	tree := shotFramesTree(set, entries, problem)
	items, _ := dynvalue.AsArray(tree.Value("dropped"))
	if len(items) != 2 || dynvalue.Get(items[0], "shot") != "M03" || dynvalue.Get(items[0], "position") != "last" || dynvalue.Get(items[1], "reason") != "continuity" {
		t.Fatalf("dropped в задании: %s", dynvalue.Stringify(tree))
	}
	// Без лишних кадров ключа нет: задание описания не меняется.
	set.Dropped = []ShotFrame{}
	if tree := shotFramesTree(set, entries, problem); tree.Has("dropped") {
		t.Fatalf("dropped без лишних кадров: %s", dynvalue.Stringify(tree))
	}
}

// TestShotFrameReference — опора своего описания M02 называет последний кадр принятого M01:
// путь разрешён только описанию, кадр извлекается в пакет при применении, а задание опор
// подписывает его кадром плана, а не сущностью кастинга.
func TestShotFrameReference(t *testing.T) {
	run := ownRun(t)
	ctx := context.Background()
	c, err := ReadContext(run.project, "M02", "")
	if err != nil {
		t.Fatal(err)
	}
	seconds := math.Floor(c.Window) + 1
	frames := ownFrames(2, seconds)
	target := "plan/batches/M02-attempt-01"
	frames[0].ReferencePaths = []string{target + "/continuity/M01-last.png"}
	view, err := run.workflow.SaveOwn(ctx, OwnInput{Project: run.project, Shot: "M02", Stage: "description",
		Description: "Продолжение вечера.", RequestSeconds: seconds, Keyframes: frames})
	if err != nil {
		t.Fatal(err)
	}
	if view.PackageDir == nil || !strings.HasSuffix(filepath.ToSlash(*view.PackageDir), target) {
		t.Fatalf("пакет %v", view.PackageDir)
	}
	data, err := os.ReadFile(filepath.Join(run.project, filepath.FromSlash(target), "continuity", "M01-last.png"))
	if err != nil || string(data) != "M01:last:0" {
		t.Fatalf("кадр в пакете: %q %v", data, err)
	}
	// Вне задания описания кадры других планов не входят в разрешённые пути: видео их не получает.
	c, err = ReadContext(run.project, "M02", target)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range c.AllowedPaths {
		if strings.Contains(path, "/continuity/") {
			t.Fatalf("кадр другого плана разрешён не только описанию: %s", path)
		}
	}
	entities := addShotFrameEntities(c, map[string]mediaapi.ReferenceEntity{})
	want := mediaapi.ReferenceEntity{ID: "M01", Name: "Последний кадр плана M01", Kind: shotFrameKind}
	if got := entities[target+"/continuity/M01-last.png"]; got != want {
		t.Fatalf("подпись %+v", got)
	}
}

// TestMotionAttachments проверяет оба этапа. Просмотр начала и промежуточных
// фаз не должен расширять список доступных для опор кадров.
func TestMotionAttachments(t *testing.T) {
	motion := []string{"first", "2.00", "4.00", "last"}
	for _, tc := range []struct {
		name, relation      string
		description, prompt []string
	}{
		{"previous", "", motion, motion},
		{"after", `,"state_from":{"scene":"M01","phase":"after"}`, motion, motion},
		{"before", `,"state_from":{"scene":"M01","phase":"before"}`, []string{"first"}, nil},
		{"same", `,"state_from":{"scene":"M01","phase":"same"}`, []string{"first", "last"}, []string{"last"}},
		{"cut", `,"state_from":null,"continuity":"Как в M01."`, []string{"first", "last"}, nil},
		{"missing", `,"state_from":"M03"`, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := shotFramesProject(t, `{"id":"M01","start_frame":0},{"id":"M02","start_frame":100`+tc.relation+`},{"id":"M03","start_frame":200}`, "M01")
			set, err := shotFrames(project, "M02")
			if err != nil {
				t.Fatal(err)
			}
			w := New(Options{ProbeVideo: func(context.Context, string) (EditProbe, error) {
				if len(tc.description) != 4 {
					t.Fatal("лишний запрос длительности")
				}
				return EditProbe{Seconds: 6}, nil
			}, ExtractFrame: fakeExtractFrame})
			for target, want := range map[string][]string{filepath.Join(project, "attempt"): tc.description, "": tc.prompt} {
				images, entries, problem := w.relatedAttachments(t.Context(), t.TempDir(), nil, project, target, set)
				if problem != "" || len(images) != len(want) || len(entries.Items) != len(want) {
					t.Fatalf("кадры %v, ожидались %v, %s", images, want, problem)
				}
				for i, seek := range want {
					data, err := os.ReadFile(images[i])
					entry := entries.Items[i]
					if err != nil || string(data) != "M01:"+seek+":960" || dynvalue.Get(entry, "attached") != true {
						t.Fatalf("кадр %d: %s, %v", i, data, err)
					}
					if target != "" && len(want) == 4 {
						if seek == "last" {
							if dynvalue.Get(entry, "path") != "attempt/continuity/M01-last.png" {
								t.Fatal("утрачен референс стыка")
							}
						} else if dynvalue.Get(entry, "reason") != "motion" || dynvalue.Get(entry, "path") != dynvalue.Undefined {
							t.Fatal("лишний референс движения")
						}
					}
				}
			}
		})
	}
}

// TestMotionPartial проверяет доступность стыка при отказе чтения длительности
// и при потере одной из фаз. Остальные подписи сохраняют порядок файлов.
func TestMotionPartial(t *testing.T) {
	project := shotFramesProject(t, `{"id":"M01","start_frame":0},{"id":"M02","start_frame":100}`, "M01")
	set, err := shotFrames(project, "M02")
	if err != nil {
		t.Fatal(err)
	}
	for _, broken := range []string{"probe", "2.00"} {
		w := New(Options{ProbeVideo: func(context.Context, string) (EditProbe, error) {
			if broken == "probe" {
				return EditProbe{}, errors.New("нет длительности")
			}
			return EditProbe{Seconds: 6}, nil
		}, ExtractFrame: func(ctx context.Context, video, seek, target string, side int) error {
			if seek == broken {
				return errors.New("нет кадра")
			}
			return fakeExtractFrame(ctx, video, seek, target, side)
		}})
		images, entries, problem := w.relatedAttachments(t.Context(), t.TempDir(), nil, project, "", set)
		want := []string{"M01-first.jpg", "M01-last.jpg"}
		if broken == "2.00" {
			want = []string{"M01-first.jpg", "M01-4.00.jpg", "M01-last.jpg"}
			if len(entries.Items) != 4 || dynvalue.Get(entries.Items[1], "attached") != false {
				t.Fatal("нет отметки о пропуске")
			}
		}
		for i := range images {
			images[i] = filepath.Base(images[i])
		}
		if !reflect.DeepEqual(images, want) || problem == "" {
			t.Fatalf("%s: %v, %s", broken, images, problem)
		}
	}
}
