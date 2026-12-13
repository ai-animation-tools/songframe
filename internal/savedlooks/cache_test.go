package savedlooks

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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

// setListError задаёт ответ тестового провайдера. Пустая строка восстанавливает доступ.
func (f *cacheFixture) setListError(t *testing.T, message string) {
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

// checkListFailure сверяет ошибку именно этого запроса. При показе прежней библиотеки
// она приходит в Info, при отказе без данных — напрямую из Check.
func (f *cacheFixture) checkListFailure(t *testing.T, policy Policy, message string, want Report, at time.Time) {
	t.Helper()
	f.setListError(t, message)
	files, bindings := treeHash(t, f.project), treeHash(t, f.store.Dir)
	before := len(f.service.Calls(""))
	var cause error
	source := librarySource{list: func() (mediaapi.SavedLookLibrary, error) {
		library, err := f.service.ListSavedLooks(context.Background(), 0)
		cause = err
		return library, err
	}}
	report, info, err := f.store.Check(context.Background(), source, mediatest.ID, f.project, 0, policy)
	calls := f.service.Calls("")
	if len(calls) != before+1 || calls[before].Value("action") != "list_looks" || cause == nil {
		t.Fatalf("ожидался один сбой списка, вызовов до %d, после %d, причина %v", before, len(calls), cause)
	}
	if treeHash(t, f.project) != files || treeHash(t, f.store.Dir) != bindings {
		t.Fatal("при сбое списка изменились файлы проекта или привязки")
	}
	if !reflect.DeepEqual(report, want) || !info.At.Equal(at) {
		t.Fatalf("отчёт %+v от %v, ожидался %+v от %v", report, info.At, want, at)
	}
	reason := err
	if at.IsZero() {
		if !errors.Is(err, cause) || info.Err != nil {
			t.Fatalf("ожидался отказ с исходной ошибкой списка: %+v %v", info, err)
		}
	} else {
		if err != nil || !errors.Is(info.Err, cause) {
			t.Fatalf("ожидались прежние данные с исходной ошибкой списка: %+v %v", info, err)
		}
		reason = info.Err
	}
	if reason.Error() != message {
		t.Fatalf("изменено объяснение провайдера: %q", reason)
	}
}

// TestLibraryFailureWithoutData проверяет отказ прямо у Library, поскольку Check
// при ошибке сам очищает отчёт и время. Совпадение текста со сменой входа допустимо.
func TestLibraryFailureWithoutData(t *testing.T) {
	f := newCacheFixture(t)
	files := treeHash(t, f.store.Dir)
	for _, policy := range []Policy{Cached, Refresh, Fresh} {
		if policy == Fresh {
			f.store.remember(mediatest.ID, mediaapi.SavedLookLibrary{Account: "known", Looks: []mediaapi.SavedLook{{ID: "one"}}}, f.clock)
		}
		cause := errors.New(errAccountChanged.Error())
		calls := 0
		source := librarySource{list: func() (mediaapi.SavedLookLibrary, error) {
			calls++
			return mediaapi.SavedLookLibrary{}, cause
		}}
		library, info, err := f.store.Library(context.Background(), source, mediatest.ID, 0, policy)
		if calls != 1 || !errors.Is(err, cause) || library.Account != "" || len(library.Looks) != 0 || info != (Info{}) {
			t.Fatalf("режим %d: запросов %d, библиотека %+v, сведения %+v, ошибка %v", policy, calls, library, info, err)
		}
		if treeHash(t, f.store.Dir) != files {
			t.Fatalf("режим %d: при сбое списка изменились файлы состояния", policy)
		}
	}
}

// TestCheckFailureKeepsPrevious различает неизвестный список, известный пустой и список
// с привязкой. При сбое обновления пересчитываются статусы, но время списка не меняется.
func TestCheckFailureKeepsPrevious(t *testing.T) {
	f := newCacheFixture(t)
	const failure = "Слишком много запросов."
	for _, policy := range []Policy{Cached, Refresh, Fresh} {
		f.checkListFailure(t, policy, "Сервис недоступен.", Report{}, time.Time{})
	}
	f.setListError(t, "")
	at := f.clock
	empty := Report{
		Account: mediatest.DefaultAccount,
		States:  []State{{Reference: "hero", Status: StatusNone, Matches: []string{}}},
		Looks:   []AccountLook{},
	}
	before := f.lists()
	if report, info := f.check(t, Cached); !reflect.DeepEqual(report, empty) || !info.At.Equal(at) || info.Err != nil || f.lists() != before+1 {
		t.Fatalf("после восстановления доступа: %+v %+v, списков %d", report, info, f.lists())
	}
	f.clock = at.Add(time.Hour)
	f.checkListFailure(t, Cached, failure, empty, at)
	f.checkListFailure(t, Refresh, failure, empty, at)
	f.checkListFailure(t, Fresh, failure, Report{}, time.Time{})

	// После отказа Fresh библиотека остаётся доступной для просмотра. Добавление
	// образа не обновляет время получения самого списка.
	look := mediaapi.SavedLook{ID: "one", Name: "Герой"}
	f.store.AddLook(mediatest.ID, mediatest.DefaultAccount, look)
	if err := f.store.Bind(mediatest.ID, Binding{Account: mediatest.DefaultAccount, Project: f.project, Reference: "hero", Look: look.ID, Images: []string{"h1", "h2"}}); err != nil {
		t.Fatal(err)
	}
	want := Report{
		Account: mediatest.DefaultAccount, Count: 1,
		States: []State{{Reference: "hero", Status: StatusReady, Look: look.ID, Name: look.Name, Matches: []string{look.ID}}},
		Looks:  []AccountLook{{ID: look.ID, Name: look.Name, Owners: []Owner{{Hero: "hero", Current: true}}}},
	}
	f.checkListFailure(t, Cached, failure, want, at)
	writeManifest(t, f.project, map[string][]string{"hero": {"h1", "h3"}})
	want.States[0].Status = StatusStale
	f.checkListFailure(t, Refresh, failure, want, at)
	f.checkListFailure(t, Fresh, failure, Report{}, time.Time{})
	f.checkListFailure(t, Cached, failure, want, at)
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
