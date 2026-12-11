package app

import (
	"songframe/internal/animatic"
	"songframe/internal/jobs"
	"songframe/internal/wire"
)

// AnimaticService ведёт самостоятельную монтажную пробу всех планов. Сборка использует
// текущие материалы, но не требует утверждения сценария и не меняет готовность проекта.
type AnimaticService struct{ service *animatic.Service }

// NewAnimaticService связывает задания пробы с общим менеджером; проверками пригодности
// входов владеют инструменты, отдельного согласования результата у пробы нет.
func NewAnimaticService(manager *jobs.Manager) *AnimaticService {
	return &AnimaticService{service: animatic.NewService(manager, nil)}
}

// View возвращает собственные материалы и диагностику пробы без состояния её принятия.
func (s *AnimaticService) View(project string) (animatic.View, error) {
	return wire.Done(animatic.ViewAnimatic(project))
}

// Build создаёт задание сборки либо проверки текущих входов без принятия результата.
func (s *AnimaticService) Build(project string, planOnly bool) (jobs.Info, error) {
	return wire.Done(s.service.Build(project, planOnly))
}

// Fragment создаёт задание самостоятельной пробы выбранного диапазона планов.
func (s *AnimaticService) Fragment(project, from, to string) (animatic.Fragment, error) {
	return wire.Done(s.service.Fragment(project, from, to))
}
