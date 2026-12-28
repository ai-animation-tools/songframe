package costcheck

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"songframe/internal/plural"
	"songframe/internal/toolrt"
)

// accountScope берётся из подтверждённого подключения и ответа о балансе.
// Профили разных провайдеров разделены уже при загрузке таблицы.
type accountScope struct{ owner, membership string }

// applicable не позволяет распространить простую ставку на другой вид операции.
// У таблиц без ограничений сохраняется формула провайдера.
func applicable(model, request *toolrt.Dict, outputs int64) bool {
	if !model.Has("conditions") {
		// У перевода собственный тариф. Ставка обычной съёмки той же моделью не подходит.
		return !request.Has("final_source")
	}
	rules, _ := model.Value("conditions").(*toolrt.Dict)
	commands, _ := rules.Value("commands").([]any)
	ok, err := toolrt.Contains(commands, request.Value("command"))
	if err != nil || !ok || !toolrt.Equal(rules.Value("outputs"), toolrt.NewInt(outputs)) {
		return false
	}
	flags, _ := rules.Value("disabled").([]any)
	params, _ := request.Value("parameters").(*toolrt.Dict)
	for _, key := range flags {
		if v := params.Value(toolrt.Str(key)); v != nil && !toolrt.Equal(v, false) && v != "false" {
			return false
		}
	}
	pattern, _ := rules.Value("slots").(string)
	return pattern != "" && !hasSlot(request, pattern, false)
}

// hasSlot проверяет входы по маске адаптера. Некорректная маска исключает оценку.
func hasSlot(request *toolrt.Dict, pattern string, match bool) bool {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return true
	}
	inputs, _ := request.Value("inputs").([]any)
	for _, item := range inputs {
		input, _ := item.(*toolrt.Dict)
		slot, _ := input.Value("slot").(string)
		if re.MatchString(slot) == match {
			return true
		}
	}
	return false
}

// EstimateCost без данных аккаунта может использовать только общие ставки
// и наблюдения провайдеров, не требующих привязки к подписке.
func EstimateCost(pricing, request *toolrt.Dict) (Estimate, error) {
	return estimateFor(pricing, request, accountScope{})
}

// charge хранит момент самого заказа: более поздняя приёмка не меняет порядок цен.
type charge struct {
	at      time.Time
	credits float64
}

func (c charge) date() string {
	if c.at.IsZero() {
		return ""
	}
	return " от " + c.at.Local().Format("02.01.2006")
}

// creditLabel сохраняет точную сумму в пояснении, включая дробные кредиты.
func creditLabel(amount float64) string {
	word := "кредита"
	if math.Trunc(amount) == amount {
		word = plural.Word(int(math.Mod(amount, 100)), "кредит", "кредита", "кредитов")
	}
	return strconv.FormatFloat(amount, 'f', -1, 64) + " " + word
}

// choose сравнивает дату основания ставки с датой точного списания.
// Расхождение при другой длительности даёт только предупреждение.
func choose(rate Estimate, asOf time.Time, last, previous *charge, neighbor bool, source string) Estimate {
	var parts []string
	date := ""
	if rate.Credits != nil {
		if !asOf.IsZero() {
			date = " от " + asOf.Format("02.01.2006")
		}
		parts = append(parts, "По таблице"+date+".")
	}
	if last != nil {
		differs := rate.Credits != nil && *rate.Credits != last.credits
		if rate.Credits == nil || asOf.IsZero() || !last.at.Before(asOf) {
			parts = []string{"По списанию" + last.date() + "."}
			if differs {
				parts = append(parts, "По таблице"+date+" — "+creditLabel(*rate.Credits)+".")
			} else if previous != nil && previous.credits != last.credits {
				parts = append(parts, "Предыдущее списание"+previous.date()+" — "+creditLabel(previous.credits)+".")
			}
			rate = Estimate{Credits: &last.credits, Source: source, Missing: []string{}}
		} else if differs {
			parts = append(parts, "Списание"+last.date()+" — "+creditLabel(last.credits)+".")
		}
	}
	if neighbor {
		parts = append(parts, "При другой длительности списание отличалось от оценки.")
	}
	rate.Info = strings.Join(parts, " ")
	return rate
}

// estimateFor применяет одинаковые правила давности и владельца к изображениям и видео.
// Старые строки без времени упорядочены только внутри своей группы по порядку файла.
func estimateFor(pricing, request *toolrt.Dict, scope accountScope) (Estimate, error) {
	video := toolrt.Equal(request.Value("kind"), "video")
	source, key := sourceObservedImage, "image_signature"
	var rate Estimate
	model, err := modelEntry(pricing, request.Value("model"))
	if err != nil {
		return Estimate{}, err
	}
	if video {
		source, key = sourceObservedVideo, "video_signature"
		rate, err = videoRate(model, request)
	} else if toolrt.Equal(request.Value("kind"), "image") {
		rate, err = imageRate(model, request)
	} else {
		return Estimate{Missing: []string{"неизвестный вид результата"}}, nil
	}
	if err != nil {
		return Estimate{}, err
	}
	date, _ := model.Value("as_of").(string)
	asOf, _ := time.Parse(time.DateOnly, date)
	if pattern, ok := pricing.Value("metered_slots").(string); video && ok && hasSlot(request, pattern, true) {
		return Estimate{Missing: []string{"неизвестна оплачиваемая длительность входного материала"}}, nil
	}
	if pricing.Value("membership_required") == true && (scope.owner == "" || scope.membership == "") {
		return choose(rate, asOf, nil, nil, false, source), nil
	}
	if video {
		params, _ := request.Value("parameters").(*toolrt.Dict)
		if !params.Has("resolution") || number(params.Value("duration")) == nil {
			return rate, nil
		}
	}
	signature, err := requestSignature(request)
	if err != nil {
		return Estimate{}, err
	}
	all, err := toolrt.Iter(pricing.Value("observed"))
	if err != nil {
		return Estimate{}, err
	}
	var last, previous *charge
	neighbor := false
	for _, item := range all {
		row, ok := item.(*toolrt.Dict)
		if !ok {
			// Некорректная история не должна обходить проверку остатка по самостоятельной ставке.
			if rate.Credits != nil {
				return choose(rate, asOf, nil, nil, false, source), nil
			}
			return Estimate{}, valueError("Некорректная запись наблюдения цены.")
		}
		owner, _ := row.Value("order_owner").(string)
		membership, _ := row.Value("membership").(string)
		if owner != scope.owner || membership != scope.membership || !toolrt.Equal(row.Value("model"), request.Value("model")) || !toolrt.Equal(row.Value("kind"), request.Value("kind")) {
			continue
		}
		amount := number(row.Value("credits"))
		if amount == nil || *amount < 0 || math.IsNaN(*amount) || math.IsInf(*amount, 0) {
			continue
		}
		var at time.Time
		if row.Has("ordered_at") {
			at, err = time.Parse(time.RFC3339Nano, toolrt.Str(row.Value("ordered_at")))
			if err != nil {
				continue
			}
		}
		if !toolrt.Equal(row.Value(key), signature) {
			if video && !neighbor && !at.Before(asOf) && !at.IsZero() {
				if q := number(row.Value("quoted_credits")); q != nil && *q != *amount {
					neighbor = otherDuration(request, row)
				}
			}
			continue
		}
		c := &charge{at, *amount}
		if last == nil || !at.Before(last.at) {
			previous, last = last, c
		} else if previous == nil || !at.Before(previous.at) {
			previous = c
		}
	}
	return choose(rate, asOf, last, previous, neighbor, source), nil
}

// otherDuration проверяет отличие ровно в длительности без изменения замороженного запроса.
func otherDuration(request, row *toolrt.Dict) bool {
	params, _ := request.Value("parameters").(*toolrt.Dict)
	if params == nil || number(row.Value("duration")) == nil || toolrt.Equal(params.Value("duration"), row.Value("duration")) {
		return false
	}
	changed := request.Clone()
	p := params.Clone()
	p.Set("duration", row.Value("duration"))
	changed.Set("parameters", p)
	sig, err := requestSignature(changed)
	return err == nil && toolrt.Equal(row.Value("video_signature"), sig)
}
