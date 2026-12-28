package costcheck

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/toolrt"
)

// priceDict разбирает заданные тестом данные; ожидаемая цена никогда не строится из оценки.
func priceDict(t *testing.T, text string) *toolrt.Dict {
	t.Helper()
	value, err := toolrt.LoadsJSON(text)
	if err != nil {
		t.Fatal(err)
	}
	return value.(*toolrt.Dict)
}

const videoPriceRequest = `{"provider":"test","kind":"video","command":"image_to_video","model":"test-video","parameters":{"duration":5,"resolution":"720p","audio":false},"outputs":2,"inputs":[{"flag":"input","slot":"first_image","path":"frame.png","role":"опора"}]}`
const videoPriceTable = `{"schema_version":1,"currency":"credits","models":{"test-video":{"per_second":{"720p":null}}},"observed":[]}`

// TestVideoPriceExactConfiguration учит цену только на подставных документах и различает
// полный тариф запроса. Информационный запрос к аккаунту запрещён через useAccount=false.
func TestVideoPriceExactConfiguration(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "plan/batches/M08/request")
	local := t.TempDir()
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	table := filepath.Join(t.TempDir(), "pricing.json")
	for name, data := range map[string]string{filepath.Join(work, "request.json"): videoPriceRequest, filepath.Join(work, "attempt.json"): `{"credits_consumed":37}`, table: videoPriceTable} {
		if err := os.WriteFile(name, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	learned, err := Learn(root, work, table, local)
	if err != nil {
		t.Fatal(err)
	}
	if learned.Value("command") != "image_to_video" || learned.Value("video_signature") == nil {
		t.Fatal("не сохранена конфигурация")
	}
	if _, err := Learn(root, work, table, local); err != nil {
		t.Fatal(err)
	}
	items, err := LoadObservations(local, "test")
	if err != nil || len(items) != 1 {
		t.Fatalf("дубль наблюдения: %d %v", len(items), err)
	}
	pricing, err := LoadPricing(table, local, "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, from, to string
		known          bool
	}{
		{"тот же запрос", "", "", true},
		{"другая команда", "image_to_video", "omni_ref_video", false},
		{"другая длительность", `"duration":5`, `"duration":6`, false},
		{"другое число результатов", `"outputs":2`, `"outputs":1`, false},
		{"другой слот", "first_image", "video", false},
		{"другой флаг", `"flag":"input"`, `"flag":"reference"`, false},
		{"добавлен вход", `"inputs":[`, `"inputs":[{"flag":"input","slot":"video"},`, false},
		{"другой параметр", `"audio":false`, `"audio":true`, false},
		{"другая модель", "test-video", "unknown-video", false},
		{"другая картинка", "frame.png", "new.png", true},
		{"другая роль", "опора", "новая подпись", true},
		{"промпт и секреты", `"audio":false`, `"audio":false,"prompt":"новое действие","api_key":"подставной секрет"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := videoPriceRequest
			if tc.from != "" {
				text = strings.Replace(text, tc.from, tc.to, 1)
			}
			balance := 100.
			report, err := Check(context.Background(), priceDict(t, text), pricing, &balance, false, 1)
			if err != nil {
				t.Fatal(err)
			}
			if tc.known {
				if report.Value("estimate_credits") != 37. || report.Value("verdict") != "ok" {
					t.Fatalf("цена: %v", report)
				}
			} else {
				if report.Value("estimate_credits") != nil || report.Value("verdict") != "cost_or_balance_unknown" {
					t.Fatalf("выдумана цена: %v", report)
				}
			}
		})
	}
}

// TestVideoPriceLegacyAndDeclared не переучивает старые неполные наблюдения при чтении;
// объявленный линейный тариф остаётся самостоятельным источником цены.
func TestVideoPriceLegacyAndDeclared(t *testing.T) {
	request := priceDict(t, videoPriceRequest)
	for _, tc := range []struct {
		name, table string
		known       bool
	}{
		{"старое точное", strings.Replace(videoPriceTable, `"observed":[]`, `"observed":[{"model":"test-video","kind":"video","resolution":"720p","duration":5,"outputs":1,"credits":20}]`, 1), false},
		{"старое по секундам", strings.Replace(videoPriceTable, `"observed":[]`, `"observed":[{"model":"test-video","resolution":"720p","duration":10,"outputs":1,"credits":40}]`, 1), false},
		{"объявленный тариф", strings.Replace(videoPriceTable, `"720p":null`, `"720p":3`, 1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			table := priceDict(t, tc.table)
			before, _ := toolrt.DumpsJSON(table, toolrt.DumpOptions{})
			for range 2 {
				got, err := EstimateCost(table, request)
				if err != nil {
					t.Fatal(err)
				}
				if tc.known {
					if got.Credits == nil || *got.Credits != 30 {
						t.Fatalf("тариф: %+v", got)
					}
				} else if got.Credits != nil {
					t.Fatal("использовано неполное наблюдение")
				}
			}
			after, _ := toolrt.DumpsJSON(table, toolrt.DumpOptions{})
			if after != before {
				t.Fatal("чтение изменило наблюдения")
			}
		})
	}
}

// Уточняем только точный запрос. Дата заказа важнее порядка, в котором
// оплаченные попытки дошли до приёмки. Новая ставка может быть старше последней оплаты.
func TestDatedCharges(t *testing.T) {
	request := priceDict(t, videoPriceRequest)
	table := priceDict(t, `{"schema_version":1,"models":{"test-video":{"as_of":"2026-03-10","per_second":{"720p":3}}},"observed":[]}`)
	model, _ := modelEntry(table, "test-video")
	sig, err := requestSignature(request)
	if err != nil {
		t.Fatal(err)
	}
	add := func(at string, amount int64) {
		row := priceDict(t, `{"model":"test-video","kind":"video","duration":5,"quoted_credits":30}`)
		row.Set("video_signature", sig)
		row.Set("ordered_at", at)
		row.Set("credits", toolrt.NewInt(amount))
		table.Set("observed", append(table.Value("observed").([]any), row))
	}
	check := func(want float64, text string, observed bool) {
		t.Helper()
		e, err := EstimateCost(table, request)
		if err != nil || e.Credits == nil || *e.Credits != want || !strings.Contains(e.Info, text) || IsObservedSource(toolrt.Str(e.Source)) != observed {
			t.Fatal(e, err)
		}
	}
	add("2026-03-08T10:00:00Z", 53)
	check(30, "53 кредита", false)
	add("2026-03-12T10:00:00Z", 42)
	add("2026-03-11T10:00:00Z", 67)
	check(42, "10.03.2026", true)
	model.Delete("as_of")
	check(42, "30 кредит", true)
	request.Value("parameters").(*toolrt.Dict).Set("duration", toolrt.NewInt(6))
	check(36, "другой длительности", false)
	request.Set("command", "other")
	e, err := EstimateCost(table, request)
	if err != nil || strings.Contains(e.Info, "длительности") {
		t.Fatal("перенесено предупреждение другой команды")
	}
}

// У одной и той же картинки полная конфигурация без подтверждения подписки
// и владельца недостаточна. Старые наблюдения не переименовываются при чтении.
func TestImageChargeScope(t *testing.T) {
	request := priceDict(t, `{"model":"test-image","kind":"image","command":"image_to_image","parameters":{"img_resolution":"2k"}}`)
	table := priceDict(t, `{"schema_version":1,"membership_required":true,"models":{},"observed":[{"model":"test-image","kind":"image","credits":7}]}`)
	sig, err := ImageSignature(request)
	if err != nil {
		t.Fatal(err)
	}
	row := table.Value("observed").([]any)[0].(*toolrt.Dict)
	row.Set("image_signature", sig)
	for _, scope := range []accountScope{{}, {"one", ""}, {"one", "basic"}} {
		e, err := estimateFor(table, request, scope)
		if err != nil || e.Credits != nil {
			t.Fatal("наблюдению приписан аккаунт")
		}
	}
	row.Set("order_owner", "one")
	row.Set("membership", "basic")
	e, err := estimateFor(table, request, accountScope{"one", "basic"})
	if err != nil || e.Credits == nil || *e.Credits != 7 {
		t.Fatal(e, err)
	}
}

// У двух переводов могут быть разные опоры. В обоих случаях сервис получает
// одну работу, а длительность нужна даже без одноимённого аргумента команды.
func TestDraftConversionCost(t *testing.T) {
	table := priceDict(t, `{"models":{"preview":{"per_second":{"1080p":10}}},"observed":[]}`)
	req := priceDict(t, `{"model":"preview","kind":"video","command":"convert","outputs":1,"parameters":{"duration":6,"resolution":"1080p"},"final_source":{"generation_id":"draft-1"},"inputs":[{"flag":"input","slot":"first_image"},{"flag":"input","slot":"draft_original"}]}`)
	check := func(want float64) {
		t.Helper()
		estimate, err := EstimateCost(table, req)
		if err != nil || (want == 0 && estimate.Credits != nil) || (want != 0 && (estimate.Credits == nil || *estimate.Credits != want)) {
			t.Fatal("неверная оценка", estimate, err)
		}
	}
	check(0)
	row := priceDict(t, `{"model":"preview","kind":"video","command":"convert","resolution":"1080p","duration":6,"outputs":1,"credits":45}`)
	row.Set("video_signature", `{"command":"convert","inputs":[],"outputs":1,"parameters":{"duration":6,"resolution":"1080p"}}`)
	table.Set("observed", []any{row})
	check(45)
	req.Set("inputs", []any{priceDict(t, `{"flag":"input","slot":"draft_original"}`)})
	req.Set("final_source", priceDict(t, `{"generation_id":"draft-2"}`))
	check(45)
	req.Value("parameters").(*toolrt.Dict).Set("duration", toolrt.NewInt(7))
	check(0)
	req.Delete("final_source")
	req.Set("command", "image_to_video")
	check(70)
}
