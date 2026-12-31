package productionworkflow

import (
	"errors"
	"os"
	"path/filepath"

	"songframe/internal/dynvalue"
	"songframe/internal/production"
	"songframe/internal/projectfs"
	"songframe/internal/providers"
)

const methodSheet = "sheet"
const textSheetMissing = "Лист не найден или изменён. Выберите PNG заново и сверьте текст."

// sheetMedia отличает неподходящий тип плана от временной недоступности
// модели. Во втором случае описание и лист всё равно можно сохранить.
func (w *Workflow) sheetMedia(c *Context) (*providers.PaidMedia, string) {
	if c.StaticShot || c.DerivedFrom != "" || c.SingleFrame || c.Scene.Value("lipsync") == true {
		return nil, "Лист предназначен для новой видеосцены без речи. Для точного начала используйте опоры."
	}
	media := w.attemptMedia(c)
	if media == nil || media.Paid.Rules.Video.Sheet == nil {
		return nil, "Провайдер проекта не поддерживает видео по листу."
	}
	return media, ""
}

// absoluteSheet выдаёт копию для просмотра без изменения относительного пути в предложении.
func absoluteSheet(root string, s *production.Sheet) *production.Sheet {
	if s == nil {
		return nil
	}
	result := *s
	result.Path = filepath.Join(root, s.Path)
	return &result
}

// prepareSheet фиксирует именно те байты, которые увидит агент. Пока описание
// не применено, копия живёт у предложения и очищается вместе с ним.
func (w *Workflow) prepareSheet(c *Context, input *production.Sheet) error {
	media, reason := w.sheetMedia(c)
	if media == nil {
		return errors.New(reason)
	}
	if input == nil {
		input = absoluteSheet(c.Project, c.Sheet)
	}
	if input == nil || input.Path == "" {
		return errors.New(textSheetMissing)
	}
	data, err := os.ReadFile(input.Path)
	if err != nil {
		return dynvalue.FsError("open", input.Path, err)
	}
	if imageExtension(data) != "png" {
		return errors.New("Выберите лист в формате PNG.")
	}
	if validate := media.Paid.Rules.Video.Sheet.ValidatePNG; validate != nil {
		if err = validate(data, dynvalue.ToString(c.Settings.Value("aspect_ratio"))); err != nil {
			return err
		}
	}
	sheet := *input
	sheet.Version = digestHex(data)
	path := filepath.Join(w.store.CopiesDir(c.Project, c.Shot), "sheet.png")
	if err := projectfs.CheckWrite(c.Project); err != nil {
		return err
	}
	if err = projectfs.WriteFile(path, data, 0o666); err != nil {
		return err
	}
	sheet.Path = rel(c.Project, path)
	c.Sheet = &sheet
	return nil
}
