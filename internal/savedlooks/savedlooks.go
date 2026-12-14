// Package savedlooks хранит привязки «референс → сохранённый образ провайдера», считает их
// статусы, разбирает метки [@код] сущностей в видеопромпте (marks.go) и сверяет образы
// замороженного запроса перед платной отправкой (verify.go). Привязка живёт в каталоге состояния приложения, а не в проекте: ID образа
// действителен только в аккаунте провайдера, поэтому ключ записи — аккаунт, папка проекта и ID
// референса на «Исходниках». Формат проекта от привязок не зависит; перенос проекта в другую
// папку или на другой компьютер теряет связь, и пользователь привязывает готовые образы заново.
//
// Запись помнит SHA-256 снимков, по которым создан образ, и всех снимков референса на тот момент:
// если снимка образа больше нет у референса или у референса появился снимок, которого тогда не
// было, образ устарел — он не содержит нового вида. Статусы всех референсов проекта
// считаются по списку библиотеки аккаунта (mediaapi.SavedLooks), который приложение держит в памяти LibraryTTL (cache.go): без запроса к провайдеру.
//
// Библиотека аккаунта общая для всех клипов, а провайдер не даёт своих меток. Поэтому рядом с
// привязками хранится происхождение образа (Origin): для какого референса какого проекта он
// создан или привязан. Его не стирает «Отвязать», только удаление образа из аккаунта. По
// происхождению выбор готового образа делит библиотеку на подходящие референсу (общий снимок),
// неизвестные приложению и образы других героев (см. Annotate).
package savedlooks

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/projectfs"
	"songframe/internal/sources"
)

// Статусы образа референса.
const (
	// StatusNone — в текущем аккаунте образа у референса нет.
	StatusNone = "none"
	// StatusReady — образ привязан и есть в аккаунте.
	StatusReady = "ready"
	// StatusStale — образ есть в аккаунте, но снимки референса изменились после создания: пропал
	// снимок образа или добавлен новый, которого образ не содержит.
	StatusStale = "stale"
	// StatusMissing — привязанного образа больше нет в аккаунте (удалён на сайте провайдера).
	StatusMissing = "missing"
)

// Binding — привязка референса к образу в аккаунте провайдера.
type Binding struct {
	Account   string `json:"account"`
	Project   string `json:"project"`
	Reference string `json:"reference"`
	Look      string `json:"look"`
	// Name — имя образа в аккаунте на момент привязки.
	Name string `json:"name"`
	// Images — SHA-256 снимков референса, по которым образ создан; у образа, привязанного из
	// аккаунта, — все снимки референса на момент привязки.
	Images []string `json:"images"`
	// Seen — SHA-256 всех снимков референса на момент создания или привязки, включая не
	// вошедшие в образ: снимок вне Images и Seen добавлен позже, и образ его не содержит.
	Seen []string `json:"seen"`
	// Created — образ создан приложением, а не привязан готовым.
	Created bool `json:"created"`
}

// Origin — откуда образ известен приложению: референс проекта, для которого образ создан или к
// которому привязан, и SHA его снимков в тот момент. Записей у образа может быть несколько:
// один герой в нескольких клипах (общий главный снимок) или подтверждённая привязка к другому.
type Origin struct {
	Account   string   `json:"account"`
	Look      string   `json:"look"`
	Project   string   `json:"project"`
	Reference string   `json:"reference"`
	Images    []string `json:"images"`
}

// same — происхождение того же образа у того же референса проекта.
func (o Origin) same(other Origin) bool {
	return o.Account == other.Account && o.Look == other.Look && o.Project == other.Project && o.Reference == other.Reference
}

// file — saved-looks.json провайдера. Origins появились позже привязок: файл без них читается
// как пустой список, а действующие привязки сами считаются происхождением (Known).
type file struct {
	SchemaVersion int       `json:"schema_version"`
	Bindings      []Binding `json:"bindings"`
	Origins       []Origin  `json:"origins"`
}

// Store — привязки в каталоге состояния: <Dir>/providers/<провайдер>/saved-looks.json. Методы
// безопасны для параллельного вызова внутри процесса: чтение-изменение-запись идёт под общей
// блокировкой, файл заменяется атомарно.
type Store struct {
	Dir string
}

// mu — общая блокировка файлов привязок процесса.
var mu sync.Mutex

// Повреждение отличается от отсутствия файла и ошибки доступа. Для восстановления нужен путь.
type brokenBindings struct{ path string }

func (e brokenBindings) Error() string {
	return "Файл привязок образов повреждён: " + e.path + ". Удалите его и привяжите образы заново."
}

// path — файл привязок провайдера.
func (s Store) path(provider string) string {
	return filepath.Join(s.Dir, "providers", strings.ToLower(strings.TrimSpace(provider)), "saved-looks.json")
}

// ProjectKey — ключ проекта в привязках: настоящий путь папки (символические ссылки раскрыты),
// чтобы «Исходники», открытые по ссылке, и сборка запроса по настоящему пути нашли одну запись.
// Папки нет — абсолютный очищенный путь.
func ProjectKey(project string) string {
	absolute, err := filepath.Abs(project)
	if err != nil {
		return filepath.Clean(project)
	}
	if real, err := filepath.EvalSymlinks(absolute); err == nil {
		return real
	}
	return absolute
}

// read — привязки и происхождения провайдера; нет файла — пусто.
func (s Store) read(provider string) (file, error) {
	path := s.path(provider)
	content := file{SchemaVersion: 1}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return file{}, err
	}
	if err == nil && (json.Unmarshal(data, &content) != nil || content.SchemaVersion != 1) {
		return file{}, brokenBindings{path}
	}
	if content.Bindings == nil {
		content.Bindings = []Binding{}
	}
	if content.Origins == nil {
		content.Origins = []Origin{}
	}
	return content, nil
}

// bindings — привязки провайдера под блокировкой.
func (s Store) bindings(provider string) ([]Binding, error) {
	mu.Lock()
	content, err := s.read(provider)
	mu.Unlock()
	return content.Bindings, err
}

// update — чтение, изменение и атомарная запись файла под блокировкой.
func (s Store) update(provider string, change func(*file)) error {
	mu.Lock()
	defer mu.Unlock()
	content, err := s.read(provider)
	if err != nil {
		return err
	}
	change(&content)
	return projectfs.WriteJSON(s.path(provider), content)
}

// same — привязка того же аккаунта, проекта и референса.
func (b Binding) same(account, project, reference string) bool {
	return b.Account == account && b.Project == project && b.Reference == reference
}

// Bind записывает привязку референса к образу; прежняя привязка того же референса в том же
// аккаунте заменяется. Проект приводится к ProjectKey, SHA снимков (Images и Seen) — без повторов,
// в порядке передачи. Привязка записывает и происхождение образа (прежнее у того же референса заменяется
// новыми снимками): оно переживёт «Отвязать».
func (s Store) Bind(provider string, binding Binding) error {
	binding.Project = ProjectKey(binding.Project)
	binding.Images, binding.Seen = unique(binding.Images), unique(binding.Seen)
	if binding.Account == "" || binding.Reference == "" || binding.Look == "" {
		return errors.New("Привязке образа нужны аккаунт, референс и образ.")
	}
	origin := binding.origin()
	return s.update(provider, func(content *file) {
		content.Bindings = slices.DeleteFunc(content.Bindings, func(item Binding) bool {
			return item.same(binding.Account, binding.Project, binding.Reference)
		})
		content.Bindings = append(content.Bindings, binding)
		content.Origins = slices.DeleteFunc(content.Origins, origin.same)
		content.Origins = append(content.Origins, origin)
	})
}

// changed — снимки референса current разошлись с теми, что были при создании образа: пропал
// снимок образа или появился снимок, которого тогда у референса не было.
func (b Binding) changed(current []string) bool {
	removed := slices.ContainsFunc(b.Images, func(sha string) bool { return !slices.Contains(current, sha) })
	added := slices.ContainsFunc(current, func(sha string) bool { return !slices.Contains(b.Images, sha) && !slices.Contains(b.Seen, sha) })
	return removed || added
}

// unique — SHA без пустых и повторов, в порядке передачи; nil — пустой список.
func unique(shas []string) []string {
	result := []string{}
	for _, sha := range shas {
		if sha != "" && !slices.Contains(result, sha) {
			result = append(result, sha)
		}
	}
	return result
}

// origin — происхождение образа по привязке.
func (b Binding) origin() Origin {
	return Origin{Account: b.Account, Look: b.Look, Project: b.Project, Reference: b.Reference, Images: slices.Clone(b.Images)}
}

// Unbind убирает привязку референса в аккаунте; сам образ в аккаунте и его происхождение
// остаются: образ по-прежнему узнаётся как образ этого героя.
func (s Store) Unbind(provider, account, project, reference string) error {
	project = ProjectKey(project)
	return s.update(provider, func(content *file) {
		content.Bindings = slices.DeleteFunc(content.Bindings, func(item Binding) bool { return item.same(account, project, reference) })
	})
}

// ForgetLook убирает все привязки к образу аккаунта и его происхождение (во всех проектах) —
// после его удаления.
func (s Store) ForgetLook(provider, account, look string) error {
	return s.update(provider, func(content *file) {
		content.Bindings = slices.DeleteFunc(content.Bindings, func(item Binding) bool { return item.Account == account && item.Look == look })
		content.Origins = slices.DeleteFunc(content.Origins, func(item Origin) bool { return item.Account == account && item.Look == look })
	})
}

// Known — всё, что приложение знает о происхождении образов аккаунта во всех проектах:
// записанные происхождения и действующие привязки (привязка, сделанная до появления
// происхождений, тоже говорит, чей это образ). Повторы одного референса проекта склеиваются.
func (s Store) Known(provider, account string) ([]Origin, error) {
	mu.Lock()
	content, err := s.read(provider)
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	known := []Origin{}
	add := func(origin Origin) {
		if origin.Account == account && !slices.ContainsFunc(known, origin.same) {
			known = append(known, origin)
		}
	}
	for _, origin := range content.Origins {
		add(origin)
	}
	for _, binding := range content.Bindings {
		add(binding.origin())
	}
	return known, nil
}

// Bindings — привязки проекта в аккаунте.
func (s Store) Bindings(provider, account, project string) ([]Binding, error) {
	bindings, err := s.bindings(provider)
	if err != nil {
		return nil, err
	}
	project = ProjectKey(project)
	result := []Binding{}
	for _, item := range bindings {
		if item.Account == account && item.Project == project {
			result = append(result, item)
		}
	}
	return result, nil
}

// Bound — есть ли у проекта привязки образов хоть в одном аккаунте провайдера: без них список
// библиотеки не нужен, и задание агента собирается без обращения к сети.
func (s Store) Bound(provider, project string) (bool, error) {
	bindings, err := s.bindings(provider)
	if err != nil {
		return false, err
	}
	project = ProjectKey(project)
	return slices.ContainsFunc(bindings, func(item Binding) bool { return item.Project == project }), nil
}

// Reference — референс описи с текущими снимками.
type Reference struct {
	ID   string
	Kind string
	// Name — имя референса на «Исходниках»: подпись образа другого героя.
	Name string
	// Images — SHA-256 изображений референса в порядке описи.
	Images []string
}

// References — референсы source/manifest.json проекта; нет описи — пусто. Повреждённая опись —
// ошибка sources.ManifestInvalid.
func References(project string) ([]Reference, error) {
	result := []Reference{}
	if !dynvalue.Exists(sources.ManifestPath(project)) {
		return result, nil
	}
	manifest := sources.ReadManifest(project)
	items, ok := dynvalue.AsArray(dynvalue.Get(manifest, "references"))
	if manifest == nil || !ok {
		return nil, errors.New(sources.ManifestInvalid)
	}
	for _, item := range items {
		id, _ := dynvalue.Get(item, "id").(string)
		if id == "" {
			continue
		}
		kind, _ := dynvalue.Get(item, "kind").(string)
		name, _ := dynvalue.Get(item, "name").(string)
		reference := Reference{ID: id, Kind: kind, Name: name, Images: []string{}}
		files, _ := dynvalue.AsArray(dynvalue.Get(item, "files"))
		for _, entry := range files {
			if sha, _ := dynvalue.Get(entry, "sha256").(string); sha != "" {
				reference.Images = append(reference.Images, sha)
			}
		}
		result = append(result, reference)
	}
	return result, nil
}

// State — статус образа одного референса.
type State struct {
	Reference string `json:"reference"`
	Status    string `json:"status"`
	// Look и Name — привязанный образ; пусто при StatusNone.
	Look string `json:"look,omitempty"`
	Name string `json:"name,omitempty"`
	// Matches — ID образов аккаунта, которые подходят референсу: известны по нему самому или
	// по другому референсу с общим снимком (тот же герой в другом клипе). Порядок — библиотеки.
	Matches []string `json:"matches"`
}

// Owner — референс, по которому образ известен приложению: подпись образа при выборе.
type Owner struct {
	// Clip — имя папки проекта; "" — текущий проект.
	Clip string `json:"clip"`
	// Hero — имя референса на «Исходниках» того проекта; его опись недоступна — ID референса.
	Hero string `json:"hero"`
	// Current — референс текущего проекта.
	Current bool `json:"current"`
}

// AccountLook — образ библиотеки аккаунта и известные приложению владельцы (пусто — образ
// сделан вне приложения или в другой установке).
type AccountLook struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Owners []Owner `json:"owners"`
}

// Report — статусы образов референсов проекта в текущем аккаунте.
type Report struct {
	Account string `json:"account"`
	// Count — число образов в аккаунте (место в пределе библиотеки).
	Count int `json:"count"`
	// States — по референсу описи, в её порядке.
	States []State `json:"states"`
	// Looks — образы аккаунта для выбора готового образа с их владельцами.
	Looks []AccountLook `json:"looks"`
}

// Statuses — статусы референсов по привязкам аккаунта и библиотеке: нет привязки — none;
// образа нет в библиотеке — missing; снимка, по которому образ создан, больше нет у референса
// или у референса есть снимок, которого не было при создании (Binding.Seen), — stale; иначе
// ready. Имя образа берётся из библиотеки: его могли переименовать на сайте.
func Statuses(bindings []Binding, library mediaapi.SavedLookLibrary, references []Reference) Report {
	names := map[string]string{}
	for _, look := range library.Looks {
		names[look.ID] = look.Name
	}
	report := Report{Account: library.Account, Count: len(library.Looks), States: []State{}, Looks: make([]AccountLook, len(library.Looks))}
	for index, look := range library.Looks {
		report.Looks[index] = AccountLook{ID: look.ID, Name: look.Name, Owners: []Owner{}}
	}
	for _, reference := range references {
		state := State{Reference: reference.ID, Status: StatusNone, Matches: []string{}}
		index := slices.IndexFunc(bindings, func(item Binding) bool {
			return item.Account == library.Account && item.Reference == reference.ID
		})
		if index >= 0 {
			binding := bindings[index]
			state.Look, state.Name = binding.Look, binding.Name
			name, present := names[binding.Look]
			switch {
			case !present:
				state.Status = StatusMissing
			case binding.changed(reference.Images):
				state.Status, state.Name = StatusStale, name
			default:
				state.Status, state.Name = StatusReady, name
			}
		}
		report.States = append(report.States, state)
	}
	return report
}

// Annotate дописывает в отчёт проекта project владельцев образов и подходящие референсам образы
// по происхождениям known. Образ подходит референсу, если известен по нему самому или по любому
// референсу с общим снимком: один герой в разных клипах обычно делит главный снимок. heroes —
// имена референсов других проектов (project, reference → имя); "" — подписать ID.
func Annotate(report *Report, known []Origin, project string, references []Reference, heroes func(project, reference string) string) {
	project = ProjectKey(project)
	names := map[string]string{}
	for _, reference := range references {
		names[reference.ID] = reference.Name
	}
	byLook := map[string][]Origin{}
	for _, origin := range known {
		byLook[origin.Look] = append(byLook[origin.Look], origin)
	}
	for index, look := range report.Looks {
		owners := []Owner{}
		for _, origin := range byLook[look.ID] {
			owner := Owner{Current: origin.Project == project}
			if owner.Current {
				owner.Hero = names[origin.Reference]
			} else {
				owner.Clip = filepath.Base(origin.Project)
				owner.Hero = heroes(origin.Project, origin.Reference)
			}
			if owner.Hero == "" {
				owner.Hero = origin.Reference
			}
			if !slices.Contains(owners, owner) {
				owners = append(owners, owner)
			}
		}
		report.Looks[index].Owners = owners
	}
	for index, state := range report.States {
		reference := references[slices.IndexFunc(references, func(item Reference) bool { return item.ID == state.Reference })]
		for _, look := range report.Looks {
			if slices.ContainsFunc(byLook[look.ID], func(origin Origin) bool {
				return origin.Project == project && origin.Reference == reference.ID ||
					slices.ContainsFunc(origin.Images, func(sha string) bool { return slices.Contains(reference.Images, sha) })
			}) {
				report.States[index].Matches = append(report.States[index].Matches, look.ID)
			}
		}
	}
}

// Foreign — образ известен приложению только по другим героям: владельцы есть, а референсу он не
// подходит. Привязка такого образа требует отдельного подтверждения.
func (r Report) Foreign(reference, look string) bool {
	index := slices.IndexFunc(r.Looks, func(item AccountLook) bool { return item.ID == look })
	if index < 0 || len(r.Looks[index].Owners) == 0 {
		return false
	}
	state := slices.IndexFunc(r.States, func(item State) bool { return item.Reference == reference })
	return state < 0 || !slices.Contains(r.States[state].Matches, look)
}

// otherHeroes — имена референсов других проектов по их описям; опись читается один раз на
// проект, недоступная опись (папку перенесли или удалили) даёт "".
func otherHeroes() func(project, reference string) string {
	cache := map[string]map[string]string{}
	return func(project, reference string) string {
		names, ok := cache[project]
		if !ok {
			names = map[string]string{}
			if references, err := References(project); err == nil {
				for _, item := range references {
					names[item.ID] = item.Name
				}
			}
			cache[project] = names
		}
		return names[reference]
	}
}

// Report — статусы образов референсов проекта по уже полученной библиотеке аккаунта, с
// владельцами образов и подходящими референсам образами.
func (s Store) Report(provider, project string, library mediaapi.SavedLookLibrary, references []Reference) (Report, error) {
	bindings, err := s.Bindings(provider, library.Account, project)
	if err != nil {
		return Report{}, err
	}
	known, err := s.Known(provider, library.Account)
	if err != nil {
		return Report{}, err
	}
	report := Statuses(bindings, library, references)
	Annotate(&report, known, project, references, otherHeroes())
	return report, nil
}

// Check — статусы образов референсов проекта по библиотеке аккаунта, полученной по правилу policy
// (см. Policy). Статусы считаются локально, поэтому по свежей библиотеке из памяти новые снимки
// референсов сразу дают «устарел» без запроса. Info говорит, когда библиотека получена у провайдера
// и не показаны ли прежние данные из-за сбоя. Ошибка — статусы неизвестны (нет входа, сбой сервиса
// без прежней библиотеки, повреждённый файл).
func (s Store) Check(ctx context.Context, looks mediaapi.SavedLooks, provider, project string, timeout time.Duration, policy Policy) (Report, Info, error) {
	references, err := References(project)
	if err != nil {
		return Report{}, Info{}, err
	}
	library, info, err := s.Library(ctx, looks, provider, timeout, policy)
	if err != nil {
		return Report{}, Info{}, err
	}
	report, err := s.Report(provider, project, library, references)
	return report, info, err
}
