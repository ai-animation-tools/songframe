package sources

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"

	_ "golang.org/x/image/webp"
)

// Ограничения относятся только к необязательному оформлению: большой или повреждённый
// тег не должен загружать весь трек в память либо мешать импорту самого аудио.
const maxTrackTagBytes = 32 << 20
const maxTrackCoverPixels = 16 << 20

// TrackCover хранит исходные байты картинки из ID3 и расширение, проверенное по самим
// байтам. MIME и описание тега не определяют формат файла и не становятся путями проекта.
type TrackCover struct {
	Data      []byte
	Extension string
}

// TrackCoverDataURL даёт картинку сохранённого трека для текущего сеанса UI. В отличие
// от импорта, чтение не создаёт cover.* и не меняет опись существующего проекта.
func TrackCoverDataURL(name string) *string {
	cover := ReadTrackCover(name)
	if cover == nil {
		return nil
	}
	mime := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".webp": "image/webp"}[cover.Extension]
	value := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(cover.Data)
	return &value
}

// ReadTrackCover читает APIC (ID3v2.3/v2.4) или PIC (ID3v2.2) без FFmpeg и записи файлов.
// Предпочитает лицевую обложку; отсутствие, неподдерживаемые и повреждённые теги дают nil,
// чтобы необязательные метаданные не запрещали импорт трека. Полный MP3 остаётся исходником.
func ReadTrackCover(name string) *TrackCover {
	file, err := os.Open(name)
	if err != nil {
		return nil
	}
	defer file.Close()
	var header [10]byte
	if _, err := io.ReadFull(file, header[:]); err != nil || string(header[:3]) != "ID3" {
		return nil
	}
	version, flags := header[3], header[5]
	if version < 2 || version > 4 || header[4] == 255 || version == 2 && flags&0x40 != 0 {
		return nil
	}
	if version == 2 && flags&0x3f != 0 || version == 3 && flags&0x1f != 0 || version == 4 && flags&0x0f != 0 {
		return nil
	}
	size, ok := syncsafe(header[6:10])
	if !ok || size == 0 || size > maxTrackTagBytes {
		return nil
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(file, data); err != nil {
		return nil
	}
	// В v2.2/v2.3 unsynchronisation применяется ко всему тегу до разбора размеров
	// кадров. В v2.4 размеры включают вставленные байты, поэтому снимаем их покадрово.
	if version < 4 && flags&0x80 != 0 {
		data = deunsynchronise(data)
	}
	if version >= 3 && flags&0x40 != 0 {
		if len(data) < 4 {
			return nil
		}
		extended := 0
		if version == 3 {
			extended = int(binary.BigEndian.Uint32(data[:4])) + 4
		} else {
			extended, ok = syncsafe(data[:4])
		}
		if !ok || extended < 4 || extended > len(data) {
			return nil
		}
		data = data[extended:]
	}
	var first *TrackCover
	for len(data) > 0 {
		headerSize, idSize := 10, 4
		if version == 2 {
			headerSize, idSize = 6, 3
		}
		if len(data) < headerSize || !frameID(data[:idSize]) {
			break
		}
		id := string(data[:idSize])
		frameSize, frameFlags := 0, byte(0)
		switch version {
		case 2:
			frameSize = int(data[3])<<16 | int(data[4])<<8 | int(data[5])
		case 3:
			frameSize = int(binary.BigEndian.Uint32(data[4:8]))
			frameFlags = data[9]
		case 4:
			frameSize, ok = syncsafe(data[4:8])
			frameFlags = data[9]
		}
		if !ok || frameSize <= 0 || frameSize > len(data)-headerSize {
			break
		}
		payload := data[headerSize : headerSize+frameSize]
		data = data[headerSize+frameSize:]
		if id != "APIC" && id != "PIC" {
			continue
		}
		// Сжатие и шифрование требуют другого контракта; такой кадр пропускаем.
		if version == 3 && frameFlags&0xc0 != 0 || version == 4 && frameFlags&0x0c != 0 {
			continue
		}
		if version == 4 && (frameFlags&0x02 != 0 || flags&0x80 != 0) {
			payload = deunsynchronise(payload)
		}
		prefix := 0
		if version == 3 && frameFlags&0x20 != 0 || version == 4 && frameFlags&0x40 != 0 {
			prefix++ // Идентификатор группы не относится к данным APIC.
		}
		if version == 4 && frameFlags&0x01 != 0 {
			prefix += 4 // Data length indicator также не относится к картинке.
		}
		if prefix > len(payload) {
			continue
		}
		cover, kind := picture(payload[prefix:], version)
		if cover != nil {
			if kind == 3 {
				return cover
			}
			if first == nil {
				first = cover
			}
		}
	}
	return first
}

// syncsafe разбирает четыре семибитных байта ID3, отбрасывая неверные размеры.
func syncsafe(data []byte) (int, bool) {
	if len(data) != 4 {
		return 0, false
	}
	value := 0
	for _, item := range data {
		if item&0x80 != 0 {
			return 0, false
		}
		value = value<<7 | int(item)
	}
	return value, true
}

// frameID отличает штатный заголовок кадра от заполнения нулями или повреждённого хвоста.
func frameID(data []byte) bool {
	for _, item := range data {
		if !(item >= 'A' && item <= 'Z' || item >= '0' && item <= '9') {
			return false
		}
	}
	return true
}

// deunsynchronise убирает вставленные после FF нули; остальные байты, включая
// содержимое оригинальной картинки, остаются в прежнем порядке.
func deunsynchronise(data []byte) []byte {
	result := make([]byte, 0, len(data))
	for index := 0; index < len(data); index++ {
		result = append(result, data[index])
		if data[index] == 255 && index+1 < len(data) && data[index+1] == 0 {
			index++
		}
	}
	return result
}

// picture находит конец однобайтного или UTF-16 описания, затем проверяет картинку.
// Ссылки APIC с MIME «-->» и неверный формат не превращаются в сетевые запросы.
func picture(data []byte, version byte) (*TrackCover, byte) {
	if len(data) < 5 || data[0] > 3 {
		return nil, 0
	}
	encoding := data[0]
	data = data[1:]
	if version == 2 {
		data = data[3:] // PIC хранит трёхбайтное имя формата вместо MIME.
	} else {
		end := bytes.IndexByte(data, 0)
		if end < 0 || string(data[:end]) == "-->" {
			return nil, 0
		}
		data = data[end+1:]
	}
	if len(data) == 0 {
		return nil, 0
	}
	kind := data[0]
	data = data[1:]
	step := 1
	if encoding == 1 || encoding == 2 {
		step = 2
	}
	for offset := 0; offset+step <= len(data); offset += step {
		if data[offset] != 0 || step == 2 && data[offset+1] != 0 {
			continue
		}
		original := data[offset+step:]
		config, format, err := image.DecodeConfig(bytes.NewReader(original))
		extension := map[string]string{"png": ".png", "jpeg": ".jpg", "webp": ".webp"}[format]
		if err != nil || extension == "" || config.Width <= 0 || config.Height <= 0 ||
			int64(config.Width)*int64(config.Height) > maxTrackCoverPixels {
			return nil, 0
		}
		// Заголовка недостаточно: оборванное тело не должно заменять ручную обложку.
		if _, _, err := image.Decode(bytes.NewReader(original)); err != nil {
			return nil, 0
		}
		return &TrackCover{Data: original, Extension: extension}, kind
	}
	return nil, 0
}
