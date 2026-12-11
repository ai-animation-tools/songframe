package derivedworkflow

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/montage"
)

// retentionView сверяет только чтение после изменения входов: ни указатель, ни квитанции
// не должны переписываться ради показа последней целой пробы.
func retentionView(t *testing.T, flow *Workflow, root string) *View {
	t.Helper()
	before, err := golden.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	view, err := flow.View(root, "M01")
	if err != nil {
		t.Fatal(err)
	}
	after, err := golden.TreeDigest(root)
	if err != nil || before != after {
		t.Fatalf("чтение пробы изменило проект: %v", err)
	}
	return view
}

// retentionBuild запускает только fakeJobs; каталог новой пробы появляется отдельно,
// когда тест явно моделирует целую публикацию, без рендера или запуска инструментов.
func retentionBuild(t *testing.T, flow *Workflow, root string, shown *View, sequence int) (string, *View) {
	t.Helper()
	id := fmt.Sprintf("e0000000-0000-4000-8000-%012d", sequence)
	montage.RandomUUID = func() string { return id }
	view, err := flow.Build(root, "M01", parseRecipe(t, shown.Preview.Recipe))
	if err != nil {
		t.Fatal(err)
	}
	return id, view
}

// TestDerivedPreviewRetentionInterrupted отделяет последнее задание от проверенной пробы
// во время работы, после ошибки и после перезапуска без истории менеджера заданий.
func TestDerivedPreviewRetentionInterrupted(t *testing.T) {
	flow, fake, root, shown := targetWorkflow(t)
	_, started := retentionBuild(t, flow, root, shown, 2)
	if started.Job == nil || started.Job.Status != jobs.StatusRunning || started.Preview == nil || started.Preview.ID != shown.Preview.ID {
		t.Fatal("запуск повторной сборки скрыл прежнюю пробу или новое задание")
	}
	for _, status := range []jobs.Status{jobs.StatusRunning, jobs.StatusFailed} {
		fake.stored[len(fake.stored)-1].Status = status
		next := retentionView(t, flow, root)
		if next.Job == nil || next.Job.ID != started.Job.ID || next.Job.Status != status ||
			next.Preview == nil || next.Preview.ID != shown.Preview.ID || !next.Preview.Fresh || next.Preview.ResultToken != shown.Preview.ResultToken {
			t.Fatalf("проба и последнее задание смешались при статусе %s", status)
		}
	}
	next := retentionView(t, New(&fakeJobs{}), root)
	if next.Job != nil || next.Preview == nil || next.Preview.ID != shown.Preview.ID || !next.Preview.Fresh {
		t.Fatal("после перезапуска потерялась доступная проба")
	}
}

// TestDerivedPreviewRetentionRepeatedFailures сохраняет прямую ссылку на готовую пробу,
// даже когда между ней и текущим указателем уже несколько неудачных сборок.
func TestDerivedPreviewRetentionRepeatedFailures(t *testing.T) {
	flow, fake, root, shown := targetWorkflow(t)
	for sequence := 2; sequence <= 4; sequence++ {
		retentionBuild(t, flow, root, shown, sequence)
		fake.stored[len(fake.stored)-1].Status = jobs.StatusFailed
		next := retentionView(t, flow, root)
		if next.Preview == nil || next.Preview.ID != shown.Preview.ID || !next.Preview.Fresh {
			t.Fatalf("повтор %d потерял готовую пробу", sequence)
		}
	}
	if next := retentionView(t, New(&fakeJobs{}), root); next.Preview == nil || next.Preview.ID != shown.Preview.ID {
		t.Fatal("череда ошибок требует исчезнувшую историю заданий")
	}
}

// TestDerivedPreviewRetentionNewResult моделирует целую публикацию синтетической квитанции:
// после неё View выбирает новый результат, сохраняя прежние файлы на месте.
func TestDerivedPreviewRetentionNewResult(t *testing.T) {
	flow, fake, root, shown := targetWorkflow(t)
	id, started := retentionBuild(t, flow, root, shown, 2)
	copyProject(t, filepath.Join(directory(root, "M01"), shown.Preview.ID), filepath.Join(directory(root, "M01"), id))
	fake.stored[len(fake.stored)-1].Status = jobs.StatusDone
	next := retentionView(t, flow, root)
	if next.Preview == nil || next.Preview.ID != id || !next.Preview.Fresh || next.Preview.VideoPath == shown.Preview.VideoPath ||
		next.Job == nil || next.Job.ID != started.Job.ID || next.Job.Status != jobs.StatusDone {
		t.Fatal("готовая новая проба не заменила прежнюю в представлении")
	}
	if _, err := os.Stat(shown.Preview.VideoPath); err != nil {
		t.Fatalf("прежние байты удалены: %v", err)
	}
}

// TestDerivedPreviewRetentionStale перепроверяет обычную свежесть сохранённой пробы:
// ошибка новой сборки не делает её пригодной для приёмки после изменения входов или рецепта.
func TestDerivedPreviewRetentionStale(t *testing.T) {
	for _, change := range []string{"recipe", "music", "source-manifest"} {
		t.Run(change, func(t *testing.T) {
			flow, fake, root, shown := targetWorkflow(t)
			retentionBuild(t, flow, root, shown, 2)
			fake.stored[len(fake.stored)-1].Status = jobs.StatusFailed
			switch change {
			case "recipe":
				if _, err := flow.Save(root, "M01", parseRecipe(t, []byte(`{"mode":"fit","start_frame":1,"end_frame_exclusive":60}`))); err != nil {
					t.Fatal(err)
				}
			case "music":
				if err := os.WriteFile(filepath.Join(root, "source/track.mp3"), []byte("другая синтетическая песня"), 0o644); err != nil {
					t.Fatal(err)
				}
			case "source-manifest":
				path := filepath.Join(root, "assets/shots/M02/manifest.json")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			next := retentionView(t, flow, root)
			if next.Preview == nil || next.Preview.ID != shown.Preview.ID || next.Preview.Fresh || next.Preview.Problem == nil {
				t.Fatal("устаревшая проба скрылась или сохранила разрешение на приёмку")
			}
		})
	}
}

// TestDerivedPreviewRetentionCorruption не выдаёт повреждённые байты за прежнюю целую пробу;
// проверяются и кандидат без звука, и отдельный ролик просмотра с песней.
func TestDerivedPreviewRetentionCorruption(t *testing.T) {
	for _, artifact := range []string{"candidate.mp4", "preview.mp4"} {
		t.Run(artifact, func(t *testing.T) {
			flow, fake, root, shown := targetWorkflow(t)
			retentionBuild(t, flow, root, shown, 2)
			fake.stored[len(fake.stored)-1].Status = jobs.StatusFailed
			if err := os.WriteFile(filepath.Join(directory(root, "M01"), shown.Preview.ID, artifact), []byte("повреждённые байты"), 0o644); err != nil {
				t.Fatal(err)
			}
			if next := retentionView(t, flow, root); next.Preview != nil {
				t.Fatal("повреждённый результат остался доступен как готовая проба")
			}
		})
	}
}
