package montage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/jobs"
	"songframe/internal/projectfs"
)

// sourceVersion читает сохранённую версию без подстановки текущего файла.
// Старый черновик можно исправить, но исполняемая операция требует явного выбора версии.
func sourceVersion(value *dynvalue.Object, required bool) (string, error) {
	raw, present := value.Get("source_sha256")
	if !present && !required {
		return "", nil
	}
	text, ok := raw.(string)
	if !ok || !sha256Pattern.MatchString(text) {
		return "", errors.New("Выберите материал и музыку заново: в черновике не сохранена корректная версия источника.")
	}
	return strings.ToLower(text), nil
}

// sourceRevision связывает исходный путь с выбранными байтами и отдельной копией задания.
type sourceRevision struct{ path, sha, pinned string }

// draftSources сверяет фактические байты всех выбранных входов до записи и запуска задания.
// Вызывающий удерживает projectfs: дескриптор манифеста сам по себе не удостоверяет файл.
func draftSources(project string, draft checkedDraft) ([]sourceRevision, error) {
	items := append(append([]*dynvalue.Object{}, draft.clips...), draft.audio)
	result := make([]sourceRevision, 0, len(items))
	for _, item := range items {
		digest, err := sourceVersion(item, true)
		if err != nil {
			return nil, err
		}
		path, err := projectPath(project, item.Value("path"), true)
		if err != nil {
			return nil, err
		}
		actual, err := fileHash(path)
		if err != nil {
			return nil, err
		}
		if actual != digest {
			return nil, sourceChanged(item.Value("path").(string))
		}
		result = append(result, sourceRevision{path: item.Value("path").(string), sha: digest})
	}
	return result, nil
}

// sourceChanged объясняет отказ до нового явного выбора материала в редакторе.
func sourceChanged(path string) error {
	return fmt.Errorf("Материал %s изменился или недоступен. Выберите его заново перед экспортом или применением.", path)
}

// exportRevision содержит только входы этого задания и его собственные копии/рецепт.
// Он живёт до завершения задания; отдельный проектный журнал для временной пробы не нужен.
type exportRevision struct {
	sources           []sourceRevision
	snapshot          *projectfs.Snapshot
	recipe, recipeSHA string
}

// verify проверяет живые источники и байты закреплённых копий перед исполнением и публикацией.
// Снимок ограничен реестром и манифестами выбранных сцен, не посторонними рабочими пакетами.
func (r exportRevision) verify(project string) error {
	if err := r.snapshot.Verify(project); err != nil {
		return err
	}
	for _, item := range r.sources {
		for _, name := range []string{item.path, item.pinned} {
			path, err := projectPath(project, name, true)
			if err != nil {
				return sourceChanged(item.path)
			}
			digest, err := fileHash(path)
			if err != nil {
				return err
			}
			if digest != item.sha {
				return sourceChanged(item.path)
			}
		}
	}
	digest, err := fileHash(filepath.Join(project, filepath.FromSlash(r.recipe)))
	if err != nil {
		return err
	}
	if digest != r.recipeSHA {
		return errors.New("Рецепт пробы изменился после запуска. Повторите экспорт.")
	}
	return nil
}

// Export закрепляет выбранные байты в существующей папке review-manual и передаёт
// build_review только эти пути. Готовый файл появляется после повторной сверки исходников.
func (s *Service) Export(project string, draft any) (Export, error) {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(project); err != nil {
		return Export{}, err
	}
	view, err := viewProjectLocked(project)
	if err != nil {
		return Export{}, err
	}
	checked, err := validate(project, draft, true, view, true)
	if err != nil {
		return Export{}, err
	}
	sources, err := draftSources(project, checked)
	if err != nil {
		return Export{}, err
	}
	selected := map[string]bool{"plan/scenes.json": true}
	for _, clip := range checked.clips {
		selected["assets/shots/"+clip.Value("scene").(string)+"/manifest.json"] = true
	}
	snapshot, err := projectfs.SnapshotProjectSelected(project, func(name string) bool { return selected[name] })
	if err != nil {
		return Export{}, err
	}
	folder := "plan/batches/review-manual-" + RandomUUID()
	base := filepath.Join(project, filepath.FromSlash(folder))
	if err := os.MkdirAll(filepath.Dir(base), 0o700); err != nil {
		return Export{}, err
	}
	if err := os.Mkdir(base, 0o700); err != nil {
		return Export{}, err
	}
	started := false
	defer func() {
		if !started {
			_ = os.RemoveAll(base)
		}
	}()
	if err := writeDraft(project, folder+"/montage.json", draft); err != nil {
		return Export{}, err
	}
	for index := range sources {
		item := &sources[index]
		item.pinned = fmt.Sprintf("%s/sources/input-%03d%s", folder, index, filepath.Ext(item.path))
		if err := projectfs.CopyVerifiedFile(filepath.Join(project, filepath.FromSlash(item.path)), filepath.Join(project, filepath.FromSlash(item.pinned)), item.sha); err != nil {
			return Export{}, err
		}
	}
	shots := &dynvalue.Array{Items: []any{}}
	for index, clip := range checked.clips {
		shot := dynvalue.NewObject()
		for _, key := range []string{"scene", "path", "kind", "source_start_frame", "source_end_frame_exclusive"} {
			if key == "path" {
				shot.Set(key, sources[index].pinned)
			} else {
				shot.Set(key, clip.Value(key))
			}
		}
		shots.Items = append(shots.Items, shot)
	}
	audio := dynvalue.NewObject()
	audio.Set("path", sources[len(sources)-1].pinned)
	audio.Set("start_frame", checked.audio.Value("start_frame"))
	recipe := dynvalue.NewObject()
	recipe.Set("schema_version", 1.0)
	recipe.Set("shots", shots)
	recipe.Set("audio", audio)
	spec := folder + "/review-spec.json"
	if err := writeDraft(project, spec, recipe); err != nil {
		return Export{}, err
	}
	recipeSHA, err := fileHash(filepath.Join(project, filepath.FromSlash(spec)))
	if err != nil {
		return Export{}, err
	}
	revision := exportRevision{sources: sources, snapshot: snapshot, recipe: spec, recipeSHA: recipeSHA}
	video := folder + "/review.mp4"
	pending := folder + "/pending-review.mp4"
	args := []string{"--spec", filepath.Join(project, filepath.FromSlash(spec)), "--output", filepath.Join(project, filepath.FromSlash(pending))}
	step := toolStep(project, "build_review", textExportStep, args, s.run)
	execute := step.Run
	step.Run = func(ctx context.Context, journal *jobs.StepContext) error {
		pendingVideo := filepath.Join(project, filepath.FromSlash(pending))
		pendingJSON := strings.TrimSuffix(pendingVideo, ".mp4") + ".json"
		defer os.Remove(pendingVideo)
		defer os.Remove(pendingJSON)
		if err := verifyExportStart(ctx, project, revision); err != nil {
			return err
		}
		if err := execute(ctx, journal); err != nil {
			return err
		}
		lock := projectfs.LockProject(project)
		defer lock.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := projectfs.CheckWrite(project); err != nil {
			return err
		}
		if err := revision.verify(project); err != nil {
			return err
		}
		return publishExport(ctx, project, video, pendingVideo, pendingJSON)
	}
	job, err := s.jobs.Start(jobs.Spec{Kind: jobs.KindReview, Title: textExportTitle(checked.name), Project: project, Steps: []jobs.Step{step}})
	if err != nil {
		return Export{}, err
	}
	started = true
	result := Export{Job: job, Video: video}
	// Неудавшийся Start оставляет предыдущую связь, успешный запуск заменяет её даже
	// при быстром завершении: актуальный статус ViewProject получит у менеджера.
	s.mu.Lock()
	s.exports[projectKey(project)] = result
	s.mu.Unlock()
	return result, nil
}

// verifyExportStart освобождает общую границу до длительного подставного или штатного runner.
func verifyExportStart(ctx context.Context, project string, revision exportRevision) error {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	return revision.verify(project)
}

// publishExport переносит только проверенный результат в новое собственное назначение.
// JSON идёт первым: без MP4 он не обозначает готовую пробу; отказ переноса видео удаляет JSON.
func publishExport(ctx context.Context, project, video, pendingVideo, pendingJSON string) error {
	manifest, err := readObject(pendingJSON, "описание готовой пробы")
	if err != nil {
		return err
	}
	digest, err := fileHash(pendingVideo)
	if err != nil {
		return err
	}
	if !dynvalue.StrictEqual(manifest.Value("video_sha256"), digest) || !(dynvalue.ToNumber(manifest.Value("total_frames")) > 0) {
		return errors.New(textExportUnconfirmed)
	}
	target := filepath.Join(project, filepath.FromSlash(video))
	targetJSON := strings.TrimSuffix(target, ".mp4") + ".json"
	for _, name := range []string{target, targetJSON} {
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			if err != nil {
				return err
			}
			return errors.New("Результат этого экспорта уже существует.")
		}
	}
	manifest.Set("output", target)
	if err := projectfs.WriteFile(pendingJSON, encode(manifest), 0); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(pendingJSON, targetJSON); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		_ = os.Remove(targetJSON)
		return err
	}
	if err := os.Rename(pendingVideo, target); err != nil {
		_ = os.Remove(targetJSON)
		return err
	}
	return nil
}
