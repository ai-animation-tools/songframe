package savedlooks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"songframe/internal/mediaapi"
)

// LibraryTTL — срок, пока библиотека образов аккаунта, полученная от провайдера, считается
// достаточно свежей для показа статусов. Статусы привязок считаются локально (Statuses), поэтому
// сохранение исходников и смена снимков не требуют нового списка: он нужен, только когда образы
// аккаунта могли измениться вне приложения.
const LibraryTTL = 10 * time.Minute

// Policy — как Check получает библиотеку аккаунта.
type Policy int

const (
	// Cached — библиотека из памяти, если ей не больше LibraryTTL; иначе список у провайдера. Сбой
	// списка при наличии прежней библиотеки не ошибка: берутся последние известные данные (Info.Err).
	Cached Policy = iota
	// Refresh — всегда список у провайдера (явное обновление); сбой, как у Cached, отдаёт прежние данные.
	Refresh
	// Fresh — всегда список у провайдера, сбой — ошибка без прежних данных: для сверки образов перед
	// платной отправкой, где устаревший ответ недопустим. Полученный список обновляет память.
	Fresh
)

// Info — откуда взята библиотека: когда получена у провайдера и почему не свежая.
type Info struct {
	// At — время получения библиотеки у провайдера.
	At time.Time
	// Err — причина, по которой список обновить не удалось и показаны прежние данные; nil — данные свежие.
	Err error
}

// now — часы кэша; тесты подменяют.
var now = time.Now

// cacheEntry — последняя библиотека аккаунта провайдера и время её получения.
type cacheEntry struct {
	provider string
	library  mediaapi.SavedLookLibrary
	at       time.Time
}

// cache — библиотеки в памяти приложения по каталогу состояния и провайдеру: у каждого провайдера
// своя, а разные каталоги состояния (тесты) не пересекаются. Защищён mu.
var (
	cacheMu sync.Mutex
	cache   = map[string]cacheEntry{}
	// cacheGeneration отделяет ответы списка, начатые до завершения смены входа.
	cacheGeneration = map[string]uint64{}
)

func (s Store) cacheKey(provider string) string { return s.path(provider) }

// Forget сбрасывает библиотеки провайдера во всех каталогах состояния. Начатый ранее список
// больше не может ни вернуть прежний аккаунт вызывающему, ни восстановить его в памяти.
// Привязки на диске сохраняются: при возвращении в аккаунт они снова будут доступны.
func Forget(provider string) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	cacheMu.Lock()
	defer cacheMu.Unlock()
	cacheGeneration[provider]++
	for key, entry := range cache {
		if entry.provider == provider {
			delete(cache, key)
		}
	}
}

var errAccountChanged = errors.New("Вход к провайдеру изменился во время получения образов: повторите действие.")

// cloneLibrary — копия библиотеки: вызывающие не должны менять память кэша.
func cloneLibrary(library mediaapi.SavedLookLibrary) mediaapi.SavedLookLibrary {
	return mediaapi.SavedLookLibrary{Account: library.Account, Looks: append([]mediaapi.SavedLook{}, library.Looks...)}
}

// remember запоминает библиотеку, только что полученную у провайдера.
func (s Store) remember(provider string, library mediaapi.SavedLookLibrary, at time.Time) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	cache[s.cacheKey(provider)] = cacheEntry{provider: strings.ToLower(strings.TrimSpace(provider)), library: cloneLibrary(library), at: at}
}

// LocalReport пересчитывает фактические образы по текущим привязкам и последней библиотеке в
// памяти, даже просроченной; список у провайдера не запрашивает. Без привязок отсутствие образов
// известно локально; при привязках и отсутствии библиотеки false запрещает считать снимок актуальным.
func (s Store) LocalReport(provider, project string) (Report, bool, error) {
	references, err := References(project)
	if err != nil {
		return Report{}, false, err
	}
	bound, err := s.Bound(provider, project)
	if err != nil {
		return Report{}, false, err
	}
	if !bound {
		return Statuses(nil, mediaapi.SavedLookLibrary{}, references), true, nil
	}
	cacheMu.Lock()
	entry, known := cache[s.cacheKey(provider)]
	library := cloneLibrary(entry.library)
	cacheMu.Unlock()
	if !known {
		return Report{}, false, nil
	}
	report, err := s.Report(provider, project, library, references)
	return report, err == nil, err
}

// Library — библиотека аккаунта по правилу policy. Время получения (Info.At) при добавлении и
// удалении образа через AddLook и RemoveLook не меняется: оно говорит, когда список видел сервис.
// Ошибка — когда библиотеки нет вовсе (или Fresh и сервис не ответил).
func (s Store) Library(ctx context.Context, looks mediaapi.SavedLooks, provider string, timeout time.Duration, policy Policy) (mediaapi.SavedLookLibrary, Info, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	cacheMu.Lock()
	entry, known := cache[s.cacheKey(provider)]
	generation := cacheGeneration[provider]
	if known && policy == Cached && now().Sub(entry.at) < LibraryTTL {
		cacheMu.Unlock()
		return cloneLibrary(entry.library), Info{At: entry.at}, nil
	}
	cacheMu.Unlock()
	library, err := looks.ListSavedLooks(ctx, timeout)
	cacheMu.Lock()
	defer cacheMu.Unlock()
	// Проверка нужна до обработки ошибки: прежняя библиотека при сбое тоже принадлежит
	// старому входу и после Forget не может служить запасным ответом.
	if cacheGeneration[provider] != generation {
		return mediaapi.SavedLookLibrary{}, Info{}, errAccountChanged
	}
	if err != nil {
		if known && policy != Fresh {
			return cloneLibrary(entry.library), Info{At: entry.at, Err: err}, nil
		}
		return mediaapi.SavedLookLibrary{}, Info{}, err
	}
	at := now()
	cache[s.cacheKey(provider)] = cacheEntry{provider: provider, library: cloneLibrary(library), at: at}
	return library, Info{At: at}, nil
}

// AddLook дописывает в память только что созданный образ аккаунта account: лишний список не нужен.
// Нет библиотеки в памяти или она другого аккаунта — ничего не делает (следующий вид возьмёт список).
func (s Store) AddLook(provider, account string, look mediaapi.SavedLook) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	key := s.cacheKey(provider)
	entry, ok := cache[key]
	if !ok || entry.library.Account != account {
		return
	}
	entry.library.Looks = append(slices.DeleteFunc(slices.Clone(entry.library.Looks), func(item mediaapi.SavedLook) bool { return item.ID == look.ID }), look)
	cache[key] = entry
}

// RemoveLook убирает из памяти образ, удалённый в аккаунте account.
func (s Store) RemoveLook(provider, account, look string) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	key := s.cacheKey(provider)
	entry, ok := cache[key]
	if !ok || entry.library.Account != account {
		return
	}
	entry.library.Looks = slices.DeleteFunc(slices.Clone(entry.library.Looks), func(item mediaapi.SavedLook) bool { return item.ID == look })
	cache[key] = entry
}
