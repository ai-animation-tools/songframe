package production_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/production"
	"songframe/internal/tools"
)

// speechStep — шаг сценария PrepareSpeech домена cut-speech (service.json): вызов на пакете с
// границами или без, правка файлов до вызова, ожидаемый исход и содержимое audio/ пакета после.
type speechStep struct {
	Label      string             `json:"label"`
	PackageDir string             `json:"packageDir"`
	Bounds     *production.Bounds `json:"bounds"`
	Write      map[string]string  `json:"write"`
	Result     map[string]any     `json:"result"`
	Error      map[string]any     `json:"error"`
	Stderr     string             `json:"stderr"`
	Audio      map[string]struct {
		Text   *string `json:"text"`
		SHA256 string  `json:"sha256"`
		Bytes  int     `json:"bytes"`
	} `json:"audio"`
}

// TestPrepareSpeechGolden — PrepareSpeech на образце checks-base с настоящим cut_speech (FFmpeg,
// песня MP3): предложенный и явный срез, замена прежнего среза, отказы проверок и инструмента
// (с удалением прежнего WAV), отправленная попытка, пакет без shot и папка не пакета. SHA-256 WAV (декодирование MP3) сверяется только при той же версии FFmpeg.
func TestPrepareSpeechGolden(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("нет ffmpeg в PATH")
	}
	var document struct {
		FFmpegVersion string            `json:"ffmpegVersion"`
		Inputs        map[string]string `json:"inputs"`
		Steps         []speechStep      `json:"steps"`
	}
	if err := json.Unmarshal(golden.ReadFile(t, "cut-speech", "service.json"), &document); err != nil {
		t.Fatal(err)
	}
	version, _ := exec.Command("ffmpeg", "-version").Output()
	sameFFmpeg := strings.SplitN(string(version), "\n", 2)[0] == document.FFmpegVersion

	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project = filepath.Join(project, "project")
	copyTree(t, filepath.Join("..", "..", "testdata", "golden", "checks-base", "project"), project)
	// Пакет отправленной попытки — копия M03-attempt-01 с запросом, как в случаях эталона.
	copyTree(t, filepath.Join(project, "plan", "batches", "M03-attempt-01"), filepath.Join(project, "plan", "batches", "M03-attempt-02"))
	write := func(rel, text string) {
		path := filepath.Join(project, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for rel, text := range document.Inputs {
		write(rel, text)
	}
	messages := map[string]string{
		"bounds":          production.SpeechBoundsInvalid,
		"submitted":       production.SubmittedSpeechImmutable,
		"missing":         production.PackageMissing,
		"folder":          production.PackageFolderRequired,
		"keyframesReview": production.TextKeyframesReview,
	}
	const audioDir = "plan/batches/M03-attempt-01/audio"
	audio := filepath.Join(project, audioDir)
	var called, allowCut bool
	service := production.New(production.Options{Run: func(ctx context.Context, root, name string, args []string) (tools.Result, error) {
		if called || !allowCut || root != project || name != "cut_speech" {
			t.Fatalf("лишний или неверный вызов %s %q", name, args)
		}
		called = true
		for _, file := range []string{"speech.wav", "audio-recipe.json"} {
			if _, err := os.Stat(filepath.Join(audio, file)); !os.IsNotExist(err) {
				t.Fatalf("до среза не удалён %s: %v", file, err)
			}
		}
		return tools.RunContext(ctx, root, name, args)
	}})
	for _, step := range document.Steps {
		t.Log(step.Label)
		for rel, text := range step.Write {
			write(rel, text)
		}
		dir := strings.ReplaceAll(step.PackageDir, "<project>", project)
		if step.Label == "submitted" {
			// Вторая попытка скопирована до первого среза. Дадим ей готовую пару
			// WAV и рецепта, чтобы удаление в отправленном пакете было заметно.
			copyTree(t, audio, filepath.Join(project, dir, "audio"))
		}
		called, allowCut = false, step.Error == nil
		before := golden.TreeFiles(t, project)
		view, err := service.PrepareSpeech(project, dir, step.Bounds)
		for path := range golden.Changes(before, golden.TreeFiles(t, project)) {
			if !allowCut || (path != audioDir+"/speech.wav" && path != audioDir+"/audio-recipe.json") {
				t.Fatalf("%s: изменён файл %s", step.Label, path)
			}
		}
		if !called && allowCut {
			t.Fatal("пропущен запуск cut_speech")
		}
		switch {
		case step.Error != nil || step.Stderr != "":
			want := step.Stderr
			if step.Error != nil {
				want = golden.Message(t, step.Error, messages)
			}
			if err == nil || view != nil || strings.ReplaceAll(err.Error(), project, "<project>") != want {
				t.Fatalf("ожидался отказ %q без пакета, получено %v, %v", want, view, err)
			}
		case err != nil:
			t.Fatal(err)
		default:
			step.Result["stageLabel"] = golden.Message(t, step.Result["stageLabel"].(map[string]any), messages)
			want, err := json.Marshal(step.Result)
			if err != nil {
				t.Fatal(err)
			}
			golden.AssertValue(t, want, view, project)
		}
		entries, err := os.ReadDir(audio)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		names := []string{}
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		want := slices.Sorted(maps.Keys(step.Audio))
		if !slices.Equal(names, want) {
			t.Fatalf("%s: audio/ %v, ожидалось %v", step.Label, names, want)
		}
		for name, expected := range step.Audio {
			data, err := os.ReadFile(filepath.Join(audio, name))
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case expected.Text != nil:
				want := *expected.Text
				if !sameFFmpeg {
					// Декодирование MP3 зависит от версии. Рецепт всё равно обязан
					// ссылаться именно на WAV этой попытки.
					wav, err := os.ReadFile(filepath.Join(audio, "speech.wav"))
					if err != nil {
						t.Fatal(err)
					}
					sum := sha256.Sum256(wav)
					want = strings.Replace(want, step.Audio["speech.wav"].SHA256, hex.EncodeToString(sum[:]), 1)
				}
				if string(data) != want {
					t.Fatalf("%s: рецепт не совпадает с ожидаемым", name)
				}
			default:
				sum := sha256.Sum256(data)
				if len(data) != expected.Bytes || (sameFFmpeg && hex.EncodeToString(sum[:]) != expected.SHA256) {
					t.Fatalf("%s: %s %x (%d байт), ожидалось %s (%d)", step.Label, name, sum, len(data), expected.SHA256, expected.Bytes)
				}
			}
		}
	}
}
