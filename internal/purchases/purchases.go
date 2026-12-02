// Package purchases хранит покупки пользователя у сервисов генерации и оценивает по ним расход в
// долларах по средней цене баланса.
//
// Покупка — «$ сумма за N единиц» в день покупки: кредиты сервиса (unit credits, provider —
// сервис, у каждого свои кредиты) или обмен рублей на доллары для сервисов с оплатой в рублях
// (unit RUB, сервис необязателен). Покупка пополняет баланс: разовая покупка кредитов, месячная
// подписка и обмен рублей — в день покупки, годовая подписка — двенадцатью месячными долями суммы и
// кредитов от дня покупки (кредиты подписки приходят помесячно). Купленное не сгорает: разовые
// кредиты живут, пока их не потратят.
//
// Трата (запись журнала расходов с датой, по порядку дат) стоит «единицы × средняя цена баланса»
// на её день и уменьшает баланс и его стоимость, как на складе со средней себестоимостью. Порядок
// списания у сервиса знать не нужно: средняя цена от него не зависит. Трата сверх баланса (купленное
// до начала учёта, траты вне журнала) оценивается по текущей средней цене с пометкой «по оценке»;
// до первой покупки цены нет — сумма в долларах неизвестна, а не ноль. Записи без даты в расчёт не
// входят.
//
// Покупки — свойство аккаунта пользователя, а не клипа: файл purchases.json лежит в каталоге
// состояния приложения рядом с settings.json и общий для всех проектов.
package purchases

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"songframe/internal/projectfs"
)

// File — файл покупок в каталоге состояния.
const File = "purchases.json"

// Единицы покупки.
const (
	UnitCredits = "credits"
	UnitRUB     = "RUB"
	// UnitUSD — расход уже в долларах: курс 1, покупка не нужна.
	UnitUSD = "USD"
)

// Виды покупки (Purchase.Kind).
const (
	// KindOnce — разовая покупка кредитов или обмен рублей: баланс пополняется в день покупки.
	KindOnce = "once"
	// KindMonthly — месячная подписка: кредиты месяца приходят в день покупки, как у разовой;
	// отличается подписью.
	KindMonthly = "monthly"
	// KindYearly — годовая подписка: сумма и кредиты за год, по двенадцатой доле в каждый из
	// двенадцати месяцев от дня покупки.
	KindYearly = "yearly"
)

// Тексты отказов.
const (
	textDateInvalid     = "Дата покупки — день в формате ГГГГ-ММ-ДД."
	textUnitInvalid     = "Покупка — кредиты сервиса или рубли."
	textKindInvalid     = "Вид покупки — разовая покупка кредитов, месячная или годовая подписка."
	textRublesOnce      = "Обмен рублей — разовая покупка."
	textProviderMissing = "Укажите сервис: у разных сервисов свои кредиты."
	textNumbersInvalid  = "Сумма в долларах и число единиц — числа больше 0."
	textDamaged         = "Файл покупок " + File + " повреждён; исправьте или удалите его."
)

// Purchase — одна покупка.
type Purchase struct {
	// ID — ключ покупки; пустой при сохранении — новая покупка, ID назначит Save.
	ID string `json:"id"`
	// Date — день покупки ГГГГ-ММ-ДД: в этот день приходят её кредиты (у годовой — первая доля).
	Date string `json:"date"`
	// Kind — KindOnce, KindMonthly или KindYearly; у рублей — только KindOnce.
	Kind string `json:"kind"`
	// Provider — сервис, чьи кредиты куплены; пусто у рублей без сервиса.
	Provider string `json:"provider"`
	// Unit — credits или RUB.
	Unit string `json:"unit"`
	// USD — заплачено долларов (у годовой подписки — за год).
	USD float64 `json:"usd"`
	// Units — получено единиц (у годовой подписки — кредитов за год).
	Units float64 `json:"units"`
}

// document — содержимое purchases.json.
type document struct {
	SchemaVersion int        `json:"schema_version"`
	Purchases     []Purchase `json:"purchases"`
}

// Store владеет purchases.json каталога состояния dir.
type Store struct {
	dir string
}

// NewStore — покупки в каталоге состояния dir.
func NewStore(dir string) *Store { return &Store{dir: dir} }

func (s *Store) file() string { return filepath.Join(s.dir, File) }

// List — покупки по датам; нет файла — пусто, повреждённый — ошибка (файл не перезаписывается
// молча).
func (s *Store) List() ([]Purchase, error) {
	data, err := os.ReadFile(s.file())
	if errors.Is(err, os.ErrNotExist) {
		return []Purchase{}, nil
	}
	if err != nil {
		return nil, err
	}
	var value document
	if err := json.Unmarshal(data, &value); err != nil || value.SchemaVersion != 1 {
		return nil, errors.New(textDamaged)
	}
	for _, item := range value.Purchases {
		if _, err := check(item); err != nil || item.ID == "" {
			return nil, errors.New(textDamaged)
		}
	}
	if value.Purchases == nil {
		value.Purchases = []Purchase{}
	}
	return value.Purchases, nil
}

// Save заменяет список покупок целиком: раздел «Настроек» правит его как таблицу. Каждая покупка
// проверяется; новой назначается ID. Возвращает сохранённый список в порядке дат.
func (s *Store) Save(list []Purchase) ([]Purchase, error) {
	result := make([]Purchase, 0, len(list))
	for _, item := range list {
		checked, err := check(item)
		if err != nil {
			return nil, err
		}
		if checked.ID == "" {
			bytes := make([]byte, 8)
			if _, err := rand.Read(bytes); err != nil {
				return nil, err
			}
			checked.ID = hex.EncodeToString(bytes)
		}
		result = append(result, checked)
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Date < result[j].Date })
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	if err := projectfs.WriteJSON(s.file(), document{SchemaVersion: 1, Purchases: result}); err != nil {
		return nil, err
	}
	return result, nil
}

// check — проверенная покупка с обрезанными строками.
func check(item Purchase) (Purchase, error) {
	item.Date, item.Provider = strings.TrimSpace(item.Date), strings.TrimSpace(item.Provider)
	if _, err := time.Parse(time.DateOnly, item.Date); err != nil {
		return item, errors.New(textDateInvalid)
	}
	if !slices.Contains([]string{KindOnce, KindMonthly, KindYearly}, item.Kind) {
		return item, errors.New(textKindInvalid)
	}
	switch item.Unit {
	case UnitCredits:
		if item.Provider == "" {
			return item, errors.New(textProviderMissing)
		}
	case UnitRUB:
		if item.Kind != KindOnce {
			return item, errors.New(textRublesOnce)
		}
	default:
		return item, errors.New(textUnitInvalid)
	}
	if !positive(item.USD) || !positive(item.Units) {
		return item, errors.New(textNumbersInvalid)
	}
	return item, nil
}

// positive — конечное число больше 0.
func positive(value float64) bool {
	return value > 0 && !math.IsInf(value, 0) && !math.IsNaN(value)
}

// AddMonths — тот же день через months месяцев; дня нет в коротком месяце — его последний день
// (31 января + 1 месяц = 28 или 29 февраля).
func AddMonths(day time.Time, months int) time.Time {
	first := time.Date(day.Year(), day.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return time.Date(first.Year(), first.Month(), min(day.Day(), last), 0, 0, 0, 0, time.UTC)
}

// arrival — пополнение баланса: день, доллары и единицы.
type arrival struct {
	day        time.Time
	usd, units float64
}

// key — ключ баланса: кредиты конкретного сервиса или рубли (любого сервиса).
func key(provider, unit string) string {
	if unit == UnitRUB {
		return UnitRUB
	}
	return provider + "\x00" + unit
}

// arrivals — пополнения баланса по покупкам list, по ключам: годовая подписка — двенадцать
// месячных долей от дня покупки, остальные — одно пополнение в день покупки.
func arrivals(list []Purchase) map[string][]arrival {
	result := map[string][]arrival{}
	for _, item := range list {
		day, err := time.Parse(time.DateOnly, item.Date)
		if err != nil {
			continue
		}
		months := 1
		if item.Kind == KindYearly {
			months = 12
		}
		k := key(item.Provider, item.Unit)
		for index := range months {
			result[k] = append(result[k], arrival{day: AddMonths(day, index), usd: item.USD / float64(months), units: item.Units / float64(months)})
		}
	}
	return result
}

// Spend — трата для оценки: момент записи (RFC 3339), сервис, единица и сумма.
type Spend struct {
	At       string
	Provider string
	Unit     string
	Amount   float64
}

// Valuation — оценка траты в долларах.
type Valuation struct {
	// USD — стоимость траты; смысл только при OK.
	USD float64
	// OK — стоимость известна; false — нет даты, единица без покупок или трата до первой покупки.
	OK bool
	// Estimated — трата превысила баланс: превышение оценено по текущей средней цене.
	Estimated bool
}

// Value оценивает траты spends в долларах по покупкам list. Результат — в порядке spends. Траты
// каждого баланса проходят по возрастанию момента (одинаковые — в исходном порядке); пополнения
// дня считаются пришедшими в его начало, до трат того же дня. Доллары — по номиналу.
func Value(list []Purchase, spends []Spend) []Valuation {
	result := make([]Valuation, len(spends))
	byKey := map[string][]int{}
	moments := make([]time.Time, len(spends))
	for index, item := range spends {
		if item.Unit == UnitUSD {
			result[index] = Valuation{USD: item.Amount, OK: true}
			continue
		}
		at, err := time.Parse(time.RFC3339, item.At)
		if err != nil {
			continue
		}
		moments[index] = at.UTC()
		k := key(item.Provider, item.Unit)
		byKey[k] = append(byKey[k], index)
	}
	incoming := arrivals(list)
	for k, indexes := range byKey {
		sort.SliceStable(indexes, func(a, b int) bool { return moments[indexes[a]].Before(moments[indexes[b]]) })
		pending := slices.Clone(incoming[k])
		sort.SliceStable(pending, func(a, b int) bool { return pending[a].day.Before(pending[b].day) })
		balance, value, price, priced := 0.0, 0.0, 0.0, false
		for _, index := range indexes {
			for len(pending) > 0 && !pending[0].day.After(moments[index]) {
				balance += pending[0].units
				value += pending[0].usd
				pending = pending[1:]
			}
			if balance > 0 {
				price, priced = value/balance, true
			}
			if !priced {
				continue
			}
			amount := spends[index].Amount
			covered := min(amount, max(balance, 0))
			result[index] = Valuation{USD: amount * price, OK: true, Estimated: amount > covered}
			balance -= covered
			value -= covered * price
			if balance <= 1e-9 {
				balance, value = 0, 0
			}
		}
	}
	return result
}
