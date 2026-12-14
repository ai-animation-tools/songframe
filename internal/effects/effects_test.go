package effects

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/mediacmd"
	"songframe/internal/process"
)

// solid — кадр одного цвета sRGB.
func solid(w, h int, r, g, b uint8) *Frame {
	f := NewFrame(w, h)
	for i := 0; i < w*h; i++ {
		f.Pix[i*3], f.Pix[i*3+1], f.Pix[i*3+2] = toLinear[r], toLinear[g], toLinear[b]
	}
	return f
}

// setRect закрашивает прямоугольник цветом sRGB.
func setRect(f *Frame, x0, y0, x1, y1 int, r, g, b uint8) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			i := (y*f.Width + x) * 3
			f.Pix[i], f.Pix[i+1], f.Pix[i+2] = toLinear[r], toLinear[g], toLinear[b]
		}
	}
}

// pixel — пиксель кадра в sRGB.
func pixel(f *Frame, x, y int) [3]uint8 {
	i := (y*f.Width + x) * 3
	return [3]uint8{encode(f.Pix[i]), encode(f.Pix[i+1]), encode(f.Pix[i+2])}
}

func digest(f *Frame) string {
	buffer := make([]byte, f.Width*f.Height*3)
	f.RGB24(buffer)
	sum := sha256.Sum256(buffer)
	return hex.EncodeToString(sum[:])
}

func TestResolve(t *testing.T) {
	specs := []ParamSpec{{"a", "", 0, 10, 3, 1, ""}, {"b", "", -1, 1, 0, 0.1, ""}}
	got, err := Resolve(specs, map[string]float64{"b": 0.5})
	if err != nil || got["a"] != 3 || got["b"] != 0.5 {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	for name, given := range map[string]map[string]float64{
		"вне диапазона": {"a": 11},
		"бесконечность": {"b": math.Inf(1)},
		"неизвестный":   {"c": 1},
		"дробное целое": {"a": 2.5},
	} {
		if _, err := Resolve(specs, given); err == nil {
			t.Errorf("%s: нет ошибки", name)
		}
	}
}

// TestRegistry — у каждого эффекта значения по умолчанию в диапазоне, имена параметров не
// повторяются, у эффекта и каждого параметра (и плана из опор) есть подсказка человеку, а
// неизвестный эффект в рецепте — ошибка.
func TestRegistry(t *testing.T) {
	kinds := Kinds()
	var ids []string
	for _, kind := range kinds {
		ids = append(ids, kind.ID)
		if kind.Version < 1 || kind.Title == "" || kind.Hint == "" {
			t.Errorf("%s: версия %d, подпись %q, подсказка %q", kind.ID, kind.Version, kind.Title, kind.Hint)
		}
		seen := map[string]bool{}
		for _, spec := range kind.Params {
			if seen[spec.Name] || spec.Title == "" || spec.Hint == "" || spec.Default < spec.Min || spec.Default > spec.Max {
				t.Errorf("%s: параметр %+v", kind.ID, spec)
			}
			seen[spec.Name] = true
		}
	}
	for _, spec := range StaticParams {
		if spec.Title == "" || spec.Hint == "" {
			t.Errorf("сборка из опор: параметр %+v", spec)
		}
	}
	if strings.Join(ids, ",") != "reverse,push,light,grain" {
		t.Fatalf("эффекты %v", ids)
	}
	if !Reversed([]Step{{ID: "grain"}, {ID: "reverse"}}) || Reversed([]Step{{ID: "light"}, {ID: "snow"}}) {
		t.Fatal("признак реверса в цепочке")
	}
	if _, err := Build([]Step{{ID: "snow"}}, Size{4, 4, 1}); err == nil {
		t.Fatal("неизвестный эффект без ошибки")
	}
	if _, err := Build([]Step{{ID: "grain", Params: map[string]float64{"amount": -1}}}, Size{4, 4, 1}); err == nil {
		t.Fatal("параметр вне диапазона без ошибки")
	}
}

// TestDiffMaskCatchesFaintGlow — слабое свечение в темноте (разница 4 из 255) входит в маску,
// хотя в линейном свете эта разница меньше тысячной.
func TestDiffMaskCatchesFaintGlow(t *testing.T) {
	a := solid(40, 20, 2, 2, 2)
	b := a.Clone()
	setRect(b, 5, 5, 8, 8, 6, 6, 6)
	mask := DiffMask(a, b, 0.012, 0, 0)
	if mask[6*40+6] != 1 || mask[15*40+30] != 0 {
		t.Fatalf("маска %v / %v", mask[6*40+6], mask[15*40+30])
	}
}

// TestStaticShotPullOut — отъезд зеркален наезду: первый кадр отъезда — последний кадр наезда той
// же силы, последний кадр отъезда — вся опора, как у неподвижного кадра.
func TestStaticShotPullOut(t *testing.T) {
	base := solid(64, 36, 10, 20, 30)
	setRect(base, 8, 6, 20, 14, 200, 40, 0)
	setRect(base, 44, 22, 58, 32, 0, 60, 220)
	build := func(push float64) *StaticShot {
		shot, err := NewStaticShot(base, []State{{Image: base, From: 0}}, map[string]float64{"push_in": push}, Size{64, 36, 20})
		if err != nil {
			t.Fatal(err)
		}
		return shot
	}
	in, out, still := build(0.2), build(-0.2), build(0)
	same := func(a, b *Frame) bool {
		for i := range a.Pix {
			if a.Pix[i] != b.Pix[i] {
				return false
			}
		}
		return true
	}
	if !same(out.Frame(0), in.Frame(19)) {
		t.Error("первый кадр отъезда не равен последнему кадру наезда")
	}
	if !same(out.Frame(19), still.Frame(0)) {
		t.Error("последний кадр отъезда не равен всей опоре")
	}
	if same(out.Frame(0), still.Frame(0)) {
		t.Error("отъезд начинается без приближения")
	}
}

// TestStaticShotPushEnd — с концом наезда меньше 1 движение набирает всю силу к этой доле плана
// и дальше стоит: кадр на конце равен последнему кадру наезда на весь план той же силы.
func TestStaticShotPushEnd(t *testing.T) {
	base := solid(64, 36, 10, 20, 30)
	setRect(base, 8, 6, 20, 14, 200, 40, 0)
	build := func(params map[string]float64) *StaticShot {
		shot, err := NewStaticShot(base, []State{{Image: base, From: 0}}, params, Size{64, 36, 21})
		if err != nil {
			t.Fatal(err)
		}
		return shot
	}
	whole, early := build(map[string]float64{"push_in": 0.2}), build(map[string]float64{"push_in": 0.2, "push_end": 0.25})
	same := func(a, b *Frame) bool {
		for i := range a.Pix {
			if a.Pix[i] != b.Pix[i] {
				return false
			}
		}
		return true
	}
	if !same(early.Frame(5), whole.Frame(20)) || !same(early.Frame(20), whole.Frame(20)) {
		t.Error("наезд не набрал всю силу к концу наезда или продолжился после него")
	}
	if same(early.Frame(3), early.Frame(5)) {
		t.Error("до конца наезда кадр не движется")
	}
	if !same(build(map[string]float64{"push_in": 0.2, "push_end": 1}).Frame(10), whole.Frame(10)) {
		t.Error("конец наезда по умолчанию меняет сборку")
	}
}

// TestStaticShot — вне области смены кадр повторяет базовую опору, внутри — состояние;
// переход идёт между состояниями; ошибки состояний.
func TestStaticShot(t *testing.T) {
	base := solid(64, 36, 10, 20, 30)
	setRect(base, 10, 10, 16, 16, 0, 200, 0)
	red := base.Clone()
	setRect(red, 10, 10, 16, 16, 0, 0, 0)
	setRect(red, 40, 10, 46, 16, 220, 0, 0)
	params := map[string]float64{"push_in": 0, "dilate": 2, "feather": 0, "transition": 3}
	shot, err := NewStaticShot(base, []State{{Image: base, From: 0}, {Image: red, From: 10}}, params, Size{64, 36, 20})
	if err != nil {
		t.Fatal(err)
	}
	if got := pixel(shot.Frame(0), 42, 12); got != [3]uint8{10, 20, 30} {
		t.Errorf("до смены %v", got)
	}
	if got := pixel(shot.Frame(15), 42, 12); got != [3]uint8{220, 0, 0} {
		t.Errorf("после смены %v", got)
	}
	if got := pixel(shot.Frame(15), 30, 30); got != [3]uint8{10, 20, 30} {
		t.Errorf("фон после смены %v", got)
	}
	if got := pixel(shot.Frame(11), 42, 12); got[0] <= 30 || got[0] >= 220 {
		t.Errorf("переход %v", got)
	}
	for name, states := range map[string][]State{
		"нет состояний":     nil,
		"начало не с нуля":  {{Image: base, From: 1}},
		"не по возрастанию": {{Image: base, From: 0}, {Image: red, From: 0}},
		"за концом плана":   {{Image: base, From: 0}, {Image: red, From: 20}},
		"другого размера":   {{Image: base, From: 0}, {Image: solid(10, 10, 0, 0, 0), From: 5}},
	} {
		if _, err := NewStaticShot(base, states, nil, Size{64, 36, 20}); err == nil {
			t.Errorf("%s: нет ошибки", name)
		}
	}
}

// TestDeterministic — один рецепт даёт одинаковые кадры в любом порядке расчёта, другой
// сила зерна — другие.
func TestDeterministic(t *testing.T) {
	base := solid(160, 90, 8, 8, 12)
	setRect(base, 70, 30, 90, 50, 0, 180, 40)
	size := Size{160, 90, 12}
	build := func(amount float64) (Source, []Effect) {
		shot, err := NewStaticShot(base, []State{{Image: base, From: 0}}, nil, size)
		if err != nil {
			t.Fatal(err)
		}
		chain, err := Build([]Step{
			{ID: "light", Params: map[string]float64{"start": 0}},
			{ID: "grain", Params: map[string]float64{"amount": amount}},
		}, size)
		if err != nil {
			t.Fatal(err)
		}
		return shot, chain
	}
	source, chain := build(0.05)
	forward := digest(RenderFrame(source, chain, 30, 7))
	source, chain = build(0.05)
	RenderFrame(source, chain, 30, 11)
	if again := digest(RenderFrame(source, chain, 30, 7)); again != forward {
		t.Fatal("кадр зависит от порядка расчёта")
	}
	source, chain = build(0.1)
	if other := digest(RenderFrame(source, chain, 30, 7)); other == forward {
		t.Fatal("другая сила зерна дала тот же кадр")
	}
}

func requireFFmpeg(t *testing.T) {
	t.Helper()
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " не найден в PATH")
		}
	}
}

// TestRender — ролик нужного размера, длины и частоты, без B-кадров; отмена останавливает FFmpeg.
func TestRender(t *testing.T) {
	requireFFmpeg(t)
	base := solid(64, 36, 10, 10, 10)
	size := Size{64, 36, 15}
	shot, err := NewStaticShot(base, []State{{Image: base, From: 0}}, nil, size)
	if err != nil {
		t.Fatal(err)
	}
	chain, err := Build([]Step{{ID: "grain"}}, size)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "out.mp4")
	var last int
	if err := Render(context.Background(), Job{Source: shot, Chain: chain, FPS: 30, Output: output}, func(done, total int) {
		last = done
	}); err != nil {
		t.Fatal(err)
	}
	if last != size.Frames {
		t.Errorf("прогресс %d из %d", last, size.Frames)
	}
	probe, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-count_frames",
		"-show_entries", "stream=width,height,r_frame_rate,nb_read_frames", "-of", "json", output).Output()
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		Streams []struct {
			Width, Height int
			Rate          string `json:"r_frame_rate"`
			Frames        string `json:"nb_read_frames"`
		}
	}
	if err := json.Unmarshal(probe, &info); err != nil || len(info.Streams) != 1 {
		t.Fatalf("ffprobe: %s", probe)
	}
	if s := info.Streams[0]; s.Width != 64 || s.Height != 36 || s.Rate != "30/1" || s.Frames != "15" {
		t.Errorf("ролик %+v", s)
	}
	types, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "frame=pict_type", "-of", "csv=p=0", output).Output()
	if err != nil || strings.Contains(string(types), "B") {
		t.Errorf("типы кадров: %q, %v", types, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	long, _ := NewStaticShot(base, []State{{Image: base, From: 0}}, nil, Size{64, 36, 100000})
	err = Render(ctx, Job{Source: long, FPS: 30, Output: filepath.Join(t.TempDir(), "cancel.mp4")}, func(done, total int) {
		if done == 5 {
			cancel()
		}
	})
	if !errors.Is(err, process.ErrCanceled) && !errors.Is(err, context.Canceled) {
		t.Fatalf("отмена: %v", err)
	}
}

// meanYUV — средние Y, U, V первого кадра ролика.
func meanYUV(t *testing.T, path string) [3]float64 {
	t.Helper()
	data, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-frames:v", "1", "-vf", "format=yuv444p", "-f", "rawvideo", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	plane := len(data) / 3
	var mean [3]float64
	for channel := range mean {
		for _, value := range data[channel*plane : (channel+1)*plane] {
			mean[channel] += float64(value)
		}
		mean[channel] /= float64(plane)
	}
	return mean
}

// watchShortVideo считает обращения за декодером до возврата Close. При нехватке
// кадров даже реверсу достаточно первой части, исходник и готовый рендер неприкосновенны.
func watchShortVideo(t *testing.T, directory string) {
	t.Helper()
	before, err := golden.TreeDigest(directory)
	if err != nil {
		t.Fatal(err)
	}
	programs, calls := mediacmd.Programs, 0
	mediacmd.Programs = func() (string, string) {
		calls++
		return programs()
	}
	t.Cleanup(func() {
		mediacmd.Programs = programs
		if calls != 1 {
			t.Errorf("обращений за декодером: %d, ожидалось одно", calls)
		}
		if after, err := golden.TreeDigest(directory); err != nil || after != before {
			t.Errorf("чтение изменило файлы: %v", err)
		}
	})
}

// checkShortVideo дочитывает весь запрос, как кодировщик. До конца неполной
// части декодер повторяет последний кадр, но Close обязан вернуть исходный EOF.
func checkShortVideo(t *testing.T, video interface {
	Source
	io.Closer
}, available, requested int) {
	t.Helper()
	var last *Frame
	for i := 0; i < video.Size().Frames; i++ {
		frame := video.Frame(i)
		if i == available-1 {
			last = frame
		} else if i >= available && i < requested && !reflect.DeepEqual(frame, last) {
			t.Errorf("кадр %d не повторяет последний доступный", i)
		}
	}
	err := video.Close()
	if !errors.Is(err, io.EOF) || err.Error() != fmt.Errorf(textShortVideo, requested, io.EOF).Error() {
		t.Fatalf("ожидался конец потока при запросе %d кадров: %v", requested, err)
	}
}

// TestVideoRoundTrip — ролик с пометкой bt709 после декодирования и кодирования без эффекта
// сохраняет значения YUV (матрица на обоих концах одна); ролик короче нужного — ошибка Close.
func TestVideoRoundTrip(t *testing.T) {
	requireFFmpeg(t)
	directory := t.TempDir()
	source := filepath.Join(directory, "tagged.mp4")
	if output, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "color=c=0x20C040:size=320x180:rate=30",
		"-frames:v", "4", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", source).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, output)
	}
	size := Size{320, 180, 4}
	video, err := OpenVideo(context.Background(), source, size)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(directory, "out.mp4")
	renderErr := Render(context.Background(), Job{Source: video, FPS: 30, Output: output}, nil)
	if err := video.Close(); renderErr == nil {
		renderErr = err
	}
	if renderErr != nil {
		t.Fatal(renderErr)
	}
	want, got := meanYUV(t, source), meanYUV(t, output)
	for channel := range want {
		if math.Abs(want[channel]-got[channel]) > 1.5 {
			t.Fatalf("YUV до %v, после %v", want, got)
		}
	}

	watchShortVideo(t, directory)
	short, err := OpenVideo(context.Background(), source, Size{320, 180, 10})
	if err != nil {
		t.Fatal(err)
	}
	checkShortVideo(t, short, size.Frames, 10)
}

// TestReversedVideo — обратное чтение частями: кадр t — кадр n−1−t прямого чтения пиксель в пиксель
// (части стыкуются без пропусков и повторов); короткий ролик — ошибка Close, остановка рендера
// раньше конца — нет.
func TestReversedVideo(t *testing.T) {
	requireFFmpeg(t)
	directory := t.TempDir()
	source := filepath.Join(directory, "counter.mp4")
	const frames = 2*reverseChunk + 7
	if output, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=30",
		"-frames:v", strconv.Itoa(frames), "-c:v", "libx264", "-pix_fmt", "yuv420p", source).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, output)
	}
	size := Size{160, 90, frames}
	forward, err := OpenVideo(context.Background(), source, size)
	if err != nil {
		t.Fatal(err)
	}
	want := make([]*Frame, frames)
	for i := range want {
		want[i] = forward.Frame(i)
	}
	if err := forward.Close(); err != nil {
		t.Fatal(err)
	}
	reversed, err := OpenVideoReversed(context.Background(), source, size)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < frames; i++ {
		got := reversed.Frame(i)
		if !reflect.DeepEqual(got.Pix, want[frames-1-i].Pix) {
			t.Fatalf("кадр %d не совпал с кадром %d источника", i, frames-1-i)
		}
	}
	if err := reversed.Close(); err != nil {
		t.Fatal(err)
	}

	early, err := OpenVideoReversed(context.Background(), source, size)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		early.Frame(i)
	}
	if err := early.Close(); err != nil {
		t.Fatalf("остановка раньше конца: %v", err)
	}

	watchShortVideo(t, directory)
	long, err := OpenVideoReversed(context.Background(), source, Size{160, 90, frames + 3})
	if err != nil {
		t.Fatal(err)
	}
	checkShortVideo(t, long, reverseChunk-3, reverseChunk)
}

// TestLightFade — сила «Света» по кадрам: без затухания — прежняя кривая нарастания, с
// затуханием — держится полной между нарастанием и затуханием и гаснет к его концу.
func TestLightFade(t *testing.T) {
	kind, _ := Lookup("light")
	level := func(given map[string]float64, frame, frames int) float64 {
		given["flicker"] = 0
		params, err := Resolve(kind.Params, given)
		if err != nil {
			t.Fatal(err)
		}
		l := kind.New(params, Size{Width: 4, Height: 4, Frames: frames}).(*light)
		return float64(l.levelAt(&Context{Frame: frame, Frames: frames}))
	}
	const frames = 101
	for frame := 0; frame < frames; frame++ {
		t0 := float64(frame) / (frames - 1)
		old := math.Pow(smoothstep(0.45, 1, t0), 2) * 4
		if got := level(map[string]float64{}, frame, frames); math.Abs(got-old) > 1e-5 {
			t.Fatalf("кадр %d без затухания: %v, прежде %v", frame, got, old)
		}
	}
	fading := func(frame int) float64 {
		return level(map[string]float64{"start": 0, "end": 0.2, "fade_start": 0.5, "fade_end": 0.8}, frame, frames)
	}
	for _, frame := range []int{20, 35, 50} {
		if got := fading(frame); math.Abs(got-4) > 1e-5 {
			t.Fatalf("кадр %d между нарастанием и затуханием: %v", frame, got)
		}
	}
	if mid, late := fading(65), fading(75); !(mid < 4 && late < mid && late > 0) {
		t.Fatalf("затухание не убывает: %v, %v", mid, late)
	}
	for _, frame := range []int{80, 100} {
		if got := fading(frame); got != 0 {
			t.Fatalf("кадр %d после затухания: %v", frame, got)
		}
	}
}

// TestStaticShotDissolve — состояние с растворением сменяет весь кадр, а не только отличия от
// базовой: до начала кадр базовый, в середине растворения — смесь, после — опора целиком; конец
// растворения позже следующей смены или конца плана — ошибка.
func TestStaticShotDissolve(t *testing.T) {
	base := solid(64, 36, 200, 200, 200)
	dusk := solid(64, 36, 20, 30, 90)
	params := map[string]float64{"push_in": 0}
	shot, err := NewStaticShot(base, []State{{Image: base, From: 0}, {Image: dusk, From: 4, Dissolve: 10}}, params, Size{64, 36, 20})
	if err != nil {
		t.Fatal(err)
	}
	if got := pixel(shot.Frame(3), 5, 5); got != [3]uint8{200, 200, 200} {
		t.Errorf("до растворения %v", got)
	}
	middle := pixel(shot.Frame(9), 5, 5)
	if middle[0] <= 20 || middle[0] >= 200 {
		t.Errorf("середина растворения %v", middle)
	}
	early, late := pixel(shot.Frame(5), 5, 5), pixel(shot.Frame(12), 5, 5)
	if !(early[0] > middle[0] && middle[0] > late[0]) {
		t.Errorf("растворение не идёт к опоре: %v %v %v", early, middle, late)
	}
	if got := pixel(shot.Frame(14), 5, 5); got != [3]uint8{20, 30, 90} {
		t.Errorf("после растворения %v", got)
	}
	for name, states := range map[string][]State{
		"за концом плана":        {{Image: base, From: 0}, {Image: dusk, From: 15, Dissolve: 6}},
		"позже следующей смены":  {{Image: base, From: 0}, {Image: dusk, From: 4, Dissolve: 8}, {Image: base, From: 10}},
		"у базовой опоры":        {{Image: base, From: 0, Dissolve: 3}},
		"отрицательное значение": {{Image: base, From: 0}, {Image: dusk, From: 4, Dissolve: -1}},
	} {
		if _, err := NewStaticShot(base, states, params, Size{64, 36, 20}); err == nil {
			t.Errorf("%s: нет ошибки", name)
		}
	}
}

// TestStaticShotPan — опора шире кадра без панорамы обрезается по центру, как раньше; панорама
// 0 → 1 начинает план у левого края опоры и заканчивает у правого. У опоры в пропорциях кадра
// панорама ничего не меняет.
func TestStaticShotPan(t *testing.T) {
	wide := solid(96, 18, 10, 10, 10)
	setRect(wide, 0, 0, 8, 18, 250, 0, 0)
	setRect(wide, 88, 0, 96, 18, 0, 0, 250)
	size := Size{64, 36, 11}
	pan, err := NewStaticShot(wide, []State{{Image: wide, From: 0}}, map[string]float64{"push_in": 0, "pan_from": 0, "pan_to": 1}, size)
	if err != nil {
		t.Fatal(err)
	}
	if got := pixel(pan.Frame(0), 2, 18); got != [3]uint8{250, 0, 0} {
		t.Errorf("начало панорамы — левый край опоры: %v", got)
	}
	if got := pixel(pan.Frame(10), 61, 18); got != [3]uint8{0, 0, 250} {
		t.Errorf("конец панорамы — правый край опоры: %v", got)
	}
	still, _ := NewStaticShot(wide, []State{{Image: wide, From: 0}}, map[string]float64{"push_in": 0}, size)
	if got := pixel(still.Frame(0), 2, 18); got != [3]uint8{10, 10, 10} {
		t.Errorf("без панорамы опора обрезана по центру: %v", got)
	}
	frame := solid(64, 36, 30, 40, 50)
	setRect(frame, 0, 0, 4, 36, 250, 0, 0)
	plain, _ := NewStaticShot(frame, []State{{Image: frame, From: 0}}, map[string]float64{"push_in": 0, "pan_from": 0, "pan_to": 1}, size)
	for _, t0 := range []int{0, 10} {
		if got := pixel(plain.Frame(t0), 1, 18); got != [3]uint8{250, 0, 0} {
			t.Errorf("опора в пропорциях кадра сдвинулась на кадре %d: %v", t0, got)
		}
	}
}

// TestPush — «Наезд» поверх видео идёт тем же ходом, что наезд и отъезд сборки из опор, а вне моментов
// начала и конца кадр стоит: до начала — весь кадр у наезда, после конца — итоговое приближение.
func TestPush(t *testing.T) {
	base := solid(64, 36, 10, 20, 30)
	setRect(base, 8, 6, 20, 14, 200, 40, 0)
	setRect(base, 44, 22, 58, 32, 0, 60, 220)
	size := Size{64, 36, 21}
	apply := func(params map[string]float64, frame int) *Frame {
		chain, err := Build([]Step{{ID: "push", Params: params}}, size)
		if err != nil {
			t.Fatal(err)
		}
		f := base.Clone()
		chain[0].Apply(&Context{Frame: frame, Frames: size.Frames, FPS: 24}, f)
		return f
	}
	same := func(a, b *Frame) bool {
		for i := range a.Pix {
			if a.Pix[i] != b.Pix[i] {
				return false
			}
		}
		return true
	}
	for _, amount := range []float64{0.2, -0.2} {
		shot, err := NewStaticShot(base, []State{{Image: base, From: 0}}, map[string]float64{"push_in": amount, "center_x": 0.3, "center_y": 0.6}, size)
		if err != nil {
			t.Fatal(err)
		}
		for _, frame := range []int{0, 7, 20} {
			if !same(apply(map[string]float64{"amount": amount, "center_x": 0.3, "center_y": 0.6}, frame), shot.Frame(frame)) {
				t.Errorf("наезд %v, кадр %d: не как у сборки из опор", amount, frame)
			}
		}
	}
	window := map[string]float64{"amount": 0.2, "start": 0.25, "end": 0.5}
	if !same(apply(window, 3), base) {
		t.Error("до начала движения кадр изменился")
	}
	if !same(apply(window, 12), apply(window, 20)) || same(apply(window, 12), base) {
		t.Error("после конца движения кадр не стоит на итоговом приближении")
	}
	if !same(apply(map[string]float64{"amount": 0}, 20), base) {
		t.Error("нулевой наезд изменил кадр")
	}
}
