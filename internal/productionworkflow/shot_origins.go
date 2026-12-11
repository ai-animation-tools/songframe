package productionworkflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/production"
	"songframe/internal/projectfs"
)

// ownShotFrameNames выбирает из строки опоры только кадры принятого плана в собственной
// continuity попытки. Путь от проекта сохраняется, копии по ID и исходники сюда не входят.
func ownShotFrameNames(project, directory string, frame any) []string {
	prefix := rel(project, filepath.Join(directory, "continuity")) + "/"
	paths, _ := dynvalue.AsArray(dynvalue.Get(frame, "referencePaths"))
	paths = slices.Clone(paths)
	paths = append(paths, dynvalue.Get(frame, "copyOf"))
	names := []string{}
	for _, value := range paths {
		text, _ := value.(string)
		name, own := strings.CutPrefix(text, prefix)
		if own && shotFrameFile.MatchString(name) && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// frameOriginVersions удерживает происхождение до замены continuity при доработке описания.
// Отсутствие сведений остаётся отсутствием: старому PNG не приписывается нынешняя версия видео.
func frameOriginVersions(c *Context) map[string]production.FrameOrigin {
	result := map[string]production.FrameOrigin{}
	for _, frame := range c.FramePrompts.Items {
		for _, name := range ownShotFrameNames(c.Project, c.PackageDir, frame) {
			origin, _ := production.ReadFrameOrigin(c.PackageDir, name)
			result[name] = origin
		}
	}
	return result
}

// placeShotFrameOrigins готовит кадры вне общей границы и публикует PNG с квитанцией под ней.
// Источники и прежние файлы сверяются перед первой заменой. Внешний applyPackage уже владеет
// откатом попытки, поэтому отдельный журнал для этих производных данных не нужен.
func (w *Workflow) placeShotFrameOrigins(ctx context.Context, project, target string, frames []any) error {
	names := []string{}
	for _, frame := range frames {
		for _, name := range ownShotFrameNames(project, target, frame) {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		return nil
	}
	return w.localMedia(ctx, project, "Подготовка кадров описания", "description_frames", func(ctx context.Context) error {
		return w.prepareShotFrameOrigins(ctx, project, target, names)
	})
}

// prepareShotFrameOrigins выполняет извлечение и публикацию внутри одного отменяемого задания.
// Журнал применения остаётся владельцем отката пакета после ошибки или прерывания.
func (w *Workflow) prepareShotFrameOrigins(ctx context.Context, project, target string, names []string) error {
	staging, err := os.MkdirTemp("", "songframe-continuity-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	lock := projectfs.LockProject(project)
	origins := map[string]production.FrameOrigin{}
	selected := map[string]bool{rel(project, filepath.Join(target, "continuity", production.FrameOriginsFile)): true}
	for _, name := range names {
		match := shotFrameFile.FindStringSubmatch(name)
		source := acceptance.ReadAcceptedVideo(project, match[1])
		if source == nil {
			lock.Unlock()
			return errors.New(textShotFrameUnavailable(match[1]))
		}
		origins[name] = production.FrameOrigin{Shot: match[1], Position: match[2], SourceVideoPath: rel(project, source.VideoPath), SourceVideoSHA256: source.AcceptedVideoSha256}
		selected[rel(project, filepath.Join(project, "assets/shots", match[1], "manifest.json"))] = true
		selected[rel(project, source.VideoPath)] = true
		selected[rel(project, filepath.Join(target, "continuity", name))] = true
	}
	snapshot, err := projectfs.SnapshotProjectSelected(project, func(name string) bool { return selected[name] })
	if err == nil {
		err = snapshot.CopyTo(project, staging)
	}
	lock.Unlock()
	if err != nil {
		return err
	}
	prepared := map[string][]byte{}
	for _, name := range names {
		origin := origins[name]
		output := filepath.Join(staging, name)
		if err := w.options.ExtractFrame(ctx, filepath.Join(staging, filepath.FromSlash(origin.SourceVideoPath)), origin.Position, output, 0); err != nil {
			return errors.New(textShotFrameFailed(origin.Shot, err.Error()))
		}
		data, err := os.ReadFile(output)
		if err != nil {
			return err
		}
		origin.FrameSHA256 = digestHex(data)
		origins[name] = origin
		prepared[name] = data
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	lock = projectfs.LockProject(project)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	if err := snapshot.Verify(project); err != nil {
		return err
	}
	manifestPath := filepath.Join(target, "continuity", production.FrameOriginsFile)
	manifest := dynvalue.NewObject()
	// Повторное применение явного описания перестраивает производную квитанцию. Пригодные
	// дополнительные поля сохраняются; при отказе весь прежний файл возвращает applyPackage.
	if old, err := readJSON(manifestPath); err == nil {
		if object, ok := old.(*dynvalue.Object); ok {
			manifest = object
		}
	}
	manifest.Set("schema_version", float64(1))
	records, ok := manifest.Value("frames").(*dynvalue.Object)
	if !ok {
		records = dynvalue.NewObject()
	}
	defer lock.Changed()
	for _, name := range names {
		origin := origins[name]
		record, ok := records.Value(name).(*dynvalue.Object)
		if !ok {
			record = dynvalue.NewObject()
		}
		record.Set("shot", origin.Shot)
		record.Set("position", origin.Position)
		record.Set("source_video_path", origin.SourceVideoPath)
		record.Set("source_accepted_video_sha256", origin.SourceVideoSHA256)
		record.Set("frame_sha256", origin.FrameSHA256)
		records.Set(name, record)
		path := filepath.Join(target, "continuity", name)
		if current, err := os.ReadFile(path); err != nil || digestHex(current) != origin.FrameSHA256 {
			if err := projectfs.WriteFile(path, prepared[name], 0); err != nil {
				return err
			}
		}
	}
	manifest.Set("frames", records)
	return projectfs.WriteFile(manifestPath, []byte(dynvalue.Stringify(manifest)), 0)
}
