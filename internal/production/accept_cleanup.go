package production

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"songframe/internal/acceptshot"
	"songframe/internal/spend"
)

// CleanupAttempt — попытка, которую удалит приёмка другой попытки плана, с тем, что за неё заплачено.
// Окно «Принять результат» перечисляет такие попытки до нажатия: приёмка удаляет рабочие попытки
// плана вместе с оригиналами, а plan/batches вне Git, поэтому вернуть оригинал можно только из истории
// сервиса по номеру генерации, который остаётся в журнале расхода.
type CleanupAttempt struct {
	// Dir — папка попытки (абсолютный путь): по ней окно находит подпись попытки на странице.
	Dir string `json:"dir"`
	// Relative — папка от корня проекта через «/».
	Relative string `json:"relative"`
	// PaidVideo — видео попытки отправлено сервису (номер генерации или неизвестный исход отправки).
	PaidVideo bool `json:"paidVideo"`
	// UploadedVideo — в попытке видео, сделанное вне приложения (ручная генерация, своё видео).
	UploadedVideo bool `json:"uploadedVideo"`
	// PaidImages — отправки опор сервису у этой попытки.
	PaidImages int `json:"paidImages"`
	// Totals — известные суммы этих отправок и загруженного видео по источнику и единице.
	Totals []spend.Total `json:"totals"`
	// Unknown — среди них есть отправка или видео без известной суммы: Totals — нижняя граница.
	Unknown bool `json:"unknown"`
}

// AcceptCleanupFor — попытки плана shot, которые удалит приёмка пакета packageDir с очисткой
// (acceptshot.CleanupFolders — тот же отбор, что у самой очистки), и только те, за которые что-то
// заплачено: отправка видео или опор сервису либо видео вне приложения. Своя опора, загруженная
// файлом, сюда не входит: её исходник у пользователя. Только чтение; пусто — платного не теряется.
func AcceptCleanupFor(project, shot, packageDir string) ([]CleanupAttempt, error) {
	if !acceptedShotID.MatchString(shot) {
		return nil, fmt.Errorf("неверный код плана: %q", shot)
	}
	folders, err := acceptshot.CleanupFolders(project, shot, packageDir)
	if err != nil {
		return nil, err
	}
	return cleanupAttempts(project, packageDir, folders)
}

// checkedCleanup сверяет показанные расходы до регистрации задания под блокировкой сервиса.
// Сохраняем именно проверенный набор папок: пока собирается комплект, монтаж может
// перестать удерживать соседнюю попытку, которой в подтверждении не было.
func checkedCleanup(project, shot, directory string, expected []CleanupAttempt) ([]string, error) {
	folders, err := acceptshot.CleanupFolders(project, shot, directory)
	if err != nil {
		return nil, err
	}
	actual, err := cleanupAttempts(project, directory, folders)
	if err != nil {
		return nil, err
	}
	if !slices.EqualFunc(actual, expected, func(a, b CleanupAttempt) bool { return reflect.DeepEqual(a, b) }) {
		return nil, errors.New(textCleanupChanged)
	}
	return folders, nil
}

func cleanupAttempts(project, directory string, folders []string) ([]CleanupAttempt, error) {
	if len(folders) == 0 {
		return []CleanupAttempt{}, nil
	}
	entries, err := spend.Entries(project)
	if err != nil {
		return nil, err
	}
	// При приёмке финала его локальный вход сохранится в комплекте. Предупреждать
	// об удалении нужно только для остальных оплаченных материалов этой попытки.
	current, err := ReadPackage(project, directory)
	if err != nil {
		return nil, err
	}
	result := []CleanupAttempt{}
	for _, relative := range folders {
		attempt := CleanupAttempt{Dir: filepath.Join(project, filepath.FromSlash(relative)), Relative: relative, Totals: []spend.Total{}}
		paid := false
		for _, entry := range entries {
			if entry.Frame != "" || (entry.Attempt != relative && !strings.HasPrefix(entry.Attempt, relative+"/")) {
				continue
			}
			if current != nil && current.Request != nil && current.Request.FinalSource != "" && current.Request.Provider != nil && *current.Request.Provider == entry.Provider && entry.Kind == "video" && entry.GenerationID != nil && *entry.GenerationID == current.Request.FinalSource {
				continue
			}
			switch {
			case entry.Kind == "video" && entry.Status == spend.StatusManual:
				attempt.UploadedVideo = true
			case entry.Kind == "video":
				attempt.PaidVideo = true
			case entry.Status != spend.StatusManual:
				attempt.PaidImages++
			default:
				continue
			}
			paid = true
			if entry.Amount == nil {
				attempt.Unknown = true
				continue
			}
			var provider *string
			if entry.Status != spend.StatusManual {
				provider = &entry.Provider
			}
			attempt.Totals = addTotal(attempt.Totals, provider, entry.Unit, *entry.Amount)
		}
		if paid {
			result = append(result, attempt)
		}
	}
	return result, nil
}

// addTotal — прибавляет amount к сумме своего источника и единицы: кредиты разных сервисов и
// разные валюты не складываются (как в сводке расхода плана).
func addTotal(totals []spend.Total, provider, unit *string, amount float64) []spend.Total {
	same := func(a, b *string) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
	for index := range totals {
		if same(totals[index].Provider, provider) && same(totals[index].Unit, unit) {
			totals[index].Amount += amount
			return totals
		}
	}
	return append(totals, spend.Total{Provider: provider, Unit: unit, Amount: amount})
}
