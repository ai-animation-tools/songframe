package production

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaadapters"
)

// cardEnv — комплект плана M01 с файлами inputs и video.mp4 (если video не пуст) во временном
// проекте; каталог состояния приложения подменён временной папкой. Возвращает проект, папку
// комплекта и манифест.
func cardEnv(t *testing.T, kind string, inputs []map[string]any, videoSHA string) (string, string, any) {
	t.Helper()
	state := t.TempDir()
	saved := mediaadapters.StateDir
	mediaadapters.StateDir = func() (string, error) { return state, nil }
	t.Cleanup(func() { mediaadapters.StateDir = saved })
	project := t.TempDir()
	dir := filepath.Join(project, "assets", "shots", "M01")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	list := []any{}
	for _, input := range inputs {
		if err := os.WriteFile(filepath.Join(dir, input["path"].(string)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		list = append(list, input)
	}
	manifest := map[string]any{"generation": map[string]any{"inputs": list}}
	if kind != "" {
		manifest["kind"] = kind
	}
	if videoSHA != "" {
		if err := os.WriteFile(filepath.Join(dir, "video.mp4"), []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
		manifest["accepted_edit"] = map[string]any{"video": map[string]any{"path": "video.mp4", "sha256": videoSHA}}
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := dynvalue.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return project, dir, parsed
}

func input(path, slot, role, sha string) map[string]any {
	item := map[string]any{"path": path, "role": role, "sha256": sha}
	if slot != "" {
		item["slot"] = slot
	}
	return item
}

// stubExtract подменяет извлечение кадра: пишет файл и считает вызовы; fail — ошибка вместо файла.
func stubExtract(t *testing.T, fail bool) *int {
	t.Helper()
	calls := 0
	saved := extractCardFrame
	extractCardFrame = func(_ context.Context, _, target string, _ int) error {
		calls++
		if fail {
			return errors.New("нет FFmpeg")
		}
		return os.WriteFile(target, []byte("jpeg"), 0o644)
	}
	t.Cleanup(func() { extractCardFrame = saved })
	return &calls
}

// shaA и shaB — произвольные sha256 в шестнадцатеричной записи.
var (
	shaA = strings.Repeat("a", 64)
	shaB = strings.Repeat("b", 64)
	shaC = strings.Repeat("c", 64)
)

// TestCardFrameSupportChoice — опора выбирается по слоту, роли или виду комплекта; first_image
// предпочтительнее; референсы, места и исходное видео картинкой не становятся.
func TestCardFrameSupportChoice(t *testing.T) {
	calls := stubExtract(t, false)
	cases := []struct {
		name   string
		kind   string
		inputs []map[string]any
		want   string
	}{
		{"first и tail", "", []map[string]any{input("tail.png", "tail_image", "Последний кадр", shaB), input("first.png", "first_image", "Первый кадр", shaA)}, "first.png"},
		{"слот image с ролью кадра", "", []map[string]any{input("a.png", "image", "Первый кадр", shaA)}, "a.png"},
		{"промежуточный кадр", "", []map[string]any{input("m.png", "keyframe_1", "Промежуточный кадр", shaA)}, "m.png"},
		{"референс после опоры", "", []map[string]any{input("r.png", "image", "Референс", shaB), input("a.png", "image", "Первый кадр", shaA)}, "a.png"},
		{"сборка из опор без слотов", "static_video", []map[string]any{input("state-01.png", "", "Базовая опора", shaA), input("state-02.png", "", "Состояние 2", shaB)}, "state-01.png"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			project, dir, manifest := cardEnv(t, c.kind, c.inputs, shaC)
			card, ok := CardFrameFor(project, dir, manifest)
			if !ok || card.Path != filepath.Join(dir, c.want) {
				t.Fatalf("картинка %q (%v), ждали %q", card.Path, ok, c.want)
			}
			if card.Version == "" || card.Version == shaC {
				t.Fatalf("версия опоры %q: ждали sha256 входа", card.Version)
			}
		})
	}
	if *calls != 0 {
		t.Fatalf("FFmpeg вызван %d раз при наличии опор", *calls)
	}
}

// TestCardFrameVideoFrame — без опор берётся первый кадр видео из кэша состояния; повторное
// чтение кэш не пересоздаёт, у видео без референса-картинки та же логика.
func TestCardFrameVideoFrame(t *testing.T) {
	calls := stubExtract(t, false)
	for name, inputs := range map[string][]map[string]any{
		"без входов":       nil,
		"исходное видео":   {input("src.mp4", "video", "Исходное видео правки", shaB)},
		"референс и место": {input("r.png", "image", "Референс", shaB), input("p.png", "image_1", "Место: Двор", shaA)},
	} {
		t.Run(name, func(t *testing.T) {
			*calls = 0
			project, dir, manifest := cardEnv(t, "", inputs, shaC)
			state, _ := mediaadapters.StateDir()
			want := filepath.Join(state, "card-frames", shaC+".jpg")
			if err := os.MkdirAll(filepath.Dir(want), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(want, []byte("готовый кадр"), 0o644); err != nil {
				t.Fatal(err)
			}
			card, ok := CardFrameFor(project, dir, manifest)
			if !ok || card.Path != want || card.Version != shaC {
				t.Fatalf("картинка %+v (%v), ждали %q с версией %q", card, ok, want, shaC)
			}
			if _, ok := CardFrameFor(project, dir, manifest); !ok || *calls != 0 {
				t.Fatalf("повторное чтение: вызовов FFmpeg %d, ждали 0", *calls)
			}
			if matches, _ := filepath.Glob(filepath.Join(state, "card-frames", ".frame-*")); len(matches) != 0 {
				t.Fatalf("остались временные файлы: %v", matches)
			}
			if entries, _ := os.ReadDir(project); len(entries) != 1 {
				t.Fatal("проект изменён")
			}
		})
	}
}

// TestCardFrameFailureRemembered — отсутствие кэша даёт «картинки нет» без попытки извлечения
// внутри чтения; за фоновый запуск отвечает Service.
func TestCardFrameFailureRemembered(t *testing.T) {
	calls := stubExtract(t, true)
	sha := strings.Repeat("d", 64)
	project, dir, manifest := cardEnv(t, "", nil, sha)
	for range 3 {
		if card, ok := CardFrameFor(project, dir, manifest); ok {
			t.Fatalf("картинка %+v при ошибке FFmpeg", card)
		}
	}
	if *calls != 0 {
		t.Fatalf("FFmpeg вызван %d раз, ждали 0", *calls)
	}
}

// TestCardFrameNoVideo — без опор и без читаемого видео (или без sha256) картинки нет.
func TestCardFrameNoVideo(t *testing.T) {
	calls := stubExtract(t, false)
	project, dir, manifest := cardEnv(t, "", nil, "")
	if _, ok := CardFrameFor(project, dir, manifest); ok {
		t.Fatal("картинка без видео")
	}
	project, dir, manifest = cardEnv(t, "", nil, "не-sha")
	if _, ok := CardFrameFor(project, dir, manifest); ok {
		t.Fatal("картинка при неверном sha256")
	}
	if *calls != 0 {
		t.Fatalf("FFmpeg вызван %d раз", *calls)
	}
}
