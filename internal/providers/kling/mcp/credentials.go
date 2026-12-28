package mcp

import (
	"os"
	"path/filepath"
	"time"

	"songframe/internal/toolrt"
)

// Записи входа: `<каталог состояния>/providers/<id>/credentials.json` с полями client_id,
// access_token, refresh_token, expires_at (секунды Unix, 0 — срок неизвестен), token_endpoint,
// revocation_endpoint, resource, scope. Запись хранится словарём toolrt, чтобы порядок ключей
// и байты файла (JSON с отступом 2) совпадали с эталонами.

// CredentialsPath — путь записи входа в каталоге состояния, вне проекта и вне файлов
// официального CLI.
func (c *Client) CredentialsPath() string {
	return filepath.Join(c.StateDir, "providers", c.Provider(), "credentials.json")
}

// Provider — ключ подключения в реестре и каталоге состояния.
func (c *Client) Provider() string {
	if c.Mainland {
		return ChinaID
	}
	return ProviderID
}

// resource проверяет принадлежность записи подключению до передачи любого токена.
// Global с исходным входом продолжает работать на том же ресурсе.
func (c *Client) resource(record *toolrt.Dict) (string, error) {
	base := c.baseURL()
	target := record.Value("resource")
	if target == base+pluginPath {
		return base + pluginPath, nil
	}
	if !c.Mainland && (target == nil || target == base+"/mcp") {
		return base + "/mcp", nil
	}
	return "", &AuthRequiredError{LoginRequired}
}

// ReadCredentials — запись с непустым access_token или nil. Отсутствующий,
// повреждённый файл и не-объект одинаково означают «нет входа».
func (c *Client) ReadCredentials() *toolrt.Dict {
	value, _ := toolrt.ReadJSON(c.CredentialsPath())
	record, ok := value.(*toolrt.Dict)
	if !ok || !toolrt.Truthy(record.Value("access_token")) {
		return nil
	}
	return record
}

// WriteCredentials заменяет запись атомарно. WriteJSONAtomic задаёт права 0600
// на временном файле до замены, поэтому ошибка записи сохраняет прежний вход.
func (c *Client) WriteCredentials(record *toolrt.Dict) error {
	return toolrt.WriteJSONAtomic(c.CredentialsPath(), record)
}

// lockWait — ожидание блокировки в Windows (в Linux flock ждёт без срока).
const lockWait = 60 * time.Second

// withCredentialsLock — межпроцессная блокировка файла credentials.lock
// рядом с записью. Ротируемый refresh token должен обновлять ровно один процесс; блокировка
// также сериализует горутины одного процесса, потому что каждая открывает файл заново
// (flock и LockFileEx действуют на открытое описание файла).
func (c *Client) withCredentialsLock(action func() error) error {
	path := filepath.Join(filepath.Dir(c.CredentialsPath()), "credentials.lock")
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return toolrt.OSErrorFrom(err, filepath.Dir(path))
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o666)
	if err != nil {
		return toolrt.OSErrorFrom(err, path)
	}
	defer file.Close()
	if err := lockFile(file, lockWait); err != nil {
		return toolrt.OSErrorFrom(err, path)
	}
	defer unlockFile(file)
	return action()
}
