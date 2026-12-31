package main

// Лицензионные материалы поставки: LICENSE проекта, MIT-уведомление Forktopus для bootstrap
// AppImage, copyright исходных Debian-пакетов вложенных ELF, лицензии Go-модулей из
// module cache и runtime-зависимостей frontend. Состав каталога — часть поставки, поэтому
// обход и размещение файлов детерминированы: порядок зависимостей frontend берётся из
// package.json, как при разрешении модулей Node.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// noticesCommand — `notices APPDIR [linux|windows|deb]`, запускается из корня репозитория.
// Каталог уведомлений: licenses/ для Windows, usr/share/doc/songframe/ для Linux.
func noticesCommand(arguments []string) error {
	if len(arguments) < 1 || len(arguments) > 2 {
		return errors.New("использование: packtool notices APPDIR [linux|windows|deb]")
	}
	appdir, platform := arguments[0], "linux"
	if len(arguments) == 2 {
		platform = arguments[1]
	}
	target := filepath.Join(appdir, "usr/share/doc/songframe")
	var packages []string
	if platform == "linux" {
		var err error
		packages, err = systemPackages(filepath.Join(appdir, "usr/lib"))
		if err != nil {
			return err
		}
	}
	if platform == "windows" {
		target = filepath.Join(appdir, "licenses")
	}
	// Результат packtool входит в NSIS целиком, включая каталоги исчезнувших версий.
	// Профиль Windows дополняет чистое дерево лицензией MSVC после вызова notices.
	notices := target
	if platform == "windows" || platform == "linux" {
		parent := filepath.Dir(target)
		if err := os.MkdirAll(parent, 0o777); err != nil {
			return err
		}
		staging, err := os.MkdirTemp(parent, ".notices-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(staging)
		notices = filepath.Join(staging, filepath.Base(target))
	}
	if err := os.MkdirAll(notices, 0o777); err != nil {
		return err
	}
	if err := copyFile("LICENSE", filepath.Join(notices, "LICENSE")); err != nil {
		return err
	}
	// Bootstrap адаптирован из Forktopus; полный MIT notice сохранён в заголовке исходника.
	if platform == "linux" {
		source, err := os.ReadFile("scripts/appimage-bootstrap/main_linux.go")
		if err != nil {
			return err
		}
		text := strings.ReplaceAll(strings.ReplaceAll(string(source), "\r\n", "\n"), "\r", "\n")
		header, _, _ := strings.Cut(text, "package main")
		if err := os.WriteFile(filepath.Join(notices, "Forktopus-MIT.txt"), []byte(header), 0o666); err != nil {
			return err
		}
	}
	for _, name := range packages {
		name, _, _ = strings.Cut(name, ":")
		copyright := filepath.Join("/usr/share/doc", name, "copyright")
		target := filepath.Join(notices, "system", name)
		if err := os.MkdirAll(target, 0o777); err != nil {
			return err
		}
		if err := copyFile(copyright, filepath.Join(target, "copyright")); err != nil {
			return fmt.Errorf("лицензия системного пакета %s: %w", name, err)
		}
	}
	// В deb системные библиотеки не вкладываются, а ставятся зависимостями пакета.
	if platform != "deb" {
		list := strings.Join(packages, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(notices, "system-packages.txt"), []byte(list), 0o666); err != nil {
			return err
		}
	}
	if err := goNotices(notices); err != nil {
		return err
	}
	if err := frontendNotices(notices); err != nil {
		return err
	}
	if platform == "linux" {
		if err := pruneLinuxdeployNotices(appdir, packages); err != nil {
			return err
		}
	}
	if notices != target {
		if err := os.RemoveAll(target); err != nil {
			return err
		}
		return os.Rename(notices, target)
	}
	return nil
}

// walkPaths перечисляет все пути под каталогом, не заходя в symlink на каталоги.
// Отсутствующий каталог даёт пустой список.
func walkPaths(root string) ([]string, error) {
	if _, err := os.Lstat(root); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var result []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != root {
			result = append(result, path)
		}
		return nil
	})
	return result, err
}

// isFile — путь ведёт к обычному файлу с учётом symlink.
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// licenseName — файл лицензии, copying или notice по началу имени без учёта регистра.
func licenseName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "license") || strings.HasPrefix(lower, "copying") || strings.HasPrefix(lower, "notice")
}

// copyLicenseFiles копирует файлы лицензий из каталога пакета в target.
func copyLicenseFiles(directory, target string, create bool) error {
	items, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	for _, item := range items {
		path := filepath.Join(directory, item.Name())
		if !licenseName(item.Name()) || !isFile(path) {
			continue
		}
		if create {
			if err := os.MkdirAll(target, 0o777); err != nil {
				return err
			}
		}
		if err := copyFile(path, filepath.Join(target, item.Name())); err != nil {
			return err
		}
	}
	return nil
}

// goNotices копирует лицензии всех зависимых Go-модулей из module cache в go/<module>/<version>.
func goNotices(notices string) error {
	output, err := exec.Command("go", "list", "-m", "-json", "all").Output()
	if err != nil {
		return fmt.Errorf("go list -m -json all: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var module struct {
			Path, Version, Dir string
			Main               bool
		}
		if err := decoder.Decode(&module); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if module.Dir == "" || module.Main {
			continue
		}
		target := filepath.Join(notices, "go", module.Path, module.Version)
		if err := copyLicenseFiles(module.Dir, target, true); err != nil {
			return err
		}
	}
}

// frontendNotices обходит только runtime dependencies frontend, а не все dev-инструменты
// node_modules, в порядке объявления в package.json.
func frontendNotices(notices string) error {
	root, err := filepath.Abs("frontend")
	if err != nil {
		return err
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return err
	}
	metadata, err := readOrderedJSON(filepath.Join(root, "package.json"))
	if err != nil {
		return err
	}
	dependencies, _ := metadata.get("dependencies")
	visited := map[string]bool{}
	copies := map[string]int{}
	for _, dependency := range dependencies.(object) {
		if err := frontendPackage(dependency.Key, root, notices, visited, copies); err != nil {
			return err
		}
	}
	return nil
}

// readOrderedJSON читает JSON-объект с сохранением порядка ключей.
func readOrderedJSON(path string) (object, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	value, err := decodeOrdered(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	result, ok := value.(object)
	if !ok {
		return nil, fmt.Errorf("%s: ожидался JSON-объект", path)
	}
	return result, nil
}

// frontendPackage разрешает зависимость как Node — от ближайшего node_modules к корневому —
// и записывает её метаданные и лицензии в frontend/<name>/<version>. Каждый каталог
// источника обходится один раз. Дополнительные копии той же версии получают свои каталоги,
// поскольку их уведомления могут различаться даже при совпадающем номере версии.
func frontendPackage(name, parent, notices string, visited map[string]bool, copies map[string]int) error {
	directory := parent
	for !isFile(filepath.Join(directory, "node_modules", name, "package.json")) {
		if directory == filepath.Dir(directory) {
			return fmt.Errorf("Не найдена frontend dependency %s", name)
		}
		directory = filepath.Dir(directory)
	}
	packageDir := filepath.Join(directory, "node_modules", name)
	if visited[packageDir] {
		return nil
	}
	visited[packageDir] = true
	metadata, err := readOrderedJSON(filepath.Join(packageDir, "package.json"))
	if err != nil {
		return err
	}
	value, _ := metadata.get("version")
	version, ok := value.(string)
	if !ok || version == "" || version == "." || version == ".." || strings.ContainsAny(version, `/\:`) {
		return fmt.Errorf("%s: версия frontend-пакета должна быть именем каталога", packageDir)
	}
	summary := object{}
	for _, key := range []string{"name", "version", "license"} {
		value, _ := metadata.get(key)
		summary = append(summary, field{key, value})
	}
	target := filepath.Join(notices, "frontend", name, version)
	copies[target]++
	if number := copies[target]; number > 1 {
		target = filepath.Join(target, "copies", strconv.Itoa(number))
	}
	if err := os.MkdirAll(target, 0o777); err != nil {
		return err
	}
	data := append(encodeJSON(summary, jsonOptions{indent: 2, ensureASCII: true}), '\n')
	if err := os.WriteFile(filepath.Join(target, "package.json"), data, 0o666); err != nil {
		return err
	}
	if err := copyLicenseFiles(packageDir, target, false); err != nil {
		return err
	}
	dependencies, _ := metadata.get("dependencies")
	nested, _ := dependencies.(object)
	for _, dependency := range nested {
		if err := frontendPackage(dependency.Key, packageDir, notices, visited, copies); err != nil {
			return err
		}
	}
	return nil
}

// copyFile копирует содержимое (по symlink — содержимое цели) в новый или усечённый файл
// с правами по умолчанию; права источника не переносятся.
func copyFile(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		output.Close()
		return err
	}
	return output.Close()
}
