package mediaapi

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// SheetRules — модели, принимающие целый лист как первый кадр видео, и требования к файлу.
type SheetRules struct {
	Models      []string
	ValidatePNG func(data []byte, aspectRatio string) error
}

var projectRatio = regexp.MustCompile(`^(\d+(?:\.\d+)?):(\d+(?:\.\d+)?)$`)

// FrameRatio — пропорции первого кадра. У листа и опоры одинаковый допуск на округление пикселей.
type FrameRatio float64

// ParseFrameRatio распознаёт настройку проекта W:H. «auto» не требует сверки с размером кадра.
func ParseFrameRatio(value string) (FrameRatio, bool) {
	ratio := projectRatio.FindStringSubmatch(strings.TrimSpace(value))
	if ratio == nil {
		return 0, false
	}
	left, _ := strconv.ParseFloat(ratio[1], 64)
	right, _ := strconv.ParseFloat(ratio[2], 64)
	return FrameRatio(left / right), true
}

// Matches допускает отклонение до одного процента от заданных пропорций.
func (r FrameRatio) Matches(width, height int) bool {
	return math.Abs(float64(width)/float64(height)-float64(r))/float64(r) <= 0.01
}
