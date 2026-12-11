package buildanimatic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/projectfs"
	"songframe/internal/sceneregistry"
	"songframe/internal/shoteffects"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// materialJSON записывает синтетические данные; медиа — текстовые маркеры, не кодеки.
func materialJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(data))
}

// materialProject создаёт два независимых входа: принятое видео и текстовую карточку.
// Данные заданы явно и не зависят от эталона, реального клипа или установленного профиля.
func materialProject(t *testing.T) string {
	t.Helper()
	publicationState(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "plan/project.json"), `{"schema_version":1,"name":"Синтетическая сборка","animatic_video":"film.mp4","fps":30}`)
	writeFile(t, filepath.Join(root, "plan/scenes.json"), `{"schema_version":1,"fps":30,"audio":{"path":"source/track.mp3","end_seconds":"0.8"},"references":{},"sequences":[{"id":"part","title":"Часть"}],"scenes":[{"id":"M01","original":"M01","sequence":"part","start_frame":0,"end_frame_exclusive":12,"camera":"Статика","action":"Синтетическое действие А","references":[],"continuity":"","state_from":null,"state_changes":{}},{"id":"M02","original":"M02","sequence":"part","start_frame":12,"end_frame_exclusive":24,"camera":"Статика","action":"Синтетическое действие Б","references":[],"continuity":"","state_from":null,"state_changes":{}}]}`)
	writeFile(t, filepath.Join(root, "source/track.mp3"), "песня версии А")
	writeFile(t, filepath.Join(root, "assets/shots/M01/video.mp4"), "видео версии А")
	writeFile(t, filepath.Join(root, "plan/animatic/cards/M02.png"), "карточка версии А")
	digest, err := sha(filepath.Join(root, "assets/shots/M01/video.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	materialJSON(t, filepath.Join(root, "assets/shots/M01/manifest.json"), map[string]any{"shot": "M01", "accepted_edit": map[string]any{"fps": 30, "frames": 12, "video": map[string]any{"path": "video.mp4", "sha256": digest}}})
	registry, err := sceneregistry.AnimaticDigestFile(filepath.Join(root, "plan/scenes.json"))
	if err != nil {
		t.Fatal(err)
	}
	card, err := sha(filepath.Join(root, "plan/animatic/cards/M02.png"))
	if err != nil {
		t.Fatal(err)
	}
	materialJSON(t, filepath.Join(root, "plan/animatic/cards/manifest.json"), map[string]any{"registry_sha256": registry, "project_inputs": map[string]any{"name": "Синтетическая сборка"}, "reference_hashes": map[string]any{}, "cards": map[string]any{"M02": map[string]any{"path": "plan/animatic/cards/M02.png", "sha256": card}}})
	return root
}

// materialProbe — контейнер stub-видео: параметры, которые читает настоящий код сборки,
// и маркер фактически прочитанных источников, который проверяет тест независимо от рецепта.
func materialProbe(frames, chapters int, marker string) []byte {
	v := map[string]any{"streams": []any{map[string]any{"codec_type": "video", "width": 1920, "height": 1080, "r_frame_rate": "30/1", "nb_frames": strconv.Itoa(frames), "duration": float64(frames) / 30}, map[string]any{"codec_type": "audio", "channels": 2, "sample_rate": "44100", "duration": float64(frames) / 30}}, "chapters": make([]any, chapters), "material": marker}
	data, _ := json.Marshal(v)
	return data
}

// materialRuntime подменяет обе границы медиа непосредственно: внешние программы даже
// не ищутся. Stub кодирования читает настоящий путь -i, поэтому проверяет закрепление байтов.
func materialRuntime(t *testing.T, during func([]string)) {
	t.Helper()
	previousRun, previousAudio := run, audioDuration
	t.Cleanup(func() { run, audioDuration = previousRun, previousAudio })
	audioDuration = func(_ context.Context, path string) (toolrt.Decimal, error) {
		if !strings.Contains(path, "songframe-animatic-sources-") {
			t.Fatalf("звук прочитан вне снимка: %s", path)
		}
		if _, err := os.ReadFile(path); err != nil {
			return toolrt.Decimal{}, err
		}
		return toolrt.NewDecimal("0.8")
	}
	run = func(ctx context.Context, _ string, args ...string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(args) == 1 && args[0] == "-version" {
			return []byte("подставной кодировщик\n"), nil
		}
		target := args[len(args)-1]
		if strings.Contains(strings.Join(args, " "), "-show_streams") {
			data, err := os.ReadFile(target)
			if err != nil {
				return nil, err
			}
			if json.Valid(data) {
				return data, nil
			}
			return materialProbe(12, 0, string(data)), nil
		}
		if isNullDecode(args) {
			return nil, nil
		}
		if during != nil {
			during(args)
		}
		frames, chapters := 0, 0
		var inputs []string
		for i, arg := range args {
			if i+1 < len(args) {
				switch arg {
				case "-frames:v":
					frames, _ = strconv.Atoi(args[i+1])
				case "-i":
					inputs = append(inputs, args[i+1])
				}
			}
		}
		marker := ""
		if frames > 0 {
			for _, path := range inputs {
				data, err := os.ReadFile(path)
				if err != nil {
					return nil, err
				}
				marker += string(data) + "|"
			}
		} else {
			if len(inputs) != 3 {
				return nil, fmt.Errorf("неожиданный вызов: %v", args)
			}
			listing, err := os.ReadFile(inputs[0])
			if err != nil {
				return nil, err
			}
			for _, line := range strings.Split(strings.TrimSpace(string(listing)), "\n") {
				path := strings.TrimSuffix(strings.TrimPrefix(line, "file '"), "'")
				data, err := os.ReadFile(path)
				if err != nil {
					return nil, err
				}
				var info map[string]any
				if err := json.Unmarshal(data, &info); err != nil {
					return nil, err
				}
				marker += info["material"].(string)
			}
			track, err := os.ReadFile(inputs[1])
			if err != nil {
				return nil, err
			}
			marker += string(track)
			metadata, err := os.ReadFile(inputs[2])
			if err != nil {
				return nil, err
			}
			chapters = strings.Count(string(metadata), "[CHAPTER]")
			frames = 24
		}
		return nil, os.WriteFile(target, materialProbe(frames, chapters, marker), 0o600)
	}
}

// TestMaterialSnapshotCache кодирует card/video/две опоры при краткой подмене живых
// файлов. Подмена возвращается до финальной сверки, поэтому проверяется сам источник кэша.
func TestMaterialSnapshotCache(t *testing.T) {
	for _, media := range []string{"card", "video", "keyframes"} {
		t.Run(media, func(t *testing.T) {
			root := t.TempDir()
			path := "assets/input.mp4"
			last := "assets/last.png"
			writeFile(t, filepath.Join(root, path), "исходный первый материал")
			writeFile(t, filepath.Join(root, last), "исходный последний материал")
			digest, _ := sha(filepath.Join(root, path))
			lastDigest, _ := sha(filepath.Join(root, last))
			shot := toolcli.Record("id", "M09", "media", media, "path", path, "sha256", digest, "frames", toolrt.NewInt(12))
			if media == "keyframes" {
				shot.Set("path_last", last)
				shot.Set("sha256_last", lastDigest)
			}
			materialRuntime(t, func(args []string) {
				for i, arg := range args {
					if arg == "-i" {
						if strings.HasPrefix(args[i+1], root+string(filepath.Separator)) {
							t.Fatal("кодировщик открыл живой вход")
						}
					}
				}
				writeFile(t, filepath.Join(root, path), "временная подмена первого")
				writeFile(t, filepath.Join(root, last), "временная подмена последнего")
			})
			cache := &artifactCache{directory: t.TempDir()}
			result, err := segment(context.Background(), cache, root, shot, "stub", 30)
			if err != nil {
				t.Fatal(err)
			}
			data := string(readFile(t, result))
			if strings.Contains(data, "подмена") || !strings.Contains(data, "исходный первый") || (media == "keyframes" && !strings.Contains(data, "исходный последний")) {
				t.Fatalf("кэш содержит чужие кадры: %s", data)
			}
			writeFile(t, filepath.Join(root, path), "исходный первый материал")
			writeFile(t, filepath.Join(root, last), "исходный последний материал")
			again, err := segment(context.Background(), cache, root, shot, "stub", 30)
			if err != nil || again != result || !cache.events[len(cache.events)-1].hit {
				t.Fatalf("неверное повторное получение: %v", err)
			}
		})
	}
}

// TestMaterialSnapshotRejectsChangedBeforePin не записывает квитанцию при смене байтов
// между расчётом рецепта и закреплением; после возврата источника кэш строится заново.
func TestMaterialSnapshotRejectsChangedBeforePin(t *testing.T) {
	root := t.TempDir()
	path := "card.png"
	writeFile(t, filepath.Join(root, path), "первая карточка")
	digest, _ := sha(filepath.Join(root, path))
	shot := toolcli.Record("id", "M09", "path", path, "sha256", digest, "media", "card", "frames", toolrt.NewInt(12))
	writeFile(t, filepath.Join(root, path), "чужая карточка")
	cache := &artifactCache{directory: t.TempDir()}
	materialRuntime(t, nil)
	if _, err := segment(context.Background(), cache, root, shot, "stub", 30); err == nil {
		t.Fatal("подмена до pin принята")
	}
	files, _ := filepath.Glob(filepath.Join(cache.directory, "segments", "*.json"))
	if len(files) > 0 {
		t.Fatal("записана ложная квитанция")
	}
}

// materialAddEffect меняет выбор материала через существующий формат рецепта,
// оставляя чистое принятое видео и его манифест неизменными.
func materialAddEffect(t *testing.T, root string) {
	t.Helper()
	sourceSHA, _ := sha(filepath.Join(root, "assets/shots/M01/video.mp4"))
	path := "assets/effects/M01/video-new.mp4"
	writeFile(t, filepath.Join(root, path), "новый эффект")
	outputSHA, _ := sha(filepath.Join(root, path))
	steps, err := shoteffects.Apply([]shoteffects.Step{{Effect: "grain"}})
	if err != nil {
		t.Fatal(err)
	}
	materialJSON(t, filepath.Join(root, "assets/effects/M01/recipe.json"), shoteffects.Recipe{SchemaVersion: shoteffects.SchemaVersion, Shot: "M01", Source: shoteffects.File{Path: "assets/shots/M01/video.mp4", SHA256: sourceSHA}, FPS: 30, Frames: 12, Steps: steps, Output: shoteffects.File{Path: path, SHA256: outputSHA}})
}

// TestMaterialPublicationSelection отделяет проверку выбора от прежних путей:
// появление/снятие эффекта отменяет latest, допускаемые generation/format не отменяют.
func TestMaterialPublicationSelection(t *testing.T) {
	for _, change := range []string{"add-effect", "remove-effect", "accepted-path", "card-accepted", "new-keyframes", "generation", "registry-format", "cancel"} {
		t.Run(change, func(t *testing.T) {
			root := materialProject(t)
			materialRuntime(t, nil)
			if change == "remove-effect" {
				materialAddEffect(t, root)
			}
			if _, err := Build(context.Background(), root, false, func(string) error { return nil }); err != nil {
				t.Fatal(err)
			}
			latest := filepath.Join(root, "plan/animatic/latest")
			before := map[string]string{}
			for _, name := range []string{"film.mp4", "manifest.json", "README.md"} {
				before[name] = string(readFile(t, filepath.Join(latest, name)))
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			once := false
			_, err := Build(ctx, root, false, func(string) error {
				if once {
					return nil
				}
				once = true
				lock := projectfs.LockProject(root)
				defer lock.Unlock()
				switch change {
				case "add-effect":
					materialAddEffect(t, root)
				case "remove-effect":
					if err := os.Remove(filepath.Join(root, "assets/effects/M01/recipe.json")); err != nil {
						t.Fatal(err)
					}
				case "accepted-path":
					old := filepath.Join(root, "assets/shots/M01/manifest.json")
					text := string(readFile(t, old))
					writeFile(t, filepath.Join(root, "assets/shots/M01/other.mp4"), "видео версии А")
					writeFile(t, old, strings.ReplaceAll(text, "video.mp4", "other.mp4"))
				case "card-accepted":
					writeFile(t, filepath.Join(root, "assets/shots/M02/video.mp4"), "новая приёмка")
					digest, _ := sha(filepath.Join(root, "assets/shots/M02/video.mp4"))
					materialJSON(t, filepath.Join(root, "assets/shots/M02/manifest.json"), map[string]any{"shot": "M02", "accepted_edit": map[string]any{"fps": 30, "frames": 12, "video": map[string]any{"path": "video.mp4", "sha256": digest}}})
				case "new-keyframes":
					// Текущий отпечаток принадлежит существующему владельцу постановки.
					current := acceptance.CurrentShotFingerprint(root, "M02")
					if current == "" {
						t.Fatal("не найден текущий отпечаток")
					}
					path := filepath.Join(root, "plan/batches/fresh")
					writeFile(t, filepath.Join(path, "first.png"), "новая опора")
					materialJSON(t, filepath.Join(path, "workflow.json"), map[string]any{"shot": "M02", "stage": "keyframes_approved", "scene_sha256": current, "keyframes": []any{map[string]any{"id": "first", "path": "first.png", "approved": true}}})
				case "generation":
					writeFile(t, filepath.Join(root, "plan/project.json"), `{"schema_version":1,"name":"Синтетическая сборка","animatic_video":"film.mp4","fps":30,"generation":{"video":{"provider":"test","model":"другая"}}}`)
				case "registry-format":
					var value any
					if err := json.Unmarshal(readFile(t, filepath.Join(root, "plan/scenes.json")), &value); err != nil {
						t.Fatal(err)
					}
					data, _ := json.MarshalIndent(value, "", "  ")
					writeFile(t, filepath.Join(root, "plan/scenes.json"), string(data)+"\n")
				case "cancel":
					cancel()
				}
				lock.Changed()
				return nil
			})
			allowed := change == "generation" || change == "registry-format"
			if allowed {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				if err == nil {
					t.Fatal("смена выбранного материала опубликована")
				}
				if change == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				for name, want := range before {
					if string(readFile(t, filepath.Join(latest, name))) != want {
						t.Fatalf("изменён %s", name)
					}
				}
			}
		})
	}
}

// TestMaterialPublicationPinnedInputs временно подменяет все живые входы на время
// каждого чтения исполнителя и возвращает их до сверки. Готовые байты и кэш должны
// происходить из закреплённой версии, даже когда финальная проверка не видит подмены.
func TestMaterialPublicationPinnedInputs(t *testing.T) {
	root := materialProject(t)
	materialRuntime(t, nil)
	mock := run
	run = func(ctx context.Context, program string, args ...string) ([]byte, error) {
		encode := false
		for _, arg := range args {
			if arg == "-frames:v" || arg == "concat" {
				encode = true
			}
		}
		if !encode {
			return mock(ctx, program, args...)
		}
		previous := map[string][]byte{}
		for _, name := range []string{"assets/shots/M01/video.mp4", "plan/animatic/cards/M02.png", "source/track.mp3"} {
			path := filepath.Join(root, filepath.FromSlash(name))
			previous[path] = readFile(t, path)
			writeFile(t, path, "временная подмена")
		}
		data, err := mock(ctx, program, args...)
		for path, original := range previous {
			writeFile(t, path, string(original))
		}
		return data, err
	}
	if _, err := Build(context.Background(), root, false, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	output := string(readFile(t, filepath.Join(root, "plan/animatic/latest/film.mp4")))
	for _, want := range []string{"видео версии А", "карточка версии А", "песня версии А"} {
		if !strings.Contains(output, want) {
			t.Fatalf("нет материала %s: %s", want, output)
		}
	}
	if strings.Contains(output, "подмена") {
		t.Fatal("закодированы живые входы")
	}
}

// TestMaterialSnapshotRejectsChangedCopy проверяет сверку копии до квитанции кэша:
// исполнитель, изменивший собственный вход, не оставляет готовую запись старого рецепта.
func TestMaterialSnapshotRejectsChangedCopy(t *testing.T) {
	root := t.TempDir()
	path := "card.png"
	writeFile(t, filepath.Join(root, path), "первая карточка")
	digest, _ := sha(filepath.Join(root, path))
	shot := toolcli.Record("id", "M09", "path", path, "sha256", digest, "media", "card", "frames", toolrt.NewInt(12))
	materialRuntime(t, nil)
	mock := run
	run = func(ctx context.Context, program string, args ...string) ([]byte, error) {
		data, err := mock(ctx, program, args...)
		for _, arg := range args {
			if arg == "-frames:v" {
				for j, item := range args {
					if item == "-i" {
						writeFile(t, args[j+1], "испорченная копия")
					}
				}
				break
			}
		}
		return data, err
	}
	cache := &artifactCache{directory: t.TempDir()}
	if _, err := segment(context.Background(), cache, root, shot, "stub", 30); err == nil {
		t.Fatal("изменённая копия удостоверена")
	}
	files, _ := filepath.Glob(filepath.Join(cache.directory, "segments", "*.json"))
	if len(files) > 0 {
		t.Fatal("записана ложная квитанция")
	}
}

// TestMaterialPlanOnlyNeedsNoScratch сохраняет читающий контракт проверки входов:
// недоступный TMPDIR не требует места для копий, медиа-исполнитель не вызывается.
func TestMaterialPlanOnlyNeedsNoScratch(t *testing.T) {
	root := materialProject(t)
	materialRuntime(t, nil)
	audioDuration = func(_ context.Context, path string) (toolrt.Decimal, error) {
		if path != filepath.Join(root, "source/track.mp3") {
			t.Fatal("проверка создала копию песни")
		}
		return toolrt.NewDecimal("0.8")
	}
	run = func(context.Context, string, ...string) ([]byte, error) {
		t.Fatal("plan-only запустил кодировщик")
		return nil, nil
	}
	blocked := filepath.Join(t.TempDir(), "tmp-file")
	writeFile(t, blocked, "файл вместо временной папки")
	t.Setenv("TMPDIR", blocked)
	report, err := Build(context.Background(), root, true, func(string) error { t.Fatal("plan-only кодирует фрагменты"); return nil })
	if err != nil || report.Value("build_started") != false {
		t.Fatalf("проверка требует staging: %v", err)
	}
}
