package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeNoticeFixture(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSystemPackagesIdentifyDeployedELFs(t *testing.T) {
	for _, tool := range []string{"gcc", "strip", "readelf", "dpkg-query"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("Для синтетических ELF и базы пакетов нужен %s", tool)
		}
	}
	root := t.TempDir()
	libraries := filepath.Join(root, "AppDir", "usr", "lib")
	db := filepath.Join(root, "dpkg")
	t.Setenv("DPKG_ADMINDIR", db)

	run := func(command string, arguments ...string) {
		t.Helper()
		if output, err := exec.Command(command, arguments...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", command, err, output)
		}
	}
	build := func(relative string, value int, buildID string) string {
		t.Helper()
		target := filepath.Join(root, relative)
		source := target + ".c"
		writeNoticeFixture(t, source, fmt.Sprintf("int fixture(void) { return %d; }\n", value))
		run("gcc", "-g", "-shared", "-fPIC", "-nostdlib", "-Wl,--build-id="+buildID, source, "-o", target)
		return target
	}
	deploy := func(original, relative string) string {
		t.Helper()
		target := filepath.Join(libraries, relative)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := copyFile(original, target); err != nil {
			t.Fatal(err)
		}
		return target
	}
	library := build("host/packaged/libfixture.so.1.2", 1, "sha1")
	decoy := build("host/app/libfixture.so.1", 2, "sha1")
	helper := build("host/webkitgtk-6.0/WebKitWebProcess", 3, "sha1")
	withoutID := build("host/packaged/libno-note.so", 4, "none")
	alias := filepath.Join(filepath.Dir(library), "libfixture.so.1")
	if err := os.Symlink(filepath.Base(library), alias); err != nil {
		t.Fatal(err)
	}
	bundled := deploy(alias, "libfixture.so.1")
	run("strip", "--strip-unneeded", bundled)
	before, err := fileDigest(library)
	if err != nil {
		t.Fatal(err)
	}
	after, err := fileDigest(bundled)
	if err != nil || before == after {
		t.Fatalf("strip должен изменить ELF, ошибка %v", err)
	}
	deploy(helper, "webkitgtk-6.0/WebKitWebProcess")
	deploy(withoutID, "libno-note.so")
	if err := os.Symlink(filepath.Base(bundled), filepath.Join(libraries, "libfixture.so")); err != nil {
		t.Fatal(err)
	}

	var status strings.Builder
	for name, files := range map[string][]string{
		"fixture-library":    {library},
		"fixture-links":      {alias},
		"fixture-unrelated":  {decoy},
		"fixture-webkit":     {helper},
		"fixture-without-id": {withoutID},
	} {
		fmt.Fprintf(&status, "Package: %s\nStatus: install ok installed\nArchitecture: amd64\nVersion: 1\nMaintainer: Fixture <fixture@example.invalid>\nDescription: fixture\n\n", name)
		writeNoticeFixture(t, filepath.Join(db, "info", name+".list"), strings.Join(files, "\n")+"\n")
	}
	writeNoticeFixture(t, filepath.Join(db, "status"), status.String())

	want := []string{"fixture-library", "fixture-webkit", "fixture-without-id"}
	if got, err := systemPackages(libraries); err != nil || !slices.Equal(got, want) {
		t.Fatalf("пакеты ELF: получено %v, ошибка %v, ожидалось %v", got, err, want)
	}

	// Два установленных пакета могут содержать одну и ту же сборку ELF.
	if err := copyFile(library, decoy); err != nil {
		t.Fatal(err)
	}
	if _, err := systemPackages(libraries); err == nil || !strings.Contains(err.Error(), "найден в нескольких пакетах") {
		t.Fatalf("неоднозначное происхождение должно остановить сбор уведомлений, ошибка %v", err)
	}
	build("host/app/libfixture.so.1", 2, "sha1")

	// Одноимённый ELF мог изменить версию на хосте между развёртыванием и сбором лицензий.
	build("host/packaged/libfixture.so.1.2", 5, "sha1")
	if _, err := systemPackages(libraries); err == nil || !strings.Contains(err.Error(), "usr/lib/libfixture.so.1: не найден пакет") {
		t.Fatalf("несовпадающий ELF должен остановить сбор уведомлений, ошибка %v", err)
	}
}

func TestNoticesReplaceWindowsDependencyVersions(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("GOWORK", "off")
	work := filepath.Join(root, "packaging", "windows")
	notices := filepath.Join(work, "licenses")
	write := func(path, text string) { writeNoticeFixture(t, filepath.Join(root, path), text) }
	write("LICENSE", "Лицензия SongFrame")
	write("fixture-go/go.mod", "module example.invalid/fixture-go\n")
	write("fixture-go/LICENSE", "Лицензия первой версии Go")
	write("go.mod", "module fixture\n\nrequire example.invalid/fixture-go v1.0.0\nreplace example.invalid/fixture-go => ./fixture-go\n")
	write("frontend/package.json", `{"dependencies":{"left":"1","removed":"1"}}`)
	write("frontend/node_modules/left/package.json", `{"name":"left","version":"1.0.0","license":"MIT"}`)
	write("frontend/node_modules/left/LICENSE", "Лицензия первой версии frontend")
	write("frontend/node_modules/removed/package.json", `{"name":"removed","version":"1.0.0","license":"MIT"}`)
	write("frontend/node_modules/removed/LICENSE", "Лицензия исключённой зависимости")

	if err := noticesCommand([]string{work, "windows"}); err != nil {
		t.Fatal(err)
	}
	stale := []string{
		"go/example.invalid/fixture-go/v1.0.0/LICENSE",
		"frontend/left/1.0.0/LICENSE",
		"frontend/removed/1.0.0/LICENSE",
		"msvc-runtime/LICENSE",
	}
	writeNoticeFixture(t, filepath.Join(notices, stale[3]), "Лицензия предыдущего архива MSVC")
	for _, path := range stale {
		if !isFile(filepath.Join(notices, path)) {
			t.Fatalf("до повторной упаковки отсутствует %s", path)
		}
	}

	write("fixture-go/LICENSE", "Лицензия второй версии Go")
	write("go.mod", "module fixture\n\nrequire example.invalid/fixture-go v1.1.0\nreplace example.invalid/fixture-go => ./fixture-go\n")
	write("frontend/package.json", `{"dependencies":{"left":"2"}}`)
	write("frontend/node_modules/left/package.json", `{"name":"left","version":"2.0.0","license":"MIT"}`)
	write("frontend/node_modules/left/LICENSE", "Лицензия второй версии frontend")
	if err := noticesCommand([]string{work, "windows"}); err != nil {
		t.Fatal(err)
	}
	for _, path := range stale {
		if _, err := os.Stat(filepath.Join(notices, path)); !os.IsNotExist(err) {
			t.Errorf("после повторной упаковки остаётся %s, ошибка %v", path, err)
		}
	}
	for path, want := range map[string]string{
		"LICENSE": "Лицензия SongFrame",
		"go/example.invalid/fixture-go/v1.1.0/LICENSE": "Лицензия второй версии Go",
		"frontend/left/2.0.0/LICENSE":                  "Лицензия второй версии frontend",
	} {
		got, err := os.ReadFile(filepath.Join(notices, path))
		if err != nil || string(got) != want {
			t.Errorf("%s: получено %q, ошибка %v, ожидалось %q", path, got, err, want)
		}
	}
}

// TestFrontendNoticesKeepVersionLicenses сверяет состав от ближайших node_modules до
// поднятой зависимости. Версии и отдельные копии каждой версии имеют свои уведомления.
func TestFrontendNoticesKeepVersionLicenses(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)

	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(root, "frontend", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"dependencies":{"left":"1","right":"1","duplicate":"1"},"devDependencies":{"dev-only":"1"}}`)
	for _, name := range []string{"left", "right", "duplicate"} {
		write("node_modules/"+name+"/package.json", `{"name":"`+name+`","version":"1.0.0","dependencies":{"@fixture/shared":"*"}}`)
	}
	packages := []struct {
		source, target, version, license, notice string
	}{
		{"node_modules/left/node_modules/@fixture/shared", "1.0.0", "1.0.0", "MIT", "Первое уведомление\n"},
		{"node_modules/@fixture/shared", "2.0.0", "2.0.0", "BSD-2-Clause", "Второе уведомление\n"},
		{"node_modules/duplicate/node_modules/@fixture/shared", "2.0.0/copies/2", "2.0.0", "BSD-2-Clause", "Уведомление второй копии\n"},
	}
	for _, p := range packages {
		write(p.source+"/package.json", `{"name":"@fixture/shared","version":"`+p.version+`","license":"`+p.license+`"}`)
		write(p.source+"/LICENSE", p.notice)
	}

	out := filepath.Join(root, "notices")
	if err := frontendNotices(out); err != nil {
		t.Fatal(err)
	}
	for _, p := range packages {
		t.Run(p.target, func(t *testing.T) {
			dir := filepath.Join(out, "frontend/@fixture/shared", p.target)
			got, err := os.ReadFile(filepath.Join(dir, "LICENSE"))
			if err != nil || string(got) != p.notice {
				t.Errorf("LICENSE: получено %q, ошибка %v, ожидалось %q", got, err, p.notice)
			}
			metadata, err := readOrderedJSON(filepath.Join(dir, "package.json"))
			if err != nil {
				t.Fatal(err)
			}
			for key, want := range map[string]string{"name": "@fixture/shared", "version": p.version, "license": p.license} {
				if got, _ := metadata.get(key); got != want {
					t.Errorf("%s: получено %v, ожидалось %q", key, got, want)
				}
			}
		})
	}
}
