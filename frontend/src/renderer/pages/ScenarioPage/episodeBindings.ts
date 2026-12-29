/** Выбор режиссёра хранится отдельно от исходной редакции до утверждения. */
import type { CastEdit, CastText, StoryEdit } from '@shared/scenario-workflow';
import type { CastFile, ScenarioStory, StoryBindings, StoryOutline } from '@shared/types';
import { scenarioTexts } from '@shared/texts/scenario';

export type CastDraft = CastText & Pick<CastEdit, 'rejected'>;
export type StoryDraft = Omit<StoryEdit, 'project' | 'id'>;

/** Произвольный авторский текст, включая constructor, может совпасть с именем свойства прототипа. */
export function assigned(bindings: StoryBindings, episode: string, need: string): string[] {
  const rows = Object.hasOwn(bindings, episode) ? bindings[episode] : undefined;
  return rows && Object.hasOwn(rows, need) ? [...new Set(rows[need])] : [];
}

/** Если карточка уже недоступна, код позволяет увидеть и снять прежнюю связь. */
export function cardName(cast: CastFile | null | undefined, id: string): string {
  const entity = cast?.entities.find((e) => e.id === id);
  return entity ? scenarioTexts.casting.card(entity.name, id) : id;
}

/** Порядок кликов и повтор одного кода не влияют на сравнение. */
export function compareAssignments(before: StoryBindings, after: StoryBindings, episode: string, need: string) {
  const old = assigned(before, episode, need);
  const next = assigned(after, episode, need);
  return {
    kept: old.filter((id) => next.includes(id)),
    added: next.filter((id) => !old.includes(id)),
    removed: old.filter((id) => !next.includes(id))
  };
}

/** Одна карточка может участвовать в нескольких требованиях и эпизодах. */
export function usedCards(bindings: StoryBindings): Set<string> {
  return new Set(Object.values(bindings).flatMap((episode) => Object.values(episode).flat()));
}

/** Отказ обратим в черновике. Для оценки последствий и записи используется один и тот же состав. */
export function castReview(value: CastDraft, outline: StoryOutline, saved: CastFile | null) {
  const { cast, bindings, rejected = [] } = value;
  const used = usedCards(bindings);
  const entities = cast.entities.filter((e) => !rejected.includes(e.id));
  const unassigned = entities.filter((e) => e.kind !== 'world' && !used.has(e.id) && !saved?.entities.some((item) => item.id === e.id));
  const missing = outline.episodes.flatMap((ep, index) =>
    [...new Set(ep.needs)].flatMap((need) => {
      const ids = assigned(bindings, ep.id, need);
      return !ids.length || ids.some((id) => !entities.some((e) => e.id === id)) ? [{ index, need }] : [];
    })
  );
  return { cast: { ...cast, entities }, used, unassigned, missing, incomplete: !!(missing.length || unassigned.length) };
}

/** Источник переноса должен исчезнуть, а цель впервые появиться в том же эпизоде.
 * Смена текста ещё раз отменяет прежнее решение, даже если его позиция не изменилась. */
export function validRenames(saved: ScenarioStory | undefined, draft: StoryDraft) {
  return (draft.renames ?? []).filter(({ episodeId, from, to }) => {
    const old = saved?.outline?.episodes.find((ep) => ep.id === episodeId);
    const next = draft.outline.episodes.find((ep) => ep.id === episodeId);
    return (
      old?.needs.includes(from) &&
      !old.needs.includes(to) &&
      next?.needs.includes(to) &&
      !next.needs.includes(from) &&
      assigned(saved?.bindings ?? {}, episodeId, from).length
    );
  });
}

/** Изменения всегда считаются относительно проекта, даже при сравнении двух редакций агента. */
export function storyAssignmentChanges(saved: ScenarioStory, draft: StoryDraft) {
  const old = saved.outline?.episodes ?? [];
  const next = draft.outline.episodes;
  const renames = validRenames(saved, draft);
  const bindings = saved.bindings ?? {};
  return [...next, ...old.filter((ep) => !next.some((item) => item.id === ep.id))].flatMap((ep) => {
    const removed = !next.includes(ep);
    const previous = old.find((item) => item.id === ep.id);
    const sources = [...new Set(previous?.needs)].filter((need) => (removed || !ep.needs.includes(need)) && assigned(bindings, ep.id, need).length);
    const targets = removed ? [] : [...new Set(ep.needs)].filter((need) => !previous?.needs.includes(need));
    if (!sources.length && !targets.length) return [];
    return [
      {
        ep,
        sources,
        targets,
        index: (removed ? old : next).indexOf(ep),
        removed,
        transfers: renames.filter((item) => item.episodeId === ep.id)
      }
    ];
  });
}
