package production

import (
	"encoding/json"
	"fmt"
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
	project := filepath.Join(t.TempDir(), "Проект кадра")
	directory := filepath.Join(project, "plan", "batches", "M02-attempt-01")
	originJSON(t, filepath.Join(directory, "workflow.json"), map[string]any{"stage": "prompt_review"})
	return AddFrameOrigin(t, project, directory)
}

// AddFrameOrigin добавляет стык также в готовый пакет теста отправки,
// сохраняя его вопрос, запрос и возможность получить оценку.
func AddFrameOrigin(t *testing.T, project, directory string) originFixture {
	t.Helper()
	f := originFixture{project: project, directory: directory}
	f.source = filepath.Join(f.project, "assets", "shots", "M01", "video.mp4")
	f.frame = filepath.Join(f.directory, "continuity", "M01-last.png")
	originWrite(t, f.source, []byte("синтетическое принятое видео"))
	originWrite(t, f.frame, mediatest.BuiltinPNG)
	videoDigest, _ := filedigest.File(f.source)
	frameDigest, _ := filedigest.File(f.frame)
	f.origin = FrameOrigin{Shot: "M01", Position: "last", SourceVideoPath: "assets/shots/M01/video.mp4", SourceVideoSHA256: videoDigest, FrameSHA256: frameDigest}
	f.acceptSource(t)
	path := "plan/batches/" + filepath.Base(directory) + "/continuity/M01-last.png"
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

// TestFrameOriginAdvice проверяет выбор шаблона и передачу стороны стыка,
// номера плана и совета отдельно от диагностики файлов.
func TestFrameOriginAdvice(t *testing.T) {
	for reason, format := range map[frameOriginReason]string{
		originMissing:        textOriginMissing,
		originReceiptDamaged: textOriginReceiptDamaged,
		originFrameChanged:   textOriginFrameChanged,
		originSourceChanged:  textOriginSourceChanged,
	} {
		for position, title := range map[string]string{"first": textFirstFrame, "last": textLastFrame} {
			issue := frameOriginIssue{"M01", position, reason}
			message := issue.message()
			if !strings.Contains(message, title) || !strings.Contains(message, issue.shot) || !strings.Contains(message, textReviseFrameDescription) {
				t.Fatalf("потерян кадр или совет: %s", message)
			}
			// Формулировку подписи задаёт общий источник, текст причины зависит от входа.
			if !strings.Contains(message, fmt.Sprintf(format, issue.label())) {
				t.Fatalf("неверное объяснение для %+v: %s", issue, message)
			}
		}
	}
}

// Проблемы источника, PNG и квитанции отличаются от отсутствующего происхождения.
func TestFrameOriginsChangedDamagedAndMissing(t *testing.T) {
	cases := []struct {
		name   string
		change func(*testing.T, originFixture)
		reason frameOriginReason
	}{
		{"новое принятое видео", func(t *testing.T, f originFixture) {
			originWrite(t, f.source, []byte("новая версия"))
			f.acceptSource(t)
		}, originSourceChanged},
		{"байты без дескриптора", func(t *testing.T, f originFixture) { originWrite(t, f.source, []byte("другие байты")) }, originSourceChanged},
		{"источник отсутствует", func(t *testing.T, f originFixture) {
			if err := os.Remove(f.source); err != nil {
				t.Fatal(err)
			}
		}, originSourceChanged},
		{"PNG повреждён", func(t *testing.T, f originFixture) { originWrite(t, f.frame, []byte("повреждён")) }, originFrameChanged},
		{"PNG отсутствует", func(t *testing.T, f originFixture) {
			if err := os.Remove(f.frame); err != nil {
				t.Fatal(err)
			}
		}, originFrameChanged},
		{"квитанция повреждена", func(t *testing.T, f originFixture) {
			originWrite(t, filepath.Join(f.directory, "continuity", FrameOriginsFile), []byte("{"))
		}, originReceiptDamaged},
		{"неверная версия", func(t *testing.T, f originFixture) {
			originWrite(t, filepath.Join(f.directory, "continuity", FrameOriginsFile), []byte(`{"schema_version":2,"frames":{}}`))
		}, originReceiptDamaged},
		{"неверная строка", func(t *testing.T, f originFixture) { f.origin.Position = "first"; f.receipt(t) }, originReceiptDamaged},
		{"нет записи", func(t *testing.T, f originFixture) {
			originWrite(t, filepath.Join(f.directory, "continuity", FrameOriginsFile), []byte(`{"schema_version":1,"frames":{}}`))
		}, originMissing},
		{"нет квитанции", func(t *testing.T, f originFixture) {
			if err := os.Remove(filepath.Join(f.directory, "continuity", FrameOriginsFile)); err != nil {
				t.Fatal(err)
			}
		}, originMissing},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			f := newOriginFixture(t)
			test.change(t, f)
			before := originTree(t, f.project)
			want := frameOriginIssue{"M01", "last", test.reason}
			if issues := frameOriginIssues(f.project, f.directory); len(issues) != 1 || issues[0] != want {
				t.Fatalf("причины стыка: %+v, нужна %+v", issues, want)
			}
			check := CheckFrameOrigins(f.project, f.directory)
			messages := check.Problems
			if test.reason == originMissing {
				messages = check.Missing
			}
			if len(messages) != 1 || len(check.Problems)+len(check.Missing) != 1 || messages[0] != want.message() {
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
