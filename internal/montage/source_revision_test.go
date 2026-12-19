package montage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/jobs"
	"songframe/internal/projectfs"
	"songframe/internal/sourceedit"
	"songframe/internal/timing"
	"songframe/internal/tools"
)

// revisionWrite записывает явно заданную текстовую синтетику без медиа-программ.
func revisionWrite(t *testing.T, root, name, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// revisionJSON задаёт вход теста, не формируя ожидания из результата проверяемой операции.
func revisionJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// revisionProject создаёт один план и проверяемые текстовые файлы видео/песни.
func revisionProject(t *testing.T) (string, *dynvalue.Object) {
	t.Helper()
	root := t.TempDir()
	revisionWrite(t, root, "plan/project.json", `{"schema_version":1,"name":"Монтажная проба","fps":30,"animatic_video":"preview.mp4"}`)
	revisionWrite(t, root, "plan/scenes.json", `{"schema_version":1,"fps":30,"audio":{"path":"source/track.mp3","end_seconds":1},"sequences":[{"id":"intro","title":"Начало"}],"scenes":[{"id":"M01","sequence":"intro","start_frame":0,"end_frame_exclusive":30,"action":"Свет загорается."}]}`)
	revisionWrite(t, root, "assets/shots/M01/video.mp4", "исходное видео")
	revisionWrite(t, root, "source/track.mp3", "исходная песня")
	revisionWrite(t, root, "source/text.md", "Свет загорается.")
	videoSHA, err := fileHash(filepath.Join(root, "assets/shots/M01/video.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	trackSHA, err := fileHash(filepath.Join(root, "source/track.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	revisionWrite(t, root, "source/manifest.json", revisionJSON(t, map[string]any{"track": map[string]any{"path": "track.mp3", "sha256": trackSHA, "duration_seconds": 1}}))
	revisionWrite(t, root, "assets/shots/M01/manifest.json", revisionJSON(t, map[string]any{"shot": "M01", "accepted_edit": map[string]any{"frames": 30, "fps": 30, "video": map[string]any{"path": "video.mp4", "sha256": videoSHA}}}))
	view, err := ViewProject(root)
	if err != nil {
		t.Fatal(err)
	}
	var manifests any
	if err := json.Unmarshal(view.ManifestSha256, &manifests); err != nil {
		t.Fatal(err)
	}
	value := map[string]any{"schema_version": 1, "name": "Сохранённый монтаж", "base_scenes_sha256": view.ScenesSha256, "base_manifest_sha256": manifests, "note": "Пользовательская заметка", "audio": map[string]any{"path": "source/track.mp3", "source_sha256": trackSHA, "start_frame": 0, "end_frame_exclusive": 30}, "clips": []any{map[string]any{"id": "clip-1", "scene": "M01", "path": "assets/shots/M01/video.mp4", "source_sha256": videoSHA, "kind": "video", "source_start_frame": 0, "source_end_frame_exclusive": 30, "source_frames": 30}}}
	draft, err := dynvalue.Parse([]byte(revisionJSON(t, value)))
	if err != nil {
		t.Fatal(err)
	}
	return root, draft.(*dynvalue.Object)
}

// revisionClip возвращает единственный участок синтетического черновика.
func revisionClip(draft *dynvalue.Object) *dynvalue.Object {
	clips, _ := dynvalue.AsArray(draft.Value("clips"))
	return clips[0].(*dynvalue.Object)
}

// TestDraftSourceVersionsRemainEditable сохраняет старую запись при подмене и исчезновении
// файлов. Чтение/запись не добавляет текущие отпечатки или длины и сохраняет расширения.
func TestDraftSourceVersionsRemainEditable(t *testing.T) {
	for _, change := range []string{"legacy", "changed", "missing", "short-stored"} {
		t.Run(change, func(t *testing.T) {
			root, draft := revisionProject(t)
			clip := revisionClip(draft)
			audio := draft.Value("audio").(*dynvalue.Object)
			if change == "legacy" {
				clip.Delete("source_sha256")
				audio.Delete("source_sha256")
			}
			clip.Set("source_frames", nil)
			if change == "short-stored" {
				clip.Set("source_frames", 20.0)
			}
			want := string(encode(draft))
			saved, err := Save(root, draft, nil)
			if err != nil {
				t.Fatal(err)
			}
			if change == "missing" {
				if err := os.Remove(filepath.Join(root, "assets/shots/M01/video.mp4")); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(filepath.Join(root, "source/track.mp3")); err != nil {
					t.Fatal(err)
				}
			} else {
				revisionWrite(t, root, "assets/shots/M01/video.mp4", "новый короткий ролик")
				revisionWrite(t, root, "source/track.mp3", "новая песня")
			}
			loaded, err := Load(root, saved.ID)
			if err != nil {
				t.Fatal(err)
			}
			if string(encode(loaded)) != want {
				t.Fatal("чтение присвоило новую версию или метаданные")
			}
			if _, err := Save(root, loaded, &saved.ID); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(root, "plan/montage", saved.ID+".json"))
			if err != nil || string(data) != want {
				t.Fatalf("запись изменила черновик: %v", err)
			}
		})
	}
}

// TestMontageCatalogUsesActualSourceBytes не доверяет прежнему дескриптору и времени файла:
// повтор того же пути выдаёт новую версию без старой длины; песня также удостоверяется байтами.
func TestMontageCatalogUsesActualSourceBytes(t *testing.T) {
	root, _ := revisionProject(t)
	before, err := ViewProject(root)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "assets/shots/M01/video.mp4")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	revisionWrite(t, root, "assets/shots/M01/video.mp4", "другое видео А")
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	revisionWrite(t, root, "source/track.mp3", "другая песня А")
	after, err := ViewProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Sources) != 1 || len(after.Sources) != 1 || before.Sources[0].Sha256 == after.Sources[0].Sha256 || after.Sources[0].Frames != nil {
		t.Fatalf("каталог смешал версии: %+v %+v", before.Sources, after.Sources)
	}
	if before.TrackSha256 == nil || after.TrackSha256 == nil || *before.TrackSha256 == *after.TrackSha256 || after.Duration != nil {
		t.Fatal("каталог присвоил новой песне прежнюю квитанцию")
	}
}

// TestMontageExecutionRejectsUnboundSources доказывает отказ обеих исполняемых операций
// до любого файла или задания при отсутствии версии, подмене и исчезновении входов.
func TestMontageExecutionRejectsUnboundSources(t *testing.T) {
	for _, operation := range []string{"export", "apply"} {
		for _, change := range []string{"legacy-video", "legacy-audio", "changed-video", "changed-audio", "missing-video", "missing-audio"} {
			t.Run(operation+"/"+change, func(t *testing.T) {
				root, draft := revisionProject(t)
				switch change {
				case "legacy-video":
					revisionClip(draft).Delete("source_sha256")
				case "legacy-audio":
					draft.Value("audio").(*dynvalue.Object).Delete("source_sha256")
				case "changed-video":
					revisionWrite(t, root, "assets/shots/M01/video.mp4", "видео заменено")
				case "changed-audio":
					revisionWrite(t, root, "source/track.mp3", "песня заменена")
				case "missing-video":
					if err := os.Remove(filepath.Join(root, "assets/shots/M01/video.mp4")); err != nil {
						t.Fatal(err)
					}
				case "missing-audio":
					if err := os.Remove(filepath.Join(root, "source/track.mp3")); err != nil {
						t.Fatal(err)
					}
				}
				before := treeText(t, root)
				starter := &fakeJobs{}
				service := NewWithRunner(starter, func(context.Context, string, string, []string) (tools.Result, error) {
					t.Fatal("отказ запустил исполнитель")
					return tools.Result{}, nil
				})
				var err error
				if operation == "export" {
					_, err = service.Export(root, draft)
				} else {
					_, err = service.Apply(root, draft)
				}
				if err == nil || len(starter.started) != 0 || !reflect.DeepEqual(before, treeText(t, root)) {
					t.Fatalf("нет отказа до файлов/заданий: %v, заданий %d", err, len(starter.started))
				}
			})
		}
	}
}

// revisionRunner читает только закреплённые текстовые источники и создаёт контейнер-заглушку
// с квитанцией результата. Настоящие build_review/tools.RunContext не вызываются.
func revisionRunner(t *testing.T, root string, during func(string, *dynvalue.Object)) Runner {
	t.Helper()
	return func(_ context.Context, project, tool string, args []string) (tools.Result, error) {
		if project != root || tool != "build_review" || len(args) != 4 {
			t.Fatalf("неожиданный исполнитель: %s %v", tool, args)
		}
		recipe, err := readObject(args[1], "рецепт теста")
		if err != nil {
			return tools.Result{}, err
		}
		if during != nil {
			during(args[3], recipe)
		}
		clips, _ := dynvalue.AsArray(recipe.Value("shots"))
		items := append(append([]any{}, clips...), recipe.Value("audio"))
		text := ""
		for _, raw := range items {
			item := raw.(*dynvalue.Object)
			name := item.Value("path").(string)
			if !strings.Contains(name, "review-manual-") || !strings.Contains(name, "/sources/") {
				t.Fatalf("исполнитель читает живой источник: %s", name)
			}
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
			if err != nil {
				return tools.Result{}, err
			}
			text += string(data) + "|"
		}
		if err := os.WriteFile(args[3], []byte(text), 0o600); err != nil {
			return tools.Result{}, err
		}
		digest, err := fileHash(args[3])
		if err != nil {
			return tools.Result{}, err
		}
		metadata := dynvalue.NewObject()
		metadata.Set("video_sha256", digest)
		metadata.Set("total_frames", 30.0)
		metadata.Set("output", args[3])
		metadata.Set("note", "Сохранить неизвестное поле.")
		if err := os.WriteFile(strings.TrimSuffix(args[3], ".mp4")+".json", encode(metadata), 0o600); err != nil {
			return tools.Result{}, err
		}
		code := 0
		return tools.Result{Code: &code, Stdout: "Подставной результат."}, nil
	}
}

// TestMontageExportPinsSourceRevision проверяет счастливый экспорт и короткую подмену живых
// файлов во время runner: результат содержит сохранённые байты, старый сценарный снимок допустим.
func TestMontageExportPinsSourceRevision(t *testing.T) {
	for _, change := range []string{"same", "transient", "old-baseline"} {
		t.Run(change, func(t *testing.T) {
			root, draft := revisionProject(t)
			if change == "old-baseline" {
				draft.Set("base_scenes_sha256", strings.Repeat("a", 64))
				draft.Set("base_manifest_sha256", dynvalue.NewObject())
			}
			manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
			runner := revisionRunner(t, root, nil)
			if change == "transient" {
				underlying := runner
				runner = func(ctx context.Context, project, tool string, args []string) (tools.Result, error) {
					video, _ := os.ReadFile(filepath.Join(root, "assets/shots/M01/video.mp4"))
					track, _ := os.ReadFile(filepath.Join(root, "source/track.mp3"))
					revisionWrite(t, root, "assets/shots/M01/video.mp4", "временная подмена")
					revisionWrite(t, root, "source/track.mp3", "временная подмена")
					result, err := underlying(ctx, project, tool, args)
					revisionWrite(t, root, "assets/shots/M01/video.mp4", string(video))
					revisionWrite(t, root, "source/track.mp3", string(track))
					return result, err
				}
			}
			result, err := NewWithRunner(manager, runner).Export(root, draft)
			if err != nil {
				t.Fatal(err)
			}
			final, err := manager.Wait(context.Background(), result.Job.ID)
			if err != nil || final.Status != jobs.StatusDone {
				t.Fatalf("экспорт: %+v %v", final, err)
			}
			path, err := VideoPath(root, result.Video)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "исходное видео|исходная песня|" {
				t.Fatalf("байты экспорта: %s %v", data, err)
			}
			meta, err := readObject(strings.TrimSuffix(path, ".mp4")+".json", "результат")
			if err != nil || meta.Value("output") != path || meta.Value("note") != "Сохранить неизвестное поле." {
				t.Fatalf("квитанция: %+v %v", meta, err)
			}
		})
	}
}

// TestMontageExportRejectsAsyncRevision изменяет источник, копию или метаданные уже после
// запуска задания. Файл результата и его квитанция не публикуются, прочие файлы сохраняются.
func TestMontageExportRejectsAsyncRevision(t *testing.T) {
	for _, change := range []string{"source", "track", "pinned", "registry", "manifest", "recipe", "cancel"} {
		t.Run(change, func(t *testing.T) {
			root, draft := revisionProject(t)
			manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
			entered := make(chan struct{})
			release := make(chan struct{})
			runner := revisionRunner(t, root, func(_ string, _ *dynvalue.Object) { close(entered); <-release })
			result, err := NewWithRunner(manager, runner).Export(root, draft)
			if err != nil {
				t.Fatal(err)
			}
			<-entered
			lock := projectfs.LockProject(root)
			folder := filepath.ToSlash(filepath.Dir(result.Video))
			switch change {
			case "source":
				revisionWrite(t, root, "assets/shots/M01/video.mp4", "новое видео")
			case "track":
				revisionWrite(t, root, "source/track.mp3", "новая песня")
			case "pinned":
				revisionWrite(t, root, folder+"/sources/input-000.mp4", "изменённая копия")
			case "registry":
				revisionWrite(t, root, "plan/scenes.json", "новый сценарий")
			case "manifest":
				revisionWrite(t, root, "assets/shots/M01/manifest.json", "новый манифест")
			case "recipe":
				revisionWrite(t, root, folder+"/review-spec.json", "новый рецепт")
			case "cancel":
				manager.Cancel(result.Job.ID, "Проверка отмены")
			}
			lock.Changed()
			lock.Unlock()
			close(release)
			final, err := manager.Wait(context.Background(), result.Job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if final.Status == jobs.StatusDone {
				t.Fatal("задание приняло изменившуюся основу")
			}
			for _, name := range []string{result.Video, strings.TrimSuffix(result.Video, ".mp4") + ".json", folder + "/pending-review.mp4", folder + "/pending-review.json"} {
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(name))); !os.IsNotExist(err) {
					t.Fatalf("отказ оставил опубликованный/временный результат %s: %v", name, err)
				}
			}
		})
	}
}

// TestMontageExportRejectsChangesBeforeRunner останавливает отложенный шаг ещё до вызова
// исполнителя; fakeJobs лишь хранит спецификацию, поэтому поиск программ невозможен.
func TestMontageExportRejectsChangesBeforeRunner(t *testing.T) {
	for _, change := range []string{"source", "track", "pinned", "registry", "manifest", "recipe", "cancel"} {
		t.Run(change, func(t *testing.T) {
			root, draft := revisionProject(t)
			starter := &fakeJobs{}
			service := NewWithRunner(starter, func(context.Context, string, string, []string) (tools.Result, error) {
				t.Fatal("устаревший шаг вызвал runner")
				return tools.Result{}, nil
			})
			result, err := service.Export(root, draft)
			if err != nil {
				t.Fatal(err)
			}
			folder := filepath.ToSlash(filepath.Dir(result.Video))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch change {
			case "source":
				revisionWrite(t, root, "assets/shots/M01/video.mp4", "изменено до runner")
			case "track":
				revisionWrite(t, root, "source/track.mp3", "изменено до runner")
			case "pinned":
				revisionWrite(t, root, folder+"/sources/input-000.mp4", "изменена копия")
			case "registry":
				revisionWrite(t, root, "plan/scenes.json", "новый сценарий")
			case "manifest":
				revisionWrite(t, root, "assets/shots/M01/manifest.json", "новый комплект")
			case "recipe":
				revisionWrite(t, root, folder+"/review-spec.json", "новый рецепт")
			case "cancel":
				cancel()
			}
			if err := starter.started[0].Steps[0].Run(ctx, nil); err == nil {
				t.Fatal("отложенный шаг принял изменившиеся входы")
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(result.Video))); !os.IsNotExist(err) {
				t.Fatalf("отказ опубликовал файл: %v", err)
			}
		})
	}
}

// TestMontageApplyKeepsSelectedVersions передаёт инструменту применения именно выбранные
// версии и расширения черновика; fakeJobs ничего не исполняет и не читает медиа-программы.
func TestMontageApplyKeepsSelectedVersions(t *testing.T) {
	root, draft := revisionProject(t)
	starter := &fakeJobs{}
	service := NewWithRunner(starter, func(context.Context, string, string, []string) (tools.Result, error) {
		t.Fatal("подставное задание выполнено")
		return tools.Result{}, nil
	})
	before := string(encode(draft))
	_, err := service.Apply(root, draft)
	if err != nil {
		t.Fatal(err)
	}
	if len(starter.started) != 1 || len(starter.started[0].Steps) != 1 {
		t.Fatalf("неверное задание: %+v", starter.started)
	}
	args := starter.started[0].Steps[0].Args
	if len(args) != 2 || args[0] != "--spec" {
		t.Fatalf("аргументы: %v", args)
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(args[1])))
	if err != nil || string(data) != before {
		t.Fatalf("инструмент получил другой черновик: %v", err)
	}
}

// TestMontageCatalogCardVersion удостоверяет фактические PNG-байты того же пути без
// декодирования; отсутствие видео не теряет карточку из списка доступных материалов.
func TestMontageCatalogCardVersion(t *testing.T) {
	root, _ := revisionProject(t)
	if err := os.RemoveAll(filepath.Join(root, "assets/shots/M01")); err != nil {
		t.Fatal(err)
	}
	revisionWrite(t, root, "plan/animatic/cards/M01.png", "первая карточка")
	before, err := ViewProject(root)
	if err != nil {
		t.Fatal(err)
	}
	revisionWrite(t, root, "plan/animatic/cards/M01.png", "вторая карточка")
	after, err := ViewProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Sources) != 1 || len(after.Sources) != 1 || before.Sources[0].Sha256 == after.Sources[0].Sha256 || after.Sources[0].Kind != "card" {
		t.Fatalf("карточка потеряла версию: %+v %+v", before.Sources, after.Sources)
	}
}

// TestMontageCatalogDoesNotAssignUnverifiedLength оставляет длину неизвестной, когда
// descriptor вообще не удостоверяет байты; перенос текущего хеша не узаконивает старые frames.
func TestMontageCatalogDoesNotAssignUnverifiedLength(t *testing.T) {
	root, _ := revisionProject(t)
	revisionWrite(t, root, "assets/shots/M01/manifest.json", `{"shot":"M01","accepted_edit":{"frames":99,"fps":30,"video":{"path":"video.mp4"}}}`)
	view, err := ViewProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Sources) != 1 || view.Sources[0].Frames != nil || view.Sources[0].Sha256 == "" {
		t.Fatalf("недоказанная длина источника: %+v", view.Sources)
	}
}

// TestMontageExportFromSavedDraft проходит каталог с уже сохранённой записью внутри
// общей границы Export: повторный Load не должен рекурсивно брать тот же замок.
func TestMontageExportFromSavedDraft(t *testing.T) {
	root, draft := revisionProject(t)
	saved, err := Save(root, draft, nil)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	view, err := ViewProject(root)
	if err != nil || len(view.Saved) != 1 {
		t.Fatalf("каталог сохранённых: %+v %v", view, err)
	}
	starter := &fakeJobs{}
	_, err = NewWithRunner(starter, func(context.Context, string, string, []string) (tools.Result, error) {
		t.Fatal("fakeJobs исполнил runner")
		return tools.Result{}, nil
	}).Export(root, loaded)
	if err != nil || len(starter.started) != 1 {
		t.Fatalf("экспорт сохранённого черновика: %v", err)
	}
}

// TestMontageDraftReadIgnoresWriteGate сохраняет доступность исправляемой записи при
// запрете новых публикаций. Save в той же ситуации отказывает без изменения файла.
func TestMontageDraftReadIgnoresWriteGate(t *testing.T) {
	root, draft := revisionProject(t)
	saved, err := Save(root, draft, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := treeText(t, root)
	projectfs.SetWriteCheck("montage-draft-read", func(string) []string {
		return []string{"Подставная незавершённая публикация."}
	})
	t.Cleanup(func() { projectfs.SetWriteCheck("montage-draft-read", nil) })
	if _, err := Load(root, saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(root, draft, &saved.ID); err == nil {
		t.Fatal("Save проигнорировал шлюз")
	}
	if !reflect.DeepEqual(before, treeText(t, root)) {
		t.Fatal("отказ изменил черновик")
	}
}

// Новые слова с тем же номером и подмена аудио отключают только привязку.
func TestLyricBindingRequiresCurrentSources(t *testing.T) {
	for _, mode := range []string{"слова", "трек"} {
		t.Run(mode, func(t *testing.T) {
			root, _ := revisionProject(t)
			sha, err := fileHash(filepath.Join(root, "source/track.mp3"))
			if err != nil {
				t.Fatal(err)
			}
			revisionWrite(t, root, "source/description.md", "История")
			revisionWrite(t, root, "source/manifest.json", `{"schema_version":1,"track":{"path":"track.mp3","sha256":"`+sha+`","duration_seconds":1},"lyrics":{"path":"text.md"},"idea":{"path":"description.md"},"references":[]}`)
			revisionWrite(t, root, "plan/audio/timing.json", `{"version":2,"duration_decoded":1,"sha256":"`+sha+`","lyrics_sha256":"`+timing.LyricsFingerprint("Свет загорается.")+`","lines":[{"id":1,"source_line":1,"start":0.1,"end":0.8,"verified":true}],"sections":[]}`)
			v, err := ViewProject(root)
			if err != nil || len(v.LyricLines) != 1 {
				t.Fatal("нет исходной привязки", err)
			}
			if mode == "слова" {
				next := "Гаснет свет."
				if _, err = sourceedit.Save(t.Context(), root, sourceedit.Input{Lyrics: &sourceedit.TextInput{Text: &next}}, ""); err != nil {
					t.Fatal(err)
				}
			} else {
				revisionWrite(t, root, "source/track.mp3", "другой трек")
			}
			v, err = ViewProject(root)
			if err != nil {
				t.Fatal(err)
			}
			if len(v.LyricLines) > 0 || v.LyricProblem == nil || len(v.Sources) != 1 {
				t.Errorf("действует прежняя привязка: %v, проблемы: %v", v.LyricLines, v.Problems)
			}
		})
	}
}

// Завершение переобрезки оставляет прежний файл на диске после открытия.
func TestExportAfterRecutRequiresReselection(t *testing.T) {
	root, draft := revisionProject(t)
	saved, err := Save(root, draft, nil)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	const rel = "revisions/cut/video.mp4"
	const dir = "assets/shots/M01/"
	revisionWrite(t, root, dir+rel, "другой участок")
	sha, err := fileHash(filepath.Join(root, dir+rel))
	if err != nil {
		t.Fatal(err)
	}
	revisionWrite(t, root, dir+"manifest.json", revisionJSON(t, map[string]any{"shot": "M01", "accepted_edit": map[string]any{"frames": 30, "fps": 30, "video": map[string]any{"path": rel, "sha256": sha}}}))
	current, err := ViewProject(root)
	if err != nil || len(current.Sources) != 1 || current.Sources[0].Path != dir+rel {
		t.Fatalf("каталог %+v %v", current, err)
	}
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	service := NewWithRunner(manager, revisionRunner(t, root, nil))
	if _, err := service.Export(root, loaded); err == nil || !strings.Contains(err.Error(), "Выберите его заново") {
		t.Fatalf("нет отказа для предыдущего участка: %v", err)
	}
	if _, err := Save(root, loaded, &saved.ID); err != nil {
		t.Fatal(err)
	}
	clip := revisionClip(loaded.(*dynvalue.Object))
	clip.Set("path", dir+rel)
	clip.Set("source_sha256", sha)
	result, err := service.Export(root, loaded)
	if err != nil {
		t.Fatal(err)
	}
	final, err := manager.Wait(t.Context(), result.Job.ID)
	if err != nil || final.Status != jobs.StatusDone {
		t.Fatalf("повторный выбор: %v %v", final, err)
	}
}
