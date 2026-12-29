import { describe, expect, it } from 'vitest';
import type { CastEntity, CastFile, StoryOutline } from '@shared/types';
import { assigned, castReview, compareAssignments, storyAssignmentChanges, validRenames } from './episodeBindings';

const episode = (id: string, ...needs: string[]) => ({ id, music: 'Куплет', action: 'Смена караула', needs });
const outline: StoryOutline = { summary: 'У ворот', questions: [], episodes: [episode('a', 'Дозор', 'Ворота', 'Дозор'), episode('b', 'Дозор')] };
const bindings = { a: { Дозор: ['one', 'two'], Ворота: ['gate'] }, b: { Дозор: ['two'] } };
const card = (id: string, kind = 'character'): CastEntity => ({
  id,
  kind,
  name: 'Часовой',
  short_name: 'Часовой',
  appearance: '',
  role: '',
  images: [],
  initial_state: {}
});
const saved: CastFile = { schema_version: 1, properties: {}, entities: [card('one'), card('gate', 'location'), card('spare')] };
const cast: CastFile = { ...saved, entities: [...saved.entities, card('two'), card('light', 'world')] };

describe('Состав по требованиям эпизодов', () => {
  it('сравнивает коды в пределах одной строки и не учитывает порядок или дубли', () => {
    const next = { a: { Дозор: ['two', 'one', 'one'] }, b: { Дозор: ['one'] } };
    expect(compareAssignments(bindings, next, 'a', 'Дозор')).toEqual({ kept: ['one', 'two'], added: [], removed: [] });
    expect(compareAssignments(bindings, next, 'b', 'Дозор')).toEqual({ kept: [], added: ['one'], removed: ['two'] });
    expect(assigned({}, 'constructor', 'constructor')).toEqual([]);
    expect(assigned({ a: {} }, 'a', 'constructor')).toEqual([]);
  });

  it('показывает все пропуски в эпизодах, одну строку для повтора и только новые карточки без связи', () => {
    const empty = castReview({ cast, bindings: { a: { Дозор: [] } } }, outline, saved);
    expect(empty.missing).toEqual([
      { index: 0, need: 'Дозор' },
      { index: 0, need: 'Ворота' },
      { index: 1, need: 'Дозор' }
    ]);
    expect(empty.unassigned.map((c) => c.id)).toEqual(['two']);
    expect(empty.incomplete).toBe(true);
    const full = castReview({ cast, bindings }, outline, saved);
    expect([...full.used]).toEqual(['one', 'two', 'gate']);
    expect(full.incomplete).toBe(false);
  });

  it('требует решения только после последнего снятия, исключает отклонённую карточку из записи, сохраняя исходную редакцию', () => {
    const next = { ...bindings, a: { ...bindings.a, Дозор: ['one'] } };
    expect(castReview({ cast, bindings: next }, outline, saved).incomplete).toBe(false);
    const last = { ...next, b: { Дозор: ['one'] } };
    expect(castReview({ cast, bindings: last }, outline, saved).incomplete).toBe(true);
    const result = castReview({ cast, bindings: last, rejected: ['two'] }, outline, saved);
    expect(result.incomplete).toBe(false);
    expect(result.cast.entities.map((c) => c.id)).toEqual(['one', 'gate', 'spare', 'light']);
    expect(cast.entities.some((c) => c.id === 'two')).toBe(true);
  });
});

describe('Изменение требований сюжета', () => {
  const story = { outline, bindings };
  const renamed = { logline: 'Пост', outline: { ...outline, episodes: [episode('b', 'Дозор'), episode('a', 'Ворота', 'Смена')] } };
  const renames = [{ episodeId: 'a', from: 'Дозор', to: 'Смена' }];

  it('сохранение одного повтора и перестановка эпизодов не затрагивают назначения', () => {
    const draft = { ...renamed, outline: { ...outline, episodes: [episode('b', 'Дозор'), episode('a', 'Ворота', 'Дозор')] } };
    expect(storyAssignmentChanges(story, draft)).toEqual([]);
    expect(validRenames(story, { ...draft, renames })).toEqual([]);
  });

  it('сохраняет только явный выбор при переименовании в том же эпизоде', () => {
    expect(storyAssignmentChanges(story, renamed)).toMatchObject([{ index: 1, sources: ['Дозор'], targets: ['Смена'], transfers: [] }]);
    expect(storyAssignmentChanges(story, { ...renamed, renames })).toMatchObject([{ index: 1, transfers: renames }]);
    const split = { ...renamed, outline: { ...outline, episodes: [episode('a', 'Дозор', 'Ворота', 'Смена')] } };
    expect(storyAssignmentChanges(story, { ...split, renames })).toMatchObject([
      { sources: [], targets: ['Смена'], transfers: [] },
      { removed: true, sources: ['Дозор'], targets: [] }
    ]);
  });
});
