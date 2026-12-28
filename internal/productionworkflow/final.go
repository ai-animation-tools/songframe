package productionworkflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"songframe/internal/agents"
	"songframe/internal/dynvalue"
	"songframe/internal/production"
	"songframe/internal/regenerateshot"
)

// PrepareFinal открывает перевод именно просмотренного черновика. Повторный выбор
// ведёт к существующему заказу, в том числе после обрыва до получения номера.
func (w *Workflow) PrepareFinal(ctx context.Context, project, shot, packageDir, resultToken string) (View, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	c, err := ReadContext(project, shot, packageDir)
	if err != nil {
		return View{}, err
	}
	if c.PackageDir == "" || c.StaticShot || c.DerivedFrom != "" || c.SceneChanged {
		return View{}, errors.New(textPackageUnavailable)
	}
	if w.busy[key(c.Project, shot)] || slices.ContainsFunc(w.options.Agents.List(c.Project), func(job agents.Job) bool { return job.Status == "running" }) || (w.options.IsPackageBusy != nil && w.options.IsPackageBusy(c.Project, c.PackageDir)) {
		return View{}, errors.New(textOperationBusy)
	}
	if w.store.Read(c.Project, shot).active() {
		return View{}, errors.New(textResolveProposalFirstError)
	}
	pkg, err := production.ReadPackage(c.Project, c.PackageDir)
	if err != nil {
		return View{}, err
	}
	if pkg == nil || resultToken == "" || resultToken != pkg.ResultToken || pkg.Request == nil || pkg.Request.Draft == nil || pkg.Request.GenerationID == nil || pkg.Request.Provider == nil || len(pkg.Request.Downloads) != 1 {
		return View{}, errors.New("Откройте полученный черновик заново и проверьте выбранное видео.")
	}
	existing, err := production.FinalAttempt(c.Project, shot, *pkg.Request.Provider, *pkg.Request.GenerationID)
	if err != nil {
		return View{}, err
	}
	if existing != "" {
		return w.view(c.Project, shot, existing)
	}
	if err := ctx.Err(); err != nil {
		return View{}, err
	}
	target := nextPackage(c.Project, shot)
	if err := regenerateshot.PrepareFinal(c.Project, shot, c.PackageDir, target); err != nil {
		return View{}, err
	}
	// В комплект при приёмке попадут также исходное описание, опоры и перевод промпта.
	workflow, err := carryPreparation(c, target, false)
	if err == nil {
		for _, field := range []string{"description_approved", "timing", "keyframe_count", "prompt", "approved_prompt_sha256", "keyframe_notes"} {
			if v := c.workflowValue(field); v != dynvalue.Undefined {
				workflow.Set(field, v)
			}
		}
		err = writeProjectJSON(filepath.Join(target, "workflow.json"), workflow)
	}
	if err != nil {
		_ = os.RemoveAll(target)
		return View{}, err
	}
	return w.view(c.Project, shot, target)
}
