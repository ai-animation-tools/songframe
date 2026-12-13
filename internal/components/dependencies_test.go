package components

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// requireModelFileFailure отличает отказ по закреплённому файлу от отказа графа.
// Непроверенные веса нельзя передавать загрузчику или помечать проверенными в кэше.
func requireModelFileFailure(t *testing.T, m *Manager, state Snapshot, err error, id, path string) {
	t.Helper()
	c := component(t, state, id)
	if c.Status != "incompatible" || c.Paths["model"] != path || c.Reason != textFileMismatch(path) ||
		!strings.Contains(c.Reason, path) || err == nil || !strings.Contains(err.Error(), c.Reason) {
		t.Fatalf("потерян отказ по файлу %s: %v %+v", path, err, c)
	}
	for _, candidate := range m.discover() {
		if candidate.state.ID == id && m.hashes[candidate.signature] != "" {
			t.Fatal("испорченный файл остался подтверждённым", id)
		}
	}
}

// requireWaiting проверяет ожидание именно текущей причины ORT после проверки весов.
func requireWaiting(t *testing.T, state Snapshot, id string) {
	t.Helper()
	model := component(t, state, id)
	reason := component(t, state, "ort-cpu").Reason
	if model.Status != "blocked" || model.Reason != textModelWaiting(reason) ||
		!strings.Contains(model.Reason, reason) || model.Reason == reason {
		t.Fatalf("нет объяснения ожидания ORT для %s: %+v", id, model)
	}
}

// TestVerifiedModelsWaitForRuntimeAndReuseSHA заканчивает автоматическую проверку понятным ожиданием зависимости.
// После появления ORT обычная проверка использует прежний SHA и доводит models до native-ready без ручного Force.
func TestVerifiedModelsWaitForRuntimeAndReuseSHA(t *testing.T) {
	m, media, native := testManager(t)
	for _, id := range []string{"ffmpeg", "voc-ft", "ctc-ru", "ctc-vocab"} {
		installSynthetic(t, m, id)
	}
	state, err := checkReadOnly(t, m, []string{"known-text-ctc"}, false)
	if err == nil || *native != 0 || *media != 1 {
		t.Fatalf("ожидание runtime: %v native=%d media=%d", err, *native, *media)
	}
	requireUnavailable(t, state, "known-text-ctc", "ort-cpu", "missing")
	for _, id := range []string{"voc-ft", "ctc-ru"} {
		requireWaiting(t, state, id)
	}
	// Изменяем bytes с сохранёнными metadata, чтобы доказать reuse уже подтверждённого SHA,
	// а не скрытый повтор хеширования при новой автоматической проверке зависимости.
	file := component(t, state, "voc-ft").Paths["model"]
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	data[0] ^= 1
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	installSynthetic(t, m, "ort-cpu")
	state, err = checkReadOnly(t, m, []string{"known-text-ctc"}, false)
	if err != nil || *native != 1 || *media != 1 || operation(t, state, "known-text-ctc").Status != "ready" {
		t.Fatalf("модель не продолжила проверку: %v native=%d %+v", err, *native, state)
	}
	for _, id := range []string{"ort-cpu", "voc-ft", "ctc-ru", "ctc-vocab"} {
		if component(t, state, id).Status != "ready" {
			t.Fatalf("%s не готов после появления runtime: %+v", id, state)
		}
	}
	state, err = checkReadOnly(t, m, []string{"prepare-vocals"}, true)
	requireModelFileFailure(t, m, state, err, "voc-ft", file)
	requireUnavailable(t, state, "prepare-vocals", "voc-ft", "incompatible")
	if *media != 2 || *native != 2 || operation(t, state, "ctc-existing-vocals").Status != "ready" {
		t.Fatalf("повторная проверка повлияла на готовый вокал: media=%d native=%d", *media, *native)
	}
}

// TestMissingRuntimeDoesNotHideBadModelSHA сохраняет собственный отказ модели вместо общего blocked.
func TestMissingRuntimeDoesNotHideBadModelSHA(t *testing.T) {
	m, media, native := testManager(t)
	installSynthetic(t, m, "ffmpeg")
	root := installSynthetic(t, m, "voc-ft")
	if err := os.WriteFile(filepath.Join(root, "vocals.onnx"), []byte("повреждённые веса"), 0600); err != nil {
		t.Fatal(err)
	}
	state, err := checkReadOnly(t, m, []string{"prepare-vocals"}, false)
	requireModelFileFailure(t, m, state, err, "voc-ft", filepath.Join(root, "vocals.onnx"))
	requireUnavailable(t, state, "prepare-vocals", "ort-cpu", "missing")
	if *native != 0 || *media != 1 {
		t.Fatalf("лишние проверки: native=%d media=%d", *native, *media)
	}
}

// TestRuntimeNativeFailureBlocksOnlyVerifiedModels отделяет ошибку загрузчика от ошибки самих весов.
// Неверный SHA соседней модели остаётся виден, пока пригодная по SHA модель ждёт ORT.
func TestRuntimeNativeFailureBlocksOnlyVerifiedModels(t *testing.T) {
	m, media, native := testManager(t)
	for _, id := range []string{"ffmpeg", "ort-cpu", "voc-ft", "ctc-ru", "ctc-vocab"} {
		installSynthetic(t, m, id)
	}
	ctc := component(t, m.State(), "ctc-ru").Paths["model"]
	if err := os.WriteFile(ctc, []byte("неверный SHA CTC"), 0600); err != nil {
		t.Fatal(err)
	}
	loadErr := errors.New("не найдена библиотека зависимости ORT")
	m.options.ort = func(_ context.Context, _ string, models []ModelFile) (ORTReport, error) {
		*native++
		if len(models) != 1 || models[0].Artifact.Component != "voc-ft" {
			t.Fatal("загрузчику нужна только исправная модель Voc FT")
		}
		return ORTReport{}, loadErr
	}
	state, err := checkReadOnly(t, m, []string{"known-text-ctc"}, false)
	requireModelFileFailure(t, m, state, err, "ctc-ru", ctc)
	requireUnavailable(t, state, "known-text-ctc", "ort-cpu", "incompatible")
	requireWaiting(t, state, "voc-ft")
	if *native != 1 || *media != 1 || component(t, state, "ort-cpu").Reason != loadErr.Error() || !strings.Contains(err.Error(), loadErr.Error()) {
		t.Fatalf("отказ загрузчика: %v native=%d media=%d", err, *native, *media)
	}
}

// TestRuntimeWaitPreservesOwnNativeModelError не заменяет ранее доказанный отказ графа общим ожиданием ORT.
func TestRuntimeWaitPreservesOwnNativeModelError(t *testing.T) {
	m, media, native := testManager(t)
	for _, id := range []string{"ffmpeg", "ort-cpu", "voc-ft"} {
		installSynthetic(t, m, id)
	}
	const detail = "не подходит граф модели"
	m.options.ort = func(_ context.Context, _ string, models []ModelFile) (ORTReport, error) {
		*native++
		if len(models) != 1 || models[0].Artifact.Component != "voc-ft" {
			t.Fatal("не проверен граф Voc FT")
		}
		return ORTReport{API: 27, Models: map[string]ProbeOutcome{"voc-ft": {Status: "incompatible", Reason: detail}}}, nil
	}
	state, err := checkReadOnly(t, m, []string{"prepare-vocals"}, false)
	requireUnavailable(t, state, "prepare-vocals", "voc-ft", "incompatible")
	if err != nil || *native != 1 || *media != 1 || component(t, state, "ort-cpu").Status != "ready" || component(t, state, "voc-ft").Reason != detail {
		t.Fatalf("отказ графа: %v native=%d media=%d", err, *native, *media)
	}
	runtime := component(t, state, "ort-cpu").Paths["ort-library"]
	if err := os.Remove(runtime); err != nil {
		t.Fatal(err)
	}
	state, err = checkReadOnly(t, m, []string{"prepare-vocals"}, false)
	requireUnavailable(t, state, "prepare-vocals", "ort-cpu", "missing")
	if c := component(t, state, "voc-ft"); err == nil || *native != 1 || *media != 1 || c.Status != "incompatible" || c.Reason != detail {
		t.Fatalf("потерян отказ графа: %+v native=%d media=%d", c, *native, *media)
	}
}
