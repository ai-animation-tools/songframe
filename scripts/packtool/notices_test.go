package main

import (
	"os"
	"path/filepath"
	"testing"
)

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
