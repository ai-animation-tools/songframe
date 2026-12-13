package buildanimatic

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"songframe/internal/mediacmd"
	"songframe/internal/projectfs"
	"songframe/internal/projectviews"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// FragmentDirectory — отдельные результаты заданий просмотра, исключённые из Git.
// Каждый идентификатор задаёт ровно одну папку; завершённый файл больше не заменяется.
const FragmentDirectory = "plan/animatic/.cache/fragment"

// fragmentID принимает только идентификатор crypto/rand.Text без разделителей пути.
var fragmentID = regexp.MustCompile(`^[A-Z2-7]{26}$`)

// FragmentPath связывает заранее выбранный идентификатор задания с его относительным MP4.
// Сервис возвращает этот путь вместе с заданием, не извлекая результат из журнала сообщений.
func FragmentPath(id string) (string, error) {
	if !fragmentID.MatchString(id) {
		return "", toolrt.New(toolrt.ValueError, "Неверный идентификатор фрагмента.")
	}
	return FragmentDirectory + "/" + id + "/fragment.mp4", nil
}

// FragmentInputs фиксирует канонические входы задания до обновления представлений.
// Снимок не включает собственные выходы и согласования самостоятельной пробы; источники
// в source, комплекты, эффекты и рабочие опоры остаются под общей границей проекта.
func FragmentInputs(root string) (string, error) {
	root = toolrt.ResolvePath(root)
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(root); err != nil {
		return "", err
	}
	return fragmentInputsLocked(root)
}

// fragmentInputsLocked исключает только известные выходы update_scene_views и независимые
// решения пользователя. Сценарий и маркер входят содержательно через общих владельцев,
// поэтому оформление JSON и настройки генерации не отзывают пробу. Markdown исходников
// не исключается по расширению или имени.
func fragmentInputsLocked(root string) (string, error) {
	snapshot, err := projectfs.SnapshotProjectExcluding(root, func(name string) bool {
		switch name {
		case "plan/scenes.json", "plan/project.json", "ROADMAP.md", "plan/edit-list.md", "plan/storyboard.md", "plan/context/characters.md", "plan/audio/timing.md", "assets/shots/manifest.json", "plan/production-status.json", "plan/scenario-workflow.json":
			return true
		}
		for _, prefix := range []string{"plan/animatic/cards", "plan/animatic/latest"} {
			if name == prefix || strings.HasPrefix(name, prefix+"/") {
				return true
			}
		}
		parts := strings.Split(name, "/")
		return len(parts) == 4 && parts[0] == "assets" && parts[1] == "shots" && parts[3] == "README.md"
	})
	if err != nil {
		return "", err
	}
	registry, err := sceneregistry.AnimaticDigestFile(toolrt.JoinPath(root, sceneregistry.ScenesPath))
	if err != nil {
		return "", err
	}
	project, err := sceneregistry.LoadProject(root, false)
	if err != nil {
		return "", err
	}
	inputs, err := projectviews.ProjectInputs(project, true)
	if err != nil {
		return "", err
	}
	fps, err := sceneregistry.ProjectFPS(root)
	if err != nil {
		return "", err
	}
	// Частота маркера сверяется отдельно: ProjectInputs описывает печатные входы,
	// а несовпавшая с реестром сетка должна отозвать задание до чтения медиа.
	value := toolcli.Record("files", snapshot.Digest(nil), "registry", registry, "project", inputs, "fps", fps)
	text, err := toolrt.DumpsJSON(value, toolrt.DumpOptions{SortKeys: true, Compact: true})
	if err != nil {
		return "", err
	}
	data, err := toolrt.EncodeUTF8(text)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

// fragmentOptionCount сохраняет число повторов новой служебной опции: общий парсер
// оставляет только её последнее значение. После успешного разбора уникальные сокращения
// уже разрешены, но повтор не должен незаметно менять назначение или снимок задания.
func fragmentOptionCount(args []string, name string) int {
	count := 0
	for _, arg := range args {
		if arg == "--" {
			break
		}
		option, _, _ := strings.Cut(arg, "=")
		if strings.HasPrefix(option, "--fragment-") && strings.HasPrefix(name, option) {
			count++
		}
	}
	return count
}

// Ошибки снимка различают неверную команду и изменение проекта после запуска.
// В журнал задания уходит только объяснение выбранной причины.
var (
	errFragmentInputsUsage   = toolrt.New(toolrt.ValueError, "Снимок входов задаётся один раз вместе с идентификатором фрагмента и диапазоном.")
	errFragmentInputsInvalid = toolrt.New(toolrt.ValueError, "Неверный снимок входов фрагмента.")
	errFragmentInputsChanged = toolrt.New(toolrt.ValueError, "Входы фрагмента изменились после запуска задания; соберите фрагмент заново.")
)

// Тексты отказов сборки фрагмента.
const (
	textFragmentRange   = "Укажите первый и последний план фрагмента вместе (--from и --to)."
	textFragmentOnly    = "Фрагмент собирается без --plan-only."
	textFragmentOrder   = "Первый план фрагмента идёт позже последнего."
	textFragmentInvalid = "Фрагмент имеет неверный формат или длину."
)

// textFragmentUnknown — план фрагмента не найден в реестре.
func textFragmentUnknown(id string) string {
	return "План " + id + " не найден в сценарии."
}

// fragmentRange — индексы первого и последнего плана фрагмента [from, to] в порядке реестра.
func fragmentRange(shots []*toolrt.Dict, from, to string) (int, int, error) {
	first, last := -1, -1
	for index, shot := range shots {
		id := toolrt.Str(shot.Value("id"))
		if id == from {
			first = index
		}
		if id == to {
			last = index
		}
	}
	if first < 0 {
		return 0, 0, toolrt.New(toolrt.ValueError, textFragmentUnknown(from))
	}
	if last < 0 {
		return 0, 0, toolrt.New(toolrt.ValueError, textFragmentUnknown(to))
	}
	if first > last {
		return 0, 0, toolrt.New(toolrt.ValueError, textFragmentOrder)
	}
	return first, last, nil
}

// frameField — целое поле кадровой сетки плана (start_frame, end_frame_exclusive).
func frameField(shot *toolrt.Dict, key string) (int64, error) {
	value, err := toInt(shot.Value(key))
	if err != nil {
		return 0, err
	}
	frames, fits := value.Int64()
	if !fits {
		return 0, toolrt.Raise(toolrt.TypeError, "%s плана %s вне диапазона", key, toolrt.Repr(shot.Value("id")))
	}
	return frames, nil
}

// BuildFragment собирает отдельный просмотр from…to с новым собственным идентификатором.
// Входы закрепляются как у полной сборки; результат не меняет latest и приёмку планов.
func BuildFragment(ctx context.Context, root, from, to string, out func(line string) error) (*toolrt.Dict, error) {
	return buildFragmentID(ctx, root, from, to, rand.Text(), "", out)
}

// buildFragmentID принимает идентификатор, закреплённый за заданием до запуска.
// Короткий замок связывает выбор с копиями входов; звук и рендер работают вне него.
func buildFragmentID(ctx context.Context, root, from, to, id, expectedInputs string, out func(line string) error) (*toolrt.Dict, error) {
	name, err := FragmentPath(id)
	if err != nil {
		return nil, err
	}
	if expectedInputs != "" && !sceneregistry.SHA256.MatchString(expectedInputs) {
		return nil, errFragmentInputsInvalid
	}
	root = toolrt.ResolvePath(root)
	pinned, err := os.MkdirTemp("", "songframe-animatic-sources-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(pinned)
	var prepared *plan
	var shots []*toolrt.Dict
	var registryDigest string
	var inputs *toolrt.Dict
	target := toolrt.JoinPath(root, name)
	err = func() error {
		lock := projectfs.LockProject(root)
		defer lock.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := projectfs.CheckWrite(root); err != nil {
			return err
		}
		if expectedInputs != "" {
			current, err := fragmentInputsLocked(root)
			if err != nil {
				return err
			}
			if current != expectedInputs {
				return errFragmentInputsChanged
			}
		}
		var err error
		registryDigest, err = sceneregistry.AnimaticDigestFile(toolrt.JoinPath(root, "plan/scenes.json"))
		if err != nil {
			return err
		}
		project, err := sceneregistry.LoadProject(root, false)
		if err != nil {
			return err
		}
		inputs, err = projectviews.ProjectInputs(project, true)
		if err != nil {
			return err
		}
		prepared, err = selectPlan(root)
		if err != nil {
			return err
		}
		first, last, err := fragmentRange(prepared.shots, from, to)
		if err != nil {
			return err
		}
		shots = prepared.shots[first : last+1]
		if err := checkSelectedMaterials(root, shots, prepared, registryDigest, inputs); err != nil {
			return err
		}
		for _, shot := range shots {
			if err := pinShot(root, pinned, shot); err != nil {
				return err
			}
		}
		if err := pinMaterial(root, pinned, prepared.track, prepared.trackSHA); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Dir(target)), 0o700); err != nil {
			return toolrt.OSErrorFrom(err, target)
		}
		// Mkdir резервирует идентификатор один раз даже для двух команд с одинаковым ID.
		// При отказе папка остаётся занятой: следующий запуск обязан получить новый ID.
		if err := os.Mkdir(filepath.Dir(target), 0o700); err != nil {
			return toolrt.OSErrorFrom(err, target)
		}
		return nil
	}()
	if err != nil {
		return nil, err
	}
	if err := checkPlanAudio(ctx, pinned, prepared); err != nil {
		return nil, err
	}
	startFrame, err := frameField(shots[0], "start_frame")
	if err != nil {
		return nil, err
	}
	endFrame, err := frameField(shots[len(shots)-1], "end_frame_exclusive")
	if err != nil {
		return nil, err
	}
	cache := &artifactCache{directory: toolrt.JoinPath(root, "plan/animatic/.cache")}
	versionOutput, err := run(ctx, mediacmd.FFmpeg(), "-version")
	if err != nil {
		return nil, err
	}
	toolchain, err := toolrt.DecodeUTF8(versionOutput)
	if err != nil {
		return nil, err
	}
	for _, shot := range shots {
		if _, err := segmentPinned(ctx, cache, pinned, shot, toolchain, prepared.fps); err != nil {
			return nil, err
		}
		status := "подготовлена"
		if cache.events[len(cache.events)-1].hit {
			status = "из кэша"
		}
		if err := out(toolrt.Str(shot.Value("id")) + " " + status); err != nil {
			return nil, err
		}
	}
	work, err := os.MkdirTemp(cache.directory, "fragment-")
	if err != nil {
		return nil, toolrt.OSErrorFrom(err, cache.directory)
	}
	defer os.RemoveAll(work)
	listing := toolrt.JoinPath(work, "concat.txt")
	var concat strings.Builder
	for _, part := range parts(cache) {
		concat.WriteString("file '" + strings.ReplaceAll(part, "'", `'\''`) + "'\n")
	}
	if err := writeText(listing, concat.String()); err != nil {
		return nil, err
	}
	// Главы по планам от начала фрагмента: плеер и монтажные программы показывают границы.
	chapters := []string{";FFMETADATA1"}
	for _, shot := range shots {
		start, err := frameField(shot, "start_frame")
		if err != nil {
			return nil, err
		}
		end, err := frameField(shot, "end_frame_exclusive")
		if err != nil {
			return nil, err
		}
		chapters = append(chapters, "[CHAPTER]", "TIMEBASE=1/"+strconv.FormatInt(prepared.fps, 10), "START="+strconv.FormatInt(start-startFrame, 10),
			"END="+strconv.FormatInt(end-startFrame, 10), "title="+toolrt.Str(shot.Value("id")))
	}
	metadata := toolrt.JoinPath(work, "chapters.ffmeta")
	if err := writeText(metadata, strings.Join(chapters, "\n")+"\n"); err != nil {
		return nil, err
	}
	video := toolrt.JoinPath(work, "fragment.mp4")
	total := endFrame - startFrame
	if _, err := run(ctx, mediacmd.FFmpeg(),
		"-v", "error", "-nostdin", "-n", "-f", "concat", "-safe", "0", "-i", listing,
		// Поиск по входу при перекодировании точен до отсчёта: участок песни совпадает с окнами планов.
		"-ss", seconds(startFrame, prepared.fps), "-t", seconds(total, prepared.fps), "-i", toolrt.JoinPath(pinned, prepared.track), "-i", metadata,
		"-map", "0:v:0", "-map", "1:a:0", "-map_metadata", "2", "-map_chapters", "2",
		"-c:v", "copy", "-c:a", "aac", "-ac", "2", "-ar", "44100", "-threads", "1", "-b:a", "192k",
		"-af", "asetpts=PTS-STARTPTS", "-movflags", "+faststart", video); err != nil {
		return nil, err
	}
	if err := checkFragment(ctx, video, shots, total, prepared.fps); err != nil {
		return nil, err
	}
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := projectfs.CheckWrite(root); err != nil {
		return nil, err
	}
	if err := checkInputs(root, shots, prepared, registryDigest, inputs); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		if err != nil {
			return nil, toolrt.OSErrorFrom(err, target)
		}
		return nil, toolrt.New(toolrt.ValueError, "Результат этого задания уже существует; соберите новый фрагмент.")
	}
	if err := os.Rename(video, target); err != nil {
		return nil, toolrt.OSErrorFrom(err, target)
	}
	lock.Changed()
	digest, err := sha(target)
	if err != nil {
		return nil, err
	}
	return toolcli.Record(
		"status", "passed", "video", name, "video_sha256", digest, "from", from, "to", to,
		"shots", toolrt.NewInt(int64(len(shots))), "start", seconds(startFrame, prepared.fps), "end", seconds(endFrame, prepared.fps),
	), nil
}

// checkFragment — проверки готового фрагмента: формат и число кадров окна, глава на план, стерео
// 44,1 кГц и звук на всю длину окна (расхождение не больше одного кадра: вырезка MP3 по
// отсчётам), затем полное декодирование.
func checkFragment(ctx context.Context, video string, shots []*toolrt.Dict, total, fps int64) error {
	info, err := probe(ctx, video)
	if err != nil {
		return err
	}
	v, err := streamOf(info, "video")
	if err != nil {
		return err
	}
	a, err := streamOf(info, "audio")
	if err != nil {
		return err
	}
	ok, err := videoMatches(v, toolrt.NewInt(total), fps)
	if err != nil {
		return err
	}
	if ok {
		chapters, err := item(info, "chapters")
		if err != nil {
			return err
		}
		list, err := toolrt.Iter(chapters)
		if err != nil {
			return err
		}
		ok = len(list) == len(shots)
	}
	if ok {
		channels, err := item(a, "channels")
		if err != nil {
			return err
		}
		rate, err := item(a, "sample_rate")
		if err != nil {
			return err
		}
		duration, err := floatItem(a, "duration")
		if err != nil {
			return err
		}
		step := 1.0 / float64(fps)
		difference := duration - float64(total)*step
		ok = toolrt.Equal(channels, toolrt.NewInt(2)) && toolrt.Equal(rate, "44100") && difference <= step && difference >= -step
	}
	if !ok {
		return toolrt.New(toolrt.ValueError, textFragmentInvalid)
	}
	_, err = run(ctx, mediacmd.FFmpeg(), "-v", "error", "-threads", "2", "-i", video, "-f", "null", "-")
	return err
}
