package app

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	fd "github.com/ai-animation-tools/frameduet/project"
)

// Браузер экспортирует RGBA даже у холста без прозрачных пикселей.
type canvasPNG struct{ *image.NRGBA }

func (canvasPNG) Opaque() bool { return false }

func sheetPNG(t *testing.T, red, alpha uint8) []byte {
	t.Helper()
	img := canvasPNG{image.NewNRGBA(image.Rect(0, 0, 2, 2))}
	for y := range 2 {
		for x := range 2 {
			img.SetNRGBA(x, y, color.NRGBA{R: red, G: uint8(x * 17), B: uint8(y * 42), A: alpha})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func sheetDocument(t *testing.T, imports ...SheetImport) string {
	t.Helper()
	doc := fd.EmptyDocument()
	for _, file := range imports {
		doc.Originals = append(doc.Originals, fd.Original{ID: file.ID, Name: file.Name, Path: file.Path, Width: file.Width, Height: file.Height})
	}
	for _, id := range []string{"А", "Б"} {
		doc.Compositions = append(doc.Compositions, fd.Composition{
			ID: id, Name: id, Canvas: fd.Canvas{Width: 640, Height: 360},
			Frames: []fd.Frame{{ID: "frame", Rect: fd.Rect{Width: 640, Height: 360}, Content: &fd.FrameContent{Source: fd.Reference{Kind: "original", ID: imports[0].ID}, Fit: "contain"}}},
		})
	}
	data, err := fd.EncodeDocument(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func openSheets(t *testing.T, s *SheetsService, root, mode string) SheetWorkspace {
	t.Helper()
	view, err := s.Open(t.Context(), root, mode)
	if err != nil {
		t.Fatal(err)
	}
	return view
}

// Два листа используют один оригинал. После сохранения меняются и референс
// внутри клипа, и фотография на диске. Восстановление должно вернуть обе копии.
func TestSheetsSaveRecoverAndMove(t *testing.T) {
	ctx := t.Context()
	root, profile, external := t.TempDir(), t.TempDir(), t.TempDir()
	first, second := sheetPNG(t, 20, 255), sheetPNG(t, 180, 255)
	writeFiles(t, root, map[string]string{"plan/project.json": `{"name":"Клип"}`, "source/портрет.png": string(first), "plan/cast.json": "{}"})
	writeFiles(t, external, map[string]string{"портрет.png": string(second)})
	media := &registrySpy{}
	service := NewSheetsService(media, profile)
	before, dirs := treeOf(t, root)
	empty := openSheets(t, service, root, "open")
	if empty.HasDraft || empty.Originals == nil || len(empty.Originals) != 0 {
		t.Fatal("Ожидался пустой проект", empty)
	}
	items, err := service.Import(ctx, root, empty.Generation, []string{"source/портрет.png"})
	if err != nil || len(items) != 1 || items[0].URL == "" || items[0].Fingerprint == "" || items[0].Width != 2 || !strings.HasPrefix(items[0].Path, "originals/") {
		t.Fatal(items, err)
	}
	if files, now := treeOf(t, root); !maps.Equal(before, files) || !slices.Equal(dirs, now) {
		t.Fatal("Открытие или импорт изменили клип")
	}
	doc := sheetDocument(t, items[0])
	if err = service.Save(ctx, root, empty.Generation, 1, doc, false); err != nil {
		t.Fatal(err)
	}
	if after, _ := treeOf(t, root); after["source/портрет.png"] != before["source/портрет.png"] || after["plan/cast.json"] != before["plan/cast.json"] {
		t.Fatal("Сохранение изменило референс или кастинг")
	}

	other, err := service.Import(ctx, root, empty.Generation, []string{filepath.Join(external, "портрет.png")})
	if err != nil || len(other) != 1 || other[0].Path == items[0].Path {
		t.Fatal("Одноимённый оригинал", other, err)
	}
	updated := sheetDocument(t, items[0], other[0])
	before, dirs = treeOf(t, root)
	if err = service.Save(ctx, root, empty.Generation, 2, updated, true); err != nil {
		t.Fatal(err)
	}
	if files, now := treeOf(t, root); !maps.Equal(before, files) || !slices.Equal(dirs, now) {
		t.Fatal("Черновик изменил клип")
	}
	if err = service.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, root, map[string]string{"source/портрет.png": "другая картинка"})
	writeFiles(t, external, map[string]string{"портрет.png": "новая версия"})

	service = NewSheetsService(media, profile)
	t.Cleanup(func() { _ = service.ServiceShutdown() })
	saved := openSheets(t, service, root, "open")
	if !saved.HasDraft || len(saved.Originals) != 1 || saved.Document != doc {
		t.Fatal("Потерян выбор версии", saved)
	}
	recovered := openSheets(t, service, root, "recover")
	if recovered.HasDraft || recovered.Document != updated || len(recovered.Originals) != 2 {
		t.Fatal("Восстановление", recovered)
	}
	if err = service.Save(ctx, root, saved.Generation, 3, doc, false); !errors.Is(err, fd.ErrDocumentReplaced) {
		t.Fatal("Запоздалая запись", err)
	}
	if err = service.Save(ctx, root, recovered.Generation, 1, recovered.Document, false); err != nil {
		t.Fatal(err)
	}
	if err = service.Save(ctx, root, recovered.Generation, 1, doc, true); err != nil {
		t.Fatal(err)
	}
	committed := openSheets(t, service, root, "open")
	// После восстановления новый оригинал может получить другое свободное имя в
	// основной библиотеке. Его ID и байты, как и содержание обеих рамок, сохраняются.
	if committed.HasDraft || len(committed.Originals) != 2 || committed.Originals[0].ID != items[0].ID || committed.Originals[1].ID != other[0].ID {
		t.Fatal("Вернулся устаревший черновик или изменились оригиналы")
	}

	moved := filepath.Join(t.TempDir(), "Клип после переноса")
	if err = os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	before, dirs = treeOf(t, moved)
	reopened := openSheets(t, service, moved, "open")
	if reopened.Document != committed.Document || len(reopened.Originals) != 2 {
		t.Fatal("Перенос", reopened)
	}
	// Формат проверяет независимый читатель FrameDuet без профиля и рабочих файлов SongFrame.
	library := fd.NewWorkingLibrary(t.TempDir())
	defer library.Close()
	snapshot, err := library.ReadSnapshot(ctx, filepath.Join(moved, "frameduet", "project.frameduet"))
	if err != nil || len(snapshot.Document.Compositions) != 2 || len(snapshot.Originals) != 2 {
		t.Fatal("Открытие во FrameDuet", err)
	}
	for _, sheet := range snapshot.Document.Compositions {
		if len(sheet.Frames) != 1 || sheet.Frames[0].Content == nil || sheet.Frames[0].Content.Source.ID != items[0].ID {
			t.Fatal("Потерян общий оригинал двух листов", sheet.Name)
		}
	}
	for i, want := range [][]byte{first, second} {
		item := snapshot.Document.Originals[i]
		data, err := os.ReadFile(filepath.Join(moved, "frameduet", item.Path))
		if err != nil || !bytes.Equal(data, want) || reopened.Originals[i].Fingerprint != snapshot.Originals[i].Fingerprint {
			t.Fatalf("Оригинал %d изменился: %v", i, err)
		}
	}
	if files, now := treeOf(t, moved); !maps.Equal(before, files) || !slices.Equal(dirs, now) {
		t.Fatal("Открытие изменило перенесённый клип")
	}
}

func TestSheetsDiscard(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"plan/project.json": `{"name":"Клип"}`})
	service := NewSheetsService(&registrySpy{}, t.TempDir())
	defer service.ServiceShutdown()
	view := openSheets(t, service, root, "open")
	if err := service.Save(t.Context(), root, view.Generation, 1, view.Document, true); err != nil {
		t.Fatal(err)
	}
	if !openSheets(t, service, root, "open").HasDraft {
		t.Fatal("Черновик не предложен")
	}
	discarded := openSheets(t, service, root, "discard")
	if discarded.HasDraft || openSheets(t, service, root, "open").HasDraft {
		t.Fatal("Отклонённый черновик вернулся")
	}
	if _, err := os.Stat(filepath.Join(root, "frameduet")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("Черновик создал проект в клипе", err)
	}
}

func TestSheetsExport(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"plan/project.json": `{"name":"Клип"}`})
	media := &registrySpy{}
	service := NewSheetsService(media, t.TempDir())
	defer service.ServiceShutdown()
	openSheets(t, service, root, "open")
	before, dirs := treeOf(t, root)
	var previous string
	for _, tc := range []struct {
		video bool
		alpha uint8
	}{{false, 255}, {true, 255}, {true, 127}} {
		input := sheetPNG(t, 88, tc.alpha)
		if input[25] != 6 {
			t.Fatal("Тесту нужен RGBA")
		}
		path, err := service.Export(root, "Лист.png", base64.StdEncoding.EncodeToString(input), tc.video)
		if err != nil || !filepath.IsAbs(path) || path == previous || filepath.Base(path) != "Лист.png" || !slices.Contains(media.paths, path) {
			t.Fatal("Экспорт", path, err)
		}
		previous = path
		output, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if tc.video && tc.alpha == 255 {
			if output[25] != 2 {
				t.Fatal("Остался пустой альфа-канал")
			}
			img, err := png.Decode(bytes.NewReader(output))
			if err != nil || color.NRGBAModel.Convert(img.At(1, 1)) != (color.NRGBA{R: 88, G: 17, B: 42, A: 255}) {
				t.Fatal("Цвет изменился", err)
			}
		} else if !bytes.Equal(input, output) {
			t.Fatal("Скрытое преобразование PNG")
		}
	}
	if files, now := treeOf(t, root); !maps.Equal(before, files) || !slices.Equal(dirs, now) {
		t.Fatal("Экспорт сам добавил материал в клип")
	}
}

// Если при переносе клипа потерялся файл сохранённой библиотеки, копия
// из черновика остаётся доступной. Неудачный выбор основной версии её не удаляет.
func TestSheetsRecoveryAfterMissingOriginal(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"plan/project.json": `{"name":"Клип"}`, "source/портрет.png": string(sheetPNG(t, 20, 255))})
	service := NewSheetsService(&registrySpy{}, t.TempDir())
	defer service.ServiceShutdown()
	view := openSheets(t, service, root, "open")
	files, err := service.Import(t.Context(), root, view.Generation, []string{"source/портрет.png"})
	if err != nil {
		t.Fatal(err)
	}
	doc := sheetDocument(t, files[0])
	if err = service.Save(t.Context(), root, view.Generation, 1, doc, false); err != nil {
		t.Fatal(err)
	}
	draft := strings.Replace(doc, `"name":"А"`, `"name":"Вторая версия"`, 1)
	if err = service.Save(t.Context(), root, view.Generation, 2, draft, true); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(root, "frameduet", files[0].Path)
	if err = os.Rename(original, original+".moved"); err != nil {
		t.Fatal(err)
	}
	if !openSheets(t, service, root, "open").HasDraft {
		t.Fatal("Нет предложения восстановить доступные копии")
	}
	if _, err = service.Open(t.Context(), root, "discard"); err == nil {
		t.Fatal("Открыт неполный комплект")
	}
	if got := openSheets(t, service, root, "recover"); got.Document != draft || len(got.Originals) != 1 {
		t.Fatal("Не восстановилась копия")
	}
}
