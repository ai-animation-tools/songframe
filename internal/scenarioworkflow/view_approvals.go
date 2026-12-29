package scenarioworkflow

import (
	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/sourceinputs"
)

// ViewApprovalChanges вызывается под блокировкой прямо перед публикацией
// кастинга или исходников. Только здесь ещё можно сверить полный комплект
// до замены вида. При расхождении оставляем исходное решение для сверки.
func ViewApprovalChanges(project, stage string) []scenarioapply.Change {
	state := readApprovals(project)
	cards, _ := dynvalue.AsObject(state.Value("castApproval"))
	pair := hashesFrom(state.Value("approval"))
	plans, _ := dynvalue.AsObject(state.Value("scenesApproval"))
	shots := hashesFrom(dynvalue.GetPath(state, "scenesApproval", "hashes"))
	// У содержательных снимков отпечаток описи уже не включает виды.
	manifest, err := readManifest(project)
	if err != nil {
		return nil
	}
	sources := scenario.StorySources(manifest)
	sourcesDigest := documentDigest(sources)
	full := func(h *hashes) bool {
		digest, ok := h.get(sourceinputs.ManifestPath)
		return ok && !sameDigest(digest, sourcesDigest)
	}
	checkPlans := full(pair) || full(shots)
	checkCast := cards != nil && cards.Has("castImages")
	if !checkPlans && !checkCast {
		return nil
	}
	next, err := readManifest(stage)
	if err != nil || !deepEqual(sources, scenario.StorySources(next)) {
		return nil
	}
	before, err := readStoryCast(project, manifest)
	if err != nil || before == nil {
		return nil
	}
	after, err := readStoryCast(stage, next)
	composition := scenario.CastComposition(before)
	if err != nil || !deepEqual(composition, scenario.CastComposition(after)) {
		return nil
	}
	if deepEqual(before, after) && deepEqual(manifest.Value("references"), next.Value("references")) {
		return nil
	}

	changed := false
	// Сохраняем отпечатки сюжета и связей как есть. Изменение любой из
	// этих зависимостей по-прежнему потребует решения автора.
	if checkCast && cards.Value("cast") == *documentDigest(before) {
		images, err := readCastImages(project, before, manifest, nil)
		if err == nil && cards.Value("castImages") == *documentDigest(images) {
			cards.Delete("castImages")
			cards.Set("cast", *documentDigest(composition))
			changed = true
		}
	}
	if checkPlans {
		if in, err := readInputs(project); err == nil && in.pairValid && len(in.problems) == 0 {
			materials := in.materialHashes()
			if pair.matches(materials) {
				state.Set("approval", in.approval.object())
				changed = true
			}
			if plans != nil && shots.matches(materials) {
				plans.Set("hashes", in.approval.object())
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	return []scenarioapply.Change{approvalChange(state)}
}
