package providers

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"songframe/internal/dynvalue"
	"songframe/internal/tools"
)

// TestCatalogLocalKeepsConfirmedCopies проверяет локальную память без исполнителя: глубокие
// изменения результатов Read и Local не меняют её, а отказ нового запроса сохраняет прежний ответ.
func TestCatalogLocalKeepsConfirmedCopies(t *testing.T) {
	calls := 0
	failure := false
	catalogs := &Catalogs{Run: func(context.Context, string, string, []string) (tools.Result, error) {
		calls++
		if failure {
			return tools.Result{}, errors.New("Каталог недоступен.")
		}
		code := 0
		return tools.Result{Code: &code, Stdout: `{"reports":[{"command":"image_to_image","models":{"m":{"arguments":{"prompt":{"allowed":["before"]}},"slots":{},"limits":{}}}}],"problems":[]}`}, nil
	}}
	if _, known := catalogs.Local("project", "test", "image"); known || calls != 0 {
		t.Fatal("Неизвестный каталог нельзя получать исполнителем при локальном чтении.")
	}
	catalog, err := catalogs.Read(context.Background(), "project", "test", "image")
	if err != nil {
		t.Fatal(err)
	}
	allowed := func(c Catalog) *dynvalue.Array {
		return dynvalue.GetPath(c.Reports[0].Models, "m", "arguments", "prompt", "allowed").(*dynvalue.Array)
	}
	allowed(catalog).Items[0] = "changed-read"
	local, known := catalogs.Local("project", "test", "image")
	if !known || allowed(local).Items[0] != "before" {
		t.Fatal("Правка результата Read изменила локальный каталог.")
	}
	allowed(local).Items[0] = "changed-local"
	again, _ := catalogs.Local("project", "test", "image")
	if allowed(again).Items[0] != "before" || calls != 1 {
		t.Fatal("Локальная копия изменила память или запустила инструмент.")
	}
	for _, key := range [][3]string{{"other", "test", "image"}, {"project", "other", "image"}, {"project", "test", "video"}} {
		if _, known := catalogs.Local(key[0], key[1], key[2]); known {
			t.Fatalf("Каталог другого владельца известен: %v", key)
		}
	}
	failure = true
	if _, err := catalogs.Read(context.Background(), "project", "test", "image"); err == nil {
		t.Fatal("Отказ подставного исполнителя потерян.")
	}
	if local, known := catalogs.Local("project", "test", "image"); !known || allowed(local).Items[0] != "before" || calls != 2 {
		t.Fatal("Отказ запроса потерял последний подтверждённый каталог.")
	}
}

// TestPaidLocalCapabilitiesNeverRunsProvider сверяет единый разбор объявлений и замену модели
// только новым свежим запросом; локальное чтение и правка его результата не вызывают провайдера.
func TestPaidLocalCapabilitiesNeverRunsProvider(t *testing.T) {
	withFake(t, &fakePaid{})
	paid, _ := PaidAdapter("test")
	calls := 0
	model := "first"
	media := NewPaidMedia(paid, "image", PaidOptions{
		Now: func() time.Time { return time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC) },
		Run: func(context.Context, string, string, []string) (tools.Result, error) {
			calls++
			code := 0
			return tools.Result{Code: &code, Stdout: `{"reports":[{"command":"image_to_image","models":{"` + model + `":{"arguments":{"prompt":{}},"slots":{},"limits":{}}}}],"problems":[]}`}, nil
		},
	})
	if _, known := media.LocalCapabilities("project"); known || calls != 0 {
		t.Fatal("Отсутствие каталога вызвало провайдера.")
	}
	fresh := media.Capabilities(context.Background(), "project")
	local, known := media.LocalCapabilities("project")
	if !known || !fresh.Available || !reflect.DeepEqual(local, fresh) || calls != 1 {
		t.Fatalf("Разбор объявлений различается: свежие %+v, локальные %+v, вызовов %d", fresh, local, calls)
	}
	local.Models[0].Arguments[0] = '!'
	local.Models[0].ID = "changed"
	again, _ := media.LocalCapabilities("project")
	if !reflect.DeepEqual(again, fresh) || calls != 1 {
		t.Fatal("Изменение локальных возможностей испортило память.")
	}
	model = "second"
	updated := media.Capabilities(context.Background(), "project")
	local, known = media.LocalCapabilities("project")
	if !known || len(local.Models) != 1 || local.Models[0].ID != "second" || !reflect.DeepEqual(local, updated) || calls != 2 {
		t.Fatalf("Свежий запрос не заменил локальную модель: %+v, вызовов %d", local, calls)
	}
}
