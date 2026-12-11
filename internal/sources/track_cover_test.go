package sources

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// syntheticPicture создаёт маленькое изображение без аудио, внешних кодеков и сети.
func syntheticPicture(t *testing.T, jpegFormat bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(1, 1, color.RGBA{R: 220, A: 255})
	var buffer bytes.Buffer
	var err error
	if jpegFormat {
		err = jpeg.Encode(&buffer, img, nil)
	} else {
		err = png.Encode(&buffer, img)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// syncsafeBytes кодирует размер тестового тега независимо от парсера приложения.
func syncsafeBytes(value int) []byte {
	return []byte{byte(value>>21) & 127, byte(value>>14) & 127, byte(value>>7) & 127, byte(value) & 127}
}

// pictureFrame собирает разные поколения PIC/APIC, включая UTF-16 описание.
func pictureFrame(version, kind, encoding byte, data []byte) []byte {
	payload := []byte{encoding}
	if version == 2 {
		payload = append(payload, []byte("PNG")...)
	} else {
		// Намеренно неверный MIME: фактический формат определяется байтами картинки.
		payload = append(payload, []byte("image/unknown\x00")...)
	}
	payload = append(payload, kind)
	if encoding == 1 {
		payload = append(payload, 255, 254, 'A', 0, 0, 0)
	} else if encoding == 2 {
		payload = append(payload, 0, 'A', 0, 0)
	} else {
		payload = append(payload, 'A', 0)
	}
	payload = append(payload, data...)
	return rawFrame(version, payload)
}

// rawFrame задаёт размер тем способом, который определён версией ID3.
func rawFrame(version byte, payload []byte) []byte {
	header := []byte("APIC\x00\x00\x00\x00\x00\x00")
	if version == 2 {
		header = []byte{'P', 'I', 'C', byte(len(payload) >> 16), byte(len(payload) >> 8), byte(len(payload))}
	} else if version == 3 {
		binary.BigEndian.PutUint32(header[4:8], uint32(len(payload)))
	} else {
		copy(header[4:8], syncsafeBytes(len(payload)))
	}
	return append(header, payload...)
}

// writeTag сохраняет синтетический MP3 с хвостом-маркером: парсер не требует аудиокодека.
func writeTag(t *testing.T, version, flags byte, body []byte) string {
	t.Helper()
	header := append([]byte{'I', 'D', '3', version, 0, flags}, syncsafeBytes(len(body))...)
	return writeTrackBytes(t, append(append(header, body...), []byte("неизменяемый аудиохвост")...))
}

func writeTrackBytes(t *testing.T, data []byte) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "песня.mp3")
	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

// TestReadTrackCoverVersions проверяет все поддерживаемые версии, кодировки описания
// и фактический формат, сохраняя исходные байты картинки и всего трека.
func TestReadTrackCoverVersions(t *testing.T) {
	for _, version := range []byte{2, 3, 4} {
		for _, encoding := range []byte{0, 1, 2, 3} {
			for _, jpegFormat := range []bool{false, true} {
				original := syntheticPicture(t, jpegFormat)
				name := writeTag(t, version, 0, pictureFrame(version, 3, encoding, original))
				before, _ := os.ReadFile(name)
				cover := ReadTrackCover(name)
				extension := ".png"
				if jpegFormat {
					extension = ".jpg"
				}
				if cover == nil || cover.Extension != extension || !bytes.Equal(cover.Data, original) {
					t.Fatalf("версия %d, кодировка %d, JPEG %v: неверная картинка", version, encoding, jpegFormat)
				}
				after, _ := os.ReadFile(name)
				if !bytes.Equal(before, after) {
					t.Fatal("извлечение изменило MP3")
				}
			}
		}
	}
}

// TestReadTrackCoverPreference не заменяет лицевую обложку значком или повреждённым APIC.
func TestReadTrackCoverPreference(t *testing.T) {
	front, back := syntheticPicture(t, false), syntheticPicture(t, true)
	frames := append(pictureFrame(3, 4, 0, back), pictureFrame(3, 3, 0, []byte("не картинка"))...)
	frames = append(frames, pictureFrame(3, 3, 0, front)...)
	cover := ReadTrackCover(writeTag(t, 3, 0, frames))
	if cover == nil || !bytes.Equal(cover.Data, front) {
		t.Fatal("не выбрана пригодная лицевая обложка")
	}
	cover = ReadTrackCover(writeTag(t, 3, 0, pictureFrame(3, 4, 0, back)))
	if cover == nil || !bytes.Equal(cover.Data, back) {
		t.Fatal("потеряна единственная пригодная картинка")
	}
}

// unsynchroniseTest добавляет защитные нули по ID3 для проверки восстановления оригинала.
func unsynchroniseTest(data []byte) []byte {
	var result []byte
	for index, value := range data {
		result = append(result, value)
		if value == 255 && (index+1 == len(data) || data[index+1] == 0 || data[index+1] >= 224) {
			result = append(result, 0)
		}
	}
	return result
}

func TestReadTrackCoverUnsynchronisationAndExtendedHeaders(t *testing.T) {
	original := syntheticPicture(t, true)
	for _, version := range []byte{2, 3, 4} {
		frame := pictureFrame(version, 3, 1, original)
		flags := byte(0x80)
		if version < 4 {
			frame = unsynchroniseTest(frame)
		} else {
			frame = rawFrame(4, unsynchroniseTest(frame[10:]))
			frame[9] = 2
		}
		cover := ReadTrackCover(writeTag(t, version, flags, frame))
		if cover == nil || !bytes.Equal(cover.Data, original) {
			t.Fatalf("версия %d: unsynchronisation изменила оригинал", version)
		}
		if version == 2 {
			continue
		}
		extended := []byte{0, 0, 0, 6, 0, 0, 0, 0, 0, 0}
		if version == 4 {
			extended = []byte{0, 0, 0, 6, 1, 0}
		}
		cover = ReadTrackCover(writeTag(t, version, 0x40, append(extended, pictureFrame(version, 3, 0, original)...)))
		if cover == nil || !bytes.Equal(cover.Data, original) {
			t.Fatalf("версия %d: не пропущен extended header", version)
		}
	}
}

// TestReadTrackCoverWebPAndFramePrefixes использует маленький синтетический WebP
// эталонов и проверяет служебные префиксы APIC, которые не принадлежат оригиналу.
func TestReadTrackCoverWebPAndFramePrefixes(t *testing.T) {
	original, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", "animatic-cards", "project", "source", "alpha.webp"))
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []byte{3, 4} {
		frame := pictureFrame(version, 3, 0, original)
		payload := append([]byte{7}, frame[10:]...)
		flag := byte(0x20)
		if version == 4 {
			payload = append(append([]byte{7}, syncsafeBytes(len(frame)-10)...), frame[10:]...)
			flag = 0x41
		}
		frame = rawFrame(version, payload)
		frame[9] = flag
		cover := ReadTrackCover(writeTag(t, version, 0, frame))
		if cover == nil || cover.Extension != ".webp" || !bytes.Equal(cover.Data, original) {
			t.Fatalf("версия %d: потерян WebP или служебный префикс попал в картинку", version)
		}
		// Неподдерживаемый зашифрованный APIC не скрывает следующую нормальную картинку.
		frame = pictureFrame(version, 3, 0, syntheticPicture(t, true))
		frame[9] = 0x40
		if version == 4 {
			frame[9] = 0x04
		}
		frame = append(frame, pictureFrame(version, 3, 0, original)...)
		cover = ReadTrackCover(writeTag(t, version, 0, frame))
		if cover == nil || cover.Extension != ".webp" {
			t.Fatalf("версия %d: зашифрованный кадр не пропущен", version)
		}
	}
}

// TestReadTrackCoverMalformedAndBounded проверяет отсутствие отказа и ограничение
// выделения памяти при неверном размере, обрыве, внешней ссылке и испорченной картинке.
func TestReadTrackCoverMalformedAndBounded(t *testing.T) {
	valid := syntheticPicture(t, false)
	for name, data := range map[string][]byte{
		"без тегов":           []byte("обычный аудиофайл"),
		"обрыв заголовка":     []byte("ID3"),
		"слишком большой тег": append([]byte("ID3\x03\x00\x00"), syncsafeBytes(maxTrackTagBytes+1)...),
		"не syncsafe":         []byte("ID3\x04\x00\x00\xff\xff\xff\xff"),
		"обрыв тега":          []byte("ID3\x03\x00\x00\x00\x00\x00\x7f"),
	} {
		if ReadTrackCover(writeTrackBytes(t, data)) != nil {
			t.Errorf("%s: принята неподходящая картинка", name)
		}
	}
	for name, frame := range map[string][]byte{
		"обрыв картинки": pictureFrame(3, 3, 0, valid[:len(valid)/2]),
		"внешняя ссылка": rawFrame(3, []byte("\x00-->\x00\x03\x00https://example.invalid/cover.png")),
		"без описания":   rawFrame(3, []byte("\x00image/png\x00\x03описание")),
		"короткий APIC":  rawFrame(3, []byte{0, 0, 3}),
	} {
		if ReadTrackCover(writeTag(t, 3, 0, frame)) != nil {
			t.Errorf("%s: принята неподходящая картинка", name)
		}
	}
}
