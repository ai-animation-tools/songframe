package production

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/filedigest"
	"songframe/internal/mediatest"
)

// originFixture создаёт самодостаточную попытку и принятый комплект без FFmpeg и провайдеров.
type originFixture struct {
	project, directory, source, frame string
	origin                            FrameOrigin
}

// originWrite пишет только синтетические данные конкретной проверки.
func originWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// originJSON сохраняет ожидаемый документ, заданный тестом независимо от реализации чтения.
func originJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	originWrite(t, path, data)
}

// newOriginFixture задаёт оба вида потребителей: referencePaths и copyOf одного PNG.
func newOriginFixture(t *testing.T) originFixture {
	t.Helper()
	f := originFixture{project: filepath.Join(t.TempDir(), "Проект кадра")}
	f.directory = filepath.Join(f.project, "plan", "batches", "M02-attempt-01")
	f.source = filepath.Join(f.project, "assets", "shots", "M01", "video.mp4")
	f.frame = filepath.Join(f.directory, "continuity", "M01-last.png")
	originWrite(t, f.source, []byte("синтетическое принятое видео"))
	originWrite(t, f.frame, mediatest.BuiltinPNG)
	videoDigest, _ := filedigest.File(f.source)
	frameDigest, _ := filedigest.File(f.frame)
	f.origin = FrameOrigin{Shot: "M01", Position: "last", SourceVideoPath: "assets/shots/M01/video.mp4", SourceVideoSHA256: videoDigest, FrameSHA256: frameDigest}
	f.acceptSource(t)
	originJSON(t, filepath.Join(f.directory, "workflow.json"), map[string]any{"stage": "prompt_review"})
	path := "plan/batches/M02-attempt-01/continuity/M01-last.png"
	originJSON(t, filepath.Join(f.directory, "keyframe-prompts.json"), []any{map[string]any{"id": "K01", "referencePaths": []any{path}, "copyOf": path}})
	f.receipt(t)
	return f
}

// acceptSource изменяет дескриптор одновременно с синтетическим принятым роликом.
func (f originFixture) acceptSource(t *testing.T) {
	t.Helper()
	digest, _ := filedigest.File(f.source)
	originJSON(t, filepath.Join(filepath.Dir(f.source), "manifest.json"), map[string]any{
		"schema_version": 1, "shot": "M01", "accepted_edit": map[string]any{"video": map[string]any{"path": "video.mp4", "sha256": digest}},
	})
}

// receipt добавляет расширения корня и строки: они не мешают чтению принятого контракта.
func (f originFixture) receipt(t *testing.T) {
	t.Helper()
	row, err := json.Marshal(f.origin)
	if err != nil {
		t.Fatal(err)
	}
	var entry map[string]any
	if err := json.Unmarshal(row, &entry); err != nil {
		t.Fatal(err)
	}
	entry["extra"] = nil
	originJSON(t, filepath.Join(f.directory, "continuity", FrameOriginsFile), map[string]any{"schema_version": 1, "frames": map[string]any{"M01-last.png": entry}, "extra": []any{}})
}

// originTree фиксирует имена и точные байты, чтобы чтение не могло скрыто дополнить квитанцию.
func originTree(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err == nil {
			relative, _ := filepath.Rel(root, path)
			result[relative] = string(data)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// Свежий кадр переносится вместе с Unicode-проектом; повторные чтения не меняют его дерево.
func TestFrameOriginsFreshPortableReadOnly(t *testing.T) {
	f := newOriginFixture(t)
	before := originTree(t, f.project)
	for range 2 {
		check := CheckFrameOrigins(f.project, f.directory)
		if check.Problems == nil || check.Missing == nil || len(check.Problems)+len(check.Missing) != 0 {
			t.Fatalf("свежий источник: %+v", check)
		}
		if got, ok := ReadFrameOrigin(f.directory, "M01-last.png"); !ok || got != f.origin {
			t.Fatalf("происхождение: %+v, %v", got, ok)
		}
	}
	if !reflect.DeepEqual(before, originTree(t, f.project)) {
		t.Fatal("чтение изменило проект")
	}
	next := filepath.Join(t.TempDir(), "Перенесённый проект 日本語")
	if err := os.Rename(f.project, next); err != nil {
		t.Fatal(err)
	}
	check := CheckFrameOrigins(next, "plan/batches/M02-attempt-01")
	if len(check.Problems)+len(check.Missing) != 0 || !reflect.DeepEqual(before, originTree(t, next)) {
		t.Fatalf("перенос изменил результат или дерево: %+v", check)
	}
}

// Проблемы источника, PNG и квитанции отличаются от отсутствующего происхождения.
func TestFrameOriginsChangedDamagedAndMissing(t *testing.T) {
	cases := []struct {
		name    string
		change  func(*testing.T, originFixture)
		missing bool
	}{
		{"новое принятое видео", func(t *testing.T, f originFixture) {
			originWrite(t, f.source, []byte("новая версия"))
			f.acceptSource(t)
		}, false},
		{"байты без дескриптора", func(t *testing.T, f originFixture) { originWrite(t, f.source, []byte("другие байты")) }, false},
		{"источник отсутствует", func(t *testing.T, f originFixture) {
			if err := os.Remove(f.source); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"PNG повреждён", func(t *testing.T, f originFixture) { originWrite(t, f.frame, []byte("повреждён")) }, false},
		{"PNG отсутствует", func(t *testing.T, f originFixture) {
			if err := os.Remove(f.frame); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"квитанция повреждена", func(t *testing.T, f originFixture) {
			originWrite(t, filepath.Join(f.directory, "continuity", FrameOriginsFile), []byte("{"))
		}, false},
		{"неверная версия", func(t *testing.T, f originFixture) {
			originWrite(t, filepath.Join(f.directory, "continuity", FrameOriginsFile), []byte(`{"schema_version":2,"frames":{}}`))
		}, false},
		{"неверная строка", func(t *testing.T, f originFixture) { f.origin.Position = "first"; f.receipt(t) }, false},
		{"нет записи", func(t *testing.T, f originFixture) {
			originWrite(t, filepath.Join(f.directory, "continuity", FrameOriginsFile), []byte(`{"schema_version":1,"frames":{}}`))
		}, true},
		{"нет квитанции", func(t *testing.T, f originFixture) {
			if err := os.Remove(filepath.Join(f.directory, "continuity", FrameOriginsFile)); err != nil {
				t.Fatal(err)
			}
		}, true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			f := newOriginFixture(t)
			test.change(t, f)
			before := originTree(t, f.project)
			check := CheckFrameOrigins(f.project, f.directory)
			messages := check.Problems
			if test.missing {
				messages = check.Missing
			}
			if len(messages) != 1 || len(check.Problems)+len(check.Missing) != 1 || !strings.Contains(messages[0], "Последний кадр плана M01") || !strings.Contains(messages[0], "Доработайте описание") {
				t.Fatalf("диагностика: %+v", check)
			}
			if strings.Contains(messages[0], f.origin.SourceVideoSHA256) || strings.Contains(messages[0], f.origin.FrameSHA256) {
				t.Fatal("технический дескриптор попал в текст пользователя")
			}
			if !reflect.DeepEqual(before, originTree(t, f.project)) {
				t.Fatal("отказ изменил проект")
			}
		})
	}
}

// Проверка читает references.source, а чужие пакеты, ID копии и принятые попытки не затрагивает.
func TestFrameOriginsConsumersAndNoDependencies(t *testing.T) {
	for _, mode := range []string{"references", "нет зависимостей", "accepted"} {
		t.Run(mode, func(t *testing.T) {
			f := newOriginFixture(t)
			own := "plan/batches/M02-attempt-01/continuity/M01-last.png"
			workflow := map[string]any{"stage": "prompt_review"}
			prompts := []any{map[string]any{"referencePaths": []any{"plan/batches/other/continuity/M01-last.png", "source/M01-last.png", own + "/child", nil}, "copyOf": "K01"}}
			if mode == "references" {
				workflow["references"] = []any{map[string]any{"source": own}}
			} else if mode == "accepted" {
				workflow["stage"] = "accepted"
				workflow["references"] = []any{map[string]any{"source": own}}
			}
			originJSON(t, filepath.Join(f.directory, "workflow.json"), workflow)
			originJSON(t, filepath.Join(f.directory, "keyframe-prompts.json"), prompts)
			originWrite(t, filepath.Join(f.directory, "continuity", FrameOriginsFile), []byte("повреждено"))
			check := CheckFrameOrigins(f.project, f.directory)
			want := 0
			if mode == "references" {
				want = 1
			}
			if check.Problems == nil || check.Missing == nil || len(check.Problems) != want || len(check.Missing) != 0 {
				t.Fatalf("потребители: %+v", check)
			}
		})
	}
}

// Чтение отдельной записи проверяет форму и путь, но не требует доступного источника.
func TestReadFrameOriginBoundaries(t *testing.T) {
	f := newOriginFixture(t)
	if err := os.Remove(f.source); err != nil {
		t.Fatal(err)
	}
	if _, ok := ReadFrameOrigin(f.directory, "M01-last.png"); !ok {
		t.Fatal("чтение записи проверило текущий источник")
	}
	for _, path := range []string{"/tmp/video.mp4", "assets/shots/M01/../M02/video.mp4", "assets/shots/M01/./video.mp4", "assets/shots/M01\\video.mp4", "source/video.mp4", "assets/shots/M02/video.mp4"} {
		f.origin.SourceVideoPath = path
		f.receipt(t)
		if _, ok := ReadFrameOrigin(f.directory, "M01-last.png"); ok {
			t.Fatalf("допущен путь %q", path)
		}
	}
	if _, ok := ReadFrameOrigin(f.directory, "../M01-last.png"); ok {
		t.Fatal("допущено чужое имя кадра")
	}
}
