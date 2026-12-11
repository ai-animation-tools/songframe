package exportbundle

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/toolrt"
)

// makeDirs — папка вместе с недостающими родителями; существующая папка не ошибка. Права — 0o777
// с учётом umask.
func makeDirs(path string) error {
	if err := os.MkdirAll(path, 0o777); err != nil {
		return toolrt.OSErrorFrom(err, path)
	}
	return nil
}

// contextReader — источник копирования, останавливающийся при отмене задания между блоками.
type contextReader struct {
	ctx    context.Context
	source io.Reader
}

// Read — чтение очередного блока, если задание не отменено.
func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(buffer)
}

// copyFile — копия содержимого потоком (ссылка на файл разыменована), права цели — по умолчанию.
// Копия файла на самого себя — исключение toolrt OSError «это один и тот же файл»: иначе открытие цели
// обнулило бы исходник.
func copyFile(ctx context.Context, source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return toolrt.OSErrorFrom(err, source)
	}
	defer input.Close()
	from, err := input.Stat()
	if err != nil {
		return toolrt.OSErrorFrom(err, source)
	}
	if to, err := os.Stat(destination); err == nil && os.SameFile(from, to) {
		return toolrt.New(toolrt.OSError, "это один и тот же файл: "+toolrt.Repr(source)+" и "+toolrt.Repr(destination))
	}
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return toolrt.OSErrorFrom(err, destination)
	}
	_, err = io.Copy(output, contextReader{ctx, input})
	if closed := output.Close(); err == nil {
		err = closed
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return toolrt.OSErrorFrom(err, destination)
	}
	return nil
}

// copier — состояние копирования медиа: уже скопированные пути проекта и их пути в пакете.
type copier struct {
	ctx          context.Context
	root, target string
	// liveRoot нужен только внешним относительным ссылкам: перенос рабочей копии
	// не должен перенаправлять «../песня» в соседей временного каталога.
	liveRoot string
	copied   map[string]any
}

// parentOf — родитель пути отсечением последнего компонента, без разбора «..»: filepath.Dir
// схлопнул бы его лексически, и тогда папка media/ при пути «../x» не создавалась бы.
func parentOf(path string) string {
	return strings.TrimSuffix(strings.TrimSuffix(path, toolrt.PathName(path)), string(filepath.Separator))
}

// take копирует файл проекта в media/ и возвращает путь внутри пакета. Повтор того же
// пути не копирует заново, пустой путь возвращается как есть. Путь пишется через «/» на любой ОС:
// пакет передают между машинами монтажёра.
func (c *copier) take(path any) (any, error) {
	key, err := toolrt.HashKey(path)
	if err != nil {
		return nil, err
	}
	if !toolrt.Truthy(path) {
		return path, nil
	}
	if known, ok := c.copied[key]; ok {
		return known, nil
	}
	text, ok := path.(string)
	if !ok {
		_, err := pathJoin(c.root, path)
		return nil, err
	}
	source := toolrt.JoinPath(c.root, text)
	if c.liveRoot != "" && !filepath.IsLocal(filepath.FromSlash(text)) {
		source = toolrt.JoinPath(c.liveRoot, text)
	}
	// Снимок хранит файлы, без пустых промежуточных папок. Для чтения схлопываем
	// «sub/../», сохраняя исходную запись пути в таблицах и относительном назначении.
	source = toolrt.ResolvePath(source)
	if !toolrt.IsFile(source) {
		return nil, toolrt.New(toolrt.ValueError, textFileMissing+text)
	}
	destination := toolrt.JoinPath(c.target, "media", text)
	if !toolrt.IsRelativeTo(toolrt.ResolvePath(destination), c.target) {
		return nil, toolrt.New(toolrt.OSError, "Копия материала должна оставаться внутри папки пакета: "+text)
	}
	if err := makeDirs(parentOf(destination)); err != nil {
		return nil, err
	}
	if err := copyFile(c.ctx, source, destination); err != nil {
		return nil, err
	}
	relative, err := toolrt.RelativeTo(destination, c.target)
	if err != nil {
		return nil, err
	}
	result := filepath.ToSlash(relative)
	c.copied[key] = result
	return result, nil
}

// copyAll — песня, референсы и файлы планов копируются в media/, пути в bundle
// переписываются на относительные к пакету. Возвращает число разных скопированных файлов.
func copyAll(ctx context.Context, bundle *toolrt.Dict, root, target, liveRoot string) (int, error) {
	c := &copier{ctx: ctx, root: root, target: target, liveRoot: liveRoot, copied: map[string]any{}}
	if err := visitMedia(bundle, c.take, true); err != nil {
		return 0, err
	}
	return len(c.copied), nil
}

// visitMedia задаёт единый состав файлов для проверки ссылок и копирования: оба
// режима обязаны читать те же источники и не терять дополнительные входы плана.
func visitMedia(bundle *toolrt.Dict, take func(any) (any, error), rewrite bool) error {
	song, err := take(bundle.Value("song"))
	if err != nil {
		return err
	}
	bundle.Set("song", song)
	references, ok := bundle.Value("references").(*toolrt.Dict)
	if !ok {
		return toolrt.Raise(toolrt.AttributeError, "ожидается объект, получено: %s", toolrt.TypeName(bundle.Value("references")))
	}
	for _, key := range references.Keys() {
		reference := references.Value(key)
		path, err := toolrt.GetItem(reference, "path")
		if err != nil {
			return err
		}
		taken, err := take(path)
		if err != nil {
			return err
		}
		reference.(*toolrt.Dict).Set("path", taken)
	}
	for _, row := range rowsOf(bundle) {
		for _, key := range []string{"original", "accepted_clip", "rebuild_input", "prompt", "request", "speech_wav", "audio_recipe", "card"} {
			if value := row.Value(key); toolrt.Truthy(value) {
				taken, err := take(value)
				if err != nil {
					return err
				}
				row.Set(key, taken)
			}
		}
		inputs, _ := row.Value("inputs").([]any)
		taken := make([]any, 0, len(inputs))
		for _, input := range inputs {
			path, err := take(input)
			if err != nil {
				return err
			}
			taken = append(taken, path)
		}
		if rewrite {
			row.Set("inputs", taken)
		}
	}
	return nil
}
