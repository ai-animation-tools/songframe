package contactsheet

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/mediacmd"
	"songframe/internal/toolrt"
)

// TestRoundedProduct — 28 значащих цифр произведения, затем округление половины к чётному
// до целого; ожидаемые значения посчитаны точной десятичной арифметикой.
func TestRoundedProduct(t *testing.T) {
	decimal := func(text string) toolrt.Decimal {
		value, err := toolrt.NewDecimal(text)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	ntsc, err := decimal("30000").Div(decimal("1001"))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		duration string
		rate     toolrt.Decimal
		want     string
	}{
		{"2.5", decimal("1"), "2"},
		{"3.5", decimal("1"), "4"},
		{"-2.5", decimal("1"), "-2"},
		{"0.333", ntsc, "10"},
		{"2.041667", decimal("24"), "49"},
		{"0", ntsc, "0"},
		// 0.5005 × 30000/1001 = 14.99999…985 до округления до 28 цифр и 15 после него.
		{"0.5005", ntsc, "15"},
	} {
		got, err := roundedProduct(decimal(item.duration), item.rate)
		if err != nil || got.String() != item.want {
			t.Errorf("%s × %s: %v %v, ожидалось %s", item.duration, item.rate, got, err, item.want)
		}
	}
	// Run скрывает текст JSONDecodeError, хотя это тоже подтип ValueError.
	// Проверяем точный вид отказа для обоих множителей и отсутствие результата.
	for _, item := range []struct{ duration, rate, kind string }{
		{"NaN", "1", toolrt.ValueError},
		{"2", "NaN", toolrt.ValueError},
		{"sNaN", "1", toolrt.InvalidOperation},
		{"NaN", "sNaN", toolrt.InvalidOperation},
		{"Infinity", "0", toolrt.InvalidOperation},
		{"Infinity", "2", toolrt.OverflowError},
	} {
		got, err := roundedProduct(decimal(item.duration), decimal(item.rate))
		var failure *toolrt.Exception
		if !errors.As(err, &failure) || failure.Type != item.kind || got.Sign() != 0 {
			t.Errorf("%s × %s: ожидался %s без числа кадров, получено %v, %#v", item.duration, item.rate, item.kind, got, err)
		}
	}
	t.Run("сообщение", func(t *testing.T) {
		_, err := roundedProduct(decimal("NaN"), decimal("1"))
		if err == nil {
			t.Fatal("нет ошибки преобразования NaN")
		}
		before, after, found := strings.Cut(err.Error(), "NaN")
		if !found || strings.TrimSpace(before+after) == "" {
			t.Fatalf("ожидались значение NaN и пояснение, получено %q", err)
		}
	})
}

// frameCountVideo подставляет ответ ffprobe и проверяет последствия одного
// чтения. Вызов FFmpeg или повторный запрос оставит лишнюю запись в журнале.
func frameCountVideo(t *testing.T, duration, count string) (root, video string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("подставные программы требуют /bin/sh")
	}
	bin := t.TempDir()
	ffmpeg, ffprobe := filepath.Join(bin, "ffmpeg"), filepath.Join(bin, "ffprobe")
	// В синтетическом видео лежит ответ ffprobe. Обе программы отмечают
	// каждый запуск вне проекта, чтобы сверка файлов не зависела от журнала.
	for path, body := range map[string]string{
		ffprobe: "for video do :; done\ncat \"$video\"\n",
		ffmpeg:  "exit 1\n",
	} {
		script := "#!/bin/sh\nprintf '%s\\n' \"$0\" \"$@\" >> \"$CALLS\"\n" + body
		if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	previous := mediacmd.Programs
	mediacmd.Programs = func() (string, string) { return ffmpeg, ffprobe }
	t.Cleanup(func() { mediacmd.Programs = previous })

	root = toolrt.ResolvePath(t.TempDir())
	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv("CALLS", calls)
	video = filepath.Join(root, "request", "result video.mp4")
	for path, data := range map[string]string{
		filepath.Join(root, "workflow.json"):                `{}`,
		filepath.Join(root, "request", "attempt.json"):      `{"status":"downloaded","downloads":[{"path":"result video.mp4"}]}`,
		filepath.Join(root, "preview", "contact-sheet.png"): "previous",
		video: fmt.Sprintf(`{"streams":[{"codec_type":"video","width":640,"height":360,"duration":"%s","r_frame_rate":"10/1","nb_frames":"%s"}],"format":{}}`, duration, count),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before, err := golden.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		want := ffprobe + "\n-v\nerror\n-show_streams\n-show_format\n-of\njson\n" + video + "\n"
		if log, err := os.ReadFile(calls); err != nil || string(log) != want {
			t.Errorf("ожидался один вызов ffprobe для %q, получено %q, %v", video, log, err)
		}
		if after, err := golden.TreeDigest(root); err != nil {
			t.Errorf("не удалось сверить файлы после чтения: %v", err)
		} else if after != before {
			t.Error("изменились файлы попытки или сводки")
		}
	})
	return root, video
}

// TestFrameCount проверяет приоритет готового числа кадров. При его отсутствии
// 0,25 с × 10 кадров/с дают 2,5 с округлением к чётному, а NaN даёт отказ.
func TestFrameCount(t *testing.T) {
	for _, item := range []struct{ name, duration, count, want string }{
		{"расчёт", "0.25", "N/A", "2"},
		{"готовое число", "NaN", "7", "7"},
		{"ноль кадров", "0", "N/A", "0"},
		{"ошибка расчёта", "NaN", "N/A", ""},
	} {
		t.Run(item.name, func(t *testing.T) {
			_, video := frameCountVideo(t, item.duration, item.count)
			info, err := probe(context.Background(), video)
			if item.want == "" {
				var failure *toolrt.Exception
				if !errors.As(err, &failure) || failure.Type != toolrt.ValueError || info.frames.Sign() != 0 {
					t.Fatalf("ожидался ValueError без числа кадров, получено %+v, %#v", info, err)
				}
			} else if err != nil || info.frames.String() != item.want {
				t.Errorf("ожидалось %s кадров, получено %v, %v", item.want, info.frames, err)
			}
		})
	}
}

// TestFrameCountFailure вызывает инструмент с аргументами задания сводки.
// Получатель должен увидеть объяснение расчёта целиком в stderr без отчёта.
func TestFrameCountFailure(t *testing.T) {
	root, _ := frameCountVideo(t, "NaN", "N/A")
	out := Run(context.Background(), root, []string{"--package", root, "--json"})
	if out.Code != 1 || out.Stdout != "" {
		t.Errorf("ожидался отказ без отчёта, получено %+v", out)
	}
	t.Run("сообщение", func(t *testing.T) {
		duration, err := toolrt.NewDecimal("NaN")
		if err != nil {
			t.Fatal(err)
		}
		_, cause := roundedProduct(duration, toolrt.DecimalInt(10))
		if cause == nil {
			t.Fatal("нет ошибки расчёта для передачи в stderr")
		}
		if want := toolrt.TextMode(cause.Error() + "\n"); out.Stderr != want {
			t.Errorf("ожидалось %q в stderr, получено %q", want, out.Stderr)
		}
	})
}

// TestToInt — приведение к целому значений JSON ffprobe.
func TestToInt(t *testing.T) {
	for _, item := range []struct {
		value any
		want  string
		fails bool
	}{
		{"640", "640", false}, {" 1_000 ", "1000", false}, {"-7", "-7", false}, {toolrt.NewInt(5), "5", false},
		{12.9, "12", false}, {true, "1", false}, {"1__0", "", true}, {"_1", "", true}, {"", "", true}, {"N/A", "", true}, {nil, "", true},
	} {
		got, err := toInt(item.value)
		if item.fails != (err != nil) || (!item.fails && got.String() != item.want) {
			t.Errorf("%#v: %v %v", item.value, got, err)
		}
	}
}
