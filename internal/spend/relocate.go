package spend

import (
	"errors"
	"path"
	"slices"
	"strings"

	"songframe/internal/projectfs"
)

// RelocatedJournal готовит перенос сохранённых записей попытки from в to, не меняя
// проект. Вызывающий удерживает LockProject и публикует байты вместе с перемещением
// пакета: отдельная запись журнала оставила бы деньги у прежней папки после сбоя.
// nil означает отсутствие сохранённых записей; живые материалы найдутся по новой папке.
func RelocatedJournal(root, from, to string) ([]byte, error) {
	valid := func(value string) bool {
		return value != "" && !strings.ContainsAny(value, "\\:\x00") && !strings.HasPrefix(value, "/") &&
			path.Clean(value) == value && value != ".." && !strings.HasPrefix(value, "../")
	}
	if !valid(from) || !valid(to) || from == to {
		return nil, errors.New("Неверные папки переноса расхода попытки.")
	}
	entries, err := readJournal(root)
	if err != nil {
		return nil, err
	}
	original, changed := slices.Clone(entries), false
	belongs := func(attempt string) bool { return attempt == from || strings.HasPrefix(attempt, from+"/") }
	for index := range entries {
		entry := &entries[index]
		if belongs(entry.Attempt) {
			entry.Attempt = to + strings.TrimPrefix(entry.Attempt, from)
			for _, stored := range original {
				if !belongs(stored.Attempt) && (same(stored, *entry) || same(*entry, stored)) {
					return nil, errors.New("В папке назначения уже учтена другая попытка с такой же записью расхода.")
				}
			}
			changed = true
		}
	}
	if !changed {
		return nil, nil
	}
	return projectfs.MarshalJSON(journal{SchemaVersion: 1, Entries: entries})
}
