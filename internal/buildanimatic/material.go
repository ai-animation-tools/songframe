package buildanimatic

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/animaticfresh"
	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// audioDuration — подмена только чтения звука для синтетических проверок сборки.
var audioDuration = decodedAudioDuration

// checkPlanAudio проверяет длительность уже выбранной песни вне общей блокировки проекта.
func checkPlanAudio(ctx context.Context, root string, prepared *plan) error {
	duration, err := audioDuration(ctx, toolrt.JoinPath(root, prepared.track))
	if err != nil {
		return err
	}
	end, err := toolrt.NewDecimal(prepared.shots[len(prepared.shots)-1].Value("end"))
	if err != nil {
		return err
	}
	difference, err := duration.Sub(end)
	if err != nil {
		return err
	}
	step, _ := toolrt.DecimalInt(1).Div(toolrt.DecimalInt(prepared.fps))
	if order, err := difference.Abs().Cmp(step); err != nil {
		return err
	} else if order > 0 {
		return toolrt.New(toolrt.ValueError, textEndMismatch)
	}
	return nil
}

// pinMaterial копирует один выбранный вход с сохранением относительного пути в staging.
// Сверка копируемых байтов связывает ключ кэша с тем, что фактически прочитает исполнитель.
func pinMaterial(root, pinned, name, digest string) error {
	source, err := local(root, name)
	if err != nil {
		return err
	}
	target := filepath.Join(pinned, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	return projectfs.CopyVerifiedFile(source, target, digest)
}

// pinShot закрепляет оба изображения карточки опор либо единственный видео/PNG-вход.
func pinShot(root, pinned string, shot *toolrt.Dict) error {
	if err := pinMaterial(root, pinned, toolrt.Str(shot.Value("path")), toolrt.Str(shot.Value("sha256"))); err != nil {
		return err
	}
	if shot.Value("media") == "keyframes" {
		return pinMaterial(root, pinned, toolrt.Str(shot.Value("path_last")), toolrt.Str(shot.Value("sha256_last")))
	}
	return nil
}

// verifyPinnedShot не даёт подставному либо ошибочному исполнителю удостоверить чужие
// байты квитанцией старого рецепта; обычный исполнитель читает эти копии без записи.
func verifyPinnedShot(root string, shot *toolrt.Dict) error {
	for _, pair := range [][2]string{{"path", "sha256"}, {"path_last", "sha256_last"}} {
		if !shot.Has(pair[0]) {
			continue
		}
		digest, err := sha(filepath.Join(root, filepath.FromSlash(toolrt.Str(shot.Value(pair[0])))))
		if err != nil {
			return err
		}
		if !toolrt.Equal(digest, shot.Value(pair[1])) {
			return toolrt.New(toolrt.ValueError, textInputChanged)
		}
	}
	return nil
}

// checkSelectedMaterials повторно использует владельца свежести аниматика: он заново
// выбирает эффект/принятый клип и текущие опоры. Проверка только старых путей не замечает
// нового материала по другому пути. Промежуточный манифест не сохраняется в проект.
func checkSelectedMaterials(root string, shots []*toolrt.Dict, prepared *plan, registryDigest string, inputs *toolrt.Dict) error {
	list := make([]any, len(shots))
	hashes := toolcli.Record(prepared.track, prepared.trackSHA)
	for index, shot := range shots {
		list[index] = shot
		if sources, ok := shot.Value("card_sources").(*toolrt.Dict); ok {
			for _, name := range sources.Keys() {
				hashes.Set(name, sources.Value(name))
			}
		}
	}
	value := toolcli.Record("shots", list, "project_inputs", inputs, "scene_registry_sha256", registryDigest,
		"source_audio", prepared.track, "source_audio_sha256", prepared.trackSHA, "source_hashes", hashes)
	text, err := toolrt.DumpsJSON(value, toolrt.DumpOptions{})
	if err != nil {
		return err
	}
	parsed, err := dynvalue.Parse([]byte(text))
	if err != nil {
		return err
	}
	manifest, _ := dynvalue.AsObject(parsed)
	problems, err := animaticfresh.InputProblems(root, manifest)
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		return toolrt.New(toolrt.ValueError, textInputChanged+" "+strings.Join(problems, " "))
	}
	return nil
}
