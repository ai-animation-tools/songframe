package scenarioapply

import "strings"

// При открытии нужен прежний путь проекта, а при порче резерва — имя файла внутри него.
// Параметры остаются внутри Go, наружу уходит сообщение восстановления.
type (
	projectUnavailable struct{ project string }
	backupDamaged      struct{ path string }
)

func (e projectUnavailable) Error() string { return textRecoveryProjectUnavailable(e.project) }
func (e backupDamaged) Error() string      { return textBackupDamaged(e.path) }

// incompleteRollback разделяет исходный отказ и сбой отката или удаления журнала.
// Не раскрываем их через Unwrap: вызывающий не должен принять незавершённый
// откат за обычный отказ записи, после которого можно сразу повторить публикацию.
type incompleteRollback struct {
	publication, rollback error
}

func (e *incompleteRollback) Error() string {
	return textRecoveryIncomplete(e.publication.Error(), e.rollback.Error())
}

// Откат пробует вернуть все файлы. Сохраняем путь и причину каждого отказа
// в порядке записей журнала до формирования общего сообщения.
type fileFailure struct {
	path  string
	cause error
}

type restoreFailures struct {
	files []fileFailure
}

func (e *restoreFailures) Error() string {
	details := make([]string, len(e.files))
	for i, file := range e.files {
		details[i] = file.path + ": " + file.cause.Error()
	}
	return strings.Join(details, " ")
}
