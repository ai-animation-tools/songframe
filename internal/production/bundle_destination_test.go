package production_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"songframe/internal/exportbundle"
	"songframe/internal/jobs"
	"songframe/internal/production"
	"songframe/internal/projectfs"
	"songframe/internal/projectviews"
)

// TestBundleDestinationReservation запускает два одновременных запроса к одному
// назначению до первой записи исполнителя. Только одно задание получает папку.
func TestBundleDestinationReservation(t *testing.T) {
	root := t.TempDir()
	manager := jobs.New(filepath.Join(root, "state"), jobs.Options{SkipRestore: true})
	t.Cleanup(func() { _ = manager.Shutdown(context.Background(), "конец проверки") })
	runner := newGatedRuns(t)
	service := production.New(production.Options{Jobs: manager, Run: runner.run})
	project := filepath.Join(root, "project")
	target := filepath.Join(project, "plan/batches/архив/пакет")
	first := runner.expect(project, "export_edit_bundle", []string{"--out", target, "--copy"})
	start := make(chan struct{})
	var wait sync.WaitGroup
	var infos [2]jobs.Info
	var errs [2]error
	for i := range infos {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			<-start
			infos[i], errs[i] = service.ExportBundle(project, target, true)
		}(i)
	}
	close(start)
	wait.Wait()
	winner := -1
	for i := range infos {
		if errs[i] == nil {
			if winner != -1 {
				t.Fatal("два задания заняли одну папку")
			}
			winner = i
		}
	}
	if winner == -1 {
		t.Fatalf("оба запроса отвергнуты: %v", errs)
	}
	info := infos[winner]
	if len(info.Steps) != 1 || info.Steps[0].Tool != "export_edit_bundle" {
		t.Fatalf("лишние записывающие шаги: %+v", info.Steps)
	}
	first.waitStart(t)
	for _, other := range []string{target, filepath.Dir(target), filepath.Join(target, "ещё-пакет")} {
		if _, err := service.ExportBundle(project, other, false); err == nil {
			t.Fatalf("пересекающееся назначение принято: %s", other)
		}
	}
	if _, err := service.ExportBundle(filepath.Join(root, "other-project"), target, false); err == nil {
		t.Fatal("другой проект занял то же назначение")
	}
	if err := service.RemoveBundle(project, target); err == nil {
		t.Fatal("идущий экспорт разрешено удалить")
	}
	first.finish <- 1
	if _, err := manager.Wait(context.Background(), info.ID); err != nil {
		t.Fatal(err)
	}
	second := runner.expect(project, "export_edit_bundle", []string{"--out", target})
	retry, err := service.ExportBundle(project, target, false)
	if err != nil {
		t.Fatal(err)
	}
	second.waitStart(t)
	second.finish <- 0
	if _, err := manager.Wait(context.Background(), retry.ID); err != nil {
		t.Fatal(err)
	}
}

// bundleProjectTree фиксирует содержимое исходного синтетического проекта: экспорт
// наружу не должен даже обновлять его производные карточки и Markdown-документы.
func bundleProjectTree(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		digest, err := projectviews.FileSHA(path)
		if err != nil {
			return err
		}
		result[rel] = digest
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// TestBundleExportReadOnlyNested проходит полный сервисный путь без медиа-исполнителей:
// отдельный внешний пакет не пишет в проект, а вложенный виден и удаляется после переоткрытия сервиса.
func TestBundleExportReadOnlyNested(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "Проект")
	copyTree(t, filepath.Join("..", "..", "testdata/golden/checks-base/project"), project)
	if err := os.WriteFile(filepath.Join(project, "plan/animatic/cards/M03.png"), []byte("устаревшая карточка"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := bundleProjectTree(t, project)
	manager := jobs.New(filepath.Join(root, "state"), jobs.Options{SkipRestore: true})
	t.Cleanup(func() { _ = manager.Shutdown(context.Background(), "конец проверки") })
	service := production.New(production.Options{Jobs: manager})
	run := func(target string) {
		t.Helper()
		info, err := service.ExportBundle(project, target, true)
		if err != nil {
			t.Fatal(err)
		}
		finished, err := manager.Wait(context.Background(), info.ID)
		if err != nil || finished.Status != jobs.StatusDone {
			t.Fatalf("сборка: %+v, %v; %s", finished, err, manager.ReadLog(info.ID, 1<<20))
		}
	}
	run(filepath.Join(root, "внешний-пакет"))
	if !reflect.DeepEqual(before, bundleProjectTree(t, project)) {
		t.Fatal("внешний экспорт изменил исходный проект")
	}
	target := filepath.Join(project, "plan/batches/архив/год/пакет")
	run(target)
	// Новый сервис не знает прежних ID: готовый результат определяется только по файлам.
	service = production.New(production.Options{Jobs: manager})
	bundles, err := production.ListBundles(project)
	if err != nil || len(bundles) != 1 || bundles[0].Dir != target || !bundles[0].Copied {
		t.Fatalf("список вложенных пакетов: %+v, %v", bundles, err)
	}
	if err := service.RemoveBundle(project, target); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, bundleProjectTree(t, project)) {
		t.Fatal("удаление пакета изменило исходные файлы")
	}
}

// TestBundleListBoundaries не включает staging, ссылки и пакеты внутри уже готового
// либо рабочего пакета; общий каталог нельзя ни экспортировать, ни удалить.
func TestBundleListBoundaries(t *testing.T) {
	project := t.TempDir()
	write := func(rel, value string) {
		t.Helper()
		path := filepath.Join(project, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("plan/batches/архив/пакет/bundle.json", `{"shots": []}`)
	write("plan/batches/архив/пакет/media/ложный/bundle.json", `{"shots": []}`)
	write("plan/batches/рабочий/workflow.json", `{}`)
	write("plan/batches/рабочий/ложный/bundle.json", `{"shots": []}`)
	write("plan/batches/"+exportbundle.StagePrefix+"прерванный/"+exportbundle.StageMarker, "")
	write("plan/batches/"+exportbundle.StagePrefix+"прерванный/bundle/bundle.json", `{"shots": []}`)
	write("plan/batches/повреждённый/bundle.json", `{`)
	if err := os.Symlink(filepath.Join(project, "plan/batches/архив"), filepath.Join(project, "plan/batches/ссылка")); err != nil {
		t.Fatal(err)
	}
	bundles, err := production.ListBundles(project)
	if err != nil || len(bundles) != 1 {
		t.Fatalf("список: %+v, %v", bundles, err)
	}
	service := production.New(production.Options{})
	for _, target := range []string{filepath.Join(project, "plan/batches"), filepath.Join(project, "plan/batches/архив/пакет/ещё"), filepath.Join(project, "plan/batches/рабочий/ещё")} {
		if _, err := service.ExportBundle(project, target, false); err == nil {
			t.Fatalf("недопустимое назначение: %s", target)
		}
	}
	for _, target := range []string{filepath.Join(project, "plan/batches"), filepath.Join(project, "plan/batches/ссылка/пакет"), filepath.Join(project, "plan/batches/рабочий/ложный")} {
		if err := service.RemoveBundle(project, target); err == nil {
			t.Fatalf("недопустимое удаление: %s", target)
		}
	}
}

// TestBundleUserStagingLikeName сохраняет допустимость пользовательского имени,
// похожего на временное: скрывается служебный контейнер с маркером, а не префикс имени.
func TestBundleUserStagingLikeName(t *testing.T) {
	project := t.TempDir()
	for _, rel := range []string{exportbundle.StagePrefix + "готовый", exportbundle.StagePrefix + "архив/пакет"} {
		path := filepath.Join(project, "plan/batches", rel)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "bundle.json"), []byte(`{"shots": []}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bundles, err := production.ListBundles(project)
	if err != nil || len(bundles) != 2 {
		t.Fatalf("пользовательские имена скрыты: %+v, %v", bundles, err)
	}
	service := production.New(production.Options{})
	for _, bundle := range bundles {
		if err := service.RemoveBundle(project, bundle.Dir); err != nil {
			t.Fatal(err)
		}
	}
}

// TestBundleJournalGate использует уже существующий шлюз журналов: при незавершённой
// публикации ни новое задание, ни удаление готового пакета не меняют проект.
func TestBundleJournalGate(t *testing.T) {
	project := t.TempDir()
	target := filepath.Join(project, "plan/batches/архив/пакет")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "bundle.json"), []byte(`{"shots": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	before := bundleProjectTree(t, project)
	projectfs.SetWriteCheck("bundle-gate-test", func(string) []string {
		return []string{"Подставной незавершённый журнал."}
	})
	t.Cleanup(func() { projectfs.SetWriteCheck("bundle-gate-test", nil) })
	service := production.New(production.Options{})
	if err := service.RemoveBundle(project, target); err == nil {
		t.Fatal("шлюз разрешил удаление")
	}
	if _, err := service.ExportBundle(project, filepath.Join(project, "plan/batches/новый"), true); err == nil {
		t.Fatal("шлюз разрешил экспорт")
	}
	if !reflect.DeepEqual(before, bundleProjectTree(t, project)) {
		t.Fatal("шлюз изменил проект")
	}
}
