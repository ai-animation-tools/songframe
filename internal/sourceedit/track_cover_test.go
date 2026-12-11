package sourceedit_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/referenceimage"
	"songframe/internal/scenarioapply"
	"songframe/internal/sourceedit"
	"songframe/internal/sources"
)

// coverTrack собирает маленький ID3v2.3 APIC над текстовой аудиозаглушкой. Полный
// исходник и вложенная картинка сравниваются побайтово, без запуска медиакомпонентов.
func coverTrack(t *testing.T) (string, []byte, []byte) {
	t.Helper()
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	original := imageBytes.Bytes()
	payload := append([]byte("\x00image/png\x00\x03\x00"), original...)
	frame := []byte("APIC\x00\x00\x00\x00\x00\x00")
	binary.BigEndian.PutUint32(frame[4:8], uint32(len(payload)))
	body := append(frame, payload...)
	size := len(body)
	header := []byte{'I', 'D', '3', 3, 0, 0, byte(size>>21) & 127, byte(size>>14) & 127, byte(size>>7) & 127, byte(size) & 127}
	track := append(append(header, body...), []byte("аудиохвост сохранён дословно")...)
	name := filepath.Join(t.TempDir(), "песня.mp3")
	putCoverFile(t, name, track)
	return name, track, original
}

func putCoverFile(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func initialCoverInput(track string) sourceedit.Input {
	lyrics, idea := "[Куплет]\nИдёт строка\n", "Идея"
	return sourceedit.Input{Track: &sourceedit.PathInput{Path: track}, Lyrics: &sourceedit.TextInput{Text: &lyrics}, Idea: &sourceedit.TextInput{Text: &idea}, References: []sourceedit.ReferenceInput{}}
}

// coverTree позволяет проверить весь проект при отказе публикации и read-only fallback.
func coverTree(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(name)
		if err == nil {
			relative, _ := filepath.Rel(root, name)
			result[relative] = string(data)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// TestTrackCoverPublishedWithSources проходит через настоящего владельца публикации:
// оригиналы MP3/PNG и опись записываются вместе, а повторное чтение ничего не меняет.
func TestTrackCoverPublishedWithSources(t *testing.T) {
	trackPath, track, imageBytes := coverTrack(t)
	project := t.TempDir()
	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(t.TempDir())}
	if _, err := saver.SaveSources(context.Background(), project, initialCoverInput(trackPath), ""); err != nil {
		t.Fatal(err)
	}
	for relative, want := range map[string][]byte{"track.mp3": track, "cover.png": imageBytes} {
		got, err := os.ReadFile(filepath.Join(project, "source", relative))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s: исходные байты потеряны: %v", relative, err)
		}
	}
	manifest := sources.ReadManifest(project)
	if dynvalue.GetPath(manifest, "cover", "path") != "cover.png" || dynvalue.GetPath(manifest, "cover", "bytes") != float64(len(imageBytes)) {
		t.Fatal("обложка не зарегистрирована прежним описателем файла")
	}
	before := coverTree(t, project)
	view, err := sourceedit.ViewProject(project)
	if err != nil || view.CoverPath == nil || view.TrackCoverDataURL == nil {
		t.Fatalf("нет сохранённой обложки и read-only картинки трека: %v", err)
	}
	wantURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(imageBytes)
	if *view.TrackCoverDataURL != wantURL || !reflect.DeepEqual(before, coverTree(t, project)) {
		t.Fatal("чтение изменило проект или байты картинки")
	}
	if data, _ := os.ReadFile(trackPath); !bytes.Equal(data, track) {
		t.Fatal("исходный внешний MP3 изменён")
	}
}

// TestTrackCoverExplicitChoiceAndMissingTags сохраняет приоритет ручного действия,
// прежнюю обложку без APIC и картинку трека после снятия отдельной обложки.
func TestTrackCoverExplicitChoiceAndMissingTags(t *testing.T) {
	trackPath, _, imageBytes := coverTrack(t)
	project := t.TempDir()
	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(t.TempDir())}
	manualPath := filepath.Join(t.TempDir(), "ручная.jpg")
	manual := []byte("ручная обложка, прежний контракт загрузки")
	putCoverFile(t, manualPath, manual)
	input := initialCoverInput(trackPath)
	input.Cover = &sourceedit.CoverInput{Path: &manualPath}
	if _, err := saver.SaveSources(context.Background(), project, input, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(project, "source", "cover.jpg")); !bytes.Equal(got, manual) {
		t.Fatal("теги заменили явно выбранную обложку")
	}
	plainPath := filepath.Join(t.TempDir(), "без-картинки.mp3")
	putCoverFile(t, plainPath, []byte("ID3\x03\x00\x00\x00\x00\x00\x7fоборванный тег"))
	if _, err := saver.SaveSources(context.Background(), project, sourceedit.Input{Track: &sourceedit.PathInput{Path: plainPath}}, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(project, "source", "cover.jpg")); !bytes.Equal(got, manual) {
		t.Fatal("отсутствие картинки в новом треке удалило ручную обложку")
	}
	if _, err := saver.SaveSources(context.Background(), project, sourceedit.Input{Track: &sourceedit.PathInput{Path: trackPath}}, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(project, "source", "cover.png")); !bytes.Equal(got, imageBytes) {
		t.Fatal("новый трек не применил свою картинку")
	}
	if _, err := os.Stat(filepath.Join(project, "source", "cover.jpg")); !os.IsNotExist(err) {
		t.Fatal("прежняя обложка другого формата осталась отдельным файлом")
	}
	remove := true
	if _, err := saver.SaveSources(context.Background(), project, sourceedit.Input{Cover: &sourceedit.CoverInput{Remove: &remove}}, ""); err != nil {
		t.Fatal(err)
	}
	before := coverTree(t, project)
	view, err := sourceedit.ViewProject(project)
	if err != nil || view.CoverPath != nil || view.TrackCoverDataURL == nil {
		t.Fatalf("после снятия обложки не доступна картинка трека: %v", err)
	}
	if !reflect.DeepEqual(before, coverTree(t, project)) {
		t.Fatal("read-only fallback создал файл обложки")
	}
}

// TestTrackCoverExistingProjectReadOnly показывает теговую картинку старого проекта
// без миграции, создания source/cover.* и обновления времени или полей описи.
func TestTrackCoverExistingProjectReadOnly(t *testing.T) {
	_, track, _ := coverTrack(t)
	project := t.TempDir()
	putCoverFile(t, filepath.Join(project, "source", "track.mp3"), track)
	putCoverFile(t, filepath.Join(project, "source", "manifest.json"), []byte(`{"schema_version":1,"track":{"path":"track.mp3"},"cover":null,"references":[],"custom":[null,[]]}`))
	before := coverTree(t, project)
	for round := 0; round < 2; round++ {
		view, err := sourceedit.ViewProject(project)
		if err != nil || view.TrackCoverDataURL == nil || view.CoverPath != nil {
			t.Fatalf("read-only fallback старого проекта: %v", err)
		}
	}
	if !reflect.DeepEqual(before, coverTree(t, project)) {
		t.Fatal("чтение старого проекта изменило дерево")
	}
}

// TestTrackCoverPublicationFailureDoesNotLeakPreparation отклоняет публикацию после
// подготовки нового трека и обложки: никакая часть готового staging не попадёт в проект.
func TestTrackCoverPublicationFailureDoesNotLeakPreparation(t *testing.T) {
	trackPath, _, _ := coverTrack(t)
	project := t.TempDir()
	putCoverFile(t, filepath.Join(project, "source", "marker"), []byte("сохранить"))
	before := coverTree(t, project)
	blocked := filepath.Join(t.TempDir(), "не-папка")
	putCoverFile(t, blocked, []byte("блокирует каталог журнала"))
	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(blocked)}
	if _, err := saver.SaveSources(context.Background(), project, initialCoverInput(trackPath), ""); err == nil {
		t.Fatal("ожидался отказ журнала публикации")
	}
	if !reflect.DeepEqual(before, coverTree(t, project)) {
		t.Fatal("неудачная публикация оставила новый трек или обложку")
	}
}
