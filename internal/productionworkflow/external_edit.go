package productionworkflow

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
)

const (
	textGuideWindowChanged = "Длительность видео-эталона не совпадает с планом. Выберите участок заново."
	motionFromVideo        = "motion_direction"
	motionFromImage        = "image_direction"

	textExternalEditUnavailable    = "Съёмка по видео-эталону недоступна у провайдера видео проекта."
	textExternalEditPlanKind       = "Съёмка по видео-эталону недоступна для речевого плана, плана из опор и производного плана."
	textExternalEditSourceConflict = "Для новой попытки по видео-эталону выберите один внешний ролик."
	textExternalEditOneImage       = "Выберите одно изображение героя из кастинга или с диска."
	textExternalEditSourceFile     = "Выберите существующий видеофайл."
	textExternalReplaceUnavailable = "Замена героя в видео недоступна у провайдера видео проекта."
	textExternalMotionUnavailable  = "Перенос движения недоступен у провайдера видео проекта."
	textExternalMotionDirection    = "Выберите, откуда взять ориентацию героя: из видео или изображения."
	textExternalMotionMarks        = "Для переноса движения опишите сцену и героя обычным текстом без меток входов и образов."
	textExternalEditLookMarks      = "Для съёмки по видео-эталону укажите героя словами или меткой его фотографии [#R01]."
)

// ExternalEditOptions — параметры внешнего эталона и доступных для него способов съёмки.
// Внешний файл остаётся входом окна и не записывается в проект.
type ExternalEditOptions struct {
	Source        EditSourceOption `json:"source"`
	Heroes        []EditHero       `json:"heroes"`
	WindowSeconds float64          `json:"windowSeconds"`
	Replace       *EditModeOption  `json:"replace"`
	Motion        *EditModeOption  `json:"motion"`
}

// EditModeOption — длина входного участка и причина недоступности конкретного файла.
type EditModeOption struct {
	MinSeconds               float64 `json:"minSeconds"`
	MaxSeconds               float64 `json:"maxSeconds"`
	ImageDirectionMaxSeconds float64 `json:"imageDirectionMaxSeconds,omitempty"`
	UnavailableReason        string  `json:"unavailableReason,omitempty"`
}

func isExternalEdit(c *Context) bool {
	if !c.EditMethod {
		return false
	}
	record := editRecord(c)
	return record != nil && record.Value("from") == editFromExternal
}

func editMotionDirection(c *Context) string {
	if !isExternalEdit(c) {
		return ""
	}
	direction, _ := dynvalue.Get(editRecord(c), "motion_direction").(string)
	return direction
}

func (w *Workflow) externalEditModes(c *Context) *mediaapi.VideoRules {
	rules := w.videoModeRules(c)
	if rules == nil || (rules.Edit == nil && rules.Motion == nil) {
		return nil
	}
	return rules
}

func externalEditPlanReason(c *Context) string {
	if c.DerivedFrom != "" || c.StaticShot || c.Scene.Value("lipsync") == true {
		return textExternalEditPlanKind
	}
	return ""
}

func (w *Workflow) externalEditReason(c *Context) string {
	if reason := externalEditPlanReason(c); reason != "" {
		return reason
	}
	if w.externalEditModes(c) == nil {
		return textExternalEditUnavailable
	}
	return ""
}

// ExternalEditOptionsFor читает метаданные файла отменяемым локальным заданием.
func (w *Workflow) ExternalEditOptionsFor(ctx context.Context, project, shot, path string) (ExternalEditOptions, error) {
	c, err := ReadContext(project, shot, "")
	if err != nil {
		return ExternalEditOptions{}, err
	}
	if reason := externalEditPlanReason(c); reason != "" {
		return ExternalEditOptions{}, errors.New(reason)
	}
	rules := w.externalEditModes(c)
	if rules == nil {
		return ExternalEditOptions{}, errors.New(textExternalEditUnavailable)
	}
	source, err := externalEditPath(path)
	if err != nil {
		return ExternalEditOptions{}, err
	}
	var probe EditProbe
	if err := w.localMedia(ctx, c.Project, "Чтение видео-эталона "+shot, "edit_options", func(ctx context.Context) error {
		var err error
		probe, err = w.probeVideo(ctx, source)
		return err
	}); err != nil {
		return ExternalEditOptions{}, err
	}
	options := ExternalEditOptions{
		Source:        EditSourceOption{Video: editFromExternal, Path: path, Seconds: probe.Seconds, FrameRate: probe.FrameRate},
		WindowSeconds: c.Window,
		Heroes:        []EditHero{},
	}
	for _, entity := range shotEntities(c) {
		if entity.Kind == "character" {
			options.Heroes = append(options.Heroes, EditHero{Code: entity.Code, Name: entity.Name})
		}
	}
	frameReason := externalFrameReason(c, probe)
	if edit := rules.Edit; edit != nil {
		options.Replace = &EditModeOption{MinSeconds: edit.MinSeconds, MaxSeconds: edit.MaxSeconds, UnavailableReason: cmp.Or(replacementMediaReason(edit, probe), frameReason)}
	}
	if motion := rules.Motion; motion != nil {
		options.Motion = &EditModeOption{
			MinSeconds: motion.MinSeconds, MaxSeconds: motion.MaxSeconds, ImageDirectionMaxSeconds: motion.ImageDirectionMaxSeconds,
			UnavailableReason: cmp.Or(motionMediaReason(motion, probe), frameReason),
		}
	}
	return options, nil
}

func externalEditPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New(textExternalEditSourceFile)
	}
	real, err := dynvalue.Realpath(path)
	if err != nil {
		return "", errors.New(textExternalEditSourceFile)
	}
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New(textExternalEditSourceFile)
	}
	return real, nil
}

// Для внешнего эталона сверяем точный размер кадра до выбора участка и на копии
// при создании попытки. У вертикального видео разрешение задаёт ширину.
func externalFrameReason(c *Context, probe EditProbe) string {
	resolution, _ := c.Settings.Value("resolution").(string)
	aspect, _ := c.Settings.Value("aspect_ratio").(string)
	short, _ := strconv.Atoi(strings.TrimSuffix(resolution, "p"))
	if resolution == "4k" {
		short = 2160
	}
	if short <= 0 {
		return "Укажите разрешение видео в настройках проекта."
	}
	if aspect == "auto" {
		if min(probe.Width, probe.Height) != short {
			return fmt.Sprintf("Размер видео %d×%d. Выберите ролик с короткой стороной %d пикселей.", probe.Width, probe.Height, short)
		}
		return ""
	}
	ratio, ok := mediaapi.ParseFrameRatio(aspect)
	if !ok || !positiveFinite(float64(ratio)) {
		return "Укажите пропорции видео в настройках проекта."
	}
	// Округляем длинную сторону до ближайшего чётного числа пикселей.
	width, height := short, short
	if ratio >= 1 {
		width = 2 * int(math.Round(float64(short)*float64(ratio)/2))
	} else {
		height = 2 * int(math.Round(float64(short)/float64(ratio)/2))
	}
	if probe.Width != width || probe.Height != height {
		return fmt.Sprintf("Размер видео %d×%d. Выберите ролик %d×%d, как в настройках проекта.", probe.Width, probe.Height, width, height)
	}
	return ""
}

func replacementMediaReason(rules *mediaapi.EditRules, probe EditProbe) string {
	switch {
	case rules.SDROnly && probe.HDR:
		return "Для замены героя выберите видео в SDR."
	case rules.MinFPS > 0 && probe.FPS < rules.MinFPS-1e-6 || rules.MaxFPS > 0 && probe.FPS > rules.MaxFPS+1e-6:
		return fmt.Sprintf("Для замены героя выберите видео с частотой от %g до %g кадров/с.", rules.MinFPS, rules.MaxFPS)
	}
	return ""
}

func checkExternalEditSize(path string, rules *mediaapi.EditRules) error {
	if rules.MaxBytes == 0 {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() > rules.MaxBytes {
		return fmt.Errorf("Подготовленный участок больше %g МБ. Выберите другое начало участка или другой ролик.", float64(rules.MaxBytes)/1e6)
	}
	return nil
}

func motionMediaReason(rules *mediaapi.MotionRules, probe EditProbe) string {
	switch {
	case rules.SDROnly && probe.HDR:
		return "Для переноса движения выберите видео в SDR."
	case rules.MinShortEdge > 0 && min(probe.Width, probe.Height) < rules.MinShortEdge:
		return fmt.Sprintf("Для переноса движения короткая сторона видео должна быть не меньше %d пикселей.", rules.MinShortEdge)
	case rules.MaxLongEdge > 0 && max(probe.Width, probe.Height) > rules.MaxLongEdge:
		return fmt.Sprintf("Для переноса движения длинная сторона видео должна быть не больше %d пикселей.", rules.MaxLongEdge)
	}
	return ""
}

func (w *Workflow) checkExternalEdit(c *Context, direction string, probe EditProbe) error {
	rules := w.externalEditModes(c)
	if rules == nil {
		return errors.New(textExternalEditUnavailable)
	}
	var minimum, maximum float64
	switch direction {
	case "":
		if rules.Edit == nil {
			return errors.New(textExternalReplaceUnavailable)
		}
		if reason := replacementMediaReason(rules.Edit, probe); reason != "" {
			return errors.New(reason)
		}
		minimum, maximum = rules.Edit.MinSeconds, rules.Edit.MaxSeconds
	case motionFromVideo, motionFromImage:
		if rules.Motion == nil {
			return errors.New(textExternalMotionUnavailable)
		}
		if reason := motionMediaReason(rules.Motion, probe); reason != "" {
			return errors.New(reason)
		}
		minimum, maximum = rules.Motion.MinSeconds, rules.Motion.MaxSeconds
		if direction == motionFromImage {
			maximum = rules.Motion.ImageDirectionMaxSeconds
		}
	default:
		return errors.New(textExternalMotionDirection)
	}
	if reason := externalFrameReason(c, probe); reason != "" {
		return errors.New(reason)
	}
	if reason := guideWindowProblem(c.Window, minimum, maximum); reason != "" {
		return errors.New(reason)
	}
	return nil
}

func guideWindowProblem(seconds, minimum, maximum float64) string {
	if seconds < minimum || seconds > maximum {
		return fmt.Sprintf("План длится %s с. Для выбранного способа нужен план от %g до %g с.", dynvalue.ToFixed(seconds, 3), minimum, maximum)
	}
	return ""
}

// Параметр замены задаётся целыми секундами. Сам ролик сохраняет всё окно.
// Округление вверх заказало бы больше времени, чем занимает план.
func guideDuration(window float64) float64 {
	return math.Floor(window)
}

func positiveFinite(number float64) bool {
	return number > 0 && !math.IsInf(number, 0)
}
