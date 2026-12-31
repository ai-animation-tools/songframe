package app

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// У каждого источника своя версия, в том числе после повторного создания по тому же пути.
func TestNativeCheckFileVersions(t *testing.T) {
	dir := t.TempDir()
	projects := NewProjectService(&registrySpy{}, t.TempDir())
	names := []string{"Тон с пробелом.wav", "Тон с пробелом.mp3", "Цвета и тон.mp4", "Цвета и тон.webm"}
	for _, prefix := range []string{"первый", "второй"} {
		for _, name := range names {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(prefix+name), 0600); err != nil {
				t.Fatal(err)
			}
		}
		config, err := PrepareNativeCheck(projects, dir, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(config.Files) != len(names) {
			t.Fatalf("получено файлов: %d", len(config.Files))
		}
		for _, file := range config.Files {
			want := sha256.Sum256([]byte(prefix + filepath.Base(file.Path)))
			if file.SHA256 != fmt.Sprintf("%x", want) {
				t.Errorf("неверная версия %s", file.Path)
			}
		}
	}
}

// Проверка не принимает частичный либо повторённый отчёт за успешный прогон.
func TestNativeCheckRequiresCompleteEvidence(t *testing.T) {
	for _, scenario := range []string{"полный", "пропущен", "повторён", "ошибка"} {
		t.Run(scenario, func(t *testing.T) {
			report := filepath.Join(t.TempDir(), "report.json")
			completed := 0
			service := NewNativeCheckService(NativeCheckConfig{Project: "копия"}, report, func() { completed++ })
			checks := []NativeCheckItem{}
			for _, name := range nativeCheckNames(true) {
				checks = append(checks, NativeCheckItem{Name: name, Passed: true})
			}
			switch scenario {
			case "пропущен":
				checks = checks[:len(checks)-1]
			case "повторён":
				checks[len(checks)-1] = checks[0]
			case "ошибка":
				checks[0].Passed = false
			}
			if err := service.Complete(NativeCheckResult{Passed: true, Checks: checks}); err != nil {
				t.Fatal(err)
			}
			if service.Passed() != (scenario == "полный") {
				t.Fatal("неверный итог проверки")
			}
			before, _ := os.ReadFile(report)
			if err := service.Complete(NativeCheckResult{Error: "поздний timeout"}); err != nil {
				t.Fatal(err)
			}
			after, _ := os.ReadFile(report)
			if string(before) != string(after) || completed != 1 {
				t.Fatal("поздний ответ заменил первый результат")
			}
		})
	}
}

// Невозможность записать отчёт не превращается в успешное завершение GUI.
func TestNativeCheckReportFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "обычный файл")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	service := NewNativeCheckService(NativeCheckConfig{}, filepath.Join(file, "report.json"), func() {})
	checks := []NativeCheckItem{}
	for _, name := range nativeCheckNames(false) {
		checks = append(checks, NativeCheckItem{Name: name, Passed: true})
	}
	if err := service.Complete(NativeCheckResult{Passed: true, Checks: checks}); err == nil {
		t.Fatal("ожидалась ошибка записи")
	}
	if service.Passed() {
		t.Fatal("ошибка диска объявлена успехом")
	}
}
