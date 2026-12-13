package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"songframe/internal/jobs"
	"songframe/internal/production"
	"songframe/internal/tools"
)

// TestExportBundleRoute различает отказ до создания папки и сбой уже запущенной сборки.
// После добавления сценария в ту же пустую папку можно выгрузить пакет с медиа.
func TestExportBundleRoute(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root) // Даже ошибочное разрешение относительного пути останется внутри теста.
	project, target := filepath.Join(root, "project"), filepath.Join(root, "bundle")
	const song = "Синтетическая песня"
	// Готовая карточка позволяет обойтись без разметки песни и перерисовки.
	writeFiles(t, project, map[string]string{
		"plan/animatic/cards/M01.png": "Карточка плана",
		"plan/project.json":           `{"schema_version":1,"name":"Проверка экспорта","animatic_video":"film.mp4","fps":30}`,
		"source/track.mp3":            song,
	})
	manager := jobs.New(filepath.Join(root, "jobs"), jobs.Options{SkipRestore: true})
	t.Cleanup(func() { _ = manager.Shutdown(context.Background(), "конец теста") })

	// Считаем вызовы на границе настоящего инструмента. Папку обязан подготовить
	// сервис до запуска, иначе её создание самим экспортёром скроет пропуск шага.
	var calls atomic.Int32
	var failure string
	run := func(ctx context.Context, dir, tool string, args []string) (tools.Result, error) {
		n := calls.Add(1)
		want := []string{"--out", target}
		if n == 2 {
			want = append(want, "--copy")
		}
		if n > 2 || dir != project || tool != "export_edit_bundle" || !slices.Equal(args, want) {
			t.Errorf("неожиданный вызов %d: %s %s %q", n, dir, tool, args)
			return tools.Result{Code: new(2)}, nil
		}
		if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
			t.Errorf("к запуску нужна пустая папка пакета: %v, %v", entries, err)
		}
		result, err := tools.RunContext(ctx, dir, tool, args)
		if n == 1 {
			failure = strings.TrimSpace(result.Stderr)
		}
		return result, err
	}
	service := NewProductionService(production.New(production.Options{Jobs: manager, Run: run}), nil, nil, nil)
	before := treeDigest(t, root)
	inside := filepath.Join(project, "bundle")
	for _, test := range []struct {
		path string
		want error
	}{
		{"bundle", production.ErrBundleAbsolutePathRequired},
		{inside, production.ErrBundlePathInvalid},
	} {
		info, err := service.ExportBundle(project, ExportBundleOptions{Target: test.path})
		if !errors.Is(err, test.want) || info.ID != "" {
			t.Fatalf("путь %q: задание %q, отказ %v, ожидался %v", test.path, info.ID, err, test.want)
		}
		if err.Error() == "" || err.Error() != test.want.Error() {
			t.Fatalf("путь %q: искажено пояснение отказа: %v", test.path, err)
		}
		if len(manager.List()) != 0 || calls.Load() != 0 || treeDigest(t, root) != before {
			t.Fatalf("путь %q: отказ оставил задание, вызов или изменения файлов", test.path)
		}
		for _, path := range []string{target, inside} {
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Fatalf("после отказа не должно быть папки %q: %v", path, err)
			}
		}
	}

	// Оба запуска идут во внешнюю папку. Ни сбой, ни копирование медиа
	// не должны менять исходные файлы проекта.
	export := func(copyMedia bool, count int) jobs.Info {
		t.Helper()
		files := treeDigest(t, project)
		info, err := service.ExportBundle(project, ExportBundleOptions{Target: target, Copy: copyMedia})
		if err != nil || info.ID == "" {
			t.Fatalf("задание не создано: %v", err)
		}
		final, err := manager.Wait(t.Context(), info.ID)
		if err != nil || len(manager.List()) != count || int(calls.Load()) != count {
			t.Fatalf("ожидалось заданий и вызовов по %d, получено %d и %d: %v", count, len(manager.List()), calls.Load(), err)
		}
		if info.Project == nil || *info.Project != project || info.Kind != jobs.KindTool || len(info.Steps) != 1 || info.Steps[0].Tool != "export_edit_bundle" {
			t.Fatalf("неверное задание пакета: %+v", info)
		}
		if info.Title == "" || info.Title != production.BundleJobTitle(copyMedia) {
			t.Fatalf("неверный заголовок задания: %q", info.Title)
		}
		if treeDigest(t, project) != files {
			t.Fatal("внешний экспорт изменил исходные файлы проекта")
		}
		return final
	}
	failed := export(false, 1)
	if failed.Status != jobs.StatusFailed || failed.Code == nil || *failed.Code != 1 || failed.CancelledByUser {
		t.Fatalf("сборка без сценария: %+v", failed)
	}
	if failure == "" || failed.Error == nil || *failed.Error != failure {
		t.Fatalf("не передана причина сбоя инструмента: %q", failure)
	}
	if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
		t.Fatalf("после сбоя нужна пустая папка: %v, %v", entries, err)
	}

	writeFiles(t, project, map[string]string{
		"plan/scenes.json": `{"schema_version":1,"fps":30,"audio":{"path":"source/track.mp3","end_seconds":"1.000"},
			"references":{},"sequences":[{"id":"part","title":"Часть"}],"scenes":[{"id":"M01","original":"M01",
			"sequence":"part","start_frame":0,"end_frame_exclusive":30,"camera":"Статика","action":"Восход",
			"references":[],"continuity":"","state_from":null,"state_changes":{}}]}`,
	})
	done := export(true, 2)
	if done.Status != jobs.StatusDone || done.Code == nil || *done.Code != 0 || done.Error != nil {
		t.Fatalf("повтор с копированием: %+v", done)
	}
	if data, err := os.ReadFile(filepath.Join(target, "media", "source", "track.mp3")); err != nil || string(data) != song {
		t.Fatalf("неверная копия песни: %v", err)
	}
	if entry, err := os.Stat(filepath.Join(target, "bundle.json")); err != nil || !entry.Mode().IsRegular() {
		t.Fatalf("не опубликован пакет: %v", err)
	}
}
