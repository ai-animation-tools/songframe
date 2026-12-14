package savedlooks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"songframe/internal/mediaapi"
	"songframe/internal/mediatest"
	"songframe/internal/toolrt"
)

// writeManifest — опись проекта с референсами «id → SHA снимков».
func writeManifest(t *testing.T, project string, references map[string][]string) {
	t.Helper()
	ids := make([]string, 0, len(references))
	for id := range references {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	items := []string{}
	for _, id := range ids {
		files := []string{}
		for index, sha := range references[id] {
			files = append(files, `{"path": "heroes/`+id+string(rune('a'+index))+`.png", "sha256": "`+sha+`", "bytes": 1, "view": "front", "note": ""}`)
		}
		items = append(items, `{"id": "`+id+`", "kind": "character", "name": "`+id+`", "short_name": "`+id+`", "description": "", "files": [`+strings.Join(files, ", ")+`], "prompt": null}`)
	}
	text := `{"schema_version": 1, "track": null, "lyrics": null, "idea": null, "cover": null, "references": [` + strings.Join(items, ", ") + `], "updated_at": ""}`
	if err := os.MkdirAll(filepath.Join(project, "source"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "source", "manifest.json"), []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// treeHash — SHA-256 всех файлов папки с путями: проверка, что проект не изменился.
func treeHash(t *testing.T, dir string) string {
	t.Helper()
	hash := sha256.New()
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(dir, path)
		hash.Write([]byte(relative + "\x00"))
		hash.Write(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func TestBindings(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	project := filepath.Join(t.TempDir(), "клип")
	bind := func(account, reference, look string) {
		t.Helper()
		if err := store.Bind("Test", Binding{Account: account, Project: project, Reference: reference, Look: look, Name: look, Images: []string{"a", "a", "b"}}); err != nil {
			t.Fatal(err)
		}
	}
	bind("acc-1", "hero", "look-1")
	bind("acc-2", "hero", "look-9")
	bind("acc-1", "hero", "look-2") // замена прежней привязки того же референса
	bind("acc-1", "cup", "look-3")
	got, err := store.Bindings("test", "acc-1", project+string(filepath.Separator))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Reference != "hero" || got[0].Look != "look-2" || !reflect.DeepEqual(got[0].Images, []string{"a", "b"}) || got[1].Look != "look-3" {
		t.Fatalf("привязки acc-1: %+v", got)
	}
	if other, _ := store.Bindings("test", "acc-2", project); len(other) != 1 || other[0].Look != "look-9" {
		t.Fatalf("привязки acc-2: %+v", other)
	}
	if err := store.Unbind("test", "acc-1", project, "cup"); err != nil {
		t.Fatal(err)
	}
	if err := store.ForgetLook("test", "acc-1", "look-2"); err != nil {
		t.Fatal(err)
	}
	if left, _ := store.Bindings("test", "acc-1", project); len(left) != 0 {
		t.Fatalf("после отвязки: %+v", left)
	}
	if left, _ := store.Bindings("test", "acc-2", project); len(left) != 1 {
		t.Fatalf("чужой аккаунт затронут: %+v", left)
	}
	if err := store.Bind("test", Binding{Account: "acc-1", Project: project, Reference: "hero"}); err == nil {
		t.Fatal("привязка без образа принята")
	}
	path := filepath.Join(store.Dir, "providers", "test", "saved-looks.json")
	if err := os.WriteFile(path, []byte("{"), 0o666); err != nil {
		t.Fatal(err)
	}
	// Повреждённый файл нельзя считать пустой библиотекой и затирать при следующей привязке.
	before := treeHash(t, store.Dir)
	got, err = store.Bindings("test", "acc-1", project)
	if !errors.Is(err, brokenBindings{path}) || len(got) != 0 || !strings.Contains(err.Error(), path) {
		t.Fatalf("ожидался отказ чтения с путём повреждённого файла: %+v %v", got, err)
	}
	if treeHash(t, store.Dir) != before {
		t.Fatal("чтение изменило повреждённый файл привязок")
	}
	err = store.Bind("test", Binding{Account: "acc-1", Project: project, Reference: "hero", Look: "look-4"})
	if !errors.Is(err, brokenBindings{path}) || treeHash(t, store.Dir) != before {
		t.Fatalf("ожидался отказ записи с сохранением повреждённого файла: %v", err)
	}
}

// TestStatuses — статусы по привязкам: создан по части снимков (остальные были при создании),
// устарел после пропажи снимка образа и после добавления нового, не найден, нет образа.
func TestStatuses(t *testing.T) {
	references := []Reference{
		{ID: "hero", Images: []string{"h1", "h2"}},
		{ID: "cup", Images: []string{"c2"}},
		{ID: "gone", Images: []string{"g1"}},
		{ID: "plain", Images: []string{"p1"}},
		{ID: "elsewhere", Images: []string{"e1"}},
		{ID: "grown", Images: []string{"r1", "r2"}},
	}
	bindings := []Binding{
		{Account: "acc", Reference: "hero", Look: "1", Name: "Герой", Images: []string{"h1"}, Seen: []string{"h1", "h2"}},
		{Account: "acc", Reference: "cup", Look: "2", Name: "Чашка", Images: []string{"c1"}},
		{Account: "acc", Reference: "gone", Look: "3", Name: "Ушедший", Images: []string{"g1"}},
		{Account: "other", Reference: "elsewhere", Look: "4", Images: []string{"e1"}},
		{Account: "acc", Reference: "grown", Look: "5", Name: "Подрос", Images: []string{"r1"}, Seen: []string{"r1"}},
	}
	library := mediaapi.SavedLookLibrary{Account: "acc", Looks: []mediaapi.SavedLook{{ID: "1", Name: "Герой (переименован)"}, {ID: "2", Name: "Чашка"}, {ID: "5", Name: "Подрос"}, {ID: "8", Name: "Чужой"}}}
	report := Statuses(bindings, library, references)
	want := []State{
		{Reference: "hero", Status: StatusReady, Look: "1", Name: "Герой (переименован)", Matches: []string{}},
		{Reference: "cup", Status: StatusStale, Look: "2", Name: "Чашка", Matches: []string{}},
		{Reference: "gone", Status: StatusMissing, Look: "3", Name: "Ушедший", Matches: []string{}},
		{Reference: "plain", Status: StatusNone, Matches: []string{}},
		{Reference: "elsewhere", Status: StatusNone, Matches: []string{}},
		{Reference: "grown", Status: StatusStale, Look: "5", Name: "Подрос", Matches: []string{}},
	}
	if !reflect.DeepEqual(report.States, want) || report.Count != 4 || report.Account != "acc" {
		t.Fatalf("статусы %+v", report)
	}
}

// TestCheck — статусы проекта на тестовом провайдере: создан, устарел после добавления и смены снимков,
// не найден после удаления в аккаунте, другой аккаунт; проект при этом не меняется.
func TestCheck(t *testing.T) {
	ctx := context.Background()
	f := newCacheFixture(t)
	service, store, project := f.service, f.store, f.project
	writeManifest(t, project, map[string][]string{"hero": {"h1", "h2"}, "cup": {"c1"}})
	before := treeHash(t, project)

	look, err := service.CreateSavedLook(ctx, mediaapi.SavedLookDraft{Name: "Герой", Kind: mediaapi.LookCharacter, Cover: "h1.png", Extra: []string{"h2.png"}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Bind(mediatest.ID, Binding{Account: mediatest.DefaultAccount, Project: project, Reference: "hero", Look: look.ID, Name: look.Name, Images: []string{"h1", "h2"}, Created: true}); err != nil {
		t.Fatal(err)
	}
	status := func() map[string]string {
		t.Helper()
		report, _, err := store.Check(ctx, service, mediatest.ID, project, 0, Fresh)
		if err != nil {
			t.Fatal(err)
		}
		result := map[string]string{}
		for _, state := range report.States {
			result[state.Reference] = state.Status
		}
		return result
	}
	if got := status(); got["hero"] != StatusReady || got["cup"] != StatusNone {
		t.Fatalf("после создания %v", got)
	}
	if treeHash(t, project) != before {
		t.Fatal("проверка статусов изменила проект")
	}
	writeManifest(t, project, map[string][]string{"hero": {"h1", "h2", "h3"}, "cup": {"c1"}})
	if got := status(); got["hero"] != StatusStale {
		t.Fatalf("после добавления снимка %v", got)
	}
	writeManifest(t, project, map[string][]string{"hero": {"h1", "h3"}, "cup": {"c1"}})
	if got := status(); got["hero"] != StatusStale {
		t.Fatalf("после смены снимка %v", got)
	}
	if err := service.DeleteSavedLook(ctx, look.ID, 0); err != nil {
		t.Fatal(err)
	}
	if got := status(); got["hero"] != StatusMissing {
		t.Fatalf("после удаления в аккаунте %v", got)
	}
	account := toolrt.NewDict()
	account.Set("account", "second")
	if err := service.Configure(account); err != nil {
		t.Fatal(err)
	}
	if got := status(); got["hero"] != StatusNone {
		t.Fatalf("в другом аккаунте %v", got)
	}
	if len(service.Calls("list_looks")) != 5 {
		t.Fatalf("на каждую проверку — один список: %d", len(service.Calls("list_looks")))
	}
	// Даже только что полученный список второго аккаунта не заменяет свежую сверку.
	f.checkListFailure(t, Fresh, "Сервис недоступен.", Report{}, time.Time{})
}

// TestOrigins — происхождение образов в общей библиотеке аккаунта: тот же герой в другом клипе
// (общий снимок) получает образ в подходящие, образ героя другого клипа подписан клипом и
// героем и требует подтверждения, неизвестный приложению образ — без владельцев. «Отвязать»
// происхождение не стирает, удаление образа стирает; привязка из файла без происхождений тоже
// считается происхождением.
func TestOrigins(t *testing.T) {
	root := t.TempDir()
	first, second, garden := filepath.Join(root, "01_klip"), filepath.Join(root, "02_klip"), filepath.Join(root, "ogorod")
	writeManifest(t, first, map[string][]string{"fedor": {"a1", "a2"}, "girl": {"b1"}})
	writeManifest(t, second, map[string][]string{"fedor": {"a1", "a9"}, "mira": {"m1"}})
	writeManifest(t, garden, map[string][]string{"ivan": {"i1"}})
	store := Store{Dir: t.TempDir()}
	bind := func(project, reference, look string, images ...string) {
		t.Helper()
		if err := store.Bind("test", Binding{Account: "acc", Project: project, Reference: reference, Look: look, Name: look, Images: images}); err != nil {
			t.Fatal(err)
		}
	}
	bind(first, "fedor", "L-fedor", "a1", "a2")
	bind(first, "girl", "L-girl", "b1")
	bind(garden, "ivan", "L-ivan", "i1")
	library := mediaapi.SavedLookLibrary{Account: "acc", Looks: []mediaapi.SavedLook{{ID: "L-fedor"}, {ID: "L-girl"}, {ID: "L-ivan"}, {ID: "L-site"}}}
	report := func(project string) Report {
		t.Helper()
		references, err := References(project)
		if err != nil {
			t.Fatal(err)
		}
		result, err := store.Report("test", project, library, references)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	matches := func(r Report, reference string) []string {
		t.Helper()
		return r.States[slices.IndexFunc(r.States, func(item State) bool { return item.Reference == reference })].Matches
	}
	owners := func(r Report, look string) []Owner {
		t.Helper()
		return r.Looks[slices.IndexFunc(r.Looks, func(item AccountLook) bool { return item.ID == look })].Owners
	}

	got := report(second)
	if !reflect.DeepEqual(matches(got, "fedor"), []string{"L-fedor"}) || len(matches(got, "mira")) != 0 {
		t.Fatalf("подходящие во втором клипе: %+v", got.States)
	}
	if !reflect.DeepEqual(owners(got, "L-ivan"), []Owner{{Clip: "ogorod", Hero: "ivan"}}) || len(owners(got, "L-site")) != 0 {
		t.Fatalf("владельцы: %+v", got.Looks)
	}
	if !got.Foreign("fedor", "L-ivan") || !got.Foreign("fedor", "L-girl") || got.Foreign("fedor", "L-fedor") || got.Foreign("fedor", "L-site") {
		t.Fatal("чужим считается только образ другого героя")
	}
	if !reflect.DeepEqual(owners(report(first), "L-girl"), []Owner{{Hero: "girl", Current: true}}) {
		t.Fatalf("владелец в своём клипе: %+v", owners(report(first), "L-girl"))
	}

	if err := store.Unbind("test", "acc", first, "fedor"); err != nil {
		t.Fatal(err)
	}
	if got := report(first); !reflect.DeepEqual(matches(got, "fedor"), []string{"L-fedor"}) || got.States[0].Status != StatusNone {
		t.Fatalf("после «Отвязать»: %+v", got.States)
	}
	if err := store.ForgetLook("test", "acc", "L-fedor"); err != nil {
		t.Fatal(err)
	}
	if got := report(second); len(matches(got, "fedor")) != 0 || len(owners(got, "L-fedor")) != 0 {
		t.Fatalf("после удаления образа: %+v", got)
	}

	path := filepath.Join(store.Dir, "providers", "test", "saved-looks.json")
	legacy := `{"schema_version": 1, "bindings": [{"account": "acc", "project": "` + ProjectKey(garden) + `", "reference": "ivan", "look": "L-old", "name": "", "images": ["i1"], "created": false}]}`
	if err := os.WriteFile(path, []byte(legacy), 0o666); err != nil {
		t.Fatal(err)
	}
	known, err := store.Known("test", "acc")
	if err != nil || len(known) != 1 || known[0].Look != "L-old" {
		t.Fatalf("привязка без происхождений: %+v %v", known, err)
	}
}

// Проект, открытый по символической ссылке, и тот же проект по настоящему пути — одна запись
// привязок: «Исходники» и сборка запроса находят один образ.
func TestProjectKeySymlink(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "clip")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("символические ссылки недоступны:", err)
	}
	store := Store{Dir: t.TempDir()}
	if err := store.Bind("test", Binding{Account: "a", Project: link, Reference: "hero", Look: "7", Name: "Герой"}); err != nil {
		t.Fatal(err)
	}
	bindings, err := store.Bindings("test", "a", real)
	if err != nil || len(bindings) != 1 || bindings[0].Look != "7" {
		t.Fatalf("по настоящему пути: %+v %v", bindings, err)
	}
}
