package process

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// helperEnv выбирает режим TestHelperProcess в дочернем экземпляре тестового бинарника.
// Так тесты не зависят от sleep/sh и одинаково собираются для Linux и Windows.
const helperEnv = "SONGFRAME_PROCESS_HELPER"

// helper возвращает команду, запускающую этот тестовый бинарник в заданном режиме.
func helper(mode string, args ...string) Command {
	return Command{
		Path: os.Args[0],
		Args: append([]string{"-test.run=^TestHelperProcess$", "--"}, args...),
		Env:  append(os.Environ(), helperEnv+"="+mode),
	}
}

// TestHelperProcess — не тест, а дочерняя программа для остальных тестов.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv(helperEnv)
	if mode == "" {
		t.Skip("только дочерний процесс")
	}
	switch mode {
	case "exit":
		// Отдельная отметка каждого запуска переживёт повтор с тем же выводом.
		call, err := os.CreateTemp(flag.Arg(0), "run-*")
		if err != nil {
			t.Fatal(err)
		}
		if err := call.Close(); err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(os.Stdout, "вывод")
		fmt.Fprint(os.Stderr, "причина сбоя")
		os.Exit(7)
	case "both":
		fmt.Fprint(os.Stdout, "раз")
		fmt.Fprint(os.Stderr, "два")
		os.Exit(0)
	case "noise":
		chunk := bytes.Repeat([]byte("0123456789"), 1000)
		for i := 0; i < 100; i++ {
			os.Stdout.Write(chunk)
		}
		os.Stdout.WriteString("КОНЕЦ")
		os.Exit(0)
	case "hang":
		time.Sleep(time.Minute)
		os.Exit(0)
	case "pid":
		// Программа сообщает свой pid и ждёт: так тест сироты находит её после гибели родителя.
		fmt.Fprintf(os.Stdout, "%d\n", os.Getpid())
		time.Sleep(time.Minute)
		os.Exit(0)
	case "orphan-parent":
		// Родитель запускает программу через Run, как приложение запускает агента, и пересылает её pid.
		child := helper("pid")
		child.OnOutput = func(data []byte, stderr bool) {
			if !stderr {
				os.Stdout.Write(data)
			}
		}
		Run(context.Background(), child)
		os.Exit(0)
	case "spawn":
		// Потомок без Prepare наследует группу родителя: KillTree должен убить и его.
		child := helper("hang")
		command := newCommand(child)
		if err := command.Start(); err != nil {
			fmt.Fprint(os.Stderr, err)
			os.Exit(3)
		}
		fmt.Fprintf(os.Stdout, "%d\n", command.Process.Pid)
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(2)
}

// exitCommand отделяет следы запуска помощника от рабочей папки.
// И после сбоя, и при отмене до запуска в ней должен остаться только исходник.
func exitCommand(t *testing.T, wantCalls int) Command {
	t.Helper()
	calls := t.TempDir()
	command := helper("exit", calls)
	command.Dir = t.TempDir()
	input := filepath.Join(command.Dir, "input")
	if err := os.WriteFile(input, []byte("исходник"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		runs, err := os.ReadDir(calls)
		if err != nil || len(runs) != wantCalls {
			t.Errorf("запусков %d, ожидалось %d: %v", len(runs), wantCalls, err)
		}
		files, err := os.ReadDir(command.Dir)
		if err != nil || len(files) != 1 {
			t.Errorf("состав рабочей папки: %v, %v", files, err)
		}
		if data, err := os.ReadFile(input); err != nil || string(data) != "исходник" {
			t.Errorf("исходник после команды: %q, %v", data, err)
		}
	})
	return command
}

// collectStreams собирает каждый поток независимо от границ фрагментов и порядка их прихода.
func collectStreams(out, errText *strings.Builder) func([]byte, bool) {
	return func(data []byte, stderr bool) {
		if stderr {
			errText.Write(data)
		} else {
			out.Write(data)
		}
	}
}

// TestRunExitCode проверяет код для вызывающего и менеджера заданий.
// При ненулевом выходе оба потока нужны и в журнале, и в результате.
func TestRunExitCode(t *testing.T) {
	command := exitCommand(t, 1)
	command.StdoutLimit, command.StderrLimit = 1024, 1024
	var out, errText strings.Builder
	command.OnOutput = collectStreams(&out, &errText)
	result, err := Run(context.Background(), command)
	var exit *ExitError
	var start *StartError
	if !errors.As(err, &exit) || exit.Signal != "" || errors.As(err, &start) ||
		errors.Is(err, ErrCanceled) || errors.Is(err, ErrTimeout) {
		t.Fatalf("ожидалось завершение без сигнала: %T, %v", err, err)
	}
	if exit.Code != 7 || exit.ExitCode() != 7 || result.Code != 7 {
		t.Fatalf("код в ошибке %d, в ExitCode() %d, в результате %d", exit.Code, exit.ExitCode(), result.Code)
	}
	if result.StdoutTruncated || result.StderrTruncated ||
		string(result.Stdout) != "вывод" || string(result.Stderr) != "причина сбоя" {
		t.Fatalf("неверный захват: %+v", result)
	}
	if out.String() != string(result.Stdout) || errText.String() != string(result.Stderr) {
		t.Fatalf("потоки для журнала: %q %q", out.String(), errText.String())
	}

	// Без stderr потребителю остаётся сообщение ошибки. В нём 70 и -7 не заменяют 7.
	t.Run("message", func(t *testing.T) {
		numbers := regexp.MustCompile(`[+-]?[0-9]+`).FindAllString(err.Error(), -1)
		if err.Error() != fmt.Sprintf(textExitCode, 7) || len(numbers) != 1 || numbers[0] != "7" {
			t.Fatalf("сообщение о коде выхода: %v", err)
		}
	})
}

// TestRunStreams проверяет потоковую передачу с признаком потока и успешный код 0.
func TestRunStreams(t *testing.T) {
	var out, errText strings.Builder
	command := helper("both")
	command.OnOutput = collectStreams(&out, &errText)
	result, err := Run(context.Background(), command)
	if err != nil || result.Code != 0 || out.String() != "раз" || errText.String() != "два" {
		t.Fatalf("%v %+v %q %q", err, result, out.String(), errText.String())
	}
	if result.Stdout != nil && len(result.Stdout) != 0 {
		t.Fatal("поток без лимита не должен захватываться")
	}
}

// TestRunOutputLimit проверяет, что сохраняется именно хвост и выставляется признак обрезки.
func TestRunOutputLimit(t *testing.T) {
	command := helper("noise")
	command.StdoutLimit = 100
	total := 0
	command.OnOutput = func(data []byte, _ bool) { total += len(data) }
	result, err := Run(context.Background(), command)
	if err != nil || !result.StdoutTruncated || len(result.Stdout) != 100 || !bytes.HasSuffix(result.Stdout, []byte("КОНЕЦ")) {
		t.Fatalf("%v truncated=%v len=%d tail=%q", err, result.StdoutTruncated, len(result.Stdout), result.Stdout)
	}
	if total != 1000*1000+len("КОНЕЦ") {
		t.Fatalf("OnOutput получил %d байт", total)
	}
}

// TestRunTimeout проверяет собственный таймаут команды и его отличие от отмены.
func TestRunTimeout(t *testing.T) {
	command := helper("hang")
	command.Timeout = 200 * time.Millisecond
	started := time.Now()
	result, err := Run(context.Background(), command)
	if !errors.Is(err, ErrTimeout) || errors.Is(err, ErrCanceled) || result.Code != -1 || time.Since(started) > 5*time.Second {
		t.Fatalf("%v %+v %s", err, result, time.Since(started))
	}
}

// TestRunCanceledBeforeStart не запускает программу при уже отменённом context.
func TestRunCanceledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	cause := errors.New("пользователь отменил")
	cancel(cause)
	result, err := Run(ctx, exitCommand(t, 0))
	var exit *ExitError
	if !errors.Is(err, ErrCanceled) || !errors.Is(err, cause) || errors.As(err, &exit) || result.Code != -1 {
		t.Fatalf("отмена до запуска: %v, %+v", err, result)
	}
}

// TestRunStartError различает невозможность запуска и ненулевой код.
func TestRunStartError(t *testing.T) {
	_, err := Run(context.Background(), Command{Path: "/нет/такой/программы"})
	var start *StartError
	if !errors.As(err, &start) {
		t.Fatal(err)
	}
}
