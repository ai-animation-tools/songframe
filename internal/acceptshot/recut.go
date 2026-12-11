package acceptshot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"

	"songframe/internal/assetpackage"
	"songframe/internal/mediacmd"
	"songframe/internal/projectfs"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolrt"
)

// Тексты отказов смены участка принятого плана.
const (
	textRecutNoKit      = ": у плана нет принятого комплекта."
	textRecutNotVideo   = ": участок меняется только у плана, принятого из видео генерации или своего видео."
	textRecutNoOriginal = ": в комплекте нет оригинала original.mp4."
)

// Recut готовит новый участок из сохранённого original.mp4 вне общей блокировки.
// Каждый результат занимает отдельную ревизию с предыдущим манифестом: источники и история
// прежнего монтажа остаются пригодными для чтения. Новый комплект проверяется до публикации,
// а файлы и виды сохраняются существующим журналом с восстановлением после обрыва.
func Recut(ctx context.Context, root, shot string, cut CutPreview) (*toolrt.Dict, error) {
	root = toolrt.ResolvePath(root)
	lock := projectfs.LockProject(root)
	held := true
	defer func() {
		if held {
			lock.Unlock()
		}
	}()
	if err := projectfs.CheckWrite(root); err != nil {
		return nil, err
	}
	baseline, err := projectfs.SnapshotProject(root)
	if err != nil {
		return nil, err
	}
	registry, err := sceneregistry.Load(root)
	if err != nil {
		return nil, err
	}
	if err := sceneregistry.SameFPS(root, registry); err != nil {
		return nil, err
	}
	frames, err := windowFrames(registry, shot)
	if err != nil {
		return nil, err
	}
	fps := sceneregistry.FPS(registry.Value("fps"))
	kit := toolrt.JoinPath(root, "assets", "shots", shot)
	manifestPath := toolrt.JoinPath(kit, "manifest.json")
	if !toolrt.IsFile(manifestPath) {
		return nil, valueError(shot + textRecutNoKit)
	}
	if _, err := assetpackage.ValidatePackage(manifestPath, shot, root); err != nil {
		return nil, err
	}
	loaded, err := loadJSON(manifestPath)
	if err != nil {
		return nil, err
	}
	manifest := dict(loaded)
	edit := dict(manifest.Value("accepted_edit"))
	if !toolrt.Equal(manifest.Value("kind"), "generated_video") || edit == nil {
		return nil, valueError(shot + textRecutNotVideo)
	}
	original := toolrt.JoinPath(kit, "original.mp4")
	if !toolrt.IsFile(original) {
		return nil, valueError(shot + textRecutNoOriginal)
	}
	bounds := [2]toolrt.Int{toolrt.NewInt(cut.Start), toolrt.NewInt(cut.End)}
	speedText := cut.Speed
	if speedText == "" {
		speedText = "1"
	}
	options := Options{Cut: &bounds, Speed: speedText, SpeedParts: cut.SpeedParts, HoldFirst: toolrt.NewInt(cut.HoldFirst), HoldLast: toolrt.NewInt(cut.HoldLast)}
	// Отдельная копия закрепляет байты оригинала и старых ревизий до освобождения границы.
	candidate, err := os.MkdirTemp("", "songframe-recut-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(candidate)
	if err := CopyKit(kit, candidate); err != nil {
		return nil, err
	}
	if _, err := assetpackage.ValidatePackage(filepath.Join(candidate, "manifest.json"), shot, root); err != nil {
		return nil, err
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	revision := hex.EncodeToString(id[:])
	folder := filepath.Join(candidate, "revisions", revision)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, err
	}
	if err := copyFile(filepath.Join(candidate, "manifest.json"), filepath.Join(folder, "previous-manifest.json")); err != nil {
		return nil, err
	}
	original = filepath.Join(candidate, "original.mp4")
	lock.Unlock()
	held = false
	plan, err := planEdit(ctx, shot, original, frames, fps, root, options)
	if err != nil {
		return nil, err
	}
	videoName := "revisions/" + revision + "/video.mp4"
	partial := filepath.Join(candidate, filepath.FromSlash(videoName))
	if err := renderEdit(ctx, original, plan.filter, frames, partial, fps); err != nil {
		return nil, err
	}
	video, err := descriptor(candidate, videoName)
	if err != nil {
		return nil, err
	}
	speed, err := speedRecord(plan, fps)
	if err != nil {
		_ = os.Remove(partial)
		return nil, err
	}
	versionOutput, err := run(ctx, mediacmd.FFmpeg(), "-version")
	if err != nil {
		_ = os.Remove(partial)
		return nil, err
	}
	versionText, err := toolrt.DecodeUTF8(versionOutput)
	if err != nil {
		_ = os.Remove(partial)
		return nil, err
	}
	count := toolrt.IntFromBig(frames.Big())
	edit.Set("video", video)
	edit.Set("fps", toolrt.NewInt(fps))
	edit.Set("frames", count)
	edit.Set("duration_seconds", intFloat(frames.Big())/float64(fps))
	edit.Set("source_interval_seconds", plan.intervalSeconds)
	edit.Set("speed", speed)
	edit.Set("hold_first_seconds", intFloat(plan.holdFirst)/float64(fps))
	edit.Set("hold_last_seconds", intFloat(plan.holdLast)/float64(fps))
	edit.Set("montage_source", toolrt.DeepCopy(video))
	// Новая обрезка берёт оригинал генерации; источник и история старого Apply
	// сохраняются в прежних файлах и предыдущем манифесте, а не переназначаются задним числом.
	originalDesc, err := descriptor(candidate, "original.mp4")
	if err != nil {
		return nil, err
	}
	stage := toolrt.NewDict()
	stage.Set("input", "original.mp4")
	stage.Set("filter", plan.filter)
	stage.Set("frames", count)
	rebuild := dict(edit.Value("rebuild"))
	if rebuild == nil {
		rebuild = toolrt.NewDict()
		edit.Set("rebuild", rebuild)
	}
	rebuild.Set("source", originalDesc)
	rebuild.Set("stages", []any{stage})
	if lines := toolrt.SplitLines(versionText); len(lines) > 0 {
		rebuild.Set("ffmpeg_version", lines[0])
	}
	previous, err := descriptor(candidate, "revisions/"+revision+"/previous-manifest.json")
	if err != nil {
		return nil, err
	}
	montageRevision := toolrt.NewDict()
	montageRevision.Set("id", revision)
	montageRevision.Set("previous_manifest", previous)
	edit.Set("montage_revision", montageRevision)
	if generation := dict(manifest.Value("generation")); generation != nil {
		if media := dict(generation.Value("original_media")); media != nil {
			edit.Set("source_fps", media.Value("r_frame_rate"))
		}
	}
	edit.Set("source_frame_interval_exclusive", []any{toolrt.IntFromBig(plan.start), toolrt.IntFromBig(plan.end)})
	if err := writeJSON(filepath.Join(candidate, "manifest.json"), manifest); err != nil {
		return nil, err
	}
	if _, err := PublishKit(ctx, root, shot, candidate, "", true, false, baseline); err != nil {
		return nil, err
	}

	relative, _ := toolrt.RelativeTo(kit, root)
	result := toolrt.NewDict()
	result.Set("shot", shot)
	result.Set("target", relative)
	result.Set("frames", count)
	result.Set("video_sha256", video.Value("sha256"))
	return result, nil
}
