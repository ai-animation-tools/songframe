package scenarioapply

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/projectfs"
)

// acceptedMaterialFile задаёт байты и права самостоятельно: пустое before означает новый
// файл, пустое next — удаление. Медиа остаются текстовыми маркерами без запуска кодеков.
type acceptedMaterialFile struct {
	name, before, next string
	mode               os.FileMode
}

// acceptedMaterialPublication повторяет три состава публикации: замену комплекта с архивом,
// новую ревизию Recut и ручную замену в рабочем пакете. Порядок соответствует их владельцам:
// сортировка путей комплекта и удаления preview перед original, attempt и workflow.
func acceptedMaterialPublication(t *testing.T, kind string) (string, []Change, map[string]string) {
	t.Helper()
	project := newProject(t)
	kit := "assets/shots/M03/"
	files := []acceptedMaterialFile{}
	switch kind {
	case "replace":
		archive := "assets/replaced/M03/20261211T120000Z/"
		files = []acceptedMaterialFile{
			{"ROADMAP.md", "# До приёмки\r\n", "# После приёмки\r\n", 0o604},
			{archive + "manifest.json", "", "{\"version\":\"old\",\"extra\":null}\n", 0o640},
			{archive + "originals/original.mp4", "", "оплаченный оригинал А\x00", 0o640},
			{archive + "video.mp4", "", "принятый клип А\x00", 0o640},
			{kit + "manifest.json", "{\"version\":\"old\",\"extra\":null}\n", "{\"version\":\"new\",\"extra\":null}\n", 0o604},
			{kit + "obsolete.png", "лишняя прежняя опора", "", 0},
			{kit + "originals/original.mp4", "оплаченный оригинал А\x00", "оплаченный оригинал Б\x00", 0o604},
			{kit + "video.mp4", "принятый клип А\x00", "принятый клип Б\x00", 0o604},
			{"plan/production-status.json", "{\"accepted\":\"old\",\"extra\":null}\n", "{\"accepted\":\"new\",\"extra\":null}\n", 0o604},
			{"plan/storyboard.md", "# Прежний вид\n", "# Новый вид\n", 0o604},
		}
	case "recut":
		sourcePut(t, filepath.Join(project, filepath.FromSlash(kit+"originals/original.mp4")), "неизменный оплаченный оригинал\x00", 0o440)
		files = []acceptedMaterialFile{
			{"ROADMAP.md", "# Прежняя обрезка\n", "# Новая обрезка\n", 0o604},
			{kit + "edits/revision-02/manifest.json", "", "{\"video\":\"video.mp4\",\"extra\":null}\n", 0o604},
			{kit + "edits/revision-02/previous-manifest.json", "", "{\"video\":\"edits/revision-01/video.mp4\",\"extra\":null}\n", 0o640},
			{kit + "edits/revision-02/video.mp4", "", "новая обрезка\x00", 0o604},
			{kit + "manifest.json", "{\"video\":\"edits/revision-01/video.mp4\",\"extra\":null}\n", "{\"video\":\"edits/revision-02/video.mp4\",\"extra\":null}\n", 0o604},
			{"plan/production-status.json", "{\"revision\":1}", "{\"revision\":2}", 0o604},
		}
		sourcePut(t, filepath.Join(project, filepath.FromSlash(kit+"edits/revision-01/video.mp4")), "прежняя обрезка\x00", 0o640)
	case "manual-batches", "manual-awaiting":
		folder := "plan/" + strings.TrimPrefix(kind, "manual-") + "/M03-attempt-01/"
		files = []acceptedMaterialFile{
			{folder + "preview/contact.png", "прежняя сводка", "", 0},
			{folder + "preview/nested/review.json", "{\"review\":\"old\",\"extra\":null}", "", 0},
			{folder + "request-02/original.mp4", "ручное видео А\x00", "ручное видео Б\x00", 0o604},
			{folder + "request-02/attempt.json", "{\"status\":\"downloaded\",\"version\":1,\"extra\":null}\n", "{\"status\":\"downloaded\",\"version\":2,\"extra\":null}\n", 0o604},
			{folder + "workflow.json", "{\"stage\":\"downloaded\",\"question\":\"old\"}", "{\"stage\":\"downloaded\",\"question\":\"new\"}", 0o604},
		}
		sourcePut(t, filepath.Join(project, filepath.FromSlash(folder+"request-02/request.json")), "неизменный запрос с ручным результатом", 0o440)
		sourcePut(t, filepath.Join(project, filepath.FromSlash(folder+"request-01/original.mp4")), "оригинал другой попытки", 0o440)
	default:
		t.Fatalf("неизвестный состав публикации: %s", kind)
	}
	for _, file := range files {
		if file.before != "" {
			sourcePut(t, filepath.Join(project, filepath.FromSlash(file.name)), file.before, 0o640)
		}
	}
	before := sourceTree(t, project)
	expected := sourceTree(t, project)
	stage := t.TempDir()
	// Новые родители создаются как обычные папки с 0777 и umask процесса;
	// независимая проба не привязывает ожидание к правам на конкретной машине.
	probe := filepath.Join(stage, "mode-probe")
	if err := os.Mkdir(probe, 0o777); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(probe)
	if err != nil {
		t.Fatal(err)
	}
	newDirectory := fmt.Sprintf("d %04o", info.Mode().Perm())
	changes := make([]Change, 0, len(files))
	for _, file := range files {
		change := Change{Path: file.name}
		if file.next == "" {
			delete(expected, file.name)
		} else {
			change.SourcePath = filepath.Join(stage, filepath.FromSlash(file.name))
			sourcePut(t, change.SourcePath, file.next, file.mode)
			expected[file.name] = fmt.Sprintf("f %04o %s", file.mode, file.next)
			for parent := path.Dir(file.name); parent != "."; parent = path.Dir(parent) {
				if _, present := before[parent]; !present {
					expected[parent] = newDirectory
				}
			}
		}
		changes = append(changes, change)
	}
	return project, changes, expected
}

// acceptedMaterialKinds ограничивает матрицу составами принятого материала и обеими
// рабочими областями ручной замены; сценарные и исходные публикации сюда не входят.
var acceptedMaterialKinds = []string{"replace", "recut", "manual-batches", "manual-awaiting"}

// TestAcceptedMaterialAllowedTargets проверяет только новые области, включая дробный код
// плана, историю ревизий и защиту служебных proposals от подмены ручным результатом.
func TestAcceptedMaterialAllowedTargets(t *testing.T) {
	for _, name := range []string{
		"assets/shots/M03/originals/original.mp4", "assets/shots/M03.2/edits/revision-02/previous-manifest.json",
		"assets/replaced/M03/20261211T120000Z/originals/original.mp4", "assets/replaced/M03.2/20261211T120000Z/manifest.json",
		"plan/batches/pkg/request-02/attempt.json", "plan/awaiting/pkg/request-02/original.mp4",
		"plan/batches/pkg/preview/nested/review.json", "plan/awaiting/pkg/preview/contact.png",
	} {
		if !AllowedTarget(name) {
			t.Errorf("файл материала запрещён: %s", name)
		}
	}
	for _, name := range []string{
		"assets/shots/other/video.mp4", "assets/shots/M03", "assets/replaced/M03/invalid/video.mp4",
		"assets/replaced/M03/20261211T120000Z", "assets/shots/M03/../M04/video.mp4",
		"assets/shots/M03//video.mp4", `assets\shots\M03\video.mp4`, "/assets/shots/M03/video.mp4",
		"plan/batches/pkg/request-02/request.json", "plan/awaiting/pkg/request-other/original.mp4",
		"plan/batches/pkg/request-02/nested/original.mp4", "plan/batches/pkg/preview",
		"plan/batches/proposals/request-02/original.mp4", "plan/awaiting/proposals/request-02/attempt.json",
		"plan/batches/proposals/preview/contact.png", "plan/awaiting/proposals/preview/nested/review.json",
	} {
		if AllowedTarget(name) {
			t.Errorf("посторонний путь разрешён: %s", name)
		}
	}
}

// TestAcceptedMaterialCommitsBundle сверяет независимое ожидаемое дерево: архив прежнего
// комплекта, новые ревизии и ручные замены публикуются вместе с метаданными, сохраняя исходники.
func TestAcceptedMaterialCommitsBundle(t *testing.T) {
	for _, kind := range acceptedMaterialKinds {
		t.Run(kind, func(t *testing.T) {
			project, changes, expected := acceptedMaterialPublication(t, kind)
			store := newStore(t)
			if err := store.Publish(project, changes); err != nil {
				t.Fatal(err)
			}
			assertSourceTree(t, expected, project)
			if store.Pending(project) {
				t.Fatal("успех оставил журнал")
			}
			if err := projectfs.CheckWrite(project); err != nil {
				t.Fatalf("успех оставил запрет записи: %v", err)
			}
		})
	}
}

// TestAcceptedMaterialSecondStreamFailure проверяет отказ второго переноса после первой
// опубликованной замены; sticky также ломает откат, сохраняя журнал и блокировку до Recover.
func TestAcceptedMaterialSecondStreamFailure(t *testing.T) {
	for _, kind := range acceptedMaterialKinds {
		for _, sticky := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/sticky=%t", kind, sticky), func(t *testing.T) {
				project, changes, _ := acceptedMaterialPublication(t, kind)
				store := newStore(t)
				before := sourceTree(t, project)
				original := copyStream
				t.Cleanup(func() { copyStream = original })
				first := Change{}
				for _, change := range changes {
					if change.SourcePath != "" {
						first = change
						break
					}
				}
				calls := 0
				copyStream = func(target, temporary, source string, mode os.FileMode) error {
					if temporary != "" {
						calls++
						if calls == 2 {
							got, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(first.Path)))
							want, readErr := os.ReadFile(first.SourcePath)
							if err != nil || readErr != nil || string(got) != string(want) {
								t.Fatal("до второго переноса первый файл не опубликован")
							}
						}
						if calls == 2 || sticky && calls > 2 {
							return errors.New("отказ второго переноса материала")
						}
					}
					return original(target, temporary, source, mode)
				}
				if err := store.Publish(project, changes); err == nil || !strings.Contains(err.Error(), "отказ второго переноса материала") {
					t.Fatalf("отказ переноса потерян: %v", err)
				}
				if store.Pending(project) != sticky {
					t.Fatalf("pending=%t, ожидалось %t", store.Pending(project), sticky)
				}
				if sticky {
					if err := projectfs.CheckWrite(project); err == nil {
						t.Fatal("неполный откат не блокирует запись")
					}
				} else {
					assertSourceTree(t, before, project)
				}
				copyStream = original
				// Восстановлению нужны только резервы, staging удаляется до нового Store.
				for _, change := range changes {
					if change.SourcePath != "" {
						if err := os.Remove(change.SourcePath); err != nil {
							t.Fatal(err)
						}
					}
				}
				restarted := NewStore(store.localDir)
				for range 2 {
					if err := restarted.Recover(project); err != nil {
						t.Fatal(err)
					}
					assertSourceTree(t, before, project)
				}
				if restarted.Pending(project) {
					t.Fatal("восстановление оставило журнал")
				}
				if err := projectfs.CheckWrite(project); err != nil {
					t.Fatalf("восстановление не сняло блокировку: %v", err)
				}
			})
		}
	}
}

// TestAcceptedMaterialInterruptedPrefixes моделирует остановку после каждого префикса
// и внутри следующего потока. Новый Store дважды возвращает точные байты, права и папки.
func TestAcceptedMaterialInterruptedPrefixes(t *testing.T) {
	for _, kind := range acceptedMaterialKinds {
		_, sample, _ := acceptedMaterialPublication(t, kind)
		for count := 0; count <= len(sample); count++ {
			t.Run(fmt.Sprintf("%s/files=%d", kind, count), func(t *testing.T) {
				project, changes, _ := acceptedMaterialPublication(t, kind)
				store := newStore(t)
				before := sourceTree(t, project)
				_, record, err := store.begin(project, changes)
				if err != nil {
					t.Fatal(err)
				}
				partial := record
				partial.Files = record.Files[:count]
				if err := applyTree(project, partial, changes[:count]); err != nil {
					t.Fatal(err)
				}
				if count < len(changes) && changes[count].SourcePath != "" {
					sourcePut(t, filepath.Join(project, filepath.FromSlash(record.Files[count].Temporary)), "оборванное копирование материала", 0o600)
				}
				if err := projectfs.CheckWrite(project); err == nil {
					t.Fatal("прерванная публикация не блокирует запись")
				}
				for _, change := range changes {
					if change.SourcePath != "" {
						if err := os.Remove(change.SourcePath); err != nil {
							t.Fatal(err)
						}
					}
				}
				restarted := NewStore(store.localDir)
				for range 2 {
					if err := restarted.Recover(project); err != nil {
						t.Fatal(err)
					}
					assertSourceTree(t, before, project)
				}
				if restarted.Pending(project) {
					t.Fatal("восстановление оставило журнал")
				}
				if err := projectfs.CheckWrite(project); err != nil {
					t.Fatalf("восстановление не сняло блокировку: %v", err)
				}
			})
		}
	}
}

// acceptedMaterialDirectoryPublication дополняет замену комплекта пустой прежней папкой:
// архив сохраняет её режим, новый комплект удаляет её и получает свои права корня и originals.
func acceptedMaterialDirectoryPublication(t *testing.T) (string, []Change, []DirectoryChange, map[string]string) {
	t.Helper()
	project, files, expected := acceptedMaterialPublication(t, "replace")
	kit, archive := "assets/shots/M03", "assets/replaced/M03/20261211T120000Z"
	for name, mode := range map[string]os.FileMode{kit: 0o751, kit + "/originals": 0o750, kit + "/empty": 0o711} {
		full := filepath.Join(project, filepath.FromSlash(name))
		if err := os.MkdirAll(full, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(full, mode); err != nil {
			t.Fatal(err)
		}
	}
	directories := []DirectoryChange{
		{Path: kit, NextMode: sourceMode(0o750)},
		{Path: kit + "/originals", NextMode: sourceMode(0o705)},
		{Path: kit + "/empty"},
		{Path: archive, NextMode: sourceMode(0o751)},
		{Path: archive + "/originals", NextMode: sourceMode(0o750)},
		{Path: archive + "/empty", NextMode: sourceMode(0o711)},
	}
	for _, directory := range directories {
		if directory.NextMode == nil {
			delete(expected, directory.Path)
		} else {
			expected[directory.Path] = fmt.Sprintf("d %04o", *directory.NextMode)
		}
	}
	return project, files, directories, expected
}

// TestAcceptedMaterialDirectoryRecovery охватывает явные папки только принятого комплекта:
// успех, отказ второго потока, незавершённый откат, каждый префикс файлов и завершение папок.
// Восстановление дважды возвращает точные прежние права, пустую папку и весь комплект.
func TestAcceptedMaterialDirectoryRecovery(t *testing.T) {
	_, sample, _, _ := acceptedMaterialDirectoryPublication(t)
	for _, phase := range []string{"успех", "отказ", "sticky", "создание", "завершение"} {
		counts := []int{len(sample)}
		if phase == "создание" {
			counts = make([]int, len(sample)+1)
			for index := range counts {
				counts[index] = index
			}
		}
		for _, count := range counts {
			t.Run(fmt.Sprintf("%s/files=%d", phase, count), func(t *testing.T) {
				project, files, directories, expected := acceptedMaterialDirectoryPublication(t)
				store := newStore(t)
				before := sourceTree(t, project)
				if phase == "успех" {
					if err := store.PublishTree(project, files, directories); err != nil {
						t.Fatal(err)
					}
					assertSourceTree(t, expected, project)
					if store.Pending(project) {
						t.Fatal("успех оставил журнал папок")
					}
					if err := projectfs.CheckWrite(project); err != nil {
						t.Fatal(err)
					}
					return
				}
				if phase == "отказ" || phase == "sticky" {
					original := copyStream
					t.Cleanup(func() { copyStream = original })
					calls := 0
					copyStream = func(target, temporary, source string, mode os.FileMode) error {
						if temporary != "" {
							calls++
							if calls == 2 || phase == "sticky" && calls > 2 {
								return errors.New("отказ потока комплекта с папками")
							}
						}
						return original(target, temporary, source, mode)
					}
					if err := store.PublishTree(project, files, directories); err == nil {
						t.Fatal("отказ потока не остановил публикацию")
					}
					copyStream = original
					if phase == "отказ" {
						assertSourceTree(t, before, project)
					}
				} else {
					_, record, err := store.beginTree(project, files, directories)
					if err != nil {
						t.Fatal(err)
					}
					if err := createDirectories(project, record.Directories, true); err != nil {
						t.Fatal(err)
					}
					partial := record
					partial.Files, partial.Directories = record.Files[:count], nil
					if err := applyTree(project, partial, files[:count]); err != nil {
						t.Fatal(err)
					}
					if phase == "завершение" {
						if err := finishDirectories(project, record.Directories, true); err != nil {
							t.Fatal(err)
						}
						assertSourceTree(t, expected, project)
					}
				}
				pending := phase != "отказ"
				if store.Pending(project) != pending || (projectfs.CheckWrite(project) != nil) != pending {
					t.Fatalf("неверный шлюз незавершённой публикации: %s", phase)
				}
				for _, file := range files {
					if file.SourcePath != "" {
						if err := os.Remove(file.SourcePath); err != nil {
							t.Fatal(err)
						}
					}
				}
				restarted := NewStore(store.localDir)
				for range 2 {
					if err := restarted.Recover(project); err != nil {
						t.Fatal(err)
					}
					assertSourceTree(t, before, project)
				}
				if restarted.Pending(project) || projectfs.CheckWrite(project) != nil {
					t.Fatal("восстановление папок не сняло блокировку")
				}
			})
		}
	}
}

// TestAcceptedMaterialDirectoryOnlyArchive проверяет замену прежнего комплекта, в котором
// осталась только пустая папка: родители архива нужны и без файлов внутри самого архива.
func TestAcceptedMaterialDirectoryOnlyArchive(t *testing.T) {
	for _, publish := range []bool{false, true} {
		t.Run(fmt.Sprintf("publish=%t", publish), func(t *testing.T) {
			project, store := newProject(t), newStore(t)
			kit, archive := "assets/shots/M03", "assets/replaced/M03/20261211T120000Z"
			oldEmpty := filepath.Join(project, filepath.FromSlash(kit+"/empty"))
			if err := os.MkdirAll(oldEmpty, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(oldEmpty, 0o711); err != nil {
				t.Fatal(err)
			}
			before := sourceTree(t, project)
			files := []Change{{Path: kit + "/manifest.json", Next: []byte("новый комплект")}}
			directories := []DirectoryChange{
				{Path: kit + "/empty"},
				{Path: archive, NextMode: sourceMode(0o751)},
				{Path: archive + "/empty", NextMode: sourceMode(0o711)},
			}
			if publish {
				if err := store.PublishTree(project, files, directories); err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(filepath.Join(project, filepath.FromSlash(archive+"/empty")))
				if err != nil || info.Mode().Perm() != 0o711 {
					t.Fatalf("пустой архив не сохранён: %v, %v", info, err)
				}
				if _, err := os.Stat(oldEmpty); !os.IsNotExist(err) {
					t.Fatalf("прежняя пустая папка осталась: %v", err)
				}
				if store.Pending(project) || projectfs.CheckWrite(project) != nil {
					t.Fatal("успех оставил блокировку")
				}
				return
			}
			_, record, err := store.beginTree(project, files, directories)
			if err != nil {
				t.Fatal(err)
			}
			if err := applyTree(project, record, files); err != nil {
				t.Fatal(err)
			}
			if projectfs.CheckWrite(project) == nil {
				t.Fatal("неподтверждённая публикация не блокирует запись")
			}
			restarted := NewStore(store.localDir)
			for range 2 {
				if err := restarted.Recover(project); err != nil {
					t.Fatal(err)
				}
				assertSourceTree(t, before, project)
			}
			if restarted.Pending(project) || projectfs.CheckWrite(project) != nil {
				t.Fatal("восстановление не сняло блокировку")
			}
		})
	}
}

// TestAcceptedMaterialDirectoryParents ограничивает создание родителей пустого архива:
// та же ветка не разрешает удалить существующий общий корень или изменить его права.
func TestAcceptedMaterialDirectoryParents(t *testing.T) {
	for _, next := range []*uint32{nil, sourceMode(0o700)} {
		entries := []directoryEntry{
			{Path: "assets/replaced", BeforeMode: sourceMode(0o751), NextMode: next},
			{Path: "assets/replaced/M03/20261211T120000Z/empty", NextMode: sourceMode(0o711)},
		}
		if err := validDirectoryEntries(entries, nil); err == nil {
			t.Fatal("пустой архив разрешил изменение существующего общего корня")
		}
	}
}
