package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// systemPackages определяет владельцев обычных ELF в usr/lib, включая помощники WebKit.
// Ссылки AppDir учитываются через вложенный файл цели, а не как отдельные библиотеки.
func systemPackages(libraries string) ([]string, error) {
	snapshot, err := inventory(libraries)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	elfs := map[string]string{}
	names := map[string]bool{}
	for _, relative := range snapshot.sortedPaths() {
		if snapshot.entries[relative].kind != "file" {
			continue
		}
		identity, err := elfNoticeIdentity(filepath.Join(libraries, relative))
		if err != nil {
			return nil, err
		}
		if identity != "" {
			elfs[relative] = identity
			names["*/"+filepath.Base(relative)] = true
		}
	}
	owners, err := dpkgFileOwners(sortedKeys(names))
	if err != nil {
		return nil, err
	}
	// Linuxdeploy может положить цель системной ссылки под именем ссылки, в том числе
	// взятой из -dev-пакета. Лицензия нужна от пакета, которому принадлежит цель.
	sources := map[string][]string{}
	links := map[string]bool{}
	for source := range owners {
		info, err := os.Lstat(source)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		name := filepath.Base(source)
		if info.Mode()&fs.ModeSymlink != 0 {
			source, err = filepath.EvalSymlinks(source)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if !isFile(source) {
				continue
			}
			links[source] = true
			// После usrmerge dpkg ещё может хранить исходное имя под /lib.
			if legacy, ok := strings.CutPrefix(source, "/usr"); ok {
				links[legacy] = true
			}
		} else if !info.Mode().IsRegular() {
			continue
		}
		sources[name] = append(sources[name], source)
	}
	targetOwners, err := dpkgFileOwners(sortedKeys(links))
	if err != nil {
		return nil, err
	}
	for path, packages := range targetOwners {
		target, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, err
		}
		owners[target] = append(owners[target], packages...)
	}

	found := map[string]bool{}
	identities := map[string]string{}
	for _, relative := range sortedKeys(elfs) {
		matches := map[string]bool{}
		for _, source := range sources[filepath.Base(relative)] {
			identity, cached := identities[source]
			if !cached {
				identity, err = elfNoticeIdentity(source)
				if err != nil {
					return nil, err
				}
				identities[source] = identity
			}
			if identity != elfs[relative] {
				continue
			}
			if len(owners[source]) == 0 {
				return nil, fmt.Errorf("usr/lib/%s: у совпадающей цели системной ссылки нет владельца", relative)
			}
			for _, owner := range owners[source] {
				matches[owner] = true
			}
		}
		switch len(matches) {
		case 0:
			return nil, fmt.Errorf("usr/lib/%s: не найден пакет с совпадающим ELF", relative)
		case 1:
			for owner := range matches {
				found[owner] = true
			}
		default:
			return nil, fmt.Errorf("usr/lib/%s: совпадающий ELF найден в нескольких пакетах", relative)
		}
	}
	return sortedKeys(found), nil
}

func dpkgFileOwners(patterns []string) (map[string][]string, error) {
	owners := map[string][]string{}
	if len(patterns) == 0 {
		return owners, nil
	}
	command := exec.Command("dpkg-query", append([]string{"-S", "--"}, patterns...)...)
	command.Env = append(os.Environ(), "LC_ALL=C")
	output, err := command.Output()
	var exit *exec.ExitError
	// Код 1 означает, что части имён нет в базе. Достоверность проверяется для каждого ELF.
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return nil, fmt.Errorf("dpkg-query -S: %w", err)
	}
	for _, line := range strings.Split(string(output), "\n") {
		names, path, ok := strings.Cut(line, ": /")
		if !ok || strings.HasPrefix(line, "diversion ") || strings.HasPrefix(line, "local diversion ") {
			continue
		}
		owners["/"+path] = append(owners["/"+path], strings.Split(names, ", ")...)
	}
	return owners, nil
}

// elfNoticeIdentity использует GNU Build ID: strip и relocation сохраняют заметку ELF.
// Если заметки нет, происхождение подтверждает только побайтовое совпадение.
func elfNoticeIdentity(path string) (string, error) {
	magic, err := readMagic(path)
	if err != nil || !bytes.Equal(magic, []byte("\x7fELF")) {
		return "", err
	}
	command := exec.Command("readelf", "--notes", "--wide", "--", path)
	command.Env = append(os.Environ(), "LC_ALL=C")
	notes, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("readelf %s: %w", path, err)
	}
	if _, after, ok := strings.Cut(string(notes), "Build ID: "); ok {
		id, _, _ := strings.Cut(after, "\n")
		return "build-id:" + strings.TrimSpace(id), nil
	}
	digest, err := fileDigest(path)
	return "file:" + digest, err
}

// pruneLinuxdeployNotices убирает автоматические copyright от удалённых библиотек.
// Уведомление остаётся, если пакет владеет ELF или мог предоставить другой вложенный
// файл. Другие каталоги документации под usr/share/doc здесь не управляются.
func pruneLinuxdeployNotices(appdir string, packages []string) error {
	docs := filepath.Join(appdir, "usr/share/doc")
	bundled := map[string]bool{"songframe": true}
	for _, name := range packages {
		name, _, _ = strings.Cut(name, ":")
		bundled[name] = true
	}
	dirs, err := os.ReadDir(docs)
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		name := dir.Name()
		if !dir.IsDir() || bundled[name] {
			continue
		}
		path := filepath.Join(docs, name)
		contents, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		if len(contents) != 1 || contents[0].Name() != "copyright" || !contents[0].Type().IsRegular() {
			continue
		}
		// Автоматическая копия содержит только copyright исходного пакета.
		original, err := os.ReadFile(filepath.Join("/usr/share/doc", name, "copyright"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		copied, err := os.ReadFile(filepath.Join(path, "copyright"))
		if err != nil {
			return err
		}
		if !bytes.Equal(original, copied) {
			continue
		}
		files, err := commandText("dpkg-query", "-L", "--", name)
		if err != nil {
			return err
		}
		present, err := hasBundledResource(appdir, files)
		if err != nil {
			return err
		}
		if !present {
			if err := os.RemoveAll(path); err != nil {
				return err
			}
		}
	}
	return nil
}

// GTK-плагин сохраняет пути ресурсов либо убирает multiarch-каталог из /usr/lib.
func hasBundledResource(appdir, packageFiles string) (bool, error) {
	for _, path := range strings.Split(packageFiles, "\n") {
		if !strings.HasPrefix(path, "/usr/") || strings.HasPrefix(path, "/usr/share/doc/") {
			continue
		}
		paths := []string{path}
		if leaf, ok := strings.CutPrefix(path, "/usr/lib/x86_64-linux-gnu/"); ok {
			paths = append(paths, "/usr/lib/"+leaf)
		}
		for _, path := range paths {
			target := filepath.Join(appdir, path)
			info, err := os.Lstat(target)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return false, err
			}
			if info.Mode().IsRegular() {
				magic, err := readMagic(target)
				if err != nil {
					return false, err
				}
				if !bytes.Equal(magic, []byte("\x7fELF")) {
					return true, nil
				}
			}
		}
	}
	return false, nil
}
