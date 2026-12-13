package projectgit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/process"
	"songframe/internal/projectfs"
	"songframe/internal/referenceimage"
	"songframe/internal/scenarioapply"
)

// castRestoreDocument задаёт синтетический кастинг: историческая внешность и порядок
// изображений должны вернуться без подмены описанием из нынешней описи.
func castRestoreDocument(appearance string, images ...string) string {
	quoted := make([]string, len(images))
	for index, image := range images {
		quoted[index] = fmt.Sprintf("%q", image)
	}
	return fmt.Sprintf(`{"schema_version":1,"custom":"заметка","entities":[{"id":"world","kind":"world","name":"Мир","short_name":"Мир","role":"Обстановка","appearance":"Рассвет","images":[],"initial_state":{}},{"id":"beacon","kind":"prop","name":"Маяк","short_name":"Маяк","role":"Ориентир","appearance":%q,"images":[%s],"initial_state":{},"custom":null}],"properties":{"world":[],"prop":[]}}`, appearance, strings.Join(quoted, ","))
}

// castRestoreCase сохраняет точку A и оставляет несохранённую версию B. Отсутствующая
// папка props проверяет добавление изображения и каталога одним журналом.
func castRestoreCase(t *testing.T, historicalImage string) (string, string, Restorer) {
	t.Helper()
	project := repo(t)
	write(t, project, "plan/cast.json", castRestoreDocument("Историческое описание", "props/old.png", "heroes/shared.png"))
	write(t, project, "source/props/old.png", historicalImage)
	write(t, project, "source/heroes/shared.png", "Историческое общее изображение")
	write(t, project, "source/manifest.json", `{"schema_version":1,"kinds":[{"id":"prop","label":"Предметы из точки","dir":"props","custom":null}],"references":[{"id":"beacon","kind":"prop","name":"Маяк из точки","short_name":"Маяк","description":"Историческое описание","custom":"историческая заметка","files":[{"path":"props/old.png","view":"side","note":"Вид слева","sha256":"старый отпечаток","bytes":1,"prompt":"props/missing.prompt.txt","custom":"исторический описатель"},{"path":"heroes/shared.png","view":"full","note":"Существующий"}]}],"custom":"опись"}`)
	git(t, project, "add", "-A")
	git(t, project, "commit", "-qm", "Кастинг до правки")
	point := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
	write(t, project, "plan/cast.json", castRestoreDocument("Нынешнее описание", "heroes/current.png"))
	write(t, project, "source/manifest.json", `{"schema_version":1,"kinds":[{"id":"prop","label":"Нынешние предметы","dir":"props","custom":"нынешний тип"}],"references":[{"id":"beacon","kind":"prop","name":"Нынешний маяк","description":"Нынешнее описание","custom":"нынешняя заметка","files":[{"path":"heroes/current.png","custom":9}]}],"custom":"опись","cover":{"path":"cover.png"}}`)
	write(t, project, "source/heroes/current.png", "Новое изображение")
	write(t, project, "source/heroes/shared.png", "Существующие новые байты сохраняются")
	write(t, project, "plan/scenes.json", `{"references":{"beacon":{"name":"Маяк","path":"source/heroes/current.png"}},"scenes":[{"id":"M01","action":"Нынешняя постановка"}],"custom":"сценарий"}`)
	write(t, project, "plan/production-status.json", `{"shots":{},"custom":"приёмка"}`)
	write(t, project, "assets/shots/M01/original.mp4", "Платный оригинал")
	if err := os.RemoveAll(filepath.Join(project, "source", "props")); err != nil {
		t.Fatal(err)
	}
	return project, point, Restorer{Journal: scenarioapply.NewStore(t.TempDir())}
}

// castRestoreTree читает пользовательское дерево без внутренней базы Git; историю
// отдельно проверяет HEAD, чтобы отказ подготовки не создавал автоматическую точку.
func castRestoreTree(t *testing.T, project string) map[string][]byte {
	t.Helper()
	result := map[string][]byte{}
	err := filepath.WalkDir(project, func(name string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(name)
		relative, _ := filepath.Rel(project, name)
		result[filepath.ToSlash(relative)] = data
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// assertCastRestoreRefused проверяет полный отказ: ни дерево, ни история, ни наличие
// отсутствующего каталога не меняются; подготовленный журнал также не остаётся.
func assertCastRestoreRefused(t *testing.T, project, point string, restorer Restorer) {
	t.Helper()
	before := castRestoreTree(t, project)
	head := git(t, project, "rev-parse", "HEAD")
	if _, err := restorer.Restore(context.Background(), project, point, SectionCast); err == nil {
		t.Fatal("ожидался полный отказ возврата")
	}
	if !reflect.DeepEqual(before, castRestoreTree(t, project)) || head != git(t, project, "rev-parse", "HEAD") {
		t.Fatal("отказ подготовки изменил файлы или историю")
	}
	if _, err := os.Stat(filepath.Join(project, "source", "props")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("отказ создал каталог изображения: %v", err)
	}
	if restorer.Journal.Pending(project) {
		t.Fatal("отказ подготовки оставил незавершённую публикацию")
	}
}

// TestCastRestorePublishesCanonical возвращает исторический текст и выбор, сохраняя
// нынешнюю опись медиа, постановку, существующие изображения и платные оригиналы.
func TestCastRestorePublishesCanonical(t *testing.T) {
	project, point, restorer := castRestoreCase(t, "Историческое изображение")
	before := castRestoreTree(t, project)
	result, err := restorer.Restore(context.Background(), project, point, SectionCast)
	if err != nil {
		t.Fatal(err)
	}
	value := cast.Read(project)
	if value.Missing || value.Damaged {
		t.Fatal("кастинг не читается после возврата")
	}
	entities, _ := dynvalue.AsArray(dynvalue.Get(value.Value, "entities"))
	if dynvalue.Get(entities[1], "appearance") != "Историческое описание" ||
		dynvalue.Stringify(dynvalue.Get(entities[1], "images")) != `["props/old.png","heroes/shared.png"]` {
		t.Fatal("историческое описание или порядок изображений не вернулись")
	}
	if dynvalue.Get(value.Value, "custom") != "заметка" || dynvalue.Get(entities[1], "custom") != nil {
		t.Fatal("дополнительные поля кастинга потеряны")
	}
	manifest, _ := dynvalue.ReadJSONFile(filepath.Join(project, "source", "manifest.json"))
	refs, _ := dynvalue.AsArray(dynvalue.Get(manifest, "references"))
	files, _ := dynvalue.AsArray(dynvalue.Get(refs[0], "files"))
	if dynvalue.Get(refs[0], "description") != "Историческое описание" ||
		len(files) != 2 || dynvalue.Stringify(files[0]) != `{"path":"heroes/current.png","custom":9}` ||
		dynvalue.GetPath(manifest, "cover", "path") != "cover.png" || dynvalue.Get(manifest, "custom") != "опись" {
		t.Fatal("опись не сохранила нынешние медиа и заметки вместе с возвращённым описанием")
	}
	sum := sha256.Sum256([]byte("Историческое изображение"))
	if dynvalue.Get(files[1], "path") != "props/old.png" || dynvalue.Get(files[1], "view") != "side" || dynvalue.Get(files[1], "note") != "Вид слева" ||
		dynvalue.Get(files[1], "custom") != "исторический описатель" || dynvalue.Get(files[1], "prompt") != dynvalue.Undefined ||
		dynvalue.Get(files[1], "sha256") != hex.EncodeToString(sum[:]) || dynvalue.Get(files[1], "bytes") != float64(len([]byte("Историческое изображение"))) ||
		dynvalue.Get(refs[0], "name") != "Нынешний маяк" || dynvalue.Get(refs[0], "custom") != "нынешняя заметка" {
		t.Fatal("восстановленный файл не зарегистрирован с историческими подписями и фактическими метаданными")
	}
	scenes, _ := dynvalue.ReadJSONFile(filepath.Join(project, "plan", "scenes.json"))
	if dynvalue.GetPath(scenes, "references", "beacon", "path") != "source/props/old.png" ||
		dynvalue.Stringify(dynvalue.Get(scenes, "scenes")) != `[{"id":"M01","action":"Нынешняя постановка"}]` || dynvalue.Get(scenes, "custom") != "сценарий" {
		t.Fatal("карта references не согласована или изменилась постановка")
	}
	for _, name := range []string{"source/heroes/shared.png", "source/heroes/current.png", "plan/production-status.json", "assets/shots/M01/original.mp4"} {
		if !bytes.Equal(before[name], []byte(read(t, project, name))) {
			t.Fatalf("возврат изменил защищённый файл %s", name)
		}
	}
	if read(t, project, "source/props/old.png") != "Историческое изображение" {
		t.Fatal("отсутствующее изображение не возвращено")
	}
	if result.Status.ChangedFiles == 0 || !strings.HasPrefix(strings.TrimSpace(git(t, project, "log", "-1", "--format=%s")), "Автоматическая точка перед") {
		t.Fatal("возврат не оставил несохранённый результат и автоматическую точку")
	}
	if got := git(t, project, "show", "HEAD:plan/cast.json"); !strings.Contains(got, "Нынешнее описание") {
		t.Fatal("автоматическая точка не сохранила состояние перед возвратом")
	}
	automatic := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
	if _, err := restorer.Restore(context.Background(), project, automatic, SectionCast); err != nil {
		t.Fatal(err)
	}
	returned := cast.Read(project)
	returnedEntities, _ := dynvalue.AsArray(dynvalue.Get(returned.Value, "entities"))
	if returned.Damaged || len(returnedEntities) != 2 || dynvalue.Get(returnedEntities[1], "appearance") != "Нынешнее описание" {
		t.Fatal("автоматическая точка не позволяет вернуть общее описание прежнего состояния")
	}
}

// TestCastRestoreEmptyDescription не восстанавливает прежний непустой текст вместо
// намеренно пустой исторической внешности; описание мира не зависит от описи референсов.
func TestCastRestoreEmptyDescription(t *testing.T) {
	project, _, restorer := castRestoreCase(t, "Изображение")
	write(t, project, "plan/cast.json", castRestoreDocument("", "heroes/shared.png"))
	git(t, project, "add", "-A")
	git(t, project, "commit", "-qm", "Пустое общее описание")
	point := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
	write(t, project, "plan/cast.json", castRestoreDocument("Нынешнее описание", "heroes/current.png"))
	if _, err := restorer.Restore(context.Background(), project, point, SectionCast); err != nil {
		t.Fatal(err)
	}
	value := cast.Read(project)
	entities, _ := dynvalue.AsArray(dynvalue.Get(value.Value, "entities"))
	if value.Damaged || len(entities) != 2 || dynvalue.Get(entities[1], "appearance") != "" || dynvalue.Get(entities[0], "appearance") != "Рассвет" {
		t.Fatal("пустое общее описание или описание мира не возвращены")
	}
}

// TestCastRestorePreservesExistingPointer не заменяет существующий файл даже локальным
// объектом LFS: неполный рабочий файл требует отдельного решения пользователя.
func TestCastRestorePreservesExistingPointer(t *testing.T) {
	project, point, restorer := castRestoreCase(t, "Изображение")
	write(t, project, "source/heroes/shared.png", "version https://git-lfs.github.com/spec/v1\noid sha256:"+strings.Repeat("a", 64)+"\nsize 12\n")
	original := localLFSObject
	t.Cleanup(func() { localLFSObject = original })
	localLFSObject = func(context.Context, string, string) (string, error) {
		t.Fatal("существующий файл не требует поиска замены")
		return "", os.ErrNotExist
	}
	assertCastRestoreRefused(t, project, point, restorer)
}

// TestCastRestoreMissingCast очищает только производную карту, если исторического
// кастинга не было. Опись и список нынешних планов сохраняются.
func TestCastRestoreMissingCast(t *testing.T) {
	project := repo(t)
	point := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
	write(t, project, "plan/cast.json", castRestoreDocument("Описание"))
	write(t, project, "source/manifest.json", `{"schema_version":1,"references":[],"custom":"сохранить"}`)
	write(t, project, "plan/scenes.json", `{"references":{"beacon":{"path":"source/props/old.png"}},"scenes":[{"id":"M09","action":"Сохранить"}],"custom":null}`)
	manifest := read(t, project, "source/manifest.json")
	restorer := Restorer{Journal: scenarioapply.NewStore(t.TempDir())}
	if _, err := restorer.Restore(context.Background(), project, point, SectionCast); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(project, "plan", "cast.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("кастинг не удалён: %v", err)
	}
	if manifest != read(t, project, "source/manifest.json") {
		t.Fatal("исходники изменились при удалении кастинга")
	}
	scenes, _ := dynvalue.ReadJSONFile(filepath.Join(project, "plan", "scenes.json"))
	if dynvalue.Stringify(dynvalue.Get(scenes, "references")) != `{}` ||
		dynvalue.Stringify(dynvalue.Get(scenes, "scenes")) != `[{"id":"M09","action":"Сохранить"}]` {
		t.Fatal("при удалении кастинга изменён список планов или сохранена старая карта")
	}
}

// TestCastRestoreRejectsInvalidHistory проверяет невалидный JSON и непригодную
// структуру до автоточки: повреждение не переносится в нынешний проект.
func TestCastRestoreRejectsInvalidHistory(t *testing.T) {
	for _, invalid := range []string{`{"entities":`, `{"schema_version":1,"entities":[null],"properties":{}}`} {
		t.Run(invalid, func(t *testing.T) {
			project, _, restorer := castRestoreCase(t, "Изображение")
			current := read(t, project, "plan/cast.json")
			write(t, project, "plan/cast.json", invalid)
			git(t, project, "add", "-A")
			git(t, project, "commit", "-qm", "Повреждённая точка")
			point := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
			write(t, project, "plan/cast.json", current)
			assertCastRestoreRefused(t, project, point, restorer)
		})
	}
}

// TestCastRestoreRequiresLocalImage отказывает, если выбранного исторического
// изображения нет в локальной точке: история не подменяется нынешними исходниками.
func TestCastRestoreRequiresLocalImage(t *testing.T) {
	project, _, restorer := castRestoreCase(t, "Изображение")
	write(t, project, "plan/cast.json", castRestoreDocument("Историческое описание", "props/absent.png"))
	git(t, project, "add", "-A")
	git(t, project, "commit", "-qm", "Точка с отсутствующим изображением")
	point := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
	write(t, project, "plan/cast.json", castRestoreDocument("Нынешнее описание", "heroes/current.png"))
	assertCastRestoreRefused(t, project, point, restorer)
}

// TestCastRestoreLocalLFS подставляет только поиск локального объекта: настоящий Git
// хранит текстовый указатель без LFS-фильтра, сетевые и медиа-инструменты не запускаются.
func TestCastRestoreLocalLFS(t *testing.T) {
	content := []byte("Локальные байты изображения")
	sum := sha256.Sum256(content)
	oid := hex.EncodeToString(sum[:])
	pointer := fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%s\nsize %d\n", oid, len(content))
	for _, mode := range []string{"локальный объект", "нет объекта", "повреждённый объект"} {
		t.Run(mode, func(t *testing.T) {
			project, point, restorer := castRestoreCase(t, pointer)
			original := localLFSObject
			t.Cleanup(func() { localLFSObject = original })
			calls := 0
			localLFSObject = func(_ context.Context, _, requested string) (string, error) {
				calls++
				if requested != oid {
					t.Fatal("поиск другого объекта")
				}
				if mode == "нет объекта" {
					return "", os.ErrNotExist
				}
				name := filepath.Join(t.TempDir(), "object")
				data := append([]byte(nil), content...)
				if mode == "повреждённый объект" {
					data[0] ^= 1
				}
				if err := os.WriteFile(name, data, 0o600); err != nil {
					t.Fatal(err)
				}
				return name, nil
			}
			if mode == "локальный объект" {
				if _, err := restorer.Restore(context.Background(), project, point, SectionCast); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(content, []byte(read(t, project, "source/props/old.png"))) {
					t.Fatal("в проект попал указатель вместо локального содержимого")
				}
			} else {
				assertCastRestoreRefused(t, project, point, restorer)
			}
			if calls != 1 {
				t.Fatalf("число локальных поисков: %d", calls)
			}
		})
	}
}

// TestCastRestoreRegistersRemovedReference дописывает удалённый референс и его тип,
// сохраняя нынешние строки и исторические дополнительные поля. Существующее изображение,
// намеренно исключённое из описи, не регистрируется повторно вместе с восстановленным.
func TestCastRestoreRegistersRemovedReference(t *testing.T) {
	project, point, restorer := castRestoreCase(t, "Историческое изображение")
	write(t, project, "source/manifest.json", `{"schema_version":1,"kinds":[{"id":"character","label":"Герои","dir":"heroes","custom":"нынешний тип"}],"references":[{"id":"other","kind":"character","name":"Другой","description":"Сохранить","files":[{"path":"heroes/current.png","custom":9}],"custom":"нынешний референс"}]}`)
	if _, err := restorer.Restore(context.Background(), project, point, SectionCast); err != nil {
		t.Fatal(err)
	}
	manifest, _ := dynvalue.ReadJSONFile(filepath.Join(project, "source", "manifest.json"))
	refs, _ := dynvalue.AsArray(dynvalue.Get(manifest, "references"))
	kinds, _ := dynvalue.AsArray(dynvalue.Get(manifest, "kinds"))
	if len(refs) != 2 || dynvalue.Get(refs[0], "id") != "other" || dynvalue.Get(refs[0], "custom") != "нынешний референс" ||
		dynvalue.Get(refs[1], "id") != "beacon" || dynvalue.Get(refs[1], "name") != "Маяк из точки" || dynvalue.Get(refs[1], "custom") != "историческая заметка" ||
		dynvalue.Get(refs[1], "description") != "Историческое описание" {
		t.Fatal("удалённый референс не добавлен после нынешних или потеряны его исторические поля")
	}
	files, _ := dynvalue.AsArray(dynvalue.Get(refs[1], "files"))
	if len(files) != 1 || dynvalue.Get(files[0], "path") != "props/old.png" {
		t.Fatal("к восстановленному изображению самовольно добавлены существующие выбранные файлы")
	}
	if len(kinds) != 2 || dynvalue.Get(kinds[0], "custom") != "нынешний тип" ||
		dynvalue.Get(kinds[1], "id") != "prop" || dynvalue.Get(kinds[1], "label") != "Предметы из точки" || dynvalue.Get(kinds[1], "custom") != nil {
		t.Fatal("тип восстановленного референса потерял подпись или изменил нынешний тип")
	}
}

// TestCastRestoreUpdatesListedMissing меняет фактические метаданные отсутствовавшего
// файла на его прежнем месте: нынешние неизвестные поля и остальные строки не теряются.
func TestCastRestoreUpdatesListedMissing(t *testing.T) {
	project, point, restorer := castRestoreCase(t, "Историческое изображение")
	write(t, project, "source/manifest.json", `{"schema_version":1,"kinds":[{"id":"prop","label":"Предметы","dir":"props"}],"references":[{"id":"beacon","kind":"prop","name":"Нынешний маяк","description":"Нынешнее описание","files":[{"path":"heroes/current.png","custom":1},{"path":"props/old.png","sha256":"неверный нынешний отпечаток","bytes":999,"view":"top","note":"Нынешняя подпись","custom":"сохранить нынешнее"},{"path":"heroes/shared.png","custom":3}]}]}`)
	if _, err := restorer.Restore(context.Background(), project, point, SectionCast); err != nil {
		t.Fatal(err)
	}
	manifest, _ := dynvalue.ReadJSONFile(filepath.Join(project, "source", "manifest.json"))
	refs, _ := dynvalue.AsArray(dynvalue.Get(manifest, "references"))
	files, _ := dynvalue.AsArray(dynvalue.Get(refs[0], "files"))
	sum := sha256.Sum256([]byte("Историческое изображение"))
	if len(files) != 3 || dynvalue.Stringify(files[0]) != `{"path":"heroes/current.png","custom":1}` ||
		dynvalue.Stringify(files[2]) != `{"path":"heroes/shared.png","custom":3}` ||
		dynvalue.Get(files[1], "sha256") != hex.EncodeToString(sum[:]) || dynvalue.Get(files[1], "bytes") != float64(len([]byte("Историческое изображение"))) ||
		dynvalue.Get(files[1], "view") != "side" || dynvalue.Get(files[1], "note") != "Вид слева" || dynvalue.Get(files[1], "custom") != "сохранить нынешнее" {
		t.Fatal("описатель восстановленного файла не обновлён на прежнем месте или потеряны нынешние поля")
	}
}

// TestCastRestoreFallsBackToAttachmentDefaults добавляет референс из исторической
// сущности, если опись точки не содержит его подписей: первый вид full, заметка пустая.
func TestCastRestoreFallsBackToAttachmentDefaults(t *testing.T) {
	project, _, restorer := castRestoreCase(t, "Изображение")
	write(t, project, "plan/cast.json", castRestoreDocument("Описание без референса", "props/old.png"))
	write(t, project, "source/props/old.png", "Историческое изображение")
	write(t, project, "source/manifest.json", `{"schema_version":1,"references":[]}`)
	git(t, project, "add", "-A")
	git(t, project, "commit", "-qm", "Кастинг без описателя изображения")
	point := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
	write(t, project, "plan/cast.json", castRestoreDocument("Нынешнее описание", "heroes/current.png"))
	if err := os.RemoveAll(filepath.Join(project, "source", "props")); err != nil {
		t.Fatal(err)
	}
	if _, err := restorer.Restore(context.Background(), project, point, SectionCast); err != nil {
		t.Fatal(err)
	}
	manifest, _ := dynvalue.ReadJSONFile(filepath.Join(project, "source", "manifest.json"))
	refs, _ := dynvalue.AsArray(dynvalue.Get(manifest, "references"))
	if len(refs) != 1 || dynvalue.Get(refs[0], "name") != "Маяк" || dynvalue.Get(refs[0], "description") != "Описание без референса" {
		t.Fatal("референс не создан по исторической сущности")
	}
	files, _ := dynvalue.AsArray(dynvalue.Get(refs[0], "files"))
	if len(files) != 1 || dynvalue.Get(files[0], "view") != "full" || dynvalue.Get(files[0], "note") != "" || dynvalue.Get(files[0], "prompt") != dynvalue.Undefined {
		t.Fatal("не применены обычные значения первого добавленного изображения")
	}
}

// TestCastRestoreReferencePrompts проверяет обе привязки промпта общим правилом:
// новый референс не получает отсутствующий или небезопасный путь, а нынешний не меняется.
func TestCastRestoreReferencePrompts(t *testing.T) {
	for _, mode := range []string{"отсутствующий", "существующий", "выход за source", "абсолютный", "ссылка", "нынешний референс"} {
		t.Run(mode, func(t *testing.T) {
			project := t.TempDir()
			write(t, project, "source/props/restored.png", "Изображение")
			outside := filepath.Join(t.TempDir(), "outside.prompt.txt")
			if err := os.WriteFile(outside, []byte("Внешний промпт"), 0o600); err != nil {
				t.Fatal(err)
			}
			prompt := "props/common.prompt.txt"
			var expected any
			switch mode {
			case "существующий":
				write(t, project, "source/"+prompt, "Нынешний полный промпт")
				expected = prompt
			case "выход за source":
				write(t, project, "outside.prompt.txt", "Промпт вне source")
				prompt = "../outside.prompt.txt"
			case "абсолютный":
				prompt = outside
			case "ссылка":
				if err := os.Symlink(outside, filepath.Join(project, "source", "props", "common.prompt.txt")); err != nil {
					t.Fatal(err)
				}
			case "нынешний референс":
				expected = "props/current-missing.prompt.txt"
			}
			historical, err := dynvalue.Parse([]byte(fmt.Sprintf(`{"schema_version":1,"references":[{"id":"beacon","kind":"prop","name":"Маяк","description":"Описание","prompt":%q,"files":[{"path":"props/restored.png","view":"full","note":"Вид","prompt":%q}]}]}`, prompt, prompt)))
			if err != nil {
				t.Fatal(err)
			}
			currentText := `{"schema_version":1,"references":[]}`
			if mode == "нынешний референс" {
				currentText = `{"schema_version":1,"references":[{"id":"beacon","kind":"prop","name":"Нынешний маяк","description":"Нынешний текст","prompt":"props/current-missing.prompt.txt","files":[]}]}`
			}
			current, err := dynvalue.Parse([]byte(currentText))
			if err != nil {
				t.Fatal(err)
			}
			document, err := dynvalue.Parse([]byte(castRestoreDocument("Описание", "props/restored.png")))
			if err != nil {
				t.Fatal(err)
			}
			before := dynvalue.Stringify(current)
			beforeHistorical := dynvalue.Stringify(historical)
			manifest, err := referenceimage.PlanRestoredImages(project, current, historical, document, []referenceimage.RestoredImage{{Path: "props/restored.png", File: filepath.Join(project, "source", "props", "restored.png")}})
			if err != nil {
				t.Fatal(err)
			}
			refs, _ := dynvalue.AsArray(manifest.Value("references"))
			if len(refs) != 1 || dynvalue.Get(refs[0], "prompt") != expected {
				t.Fatal("новая привязка общего промпта не проверена или изменён нынешний референс")
			}
			files, _ := dynvalue.AsArray(dynvalue.Get(refs[0], "files"))
			fileExpected := any(dynvalue.Undefined)
			if mode == "существующий" {
				fileExpected = prompt
			}
			if len(files) != 1 || dynvalue.Get(files[0], "prompt") != fileExpected {
				t.Fatal("привязка промпта изображения не следует общему правилу")
			}
			if before != dynvalue.Stringify(current) || beforeHistorical != dynvalue.Stringify(historical) {
				t.Fatal("планирование изменило входную опись")
			}
		})
	}
}

// TestCastRestoreRejectsConcurrentPublication проверяет короткую границу подготовки:
// чужая согласованная публикация свободно проходит между захватом снимка и возвратом,
// после чего старый снимок отказывает до автоточки и сохраняет именно чужое дерево.
func TestCastRestoreRejectsConcurrentPublication(t *testing.T) {
	project, point, restorer := castRestoreCase(t, "Историческое изображение")
	head := git(t, project, "rev-parse", "HEAD")
	original := beforeCastRestorePublish
	t.Cleanup(func() { beforeCastRestorePublish = original })
	var checkGit func(...string)
	var published map[string][]byte
	beforeCastRestorePublish = func(root string) error {
		if published != nil {
			t.Fatal("возврат повторил подготовку после чужой публикации")
		}
		completed := make(chan error, 1)
		go func() {
			lock := projectfs.LockProject(root)
			defer lock.Unlock()
			mu.Lock()
			defer mu.Unlock()
			manifest, err := scenarioapply.ReadFile(root, "source/manifest.json")
			if err != nil {
				completed <- err
				return
			}
			manifest = bytes.ReplaceAll(manifest, []byte("Нынешнее описание"), []byte("Чужая новая внешность"))
			err = restorer.Journal.PublishLocked(root, []scenarioapply.Change{
				{Path: "source/manifest.json", Next: manifest},
				{Path: "source/heroes/shared.png", Next: []byte("Чужое опубликованное изображение")},
			})
			lock.Changed()
			completed <- err
		}()
		select {
		case err := <-completed:
			if err != nil {
				return err
			}
			published = castRestoreTree(t, root)
			checkGit = trackGit(t)
			return nil
		case <-time.After(2 * time.Second):
			// Возвращаемся из hook, чтобы ошибочная реализация освободила удержанный
			// замок и завершила писателя; тест не оставляет зависшую горутину.
			t.Cleanup(func() {
				select {
				case <-completed:
				case <-time.After(2 * time.Second):
					t.Error("чужая публикация осталась заблокированной")
				}
			})
			return errors.New("чужая публикация заблокирована подготовкой возврата")
		}
	}
	result, err := restorer.Restore(context.Background(), project, point, SectionCast)
	if published == nil || !errors.Is(err, projectfs.ErrSnapshotChanged) ||
		err.Error() != projectfs.ErrSnapshotChanged.Error() || strings.TrimSpace(err.Error()) == "" {
		t.Fatalf("ожидался отказ старого снимка после свободной чужой публикации: %v", err)
	}
	checkGit()
	if !reflect.DeepEqual(result, RestoreResult{}) {
		t.Fatal("при смене снимка возврат сообщил результат публикации")
	}
	if !reflect.DeepEqual(published, castRestoreTree(t, project)) || head != git(t, project, "rev-parse", "HEAD") {
		t.Fatal("возврат затёр чужую публикацию или создал автоточку после устаревания снимка")
	}
	if _, err := os.Stat(filepath.Join(project, "source", "props")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("отказ устаревшего снимка создал каталог исторического изображения")
	}
	if restorer.Journal.Pending(project) {
		t.Fatal("отказ устаревшего снимка оставил журнал")
	}
}

// TestCastRestoreLocalReadsDisableLazyFetch подставляет только исполнитель процессов:
// чтение JSON, дерева, потока изображения и адреса LFS обязано запрещать lazy-fetch,
// даже если окружение приложения явно разрешало его. Настоящий remote не создаётся.
func TestCastRestoreLocalReadsDisableLazyFetch(t *testing.T) {
	t.Setenv("GIT_NO_LAZY_FETCH", "0")
	t.Setenv("SONGFRAME_CAST_TEST_ENV", "наследуется")
	original := gitProcess
	t.Cleanup(func() { gitProcess = original })
	seen := map[string]bool{}
	image := []byte("Полные локальные байты изображения")
	gitProcess = func(_ context.Context, command process.Command) (process.Result, error) {
		env := map[string]string{}
		for _, entry := range command.Env {
			key, value, _ := strings.Cut(entry, "=")
			env[key] = value
		}
		if env["GIT_NO_LAZY_FETCH"] != "1" || env["GIT_TERMINAL_PROMPT"] != "0" || env["SONGFRAME_CAST_TEST_ENV"] != "наследуется" {
			t.Fatal("локальное чтение потеряло окружение или разрешило неявную загрузку")
		}
		args := command.Args[2:]
		switch args[0] {
		case "ls-tree":
			seen["дерево"] = true
			return process.Result{Stdout: []byte("100644 blob local\t" + args[len(args)-1] + "\x00")}, nil
		case "show":
			if strings.HasSuffix(args[1], ":plan/cast.json") {
				seen["кастинг"] = true
				return process.Result{Stdout: []byte(castRestoreDocument("Описание"))}, nil
			}
			if strings.HasSuffix(args[1], ":source/manifest.json") {
				seen["опись"] = true
				return process.Result{Stdout: []byte(`{"schema_version":1,"references":[]}`)}, nil
			}
			seen["изображение"] = true
			if command.StdoutLimit != 0 || command.OnOutput == nil {
				t.Fatal("изображение не читается потоком")
			}
			command.OnOutput(image, false)
			return process.Result{}, nil
		case "lfs":
			seen["LFS"] = true
			if len(args) != 3 || args[1] != "contentlocation" {
				t.Fatal("для LFS запрошено не локальное расположение объекта")
			}
			return process.Result{Stdout: []byte(filepath.Join(t.TempDir(), "object"))}, nil
		default:
			t.Fatalf("неожиданная команда локального чтения: %v", args)
			return process.Result{}, errors.New("неожиданная команда")
		}
	}
	project := t.TempDir()
	prepared, err := captureCastRestore(context.Background(), project, "local-point")
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.close()
	if _, err := castPointManifest(context.Background(), project, "local-point"); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "image.png")
	if err := stageCastBlob(context.Background(), project, "local-point", "source/props/object.png", target); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(target); err != nil || !bytes.Equal(got, image) {
		t.Fatal("потоковое чтение изменило локальные байты")
	}
	if _, err := localLFSObject(context.Background(), project, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 5 {
		t.Fatalf("проверены не все локальные чтения: %v", seen)
	}
}
