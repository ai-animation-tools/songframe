package production

import (
	"errors"
	"path/filepath"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolrt"
)

// KeepAcceptedForScene — пользователь подтверждает, что принятое видео плана соответствует
// изменённой постановке: принятый отпечаток в plan/production-status.json переписывается на текущий,
// и план снова считается принятым. Так возвращается план, ставший «постановка изменена» после
// правки формулировок под уже снятый ролик (сохранение сценария без нового производства переносит
// только ещё не устаревшие отпечатки).
//
// Действует только при причине scene_changed — изменилась постановка самого плана; причины
// производного плана (источник изменился, нет квитанции) остаются у его собственной сверки.
// Комплект, видео, монтаж, эффекты и пакеты попыток не меняются; сверка source_review сохраняется.
// Запись не совмещается с идущим заданием плана (приёмка, новый участок).
func (s *Service) KeepAcceptedForScene(project, shot string) error {
	if !acceptedShotID.MatchString(shot) {
		return errors.New(textRecutNoKit)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running(s.shotJobs[shotKey(project, shot)]) {
		return errors.New(textRecutBusy)
	}
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	scenes, ok := dynvalue.ReadJSONFile(filepath.Join(project, "plan", "scenes.json"))
	if !ok {
		return errors.New(textKeepAcceptedFailed)
	}
	result, err := acceptance.Compute(project, scenes)
	if err != nil {
		return err
	}
	if result.Problem != nil {
		return errors.New(*result.Problem)
	}
	if result.Accepted[shot] != acceptance.Stale || result.Reasons[shot] != acceptance.SceneChanged {
		return errors.New(textAcceptedSceneUnchanged)
	}
	current := result.Fingerprints[shot]
	if current == "" {
		return errors.New(textKeepAcceptedFailed)
	}
	updates := toolrt.NewDict()
	updates.Set(shot, current)
	if err := sceneregistry.WriteAcceptedFingerprintsLocked(project, updates, false); err != nil {
		return err
	}
	lock.Changed()
	return nil
}
