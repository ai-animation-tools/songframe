package scenarioworkflow

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"songframe/internal/dynvalue"
	"songframe/internal/mediafile"
	"songframe/internal/scenarioapply"
	"songframe/internal/sources"
)

// taskImages формирует подписи независимо от отправки файлов. Автор выбирает
// пути внутри source текущего проекта, не номера строк или коды прошлых частей.
func (w *Workflow) taskImages(b *proposalBasis, paths []string) (*dynvalue.Array, []string, error) {
	c := b.cast
	manifest := dynvalue.NewObject()
	manifest.Set("references", c.references)
	labels := sources.ManifestFiles(manifest)
	images := c.images
	if b.pass == "cast" {
		images = c.available
	}
	views := &dynvalue.Array{Items: []any{}}
	byPath := map[string][]*dynvalue.Object{}
	digests := map[string]string{}
	add := func(path, entity, digest string) {
		info, known := labels[path]
		if !known {
			info.Label = entity
		}
		item := dynvalue.NewObject()
		item.Set("entity", entity)
		item.Set("path", path)
		item.Set("label", info.Label)
		item.Set("view", info.View)
		item.Set("note", info.Note)
		views.Items = append(views.Items, item)
		byPath[path] = append(byPath[path], item)
		digests[path] = digest
	}
	for _, view := range images.Items {
		path := optionalString(dynvalue.Get(view, "path"))
		add(path, optionalString(dynvalue.Get(view, "entity")), optionalString(dynvalue.Get(view, "digest")))
	}
	// В описи могут быть другие ракурсы уже созданной карточки.
	for _, ref := range arrayItems(c.references) {
		for _, file := range arrayItems(dynvalue.Get(ref, "files")) {
			path := optionalString(dynvalue.Get(file, "path"))
			if len(byPath[path]) == 0 {
				add(path, optionalString(dynvalue.Get(ref, "id")), optionalString(dynvalue.Get(file, "sha256")))
			}
		}
	}
	if len(paths) == 0 {
		return views, nil, nil
	}
	root := b.story.current.project
	dir, err := w.imageDirectory(root, "scenario-"+b.pass)
	if err != nil {
		return nil, nil, err
	}
	var files []string
	budget := w.imageBudget()
	for _, path := range paths {
		rows := byPath[path]
		if len(rows) == 0 {
			return nil, nil, errors.New("Выберите изображение из текущего клипа.")
		}
		if rows[0].Has("attachment") {
			continue
		}
		relative, err := sourcePath(root, path)
		if err != nil {
			return nil, nil, err
		}
		data, err := scenarioapply.ReadFile(root, relative)
		if err != nil {
			return nil, nil, err
		}
		if data == nil || digestText(data) != digests[path] {
			return nil, nil, sourceChanged(root, relative, textSourceImageChanged)
		}
		payload, err := mediafile.ShrinkJPEGFrom(bytes.NewReader(data), checkImageSide, checkImageQuality)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", relative, err)
		}
		if !imageFits(len(files), len(payload), budget) {
			return nil, nil, errors.New("Выбранные изображения не помещаются в запрос. Снимите часть вложений.")
		}
		file := filepath.Join(dir, fmt.Sprintf("I%02d.jpg", len(files)+1))
		if err := os.WriteFile(file, payload, 0600); err != nil {
			return nil, nil, err
		}
		files = append(files, file)
		budget -= len(payload)
		for _, row := range rows {
			row.Set("attachment", float64(len(files)))
		}
	}
	return views, files, nil
}

// imageFits одинаково считает границы для явного выбора и добровольной проверки.
func imageFits(count, size, remaining int) bool {
	return count < checkImagesMax && size <= checkImageFileMax && size <= remaining
}
