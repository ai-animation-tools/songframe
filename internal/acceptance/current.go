package acceptance

import (
	"path/filepath"

	"songframe/internal/dynvalue"
)

// CurrentShotFingerprint читает постановку и унаследованное состояние кастинга для одного
// выбора материалов. Пустая строка означает неизвестную постановку: потребитель сохраняет
// прежнюю проверку пакета, не объявляя его устаревшим без пригодного текущего отпечатка.
func CurrentShotFingerprint(project, shot string) string {
	scenes, ok := dynvalue.ReadJSONFile(filepath.Join(project, "plan", "scenes.json"))
	if !ok {
		return ""
	}
	fingerprints, err := ProjectFingerprints(project, scenes)
	if err != nil || fingerprints == nil {
		return ""
	}
	value, _ := fingerprints.Value(shot).(string)
	return value
}
