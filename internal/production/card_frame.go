package production

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"songframe/internal/acceptshot"
	"songframe/internal/dynvalue"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediacmd"
)

// CardFrame — картинка карточки принятого плана: абсолютный путь к существующему файлу и метка
// версии для адреса картинки. Версия нужна, потому что файлы опор лежат под прежними именами и
// после замены комплекта WebView иначе показал бы старую картинку: это sha256 выбранного входа
// (у кадра видео — sha256 принятого видео); пустая, если манифест её не хранит.
type CardFrame struct {
	Path    string
	Version string
}

// cardFrameWidth — ширина кадра видео в кэше карточек, пикселей.
const cardFrameWidth = 640

// cardFrameTimeout — предел одного извлечения кадра из видео.
const cardFrameTimeout = 20 * time.Second

// cardFrameFolder — подпапка каталога состояния приложения с кадрами видео для карточек.
const cardFrameFolder = "card-frames"

// supportSlot — слоты входов-опор: первый, последний и промежуточные кадры.
var supportSlot = regexp.MustCompile(`^(first_image|tail_image|keyframe_\d+)$`)

// extractCardFrame достаёт первый кадр видео в JPEG заданной ширины; переменная подменяется в
// тестах, чтобы не запускать FFmpeg.
var extractCardFrame = func(ctx context.Context, video, target string, width int) error {
	result, err := mediacmd.Run(ctx, mediacmd.FFmpeg(), "-hide_banner", "-loglevel", "error", "-y", "-i", video,
		"-frames:v", "1", "-vf", fmt.Sprintf("scale=%d:-2", width), "-q:v", "3", "-f", "image2", "-c:v", "mjpeg", target)
	if err != nil {
		return err
	}
	if info, statErr := os.Stat(target); result.Code != 0 || statErr != nil || info.Size() == 0 {
		return fmt.Errorf("FFmpeg не извлёк первый кадр: %s", mediacmd.Tail(result.Stderr, 2000))
	}
	return nil
}

// failedCardFrames — sha256 видео, из которых кадр не извлёкся (нет FFmpeg, битое видео): память
// процесса, чтобы не запускать FFmpeg при каждом чтении списка. После перезапуска попытка повторится.
var failedCardFrames sync.Map

// CardFrameFor — картинка карточки плана по манифесту его принятого комплекта в папке assetDir:
//   - среди входов есть опора (слот first_image, tail_image или keyframe_N, роль «Первый кадр»,
//     «Последний кадр» или «Промежуточный кадр», любое изображение у сборки из опор) — первая опора,
//     слот first_image предпочтительнее;
//   - иначе — первый кадр принятого видео (accepted_edit.video), вынутый FFmpeg в кэш каталога
//     состояния приложения card-frames/<sha256 видео>.jpg; файл кэша уже есть — берётся он.
//
// Референсы, места и исходное видео правки картинкой карточки не бывают. ok=false — картинки нет:
// у комплекта нет опор и видео, видео не читается или кадр не извлёкся. В клип ничего не пишется.
// Карточки не показывают видео: десятки видео в сетке держали бы по декодеру на каждую.
func CardFrameFor(project, assetDir string, manifest any) (CardFrame, bool) {
	if support := supportInput(manifest); support != nil {
		if path, ok := descriptorFile(project, assetDir, support); ok {
			version, _ := dynvalue.Get(support, "sha256").(string)
			return CardFrame{Path: path, Version: version}, true
		}
	}
	return videoCardFrame(project, assetDir, manifest)
}

// supportInput — описание первой опоры среди входов запроса (generation.inputs манифеста): вход
// со слотом first_image, иначе первый вход-изображение, признанный опорой; nil — опор нет.
func supportInput(manifest any) any {
	inputs, _ := dynvalue.AsArray(dynvalue.GetPath(manifest, "generation", "inputs"))
	static := dynvalue.StrictEqual(dynvalue.Get(manifest, "kind"), "static_video")
	roles := acceptshot.SupportRoleLabels()
	var first any
	for _, item := range inputs {
		path, _ := dynvalue.Get(item, "path").(string)
		if !imageInput.MatchString(path) {
			continue
		}
		slot, _ := dynvalue.Get(item, "slot").(string)
		role, _ := dynvalue.Get(item, "role").(string)
		if !static && !supportSlot.MatchString(slot) && !slices.Contains(roles, role) {
			continue
		}
		if slot == "first_image" {
			return item
		}
		if first == nil {
			first = item
		}
	}
	return first
}

// descriptorFile — абсолютный путь файла дескриптора манифеста (path, root asset или source) и
// признак, что это существующий обычный файл внутри папки комплекта или source.
func descriptorFile(project, assetDir string, item any) (string, bool) {
	path, ok := dynvalue.Get(item, "path").(string)
	if !ok || path == "" || !filepath.IsLocal(filepath.FromSlash(path)) {
		return "", false
	}
	base := assetDir
	if dynvalue.StrictEqual(dynvalue.Get(item, "root"), "source") {
		base = filepath.Join(project, "source")
	}
	full := filepath.Join(base, filepath.FromSlash(path))
	if info, err := os.Stat(full); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return full, true
}

// videoCardFrame — первый кадр принятого видео из кэша; при отсутствии в кэше извлекает его
// атомарно (временный файл и rename). Не записывает ничего в проект.
func videoCardFrame(project, assetDir string, manifest any) (CardFrame, bool) {
	video := dynvalue.GetPath(manifest, "accepted_edit", "video")
	sha, _ := dynvalue.Get(video, "sha256").(string)
	source, ok := descriptorFile(project, assetDir, video)
	// sha идёт в имя файла кэша: только шестнадцатеричная строка, без разделителей путей.
	if !ok || !hexSHA.MatchString(sha) {
		return CardFrame{}, false
	}
	if _, failed := failedCardFrames.Load(sha); failed {
		return CardFrame{}, false
	}
	state, err := mediaadapters.StateDir()
	if err != nil {
		return CardFrame{}, false
	}
	folder := filepath.Join(state, cardFrameFolder)
	target := filepath.Join(folder, sha+".jpg")
	if info, err := os.Stat(target); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
		return CardFrame{Path: target, Version: sha}, true
	}
	if err := writeCardFrame(source, folder, target); err != nil {
		failedCardFrames.Store(sha, struct{}{})
		return CardFrame{}, false
	}
	return CardFrame{Path: target, Version: sha}, true
}

// hexSHA — sha256 в шестнадцатеричной записи.
var hexSHA = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// writeCardFrame извлекает первый кадр video в target через временный файл рядом: недописанный
// кадр под своим именем не появляется.
func writeCardFrame(video, folder, target string) error {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(folder, ".frame-*.jpg")
	if err != nil {
		return err
	}
	temporary.Close()
	defer os.Remove(temporary.Name())
	ctx, cancel := context.WithTimeout(context.Background(), cardFrameTimeout)
	defer cancel()
	if err := extractCardFrame(ctx, video, temporary.Name(), cardFrameWidth); err != nil {
		return err
	}
	if info, err := os.Stat(temporary.Name()); err != nil || info.Size() == 0 {
		return errors.New("кадр не записан")
	}
	return os.Rename(temporary.Name(), target)
}

// kitVersion — метка версии комплекта для адресов его картинок: sha256 принятого видео.
func kitVersion(manifest any) string {
	sha, _ := dynvalue.GetPath(manifest, "accepted_edit", "video", "sha256").(string)
	return strings.TrimSpace(sha)
}
