package songtiming

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"songframe/internal/components"
	"songframe/internal/filedigest"
	"songframe/internal/jobs"
	"songframe/internal/projectfs"
	"songframe/internal/songml"
)

// separate — шаг выделения вокала. Порядок публикации: полный
// трек декодируется и разделяется в памяти, WAV пишется во временный файл каталога попытки и
// переименовывается в vocals.wav, result.json пишется последним — только он делает попытку
// видимой. Перед каждой публикацией сверяется SHA исходника. Ошибка или отмена до итоговой
// записи удаляет каталог; после успешной публикации поздняя отмена не удаляет готовое.
func (s *Service) separate(ctx context.Context, step *jobs.StepContext, project, sourceSHA, output string) error {
	paths, err := s.ready(ctx, operationSeparate)
	if err != nil {
		return err
	}
	model := knownModels[0]
	modelPath := paths["voc-ft/model"]
	modelSHA, ok := filedigest.File(modelPath)
	if !ok || modelSHA != model.SHA256 {
		return errors.New("SHA-256 модели не совпадает с закреплённой версией. Скачайте модель заново.")
	}
	track := filepath.Join(project, "source", "track.mp3")
	started := time.Now()
	err = publishVocalAttempt(ctx, output, func() (metadata, error) {
		unchanged := func(stage string) error {
			digest, err := fileSHA256(track)
			if err != nil || digest != sourceSHA {
				return errors.New("Исходный трек изменился " + stage + ". Результат не опубликован.")
			}
			return nil
		}
		signal, err := songml.DecodeStereo(ctx, paths["ffmpeg/ffmpeg"], track)
		if err != nil {
			return metadata{}, err
		}
		step.Log(fmt.Sprintf("Декодировано: %.1f с stereo 44,1 кГц.\n", float64(len(signal[0]))/songml.VocalSampleRate))
		if err := components.PrepareORT(ctx, paths["ort-cpu/ort-library"]); err != nil {
			return metadata{}, err
		}
		session, err := songml.Open(ctx, modelPath, threads())
		if err != nil {
			return metadata{}, err
		}
		step.Log(fmt.Sprintf("ONNX Runtime %s, потоков: %d, загрузка модели %.1f с.\n", session.Version, session.Threads, session.LoadSeconds))
		vocals, err := session.Separate(ctx, signal, func(done, total int) {
			step.Log(fmt.Sprintf("Выделение вокала: %d/%d\n", done, total))
		})
		session.Close()
		if err != nil {
			return metadata{}, err
		}
		if err := unchanged("во время выделения вокала"); err != nil {
			return metadata{}, err
		}
		audio := filepath.Join(output, "vocals.wav")
		if err := writeWAV(audio, vocals); err != nil {
			return metadata{}, err
		}
		if err := unchanged("перед публикацией вокала"); err != nil {
			return metadata{}, err
		}
		audioSHA, err := fileSHA256(audio)
		if err != nil {
			return metadata{}, err
		}
		data := metadata{
			SchemaVersion: 1, SourceSHA256: sourceSHA, ModelID: model.ID, ModelSHA256: modelSHA, RecipeVersion: 1,
			SampleRate: songml.VocalSampleRate, Channels: 2, Samples: int64(len(vocals[0])), AudioFile: "vocals.wav",
			AudioSHA256: audioSHA, CreatedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000000-07:00"),
		}
		if err := unchanged("перед публикацией результата"); err != nil {
			return metadata{}, err
		}
		return data, nil
	}, projectfs.WriteJSON)
	if err == nil {
		step.Log(fmt.Sprintf("Готово за %.1f с: %s\n", time.Since(started).Seconds(), filepath.Join(output, "vocals.wav")))
	}
	return err
}

// publishVocalAttempt владеет каталогом попытки и границей её видимости. До последней
// записи отмена удаляет незавершённое; успешный publish сохраняет целый результат даже
// при поздней отмене. Подготовка и писатель подставляются офлайн без кодеков и моделей.
func publishVocalAttempt(ctx context.Context, output string, prepare func() (metadata, error), publish func(string, any) error) (resultErr error) {
	if err := os.MkdirAll(filepath.Dir(output), 0o700); err != nil {
		return err
	}
	if err := os.Mkdir(output, 0o700); err != nil {
		return err
	}
	defer func() {
		if resultErr != nil {
			_ = os.RemoveAll(output)
		}
	}()
	data, err := prepare()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return publish(filepath.Join(output, "result.json"), data)
}

// writeWAV пишет PCM16 во временный файл каталога и переименовывает его в итоговое имя.
func writeWAV(path string, signal [2][]float32) error {
	temporary := path + ".tmp"
	file, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(temporary)
	err = songml.WriteStereoWAV(file, signal)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(temporary, path)
}
