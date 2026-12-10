package cast

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/sources"
)

// preparedProject создаёт синтетический кастинг и опись: правка внешности должна перенести
// описание из черновика, но не вправе стереть другую публикацию между подготовкой и записью.
func preparedProject(t *testing.T) (string, any) {
	t.Helper()
	project := t.TempDir()
	input := `{"schema_version":1,"entities":[{"id":"world","kind":"world","name":"Мир","short_name":"Мир","role":"Обстановка","appearance":"Свет","images":[],"initial_state":{}},{"id":"beacon","kind":"prop","name":"Маяк","short_name":"Маяк","role":"Ориентир","appearance":"Описание из черновика","images":[],"initial_state":{}}],"properties":{"world":[],"prop":[]}}`
	for name, text := range map[string]string{
		"plan/cast.json":       input,
		"source/manifest.json": `{"schema_version":1,"references":[{"id":"beacon","description":"Прежнее описание","files":[]}]}`,
	} {
		path := filepath.Join(project, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	value, err := dynvalue.Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	return project, value
}

// TestPreparedPublicationRejectsNewSource фиксирует последовательность Prepare → другая
// публикация → Publish: отказ обязан произойти до любой замены и сохранить точные новые байты.
func TestPreparedPublicationRejectsNewSource(t *testing.T) {
	for _, name := range []string{"source/manifest.json", "plan/cast.json", "удалённая опись"} {
		t.Run(name, func(t *testing.T) {
			project, input := preparedProject(t)
			prepared, err := Prepare(project, input)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(project, filepath.FromSlash(name))
			lock := projectfs.LockProject(project)
			if name == "удалённая опись" {
				err = os.Remove(sources.ManifestPath(project))
			} else {
				data, readErr := os.ReadFile(path)
				if readErr != nil {
					err = readErr
				} else {
					// Новые байты представляют отдельную уже завершённую публикацию.
					data = bytes.ReplaceAll(data, []byte("Прежнее описание"), []byte("Новое описание исходников"))
					data = bytes.ReplaceAll(data, []byte("Ориентир"), []byte("Новая роль"))
					err = projectfs.WriteFile(path, data, 0)
				}
			}
			lock.Changed()
			lock.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			beforeManifest, manifestErr := os.ReadFile(sources.ManifestPath(project))
			beforeCast, err := os.ReadFile(Path(project))
			if err != nil {
				t.Fatal(err)
			}
			originalWrite := writeFile
			writes := 0
			writeFile = func(path string, data []byte) error { writes++; return originalWrite(path, data) }
			t.Cleanup(func() { writeFile = originalWrite })
			if _, err := prepared.Publish(); err == nil || !strings.Contains(err.Error(), "изменились после подготовки") {
				t.Fatalf("устаревшая подготовка не отклонена: %v", err)
			}
			if writes != 0 {
				t.Fatalf("до отказа начались замены: %d", writes)
			}
			afterManifest, afterErr := os.ReadFile(sources.ManifestPath(project))
			afterCast, err := os.ReadFile(Path(project))
			if err != nil || !bytes.Equal(beforeCast, afterCast) || !bytes.Equal(beforeManifest, afterManifest) || os.IsNotExist(manifestErr) != os.IsNotExist(afterErr) {
				t.Fatalf("отказ изменил исходники или кастинг: %v, %v", err, afterErr)
			}
		})
	}
}

// TestPreparedPublicationAllowsAcceptanceTransfer доказывает, что перенос приёмки между
// подготовкой и канонической записью не отменяет сохранение и не меняет намерение описания.
func TestPreparedPublicationAllowsAcceptanceTransfer(t *testing.T) {
	project, input := preparedProject(t)
	prepared, err := Prepare(project, input)
	if err != nil {
		t.Fatal(err)
	}
	lock := projectfs.LockProject(project)
	err = projectfs.WriteFile(filepath.Join(project, "plan", "production-status.json"), []byte(`{"shots":{},"current_animatic_status":"review"}`), 0)
	lock.Changed()
	lock.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prepared.Publish(); err != nil {
		t.Fatal(err)
	}
	manifest := sources.ReadManifest(project)
	references, _ := dynvalue.AsArray(dynvalue.Get(manifest, "references"))
	if len(references) != 1 || dynvalue.Get(references[0], "description") != "Описание из черновика" {
		t.Fatal("каноническое описание не получило намерение черновика")
	}
}

// TestSaveLockedUsesOuterPublication проверяет вложенную запись референса без повторного
// захвата нерекурсивного project lock: подготовка и публикация используют уже взятую границу.
func TestSaveLockedUsesOuterPublication(t *testing.T) {
	project, input := preparedProject(t)
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if _, err := SaveLocked(project, input); err != nil {
		t.Fatal(err)
	}
}
