package production

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaproviders"
	"songframe/internal/purchases"
	"songframe/internal/spend"
)

// Статусы строки страницы «Расход» (SpendRow.Status): во что превратились деньги записи.
const (
	// SpendAccepted — запись дала принятый результат плана: принятое видео, его опоры и цена
	// принятого плана без отправки.
	SpendAccepted = "accepted"
	// SpendLost — деньги ушли на отклонённую или удалённую попытку.
	SpendLost = "lost"
	// SpendWorking — попытка плана ещё в работе: результат не принят и не отброшен.
	SpendWorking = "working"
	// SpendCasting — генерация референса «Кастинга».
	SpendCasting = "casting"
	// SpendOutside — расход вне приложения, внесённый пользователем.
	SpendOutside = "outside"
)

// SpendRow — запись журнала расходов для таблицы страницы «Расход» и CSV.
type SpendRow struct {
	// ID — устойчивый ключ строки в этом журнале: по нему выбираются строки экспорта.
	ID string `json:"id"`
	// Ref — запись для «Указать дату» и окна «Расход Mxx»; у строк вне плана Shot пуст.
	Ref spend.Ref `json:"ref"`
	// Shot — план; пусто у «Кастинга» и расхода вне приложения.
	Shot string `json:"shot"`
	// Part — ID части сценария плана (sequence); пусто вне плана или без части.
	Part string `json:"part"`
	// Kind — video или image.
	Kind string `json:"kind"`
	// Own — своя опора (загружена файлом).
	Own bool `json:"own"`
	// Source — plan, casting или outside.
	Source string `json:"source"`
	// Status — SpendAccepted, SpendLost, SpendWorking, SpendCasting или SpendOutside.
	Status string `json:"status"`
	// Provider — сервис; null у материала вне приложения без сервиса.
	Provider *string `json:"provider"`
	// Amount и Unit — сумма записи; Amount null — расход неизвестен.
	Amount *float64 `json:"amount"`
	Unit   *string  `json:"unit"`
	// RefundedCredits — сумма возврата, подтверждённая для этого заказа.
	RefundedCredits float64 `json:"refundedCredits,omitempty"`
	// QuotedCredits и PriceInfo — одобренная оценка и её основание до отправки.
	QuotedCredits *float64 `json:"quotedCredits,omitempty"`
	PriceInfo     string   `json:"priceInfo,omitempty"`
	UserAmount    bool     `json:"userAmount,omitempty"`
	// Estimated — сумма — одобренная перед отправкой цена: сервис списание не сообщил.
	Estimated bool `json:"estimated"`
	// USD — сумма в долларах по средней цене баланса покупок на дату записи; null — нет даты,
	// суммы или покупок до неё.
	USD *float64 `json:"usd"`
	// USDEstimated — трата превысила купленный баланс: превышение оценено по текущей средней цене.
	USDEstimated bool `json:"usdEstimated"`
	// At — дата расхода (RFC 3339); пусто — неизвестна, её можно указать.
	At string `json:"at"`
	// Note — подпись строки вне плана.
	Note string `json:"note"`
	// OutsideID — ключ строки вне приложения для правки и удаления; пусто у остальных.
	OutsideID string `json:"outsideId"`
	// Outside — поля строки вне приложения для окна правки; null у остальных.
	Outside *spend.Outside `json:"outside"`
}

// SpendPart — часть сценария для фильтра страницы.
type SpendPart struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// SpendPage — данные страницы «Расход»: все записи журнала с живыми попытками, части сценария и
// признак, что покупки для курса есть.
type SpendPage struct {
	Rows  []SpendRow  `json:"rows"`
	Parts []SpendPart `json:"parts"`
	// HasPurchases — в «Настройках» есть хотя бы одна покупка; без них суммы в $ нет ни у одной строки.
	HasPurchases bool `json:"hasPurchases"`
}

// SpendPageFor — данные метода контракта spend.page: записи журнала проекта и живых попыток со статусом,
// частью сценария и суммой в долларах по средней цене баланса покупок list. Только чтение.
func SpendPageFor(project string, list []purchases.Purchase) (SpendPage, error) {
	entries, err := spend.Entries(project)
	if err != nil {
		return SpendPage{}, err
	}
	scenes := readJSON(filepath.Join(project, "plan", "scenes.json"))
	page := SpendPage{Rows: []SpendRow{}, Parts: []SpendPart{}, HasPurchases: len(list) > 0}
	parts := map[string]string{}
	if list, err := dynvalue.Iterate(dynvalue.Get(scenes, "scenes")); err == nil {
		for _, scene := range list {
			id, _ := dynvalue.Get(scene, "id").(string)
			part, _ := dynvalue.Get(scene, "sequence").(string)
			parts[id] = part
		}
	}
	if list, err := dynvalue.Iterate(dynvalue.Get(scenes, "sequences")); err == nil {
		for _, sequence := range list {
			id, _ := dynvalue.Get(sequence, "id").(string)
			title, _ := dynvalue.Get(sequence, "title").(string)
			if id != "" {
				page.Parts = append(page.Parts, SpendPart{ID: id, Title: title})
			}
		}
	}
	// Планы — в порядке первой записи; сводка плана даёт по записи признаки принятого и удалённого.
	shots := []string{}
	for _, entry := range entries {
		if entry.Shot != "" && !slices.Contains(shots, entry.Shot) {
			shots = append(shots, entry.Shot)
		}
	}
	for _, shot := range shots {
		accepted := acceptedResult(project, shot)
		summary := spend.Summarize(entries, shot, accepted)
		acceptedAttempt := ""
		if entry := spend.AcceptedEntry(entries, shot, accepted); entry != nil {
			acceptedAttempt = entry.Attempt
		}
		index := 0
		for _, entry := range entries {
			if entry.Shot != shot {
				continue
			}
			view := summary.Entries[index]
			index++
			status := SpendWorking
			switch {
			case view.Accepted || view.DraftSource || view.Kit || (accepted != nil && acceptedAttempt != "" && entry.Attempt == acceptedAttempt):
				status = SpendAccepted
			case accepted != nil || view.Removed:
				status = SpendLost
			}
			row := rowOf(entry)
			row.Source, row.Status, row.Part, row.Ref = "plan", status, parts[shot], view.Ref
			page.Rows = append(page.Rows, row)
		}
	}
	for _, entry := range entries {
		if entry.Shot != "" {
			continue
		}
		row := rowOf(entry)
		row.Ref = spend.Ref{Attempt: entry.Attempt, Kind: entry.Kind, Provider: entry.Provider, RequestSHA256: entry.RequestSHA256, GenerationID: entry.GenerationID}
		switch entry.Source {
		case spend.SourceCasting:
			row.Source, row.Status = "casting", SpendCasting
		case spend.SourceOutside:
			row.Source, row.Status, row.OutsideID = "outside", SpendOutside, entry.ID
			outside := spend.Outside{Kind: entry.Kind, Provider: entry.Provider, Note: entry.Note}
			if len(entry.At) >= 10 {
				outside.Date = entry.At[:10]
			}
			if entry.Amount != nil {
				outside.Amount = *entry.Amount
			}
			if entry.Unit != nil {
				outside.Unit = *entry.Unit
			}
			row.Outside = &outside
		default:
			continue
		}
		page.Rows = append(page.Rows, row)
	}
	valueRows(page.Rows, entries, list)
	return page, nil
}

// valueRows ставит строкам rows суммы в долларах по средней цене баланса покупок list
// (purchases.Value). Сервис траты — сервис записи, в том числе у материала вне приложения, чью
// цену пользователь указал в кредитах сервиса; сервис приводится к id реестра (регистр и крайние
// пробелы несущественны, как в mediaproviders.Normalize). У своего видео (ручной провайдер реестра или пустой)
// кредиты ничьи: их цена — по единственному сервису с купленными кредитами; таких несколько —
// суммы в долларах нет, сервис не угадывается.
func valueRows(rows []SpendRow, entries []spend.Entry, list []purchases.Purchase) {
	credited := map[string]bool{}
	for _, item := range list {
		if item.Unit == purchases.UnitCredits {
			credited[item.Provider] = true
		}
	}
	only := ""
	if len(credited) == 1 {
		for id := range credited {
			only = id
		}
	}
	provider := map[string]string{}
	for _, entry := range entries {
		id := entry.Provider
		if normalized, known := mediaproviders.Normalize(id); known {
			id = normalized
		}
		if info, known := mediaproviders.Lookup(id); id == "" || known && info.Manual {
			id = only
		}
		provider[rowOf(entry).ID] = id
	}
	spends := make([]purchases.Spend, len(rows))
	for index, row := range rows {
		if row.Amount != nil && row.Unit != nil {
			spends[index] = purchases.Spend{At: row.At, Provider: provider[row.ID], Unit: *row.Unit, Amount: *row.Amount}
		}
	}
	for index, value := range purchases.Value(list, spends) {
		if value.OK && rows[index].Amount != nil {
			usd := value.USD
			rows[index].USD, rows[index].USDEstimated = &usd, value.Estimated
		}
	}
}

// rowOf — общие поля строки по записи.
func rowOf(entry spend.Entry) SpendRow {
	row := SpendRow{Shot: entry.Shot, Kind: entry.Kind, Own: entry.Frame != "", Amount: entry.Amount, Unit: entry.Unit, Estimated: entry.Estimated,
		RefundedCredits: entry.Refunded, QuotedCredits: entry.Quoted, PriceInfo: entry.PriceInfo, UserAmount: entry.UserAmount, At: entry.At, Note: entry.Note}
	if entry.Provider != "" && (entry.Status != spend.StatusManual || entry.Source == spend.SourceOutside) {
		provider := entry.Provider
		row.Provider = &provider
	}
	key, _ := json.Marshal([]any{entry.Shot, entry.Attempt, entry.Kind, entry.Provider, entry.RequestSHA256, entry.GenerationID, entry.Frame, entry.FileSHA256,
		entry.Source, entry.ID})
	sum := sha256.Sum256(key)
	row.ID = hex.EncodeToString(sum[:8])
	return row
}

// Подписи CSV: файл читает человек в табличном редакторе.
var (
	csvHeader = []string{"Дата", "План", "Часть сценария", "Вид", "Источник", "Статус", "Сервис", "Сумма", "Единица", "Оценка", "Сумма, $", "$ по оценке", "Примечание"}
	csvKinds  = map[string]string{"video": "видео", "image": "изображение"}
	csvStatus = map[string]string{SpendAccepted: "принято", SpendLost: "потеряно", SpendWorking: "в работе", SpendCasting: "кастинг",
		SpendOutside: "вне приложения"}
	csvSources = map[string]string{"plan": "план", "casting": "кастинг", "outside": "вне приложения"}
	csvUnits   = map[string]string{"credits": "кредиты", "RUB": "₽", "USD": "$"}
)

// SpendCSV — строки page с ID из ids (в их порядке; неизвестные пропускаются) в CSV: UTF-8 с BOM,
// запятая, точка в числах — так файл открывается в LibreOffice и Excel без мастера импорта.
// «Оценка» — сервис не сообщил списание (Estimated); «$ по оценке» — сумма в долларах трат сверх
// купленного оценена по текущей средней цене (USDEstimated).
func SpendCSV(page SpendPage, ids []string) ([]byte, error) {
	byID := map[string]SpendRow{}
	for _, row := range page.Rows {
		byID[row.ID] = row
	}
	titles := map[string]string{}
	for _, part := range page.Parts {
		titles[part.ID] = part.Title
	}
	var buffer bytes.Buffer
	buffer.WriteString("\ufeff")
	writer := csv.NewWriter(&buffer)
	if err := writer.Write(csvHeader); err != nil {
		return nil, err
	}
	for _, id := range ids {
		row, ok := byID[id]
		if !ok {
			continue
		}
		date := ""
		if len(row.At) >= 10 {
			date = row.At[:10]
		}
		kind := csvKinds[row.Kind]
		if row.Own {
			kind = "своя опора"
		}
		provider, amount, unit, usd, estimated, usdEstimated := "", "", "", "", "", ""
		if row.Provider != nil {
			provider = *row.Provider
		}
		if row.Amount != nil {
			amount = strconv.FormatFloat(*row.Amount, 'f', -1, 64)
		}
		if row.Unit != nil {
			unit = csvUnits[*row.Unit]
			if unit == "" {
				unit = *row.Unit
			}
		}
		if row.USD != nil {
			usd = strconv.FormatFloat(*row.USD, 'f', 2, 64)
			if row.USDEstimated {
				usdEstimated = "да"
			}
		}
		if row.Estimated {
			estimated = "да"
		}
		record := []string{date, row.Shot, titles[row.Part], kind, csvSources[row.Source], csvStatus[row.Status], provider, amount, unit, estimated, usd, usdEstimated, row.Note}
		if err := writer.Write(record); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	return buffer.Bytes(), writer.Error()
}
