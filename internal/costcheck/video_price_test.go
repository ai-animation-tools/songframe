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
