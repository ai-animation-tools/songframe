package app

import (
	"context"
	"errors"
	"testing"

	"songframe/internal/mediatest"
	"songframe/internal/savedlooks"
	"songframe/internal/toolrt"
)

// TestSavedLooksRemoveUsesFreshAccount — удаление сверяет свежий аккаунт, не обращается
// к удалению при отсутствии ID или сбое списка и забывает только привязки текущего аккаунта.
func TestSavedLooksRemoveUsesFreshAccount(t *testing.T) {
	for _, scenario := range []string{"missing", "list-error", "same-id"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			config := toolrt.NewDict()
			config.Set("account", "account-a")
			entry := toolrt.NewDict()
			entry.Set("id", "look-shared")
			entry.Set("name", "Образ")
			config.Set("saved_looks", []any{entry})
			service, err := mediatest.New(t.TempDir(), config)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(service.Register())
			state, project := t.TempDir(), looksProject(t, mediatest.ID)
			store := savedlooks.Store{Dir: state}
			for _, account := range []string{"account-a", "account-b"} {
				if err := store.Bind(mediatest.ID, savedlooks.Binding{Account: account, Project: project, Reference: "hero", Look: "look-shared", Name: "Образ", Images: []string{"s1"}}); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err := store.Library(ctx, service, mediatest.ID, 0, savedlooks.Cached); err != nil {
				t.Fatal(err)
			}
			beforeState, beforeProject := treeDigest(t, state), treeDigest(t, project)
			config.Set("account", "account-b")
			if scenario == "missing" {
				config.Set("saved_looks", []any{})
			}
			if err := service.Configure(config); err != nil {
				t.Fatal(err)
			}
			var probe *failedLookList
			if scenario == "list-error" {
				probe = failLookLists(t, service, "Список недоступен.")
			}
			looks := &SavedLooksService{stateDir: func() (string, error) { return state, nil }}
			view, err := looks.Remove(ctx, project, "look-shared")
			if len(service.Calls("list_looks")) != 2 {
				t.Fatalf("удаление должно запросить свежий список, получено %d", len(service.Calls("list_looks")))
			}
			if treeDigest(t, project) != beforeProject {
				t.Fatal("удаление изменило файлы проекта")
			}
			if scenario != "same-id" {
				if probe != nil {
					probe.denied(t, "Remove", view, err)
				} else if !errors.Is(err, errLookNotInAccount) || view != (SavedLooksView{}) {
					t.Fatalf("ожидался отказ из-за отсутствия образа: %+v %v", view, err)
				}
				if len(service.Calls("")) != 2 || treeDigest(t, state) != beforeState {
					t.Fatal("при отказе удаления были лишние вызовы или изменились привязки")
				}
				return
			}
			if err != nil || len(service.Calls("delete_look")) != 1 || view.Report == nil || view.Report.Account != "account-b" || len(view.Report.Looks) != 0 {
				t.Fatalf("удаление текущего аккаунта: %+v %v", view, err)
			}
			for _, account := range []string{"account-a", "account-b"} {
				bindings, err := store.Bindings(mediatest.ID, account, project)
				want := 1
				if account == "account-b" {
					want = 0
				}
				if err != nil || len(bindings) != want {
					t.Fatalf("привязки %s: %+v %v", account, bindings, err)
				}
			}
		})
	}
}
