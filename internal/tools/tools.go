// Package tools запускает инструменты комплекса по имени на папке проекта (метод контракта
// tools.run(project, name, args) → ToolResult). Инструменты написаны на Go и выполняются в
// процессе приложения, без внешнего интерпретатора.
//
// Результат — код завершения, stdout и stderr в формате CLI-инструмента (тексты, коды и форматы
// вывода зафиксированы эталонами testdata/golden), поэтому разбор в интерфейсе от них зависит.
// Перед инструментом выбирается проект: путь разрешается до реального (ссылки разыменованы),
// отсутствующая папка — код 2 с текстом «Папка проекта не найдена».
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"songframe/internal/acceptshot"
	"songframe/internal/applymontage"
	"songframe/internal/buildanimatic"
	"songframe/internal/buildreview"
	"songframe/internal/checkassets"
	"songframe/internal/checkworkspace"
	"songframe/internal/contactsheet"
	"songframe/internal/continuitybrief"
	"songframe/internal/costcheck"
	"songframe/internal/cutspeech"
	"songframe/internal/deriveshot"
	"songframe/internal/exportbundle"
	"songframe/internal/lintregistry"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediarequest"
	"songframe/internal/regenerateshot"
	"songframe/internal/scenescaffold"
	"songframe/internal/sceneviews"
	"songframe/internal/shotstatus"
	"songframe/internal/shotworkflow"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
	"songframe/internal/verifyassetreplay"
)

// Result — ToolResult контракта (frontend/src/shared/types.ts). Code — nil, если процесс не
// завершился сам (только при отмене: инструменты выполняются в процессе). Command — строка
// запуска для диагностики: имя инструмента и аргументы в кавычках JSON.
type Result struct {
	Code    *int   `json:"code"`
	Stdout  string `json:"stdout"`
	Stderr  string `json:"stderr"`
	Command string `json:"command"`
}

// Тексты, которые видит пользователь. textNoProject направляет к выбору проекта в приложении:
// инструменты выполняются только внутри SongFrame, без отдельного CLI.
const (
	textNoProject = "Проект клипа не выбран. Откройте проект в SongFrame кнопкой «Открыть папку проекта»."
)

func textToolNameInvalid(name string) string {
	return "Недопустимое имя инструмента: " + name
}

// textToolUnknown — имя допустимо по форме, но такого инструмента в реестре приложения нет.
func textToolUnknown(name string) string {
	return "Неизвестный инструмент: " + name + "."
}
func textProjectNotFound(root string) string {
	return "Папка проекта не найдена: " + root + " (источник: argument)."
}

// toolName — допустимое имя инструмента: строчные латинские буквы и подчёркивание.
var toolName = regexp.MustCompile(`^[a-z_]+$`)

// tool — инструмент реестра: точка входа на разрешённом корне проекта.
type tool func(root string, args []string) toolcli.Output

// registry — инструменты приложения по имени. Имя вне реестра — ошибка «Неизвестный инструмент».
var registry = map[string]tool{
	"scene_scaffold":     scenescaffold.Run,
	"lint_registry":      lintregistry.Run,
	"check_assets":       checkassets.Run,
	"check_workspace":    checkworkspace.Run,
	"shot_status":        shotstatus.Run,
	"continuity_brief":   continuitybrief.Run,
	"update_scene_views": sceneviews.Run,
	// Каталог состояния нужен лишь park: остальные действия сохраняют прежний вход без профиля.
	"shot_workflow": func(root string, args []string) toolcli.Output {
		return shotworkflow.RunWithLocalDir(root, args, LocalDir)
	},
	"verify_asset_replay": verifyassetreplay.Run,
}

// contextTool — инструмент, обращающийся к сервису провайдера или ждущий его:
// получает контекст отмены задания.
type contextTool func(ctx context.Context, root string, args []string) toolcli.Output

// LocalDir — каталог состояния приложения для инструментов, которые пишут в него (наблюдения
// цен cost_check). По умолчанию — профиль store, как у приложения (SONGFRAME_LOCAL_DIR либо
// стандартная папка ОС); сервисы приложения подменяют mediaadapters.StateDir своим профилем, и
// наблюдения цен попадают туда же, где лежит вход провайдера.
var LocalDir = func() (string, error) { return mediaadapters.StateDir() }

// contextual — инструменты платной попытки и её продолжения (media_request, cost_check,
// regenerate_shot, accept_shot), медиаинструменты с долгими вызовами FFmpeg (derive_shot, build_animatic,
// build_review, contact_sheet, cut_speech) и копирование медиа пакета для монтажёра
// (export_edit_bundle): получают контекст отмены задания.
var contextual = map[string]contextTool{
	"media_request": func(ctx context.Context, root string, args []string) toolcli.Output {
		return mediarequest.RunWithLocalDir(ctx, root, args, nil, LocalDir)
	},
	"cost_check":         withLocalDir(costcheck.Run),
	"regenerate_shot":    withLocalDir(regenerateshot.Run),
	"accept_shot":        withLocalDir(acceptshot.Run),
	"apply_montage":      applymontage.Run,
	"build_animatic":     buildanimatic.Run,
	"build_review":       buildreview.Run,
	"contact_sheet":      contactsheet.Run,
	"cut_speech":         cutspeech.Run,
	"derive_shot":        deriveshot.Run,
	"export_edit_bundle": exportbundle.Run,
}

// withLocalDir — инструмент, которому нужен каталог состояния (наблюдения цен cost_check).
func withLocalDir(run func(ctx context.Context, root string, args []string, localDir string) toolcli.Output) contextTool {
	return func(ctx context.Context, root string, args []string) toolcli.Output {
		dir, err := LocalDir()
		if err != nil {
			return toolcli.Output{Code: 1, Stderr: toolrt.TextMode(err.Error() + "\n")}
		}
		return run(ctx, root, args, dir)
	}
}

// projectFree — действия инструментов без проекта: вход к
// провайдеру со страницы «Инструменты» выполняется без выбранного клипа.
var projectFree = map[string]map[string]bool{"media_request": mediarequest.ProjectFreeActions}

// Available — есть ли инструмент с таким именем в реестре приложения.
func Available(name string) bool {
	_, ok := registry[name]
	_, withContext := contextual[name]
	return ok || withContext
}

// resolve — абсолютный путь, ссылки разыменованы в существующей
// части, несуществующий хвост добавляется как есть.
func resolve(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	rest := []string{}
	for current := absolute; ; current = filepath.Dir(current) {
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			return filepath.Join(append([]string{resolved}, rest...)...)
		}
		if filepath.Dir(current) == current {
			return absolute
		}
		rest = append([]string{filepath.Base(current)}, rest...)
	}
}

// quote — строка в кавычках JSON (без экранирования HTML) для строки запуска.
func quote(part string) string {
	var builder strings.Builder
	encoder := json.NewEncoder(&builder)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(part)
	return strings.TrimSuffix(builder.String(), "\n")
}

// Run — tools.run: проверка имени, выбор проекта и запуск инструмента из реестра. Ошибка —
// отказ вызова (неверное или неизвестное имя), renderer получает его как ошибку метода;
// отказ самого инструмента — Result с ненулевым кодом.
func Run(project, name string, args []string) (Result, error) {
	return RunContext(context.Background(), project, name, args)
}

// RunContext — Run с отменой: инструменты платной попытки прерывают вызов сервиса и ожидание.
// Отменённый запуск возвращает Code nil, как процесс, завершённый сигналом.
func RunContext(ctx context.Context, project, name string, args []string) (Result, error) {
	if !toolName.MatchString(name) {
		return Result{}, errors.New(textToolNameInvalid(name))
	}
	run, ok := registry[name]
	if withContext, found := contextual[name]; found {
		ok = true
		run = func(root string, args []string) toolcli.Output { return withContext(ctx, root, args) }
	}
	if !ok {
		return Result{}, errors.New(textToolUnknown(name))
	}
	parts := []string{name}
	finish := func(code int, stdout, stderr string) (Result, error) {
		quoted := make([]string, len(parts))
		for index, part := range parts {
			quoted[index] = quote(part)
		}
		return Result{Code: &code, Stdout: stdout, Stderr: stderr, Command: strings.Join(quoted, " ")}, nil
	}
	if project == "" {
		parts = append(parts, args...)
		if len(args) > 0 && projectFree[name][args[0]] {
			output := run("", append([]string(nil), args...))
			return finish(output.Code, output.Stdout, output.Stderr)
		}
		return finish(2, "", toolrt.TextMode(textNoProject+"\n"))
	}
	root := resolve(project)
	parts = append(append(parts, "--project", root), args...)
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return finish(2, "", toolrt.TextMode(textProjectNotFound(root)+"\n"))
	}
	output := run(root, append([]string(nil), args...))
	if ctx.Err() != nil {
		result, err := finish(output.Code, output.Stdout, output.Stderr)
		result.Code = nil
		return result, err
	}
	return finish(output.Code, output.Stdout, output.Stderr)
}

// String — краткое описание результата для журналов.
func (r Result) String() string {
	code := "null"
	if r.Code != nil {
		code = fmt.Sprint(*r.Code)
	}
	return r.Command + " → " + code
}
