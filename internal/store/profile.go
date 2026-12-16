// Package store определяет постоянный каталог состояния приложения и хранит в нём текущий
// проект, историю открытых проектов и локальные привязки папок предыдущих клипов.
package store

import (
	"fmt"
	"os"
	"path/filepath"
)

// ProfileName — имя каталога состояния приложения в папке настроек ОС. Оно согласовано с
// идентификатором приложения в поставках (app ID `tools.songframe.desktop`, ключ удаления в Windows).
const ProfileName = "songframe-desktop"

// Profile владеет только расположением состояния оболочки. Открытие проекта и настройки
// принадлежат своим доменам.
type Profile struct {
	override string
}

// NewProfile получает исключительно SONGFRAME_LOCAL_DIR от точки сборки приложения.
// Отложенная проверка каталога позволяет показать ошибку хранения в интерфейсе через State.
func NewProfile(override string) *Profile {
	return &Profile{override: override}
}

// Path определяет переносимый путь профиля без записи на диск. Относительное явное
// значение разрешается относительно cwd запуска, системный путь — через os.UserConfigDir.
func (p *Profile) Path() (string, error) {
	path := p.override
	if path == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("не удалось определить папку состояния: %w", err)
		}
		path = filepath.Join(base, ProfileName)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("не удалось определить путь состояния: %w", err)
	}
	return absolute, nil
}

// Directory создаёт при необходимости каталог состояния приложения и возвращает фактический путь.
// Ошибка не маскируется временным профилем: пользователь должен видеть причину недоступности.
func (p *Profile) Directory() (string, error) {
	path, err := p.Path()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		return "", fmt.Errorf("не удалось подготовить папку состояния: %w", err)
	}
	return path, nil
}
