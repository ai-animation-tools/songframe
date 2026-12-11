package savedlooks

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"songframe/internal/mediaapi"
	"songframe/internal/mediatest"
	"songframe/internal/toolrt"
)

// librarySource подставляет только бесплатное чтение списка; остальные операции тест не вызывает.
type librarySource struct {
	mediaapi.SavedLooks
	list func() (mediaapi.SavedLookLibrary, error)
}

func (s librarySource) ListSavedLooks(context.Context, time.Duration) (mediaapi.SavedLookLibrary, error) {
	return s.list()
}

// TestForgetSeparatesProvidersAndStateDirectories — смена входа сбрасывает память провайдера
// во всех каталогах состояния, сохраняя библиотеки другого провайдера.
func TestForgetSeparatesProvidersAndStateDirectories(t *testing.T) {
	stores := []Store{{Dir: t.TempDir()}, {Dir: t.TempDir()}}
	account, calls := "account-a", 0
	source := librarySource{list: func() (mediaapi.SavedLookLibrary, error) {
		calls++
		return mediaapi.SavedLookLibrary{Account: account}, nil
	}}
	for _, store := range stores {
		for _, provider := range []string{"test", "other"} {
			if _, _, err := store.Library(context.Background(), source, provider, 0, Cached); err != nil {
				t.Fatal(err)
			}
		}
	}
	Forget(" TEST ")
	account = "account-b"
	for _, store := range stores {
		for _, provider := range []string{"test", "other"} {
			library, _, err := store.Library(context.Background(), source, provider, 0, Cached)
			want := "account-b"
			if provider == "other" {
				want = "account-a"
			}
			if err != nil || library.Account != want {
				t.Fatalf("%s: библиотека %+v, ошибка %v", provider, library, err)
			}
		}
	}
	if calls != 6 {
		t.Fatalf("ожидались четыре начальных списка и два после смены входа, получено %d", calls)
	}
}

// TestForgetRejectsLateLibrary — старый успешный ответ и прежние данные при сбое не возвращаются
// после смены входа и не затирают уже полученную библиотеку нового аккаунта.
func TestForgetRejectsLateLibrary(t *testing.T) {
	for _, policy := range []Policy{Cached, Refresh, Fresh} {
		for _, failed := range []bool{false, true} {
			t.Run(fmt.Sprintf("policy-%d/failed-%t", policy, failed), func(t *testing.T) {
				store := Store{Dir: t.TempDir()}
				store.remember("test", mediaapi.SavedLookLibrary{Account: "account-a"}, time.Now().Add(-LibraryTTL))
				started, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
				source := librarySource{list: func() (mediaapi.SavedLookLibrary, error) {
					close(started)
					<-release
					if failed {
						return mediaapi.SavedLookLibrary{}, errors.New("Сбой прежнего запроса.")
					}
					return mediaapi.SavedLookLibrary{Account: "account-a"}, nil
				}}
				go func() {
					library, info, err := store.Library(context.Background(), source, "test", 0, policy)
					if library.Account != "" || len(library.Looks) != 0 || !info.At.IsZero() || info.Err != nil {
						done <- fmt.Errorf("поздний ответ вернул данные прежнего входа: %+v %+v", library, info)
						return
					}
					done <- err
				}()
				<-started
				Forget("test")
				current := librarySource{list: func() (mediaapi.SavedLookLibrary, error) {
					return mediaapi.SavedLookLibrary{Account: "account-b"}, nil
				}}
				if _, _, err := store.Library(context.Background(), current, "test", 0, Cached); err != nil {
					t.Fatal(err)
				}
				close(release)
				if err := <-done; !errors.Is(err, errAccountChanged) {
					t.Fatalf("поздний ответ: %v", err)
				}
				if library, _, err := store.Library(context.Background(), source, "test", 0, Cached); err != nil || library.Account != "account-b" {
					t.Fatalf("память нового входа затёрта: %+v %v", library, err)
				}
			})
		}
	}
}

// cacheFixture — тестовый провайдер, каталог привязок, проект с референсом hero и управляемые часы.
type cacheFixture struct {
	service *mediatest.Service
	store   Store
	project string
	clock   time.Time
}

func newCacheFixture(t *testing.T) *cacheFixture {
	t.Helper()
	service, err := mediatest.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	fixture := &cacheFixture{service: service, store: Store{Dir: t.TempDir()}, project: t.TempDir(), clock: time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)}
	writeManifest(t, fixture.project, map[string][]string{"hero": {"h1", "h2"}})
	previous := now
	now = func() time.Time { return fixture.clock }
	t.Cleanup(func() { now = previous })
	return fixture
}

// check — Check проекта по правилу policy.
func (f *cacheFixture) check(t *testing.T, policy Policy) (Report, Info) {
	t.Helper()
	report, info, err := f.store.Check(context.Background(), f.service, mediatest.ID, f.project, 0, policy)
	if err != nil {
		t.Fatal(err)
	}
	return report, info
}

func (f *cacheFixture) lists() int { return len(f.service.Calls("list_looks")) }

func (f *cacheFixture) fail(t *testing.T, message string) {
	t.Helper()
	config := toolrt.NewDict()
	config.Set("looks_error", message)
	if err := f.service.Configure(config); err != nil {
		t.Fatal(err)
	}
}

// TestCheckCachesLibrary — повторный вид в пределах срока не зовёт провайдера, после срока и по
// Refresh — зовёт.
func TestCheckCachesLibrary(t *testing.T) {
	f := newCacheFixture(t)
	_, first := f.check(t, Cached)
	f.clock = f.clock.Add(LibraryTTL - time.Second)
	_, second := f.check(t, Cached)
	if f.lists() != 1 || !second.At.Equal(first.At) || second.Err != nil {
		t.Fatalf("в пределах срока: списков %d, %+v", f.lists(), second)
	}
	f.clock = f.clock.Add(2 * time.Second)
	_, third := f.check(t, Cached)
	if f.lists() != 2 || !third.At.Equal(f.clock) {
		t.Fatalf("после срока: списков %d, %+v", f.lists(), third)
	}
	f.check(t, Refresh)
	f.check(t, Fresh)
	if f.lists() != 4 {
		t.Fatalf("Refresh и Fresh всегда зовут провайдера: %d", f.lists())
	}
}

// TestCheckStaleWithoutList — после смены снимков референса «устарел» считается по библиотеке из памяти.
func TestCheckStaleWithoutList(t *testing.T) {
	f := newCacheFixture(t)
	ctx := context.Background()
	look, err := f.service.CreateSavedLook(ctx, mediaapi.SavedLookDraft{Name: "Герой", Kind: mediaapi.LookCharacter, Cover: "h1.png", Extra: []string{"h2.png"}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.Bind(mediatest.ID, Binding{Account: mediatest.DefaultAccount, Project: f.project, Reference: "hero", Look: look.ID, Name: look.Name, Images: []string{"h1", "h2"}, Created: true}); err != nil {
		t.Fatal(err)
	}
	if report, _ := f.check(t, Cached); report.States[0].Status != StatusReady {
		t.Fatalf("до смены снимков: %+v", report.States)
	}
	writeManifest(t, f.project, map[string][]string{"hero": {"h1", "h3"}})
	if report, _ := f.check(t, Cached); report.States[0].Status != StatusStale || f.lists() != 1 {
		t.Fatalf("после смены снимков: %+v, списков %d", report.States, f.lists())
	}
}

// TestCheckFailureKeepsPrevious — сбой сервиса при прежней библиотеке отдаёт её со временем и
// причиной (даже просроченную), Fresh сбой не прячет, без памяти — ошибка.
func TestCheckFailureKeepsPrevious(t *testing.T) {
	f := newCacheFixture(t)
	f.fail(t, "Сервис недоступен.")
	if _, _, err := f.store.Check(context.Background(), f.service, mediatest.ID, f.project, 0, Cached); err == nil {
		t.Fatal("без прежней библиотеки сбой должен быть ошибкой")
	}
	config := toolrt.NewDict()
	config.Set("looks_error", "")
	if err := f.service.Configure(config); err != nil {
		t.Fatal(err)
	}
	_, first := f.check(t, Cached)
	f.fail(t, "Слишком много запросов.")
	f.clock = f.clock.Add(time.Hour)
	report, info := f.check(t, Cached)
	if report.Account != mediatest.DefaultAccount || !info.At.Equal(first.At) || info.Err == nil || info.Err.Error() != "Слишком много запросов." {
		t.Fatalf("прежние статусы: %+v %+v", report, info)
	}
	if _, info := f.check(t, Refresh); info.Err == nil {
		t.Fatal("Refresh при сбое должен отдать прежние данные с причиной")
	}
	if _, _, err := f.store.Check(context.Background(), f.service, mediatest.ID, f.project, 0, Fresh); err == nil {
		t.Fatal("Fresh при сбое должен вернуть ошибку")
	}
}

// TestCacheAddRemoveLook — созданный образ попадает в память, удалённый уходит из неё без нового списка.
func TestCacheAddRemoveLook(t *testing.T) {
	f := newCacheFixture(t)
	f.check(t, Cached)
	f.store.AddLook(mediatest.ID, mediatest.DefaultAccount, mediaapi.SavedLook{ID: "n1", Name: "Новый"})
	report, _ := f.check(t, Cached)
	if len(report.Looks) != 1 || report.Looks[0].ID != "n1" || f.lists() != 1 {
		t.Fatalf("после создания: %+v, списков %d", report.Looks, f.lists())
	}
	f.store.AddLook(mediatest.ID, "другой-аккаунт", mediaapi.SavedLook{ID: "x", Name: "Чужой"})
	f.store.RemoveLook(mediatest.ID, mediatest.DefaultAccount, "n1")
	report, _ = f.check(t, Cached)
	if len(report.Looks) != 0 || f.lists() != 1 {
		t.Fatalf("после удаления: %+v, списков %d", report.Looks, f.lists())
	}
}
