package app

import (
	"context"
	"errors"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"

	"songframe/internal/production"
	"songframe/internal/purchases"
	"songframe/internal/spend"
	"songframe/internal/wire"
)

// SpendService реализует группу window.api.spend: страница «Расход» клипа (записи журнала с
// курсом в долларах, даты, строки вне приложения, экспорт CSV) и покупки по месяцам в каталоге
// состояния, по которым считается курс («Настройки»).
type SpendService struct {
	purchases *purchases.Store
	// saveDialog — системный диалог сохранения CSV для окна вызова; nil до ConfigureSpendDesktop.
	saveDialog func(window application.Window) (string, error)
}

// NewSpendService — сервис расхода с покупками в каталоге состояния localDir.
func NewSpendService(localDir string) *SpendService {
	return &SpendService{purchases: purchases.NewStore(localDir)}
}

// Тексты диалога экспорта и имя файла по умолчанию.
const (
	textSaveSpend   = "Сохранить расход клипа"
	textSpendFilter = "Таблица CSV"
	spendFileName   = "Расход клипа.csv"
)

// ConfigureSpendDesktop подключает системный диалог сохранения CSV.
func ConfigureSpendDesktop(s *SpendService, desktop *application.App) {
	s.saveDialog = func(window application.Window) (string, error) {
		return desktop.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
			Title: textSaveSpend, Filename: spendFileName, Window: window,
			Filters: []application.FileFilter{{DisplayName: textSpendFilter, Pattern: "*.csv"}},
		}).PromptForSingleSelection()
	}
}

// Purchases — spend.purchases: покупки по месяцам.
func (s *SpendService) Purchases() ([]purchases.Purchase, error) {
	return wire.Done(s.purchases.List())
}

// SavePurchases — spend.savePurchases: список покупок целиком; возвращает сохранённый.
func (s *SpendService) SavePurchases(list []purchases.Purchase) ([]purchases.Purchase, error) {
	return wire.Done(s.purchases.Save(list))
}

// Page — spend.page: записи расхода клипа со статусом и суммой в долларах. Повреждённый файл
// покупок не скрывает расход: суммы в долларах тогда нет, а ошибку покажут «Настройки».
func (s *SpendService) Page(project string) (production.SpendPage, error) {
	list, err := s.purchases.List()
	if err != nil {
		list = nil
	}
	return wire.Done(production.SpendPageFor(project, list))
}

// SetDate — spend.setDate: день записи без даты (ГГГГ-ММ-ДД).
func (s *SpendService) SetDate(project string, ref spend.Ref, date string) error {
	return spend.SetDate(project, ref, date)
}

// AddOutside — spend.addOutside: строка расхода вне приложения; возвращает её ID.
func (s *SpendService) AddOutside(project string, value spend.Outside) (string, error) {
	return spend.AddOutside(project, value)
}

// UpdateOutside — spend.updateOutside: изменить строку вне приложения.
func (s *SpendService) UpdateOutside(project, id string, value spend.Outside) error {
	return spend.UpdateOutside(project, id, value)
}

// DeleteOutside — spend.deleteOutside: удалить строку вне приложения.
func (s *SpendService) DeleteOutside(project, id string) error {
	return spend.DeleteOutside(project, id)
}

// ExportCSV — spend.exportCsv: строки ids (в показанном порядке и фильтре) в CSV через системный
// диалог сохранения; null — пользователь отменил выбор файла.
func (s *SpendService) ExportCSV(ctx context.Context, project string, ids []string) (*string, error) {
	page, err := s.Page(project)
	if err != nil {
		return nil, err
	}
	data, err := production.SpendCSV(page, ids)
	if err != nil {
		return nil, err
	}
	if s.saveDialog == nil {
		return nil, errors.New("нативное приложение ещё не запущено")
	}
	destination, err := fileDialogResult(s.saveDialog(window(ctx)))
	if err != nil || destination == "" {
		return nil, err
	}
	if err := os.WriteFile(destination, data, 0o666); err != nil {
		return nil, err
	}
	return &destination, nil
}
