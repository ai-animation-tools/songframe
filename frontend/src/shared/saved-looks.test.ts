import { describe, expect, it } from 'vitest';
import {
  descriptionLooksQuestion,
  defaultSavedLookKind,
  insertSavedLookMark,
  defaultSavedLookName,
  groupAccountLooks,
  savedLookNameLength,
  savedLookState,
  type SavedLookRules,
  type SavedLooksView,
  type ShotLooksView
} from './saved-looks';

const rules: SavedLookRules = {
  nameMaxChars: 5,
  extraMin: 1,
  extraMax: 3,
  kinds: ['character', 'prop', 'costume'],
  coverFixed: true,
  descriptionRequired: false
};

describe('сохранённые образы', () => {
  it('делит образы аккаунта на подходящие, неизвестные и образы других героев', () => {
    const owner = { clip: 'prichal', hero: 'Рыбак', current: false };
    const looks = [
      { id: '1', name: 'Свой', owners: [{ clip: '', hero: 'Герой', current: true }] },
      { id: '2', name: 'С сайта', owners: [] },
      { id: '3', name: 'Рыбак', owners: [owner] },
      { id: '4', name: 'Тот же герой', owners: [owner] }
    ];
    const groups = groupAccountLooks(looks, { reference: 'hero', status: 'none', matches: ['1', '4'] });
    expect(groups.matching.map((look) => look.id)).toEqual(['1', '4']);
    expect(groups.free.map((look) => look.id)).toEqual(['2']);
    expect(groups.other.map((look) => look.id)).toEqual(['3']);
  });

  it('берёт статус референса из отчёта, без отчёта или поддержки — null', () => {
    const view: SavedLooksView = {
      supported: true,
      provider: 'test',
      rules,
      report: { account: 'a', count: 1, states: [{ reference: 'hero', status: 'ready', look: '1', name: 'Герой', matches: ['1'] }], looks: [] },
      error: '',
      checkedAt: '2026-01-02T12:00:00.000Z',
      previous: false
    };
    expect(savedLookState(view, 'hero')?.status).toBe('ready');
    expect(savedLookState(view, 'cup')).toEqual({ reference: 'cup', status: 'none', matches: [] });
    expect(savedLookState({ ...view, report: null, error: 'Нет входа.' }, 'hero')).toBeNull();
    expect(savedLookState({ ...view, supported: false }, 'hero')).toBeNull();
    expect(savedLookState(null, 'hero')).toBeNull();
  });

  it('вид по умолчанию — вид референса, если провайдер его хранит, иначе первый', () => {
    expect(defaultSavedLookKind('prop', rules)).toBe('prop');
    expect(defaultSavedLookKind('style', rules)).toBe('character');
  });

  it('имя по умолчанию укорачивается по символам, а не по единицам UTF-16', () => {
    expect(defaultSavedLookName('  Девочка в плаще ', rules)).toBe('Девочка'.slice(0, 5));
    expect(defaultSavedLookName('🙂🙂🙂🙂🙂🙂', rules)).toBe('🙂🙂🙂🙂🙂');
    expect(savedLookNameLength(' 🙂я ')).toBe(2);
  });
});

describe('метка героя в своём видеопромпте', () => {
  it('встаёт за курсором с пробелами по краям и курсором за меткой', () => {
    expect(insertSavedLookMark('The man walks.', 7, 7, 'hero')).toEqual({ text: 'The man [@hero] walks.', caret: 15 });
    expect(insertSavedLookMark('The man walks.', 8, 8, 'hero')).toEqual({ text: 'The man [@hero] walks.', caret: 15 });
    expect(insertSavedLookMark('The man, tired.', 7, 7, 'hero')).toEqual({ text: 'The man [@hero], tired.', caret: 15 });
    expect(insertSavedLookMark('', 0, 0, 'hero')).toEqual({ text: '[@hero]', caret: 7 });
  });

  it('не удаляет выделенное упоминание: метка встаёт после него', () => {
    expect(insertSavedLookMark('The gull flies.', 4, 8, 'gull')).toEqual({ text: 'The gull [@gull] flies.', caret: 16 });
  });
});

describe('вопрос об образах перед описанием плана', () => {
  const view = (heroes: ShotLooksView['heroes'], extra: Partial<ShotLooksView> = {}): ShotLooksView => ({
    supported: true,
    references: false,
    model: 'test-video',
    limit: 2,
    kinds: ['character', 'prop'],
    heroes,
    error: '',
    ...extra
  });
  const hero = (code: string, kind: string, status: ShotLooksView['heroes'][number]['status']) => ({ code, name: code, kind, status });

  it('у попытки «По референсам» спрашивает о сущностях принимаемых видов без образа или с удалённым образом', () => {
    const question = descriptionLooksQuestion(
      view([hero('mira', 'character', 'none'), hero('lamp', 'prop', 'missing'), hero('pier', 'location', 'none'), hero('lev', 'character', 'ready')], {
        references: true
      })
    );
    expect(question?.without.map((item) => item.code)).toEqual(['mira', 'lamp']);
    expect(question?.choose).toEqual([]);
  });

  it('у попытки «По опорам» спрашивает без образа только о персонажах и транспорте: место, предметы и костюм держат опоры', () => {
    const kinds = ['character', 'vehicle', 'location', 'prop', 'costume'];
    const question = descriptionLooksQuestion(
      view(
        [
          hero('mira', 'character', 'none'),
          hero('bus', 'vehicle', 'missing'),
          hero('square', 'location', 'none'),
          hero('lamp', 'prop', 'none'),
          hero('coat', 'costume', 'none')
        ],
        { kinds }
      )
    );
    expect(question?.without.map((item) => item.code)).toEqual(['mira', 'bus']);
    // Место без образа при персонажах с образами вопроса не даёт.
    expect(descriptionLooksQuestion(view([hero('square', 'location', 'none'), hero('lev', 'character', 'ready')], { kinds }))).toBeNull();
    // Выбор при избытке образов остаётся: в нём и место с образом.
    const over = descriptionLooksQuestion(
      view([hero('square', 'location', 'ready'), hero('lev', 'character', 'ready'), hero('lamp', 'prop', 'none'), hero('kim', 'character', 'ready')], { kinds })
    );
    expect(over?.without).toEqual([]);
    expect(over?.choose.map((item) => item.code)).toEqual(['lev', 'kim', 'square']);
  });

  it('предлагает выбор, если образов принимаемых видов больше предела модели: персонажи первыми, устаревший образ — тоже образ', () => {
    const question = descriptionLooksQuestion(view([hero('c', 'prop', 'ready'), hero('a', 'character', 'ready'), hero('b', 'character', 'stale')]));
    expect(question?.choose.map((item) => item.code)).toEqual(['a', 'b', 'c']);
    expect(question?.without).toEqual([]);
    // Образ вида, который модель не принимает, в запрос не пойдёт и предел не занимает.
    expect(descriptionLooksQuestion(view([hero('a', 'character', 'ready'), hero('b', 'prop', 'ready'), hero('c', 'location', 'ready')]))).toBeNull();
  });

  it('не спрашивает, если модель образы не принимает, статусы неизвестны или всё в порядке', () => {
    const missing = [hero('mira', 'character', 'none')];
    expect(descriptionLooksQuestion(view(missing, { limit: 0 }))).toBeNull();
    expect(descriptionLooksQuestion(view(missing, { supported: false }))).toBeNull();
    expect(descriptionLooksQuestion(view(missing, { error: 'Нет входа.' }))).toBeNull();
    expect(descriptionLooksQuestion(view([hero('lev', 'character', 'ready')]))).toBeNull();
  });
});
