package shotworkflow

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/toolrt"
)

// unchanged проверяет и пакет, и переданные ему внешние файлы. Отказ не должен
// начинать запись замечания, решения или истории даже при последующем откате.
func unchanged(t *testing.T, run func(), roots ...string) {
	t.Helper()
	digest := func(root string) string {
		t.Helper()
		value, err := golden.TreeDigest(root)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := make([]string, len(roots))
	for i, root := range roots {
		before[i] = digest(root)
	}
	previous := Now
	defer func() { Now = previous }()
	Now = func() string {
		t.Fatal("при отказе запрошено время записи")
		return ""
	}
	run()
	for i, root := range roots {
		if digest(root) != before[i] {
			t.Fatalf("отказ изменил файлы в %s", root)
		}
	}
}

// requireRefusal отличает причину и её параметры от любой другой ошибки с тем же текстом.
func requireRefusal(t *testing.T, reason refusalReason, subjects []string, action func() error, roots ...string) string {
	t.Helper()
	var err error
	unchanged(t, func() { err = action() }, roots...)
	var got *refusal
	if !errors.As(err, &got) || !toolrt.Is(err, toolrt.ValueError) {
		t.Fatalf("ожидался отказ %d %v, получена ошибка %v", reason, subjects, err)
	}
	if got.reason != reason || !slices.Equal(got.subjects, subjects) {
		t.Fatalf("причина отказа %d %v, нужна %d %v", got.reason, got.subjects, reason, subjects)
	}
	if strings.TrimSpace(err.Error()) == "" {
		t.Fatal("нет объяснения отказа")
	}
	return err.Error()
}

// checkCommand проверяет передачу причины через настоящий разбор аргументов.
// Локальный журнал нужен только команде park и запрашивается ровно один раз.
func checkCommand(t *testing.T, root, local, message string, args ...string) {
	t.Helper()
	calls := 0
	roots := []string{root}
	if local != "" {
		roots = append(roots, local)
	}
	unchanged(t, func() {
		out := RunWithLocalDir(root, args, func() (string, error) {
			calls++
			if local == "" {
				t.Fatal("команда запросила профиль")
			}
			return local, nil
		})
		if out.Code != 1 || out.Stdout != "" || out.Stderr != toolrt.TextMode(message+"\n") {
			t.Fatalf("%v: нарушена передача отказа: %+v", args, out)
		}
	}, roots...)
	if local != "" && calls != 1 {
		t.Fatalf("обращений к профилю: %d", calls)
	}
}
