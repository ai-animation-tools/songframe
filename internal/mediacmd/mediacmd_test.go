package mediacmd

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/process"
	"songframe/internal/toolrt"
)

// TestTail — хвост считается в кодовых точках после замены неверного UTF-8.
func TestTail(t *testing.T) {
	if got := Tail([]byte("абв\xffгд"), 3); got != "�гд" {
		t.Fatalf("хвост %q", got)
	}
	if got := Tail([]byte("ab"), 10); got != "ab" {
		t.Fatalf("короткий хвост %q", got)
	}
}

// TestRunMissingProgram доходит до настоящего отказа ОС. Приёмка отличает
// файловую ошибку от ValueError запущенной команды и показывает их по-разному.
func TestRunMissingProgram(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "ffmpeg")
	source := filepath.Join(root, "исходный файл.mp4")
	if err := os.WriteFile(source, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := golden.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}

	original := runProcess
	t.Cleanup(func() { runProcess = original })
	calls := 0
	runProcess = func(ctx context.Context, cmd process.Command) (process.Result, error) {
		calls++
		if calls != 1 || cmd.Path != missing || !slices.Equal(cmd.Args, []string{"-i", source}) {
			t.Fatalf("попытка %d: %q %q", calls, cmd.Path, cmd.Args)
		}
		result, err := original(ctx, cmd)
		var start *process.StartError
		// В Windows поиск расширения программы может завершиться ещё до запуска.
		absent := errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound)
		if !errors.As(err, &start) || start.Path != missing || !absent {
			t.Fatalf("ожидался отказ запуска отсутствующей программы: %v", err)
		}
		return result, err
	}
	out, err := AnimaticRun(context.Background(), missing, "-i", source)
	if calls != 1 || len(out) != 0 || !toolrt.Is(err, toolrt.FileNotFoundError) || !toolrt.Is(err, toolrt.OSError) {
		t.Fatalf("ожидался FileNotFoundError без вывода после одной попытки, получено %d, %q, %#v", calls, out, err)
	}
	if after, readErr := golden.TreeDigest(root); readErr != nil || after != before {
		t.Fatalf("изменились файлы после отказа запуска: %v", readErr)
	}

	t.Run("сообщение", func(t *testing.T) {
		description, ok := strings.CutSuffix(err.Error(), ": "+toolrt.Repr(missing))
		if !ok || strings.TrimSpace(description) == "" {
			t.Fatalf("нужны описание и путь программы %q в кавычках, получено %q", missing, err)
		}
		if want := toolrt.OSErrorFrom(os.ErrNotExist, missing); err.Error() != want.Message {
			t.Fatalf("изменено сообщение файловой ошибки: %q, ожидалось %q", err, want.Message)
		}
	})
}

// TestAnimaticRunStarted даёт одинаковые потоки при двух кодах выхода.
// Даже сообщение об отсутствии файла в stderr не означает отказ запуска.
func TestAnimaticRunStarted(t *testing.T) {
	program := filepath.Join(t.TempDir(), "ffmpeg")
	detail := toolrt.OSErrorFrom(os.ErrNotExist, program).Message
	const output = "data\n"
	original := runProcess
	t.Cleanup(func() { runProcess = original })
	calls := 0
	runProcess = func(_ context.Context, cmd process.Command) (process.Result, error) {
		calls++
		if cmd.Path != program || !slices.Equal(cmd.Args, []string{"-version"}) {
			t.Fatalf("вместо проверки версии вызвана команда %q %q", cmd.Path, cmd.Args)
		}
		result := process.Result{Stdout: []byte(output), Stderr: []byte(detail)}
		if calls == 1 {
			result.Code = 3
			return result, &process.ExitError{Code: result.Code}
		}
		return result, nil
	}
	out, err := AnimaticRun(context.Background(), program, "-version")
	var failure *toolrt.Exception
	if calls != 1 || len(out) != 0 || !errors.As(err, &failure) || failure.Type != toolrt.ValueError {
		t.Fatalf("ожидался ValueError без вывода после одного вызова, получено %d, %q, %#v", calls, out, err)
	}
	if !strings.HasSuffix(err.Error(), detail) {
		t.Fatalf("потеряно объяснение команды: %q", err)
	}
	out, err = AnimaticRun(context.Background(), program, "-version")
	if calls != 2 || err != nil || string(out) != output {
		t.Fatalf("успешная команда: вызовов %d, вывод %q, ошибка %v", calls, out, err)
	}
}

// TestProgramsFallback — пустые пути менеджера компонентов дают имена для поиска в PATH.
func TestProgramsFallback(t *testing.T) {
	saved := Programs
	t.Cleanup(func() { Programs = saved })
	Programs = func() (string, string) { return "", "/opt/ffprobe" }
	if FFmpeg() != "ffmpeg" || FFprobe() != "/opt/ffprobe" {
		t.Fatalf("программы %s %s", FFmpeg(), FFprobe())
	}
}
