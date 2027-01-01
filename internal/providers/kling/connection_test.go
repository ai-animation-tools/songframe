package kling_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"songframe/internal/costcheck"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediarequest"
	"songframe/internal/mediatest"
	"songframe/internal/providers/kling/mcp"
	"songframe/internal/toolrt"
)

// Подменяется только скачивание по временной ссылке. Подготовка, привязка,
// отправка и получение номера используют штатный адаптер и HTTP-клиент.
type orderAdapter interface {
	mediaapi.ConnectionReader
	mediaapi.Submitter
	mediaapi.Poller
	mediaapi.SpecValidator
	mediaapi.PromptValidator
	mediaapi.FrozenFielder
	mediaapi.TaskTracer
}

type download struct {
	orderAdapter
	data        []byte
	interrupted bool
}

func (d *download) Fetch(_ context.Context, source, path string) error {
	if source != "https://example.invalid/original" {
		return fmt.Errorf("неверный адрес оригинала")
	}
	if d.interrupted {
		return fmt.Errorf("соединение оборвалось")
	}
	return os.WriteFile(path, d.data, 0600)
}

// Пользователь меняет аккаунт или повторяет вход после обрыва. Сервер отличает
// токены обоих ресурсов, фиксирует каждый заказ и проверяет журнал до списания.
func TestOrderConnection(t *testing.T) {
	for _, kind := range []string{"image", "video"} {
		for _, outcome := range []string{"download", "unknown", "changed", "legacy"} {
			t.Run(kind+"/"+outcome, func(t *testing.T) {
				checkOrder(t, kind, outcome)
			})
		}
	}
}

func checkOrder(t *testing.T, kind, outcome string) {
	root := t.TempDir()
	work := filepath.Join(root, "plan", "batches", "one", "request")
	var paid, polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name      string
				Arguments map[string]any
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		token := r.Header.Get("Authorization")
		if (token == "Bearer old") != (r.URL.Path == "/mcp") || (r.URL.Path != "/mcp" && r.URL.Path != "/mcp/plugin") {
			t.Error("токен чужого ресурса")
		}
		w.Header().Set("Content-Type", "application/json")
		result := `{}`
		if body.Method == "tools/call" {
			var value string
			switch body.Params.Name {
			case "query_membership_and_credits":
				value = `{"balance":99,"membershipType":"NORMAL","availableRemainCredits":0}`
			case "who_am_i":
				if outcome == "legacy" {
					t.Error("попытка без владельца не требует сверки аккаунта")
				}
				owner := "synthetic-owner"
				if token == "Bearer another" {
					owner = "other-owner"
				}
				value = fmt.Sprintf(`{"user":{"userId":%q}}`, owner)
			case "text_to_" + kind:
				paid.Add(1)
				state, err := mediarequest.Status(root, work)
				if err != nil || state.Value("status") != "submitting" || !state.Has("order_owner") || state.Value("order_route") != "http://"+r.Host+"/mcp" {
					t.Error("нет привязки до оплаты", err)
				}
				if outcome == "unknown" {
					panic(http.ErrAbortHandler)
				}
				value = `{"generationId":"order-1","creditsConsumed":12}`
			case "query_tasks":
				if token != "Bearer renewed" || body.Params.Arguments["generationId"] != "order-1" {
					t.Error("опрос чужого заказа")
				}
				polls.Add(1)
				value = `{"generationId":"order-1","status":"COMPLETED","works":[{"urlWithoutWatermark":"https://example.invalid/original"}]}`
				if kind == "video" {
					value = `{"generationId":"order-1","status":"COMPLETED","works":[{"contentType":"video","url":"https://example.invalid/original"}]}`
				}
			default:
				t.Errorf("лишняя команда %s", body.Params.Name)
				return
			}
			result = `{"structuredContent":` + value + `}`
		}
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, body.ID, result)
	}))
	defer server.Close()
	t.Setenv(mcp.BaseURLEnv, server.URL)
	profile := t.TempDir()
	t.Setenv("SONGFRAME_LOCAL_DIR", profile)
	client := mcp.NewClient(profile)
	login := func(token, path string) {
		record := toolrt.NewDict()
		record.Set("access_token", token)
		record.Set("client_id", "registration-"+token)
		record.Set("resource", server.URL+path)
		if err := client.WriteCredentials(record); err != nil {
			t.Fatal(err)
		}
	}
	login("old", "/mcp")
	adapter, _ := mediaadapters.Get("kling")
	data := mediatest.BuiltinPNG
	if kind == "video" {
		data = []byte("\x00\x00\x00\x18ftypmp42original video bytes")
	}
	account, err := adapter.(mediaapi.AccountReader).Account(t.Context(), 3*time.Second)
	if err != nil || account.Membership != "NORMAL" || account.Balance == nil || *account.Balance != 0 {
		t.Fatal("не выделены подписка и доступный остаток", err)
	}
	original := adapter.(orderAdapter)
	t.Cleanup(mediaadapters.Register("kling", &download{original, data, true}))
	spec := fmt.Sprintf(`{"schema_version":1,"kind":%q,"provider":"kling","command":"text_to_%s","model":"m","prompt_file":"prompt.txt"}`, kind, kind)
	for name, text := range map[string]string{"spec.json": spec, "prompt.txt": "Пейзаж."} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	request, err := mediarequest.Prepare(root, filepath.Join(root, "spec.json"), work)
	if err != nil {
		t.Fatal(err)
	}
	if outcome == "legacy" {
		// Состояние отправленного заказа из проекта без привязки.
		state, err := mediarequest.Status(root, work)
		if err != nil {
			t.Fatal(err)
		}
		state.Set("generation_id", "order-1")
		state.Set("status", "submitted")
		if err := toolrt.WriteJSONAtomic(filepath.Join(work, "attempt.json"), state); err != nil {
			t.Fatal(err)
		}
		login("renewed", "/mcp/plugin")
		t.Cleanup(mediaadapters.Register("kling", &download{original, data, false}))
		result, err := mediarequest.Resume(t.Context(), root, work, "", 0, 1, 3)
		if err != nil || result.Value("status") != "downloaded" || result.Has("order_owner") || result.Has("order_route") || paid.Load() != 0 || polls.Load() != 1 {
			t.Fatal("получение по прежнему номеру", err)
		}
		return
	}
	binding, err := mediarequest.Connection(t.Context(), "kling")
	if err != nil {
		t.Fatal(err)
	}
	ctx := mediarequest.WithConnection(t.Context(), binding)
	submit := func() error {
		_, err := mediarequest.Submit(ctx, root, work, request.Value("request_sha256").(string), nil, 3)
		return err
	}
	if outcome == "changed" {
		login("another", "/mcp/plugin")
		if err := submit(); !mediaapi.IsNotSubmitted(err) || paid.Load() != 0 {
			t.Fatal("списание после смены входа", err)
		}
		state, err := mediarequest.Status(root, work)
		if err != nil || state.Value("status") != "prepared" {
			t.Fatal("потерян запрос", err)
		}
		return
	}
	err = submit()
	if (err != nil) != (outcome == "unknown") || paid.Load() != 1 {
		t.Fatal("исход отправки", err)
	}
	saved, err := os.ReadFile(filepath.Join(work, "attempt.json"))
	if err != nil || strings.Contains(string(saved), "synthetic-owner") || strings.Contains(string(saved), "registration-") || strings.Contains(string(saved), "access_token") {
		t.Fatal("в журнал попали данные входа", err)
	}
	login("another", "/mcp/plugin")
	if submit() == nil || paid.Load() != 1 {
		t.Fatal("повторная отправка")
	}
	id := ""
	if outcome == "unknown" {
		if _, err := mediarequest.Resume(t.Context(), root, work, "", 0, 1, 3); err == nil {
			t.Fatal("опрос без номера")
		}
		id = "order-1"
	}
	if _, err := mediarequest.Resume(t.Context(), root, work, id, 0, 1, 3); err == nil || !strings.Contains(err.Error(), "исходный аккаунт Kling Global") || polls.Load() != 0 {
		t.Fatal("нет просьбы войти в исходный аккаунт", err)
	}
	watch := mediarequest.Run(t.Context(), root, []string{"watch", "--work-dir", work, "--max-minutes", "1"}, nil)
	if watch.Code == 0 || !strings.Contains(watch.Stderr, "исходный аккаунт Kling Global") || polls.Load() != 0 {
		t.Fatal("нет подсказки в задании получения", watch.Stderr)
	}
	login("renewed", "/mcp/plugin")
	if _, err := mediarequest.Resume(t.Context(), root, work, "", 0, 1, 3); err == nil || polls.Load() != 1 {
		t.Fatal("обрыв скачивания", err)
	}
	// После перезапуска вход и каталог попытки читаются с диска.
	t.Cleanup(mediaadapters.Register("kling", &download{original, data, false}))
	result, err := mediarequest.Resume(t.Context(), root, work, "", 0, 1, 3)
	if err != nil || result.Value("status") != "downloaded" || result.Value("order_route") != binding.Route || result.Value("order_owner") != binding.Owner {
		t.Fatal("получение после входа", err)
	}
	login("another", "/mcp/plugin")
	if _, err := mediarequest.Resume(t.Context(), root, work, "", 0, 1, 3); err != nil || polls.Load() != 2 || paid.Load() != 1 {
		t.Fatal("локальный результат потребовал сервис", err)
	}
}

// Для проверки региональных ставок оставляем таблицу адаптера и подменяем только счёт.
type priceAccount struct{ mediaapi.PricingDataer }

func (priceAccount) Account(context.Context, time.Duration) (mediaapi.Account, error) {
	balance := 100.
	return mediaapi.Account{Balance: &balance, Membership: "test"}, nil
}

// Цена Global не становится тарифом CN. Каждое подключение учится только на своих списаниях.
func TestRegionalPricing(t *testing.T) {
	profile := t.TempDir()
	ctx := mediarequest.WithConnection(t.Context(), mediaapi.OrderConnection{Owner: "same"})
	for _, id := range []string{"kling", "kling-cn"} {
		a, _ := mediaadapters.Get(id)
		t.Cleanup(mediaadapters.Register(id, priceAccount{a.(mediaapi.PricingDataer)}))
	}
	value, err := toolrt.LoadsJSON(`{"kind":"video","model":"kling-video-v4_0","command":"image_to_video","parameters":{"duration":5,"resolution":"1080p"},"outputs":1}`)
	if err != nil {
		t.Fatal(err)
	}
	request := value.(*toolrt.Dict)
	price := func(provider string) *float64 {
		t.Helper()
		request.Set("provider", provider)
		table, err := costcheck.PricingFor(request, "", profile)
		if err != nil {
			t.Fatal(err)
		}
		report, err := costcheck.Check(ctx, request, table, nil, true, 1)
		if err != nil {
			t.Fatal(err)
		}
		if n, ok := report.Value("estimate_credits").(float64); ok {
			return &n
		}
		return nil
	}
	if price("kling") == nil || price("kling-cn") != nil {
		t.Fatal("тариф Global попал в CN")
	}
	root := t.TempDir()
	work := filepath.Join(root, "plan", "batches", "one", "request")
	request.Set("model", "synthetic-video")
	for i, provider := range []string{"kling", "kling-cn"} {
		if price(provider) != nil {
			t.Fatal("смешаны наблюдения")
		}
		if err := toolrt.WriteJSONAtomic(filepath.Join(work, "request.json"), request); err != nil {
			t.Fatal(err)
		}
		state := toolrt.NewDict()
		state.Set("order_owner", "same")
		state.Set("membership", "test")
		state.Set("credits_consumed", toolrt.NewInt(int64(11+i)))
		if err := toolrt.WriteJSONAtomic(filepath.Join(work, "attempt.json"), state); err != nil {
			t.Fatal(err)
		}
		if _, err := costcheck.Learn(root, work, "", profile); err != nil {
			t.Fatal(err)
		}
	}
	a, b := price("kling"), price("kling-cn")
	if a == nil || b == nil || *a != 11 || *b != 12 {
		t.Fatal("ошибка оценки по региону")
	}
}

// У ставки есть границы применения даже при совпадении модели и разрешения.
// Локальное чтение встроенной таблицы не обращается к сервису.
func TestRateConditions(t *testing.T) {
	for _, tc := range []struct {
		model, command, size, slot string
		audio                      bool
		outputs, want              int
	}{
		{"v3_0", "image_to_video", "720p", "first_image", false, 1, 24},
		{"v3_0", "image_to_video", "1080p", "first_image", false, 1, 32},
		{"v3_0", "image_to_video", "1080p", "first_image", true, 1, 0},
		{"v4_0", "image_to_video", "1080p", "first_image", false, 1, 60},
		{"v4_0", "image_to_video", "1080p", "first_image", false, 2, 0},
		{"v4_0", "omni_ref_video", "1080p", "image_1", false, 1, 60},
		{"v4_0", "omni_ref_video", "1080p", "video_1", false, 1, 0},
		{"v4_0", "motion_control", "1080p", "image_1", false, 1, 0},
		{"v4_5_preview", "image_to_video", "480p", "first_image", false, 1, 0},
		{"v4_5_preview", "image_to_video", "1080p", "first_image", false, 1, 0},
	} {
		r, err := toolrt.LoadsJSON(fmt.Sprintf(`{"provider":"kling","kind":"video","model":"kling-video-%s","command":%q,"parameters":{"duration":4,"resolution":%q,"enable_audio":%t},"inputs":[{"flag":"input","slot":%q}],"outputs":%d}`, tc.model, tc.command, tc.size, tc.audio, tc.slot, tc.outputs))
		if err != nil {
			t.Fatal(err)
		}
		req := r.(*toolrt.Dict)
		table, err := costcheck.PricingFor(req, "", t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		e, err := costcheck.EstimateCost(table, req)
		if err != nil || (tc.want == 0) != (e.Credits == nil) || e.Credits != nil && *e.Credits != float64(tc.want) {
			t.Errorf("%+v: %+v %v", tc, e, err)
		}
	}
}
