package production

import (
	"encoding/json"
	"path/filepath"

	"songframe/internal/dynvalue"
)

// Sheet — отдельный вход попытки. Путь внутри записи отсчитывается от её
// каталога, интерфейс получает абсолютный адрес для просмотра.
type Sheet struct {
	Path    string       `json:"path"`
	Notes   string       `json:"notes"`
	Panels  []SheetPanel `json:"panels,omitempty"`
	Version string       `json:"version,omitempty"`
}

// SheetPanel описывает видимую часть материала в долях ширины и высоты PNG.
// Роль и код кастинга определяет режиссёр, вырез относится к оригиналу.
type SheetPanel struct {
	OriginalID string  `json:"originalId,omitempty"`
	Source     string  `json:"source"`
	Role       string  `json:"role"`
	Entity     string  `json:"entity,omitempty"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Width      float64 `json:"width"`
	Height     float64 `json:"height"`
	Crop       string  `json:"crop,omitempty"`
}

// Tree записывает версию файла тем же ключом, что у остальных входов.
func (s Sheet) Tree() *dynvalue.Object {
	data, _ := json.Marshal(s)
	value, _ := dynvalue.Parse(data)
	tree := value.(*dynvalue.Object)
	tree.Delete("version")
	tree.Set("sha256", s.Version)
	return tree
}

// ReadSheet возвращает только явно сохранённый лист. Обычный первый кадр
// остаётся опорой независимо от расширения файла и содержимого картинки.
func ReadSheet(dir string, raw any) *Sheet {
	var sheet Sheet
	if !dynvalue.IsRecord(raw) || json.Unmarshal(dynvalue.Raw(raw), &sheet) != nil || !filepath.IsLocal(sheet.Path) {
		return nil
	}
	sheet.Version, _ = dynvalue.Get(raw, "sha256").(string)
	if dir != "" {
		sheet.Path = filepath.Join(dir, sheet.Path)
	}
	return &sheet
}
