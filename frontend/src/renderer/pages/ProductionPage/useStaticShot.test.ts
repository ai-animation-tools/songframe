/** Черновик сборки из опор проверяется до записи: кадры смены и диапазоны параметров. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Api } from '@shared/api';
import { productionTexts } from '@shared/texts/production';
import type { StaticShotView } from '@shared/types';
import { deliveryJob } from '../../testing/deliveryStories';
import { deferred, HookHarness, settle } from '../../testing/hookHarness';
import { staticDraft, staticRecipe, useStaticShot } from './useStaticShot';

vi.mock('react', async (original) => ({ ...(await original<typeof import('react')>()), ...(await import('../../testing/hookHarness')).hookMocks }));
vi.mock('../../state', () => ({ useApp: () => ({ notify: vi.fn(), describeError: String }) }));
const texts = productionTexts.staticShot;

const view: StaticShotView = {
  shot: 'M04',
  fps: 25,
  frames: 100,
  states: [
    { frame: 'K01', timeSeconds: 0, fromFrame: 0, dissolveFrames: 0, path: '/p/K01.png', approved: true },
    { frame: 'K02', timeSeconds: 1.6, fromFrame: 40, dissolveFrames: 0, path: '/p/K02.png', approved: true }
  ],
  params: { dilate: 14, push_in: 0.03 },
  specs: [
    { name: 'dilate', title: 'Расширение', min: 0, max: 64, default: 14, step: 1, hint: '' },
    { name: 'push_in', title: 'Наезд', min: 0, max: 0.3, default: 0.03, step: 0.005, hint: '' }
  ],
  problem: '',
  preview: null,
  saved: false,
  jobId: ''
};

const draft = staticDraft(view);
const [dilate] = view.specs;

/** Загружаем снимок через настоящий хук. Счётчики отделяют запрет действия от показа его причины. */
async function openForm(snapshot = view) {
  const harness = new HookHarness();
  const api = {
    staticShot: vi.fn<Api['production']['staticShot']>().mockResolvedValue(snapshot),
    saveStaticRecipe: vi.fn<Api['production']['saveStaticRecipe']>(),
    buildStatic: vi.fn<Api['production']['buildStatic']>().mockResolvedValue(deliveryJob('tool', { project: '/p' }))
  };
  vi.stubGlobal('window', { api: { production: api } });
  const render = () => harness.render(() => useStaticShot('/p', 'M04-attempt', false, vi.fn()));
  render();
  await settle();
  return { api, render };
}

afterEach(() => vi.unstubAllGlobals());

describe('рецепт сборки из опор', () => {
  it('черновик по снимку даёт тот же рецепт', () => {
    expect(staticRecipe(view, staticDraft(view))).toEqual({
      schema_version: 1,
      states: [
        { frame: 'K01', from_frame: 0 },
        { frame: 'K02', from_frame: 40 }
      ],
      params: { dilate: 14, push_in: 0.03 }
    });
  });

  it.each([
    { name: 'дробный кадр', change: { from: ['0', '2.5'] }, reason: texts.frameInteger({ frame: 'K02' }) },
    { name: 'смена в конце плана', change: { from: ['0', '100'] }, reason: texts.frameOrder({ frame: 'K02', frames: view.frames }) },
    { name: 'совпавшие смены', change: { from: ['0', '0'] }, reason: texts.frameOrder({ frame: 'K02', frames: view.frames }) },
    { name: 'сдвиг базы', change: { from: ['3', '40'] }, reason: texts.baseFromZero },
    { name: 'растворение за концом', change: { dissolve: ['0', '2.5'] }, reason: texts.dissolveEnd({ frame: 'K02', end: view.frames, last: true }) },
    { name: 'отрицательное время', change: { dissolve: ['0', '-1'] }, reason: texts.dissolveNumber({ frame: 'K02' }) },
    { name: 'выше максимума', change: { params: { ...draft.params, dilate: '70' } }, reason: texts.paramRange(dilate) },
    { name: 'дробь при целом шаге', change: { params: { ...draft.params, dilate: '2.5' } }, reason: texts.paramRange(dilate) }
  ])('не записывает и не собирает ошибочный рецепт — $name', async ({ change, reason }) => {
    const { api, render } = await openForm();
    const invalid = { ...draft, ...change };
    expect(staticRecipe(view, invalid)).toBe(reason);
    render().change(invalid);
    const form = render();
    expect(form.reasons).toMatchObject({ save: reason, build: reason });
    await form.save();
    await form.build();
    expect(api.saveStaticRecipe).not.toHaveBeenCalled();
    expect(api.buildStatic).not.toHaveBeenCalled();
    expect(render().draft).toEqual(invalid);
  });

  it('растворение — секунды в кадрах проекта, только у состояний, не дальше конца плана', () => {
    expect(draft.dissolve).toEqual(['0', '0']);
    expect(staticRecipe(view, { ...draft, dissolve: ['0', '1,5'] })).toMatchObject({
      states: [
        { frame: 'K01', from_frame: 0 },
        { frame: 'K02', from_frame: 40, dissolve_frames: 38 }
      ]
    });
    expect(staticRecipe(view, { ...draft, dissolve: ['0', '2.4'] })).toMatchObject({ states: [{}, { dissolve_frames: 60 }] });
    expect(staticDraft({ ...view, states: [view.states[0], { ...view.states[1], dissolveFrames: 30 }] }).dissolve).toEqual(['0', '1.2']);
  });

  it('до утверждения опоры разрешает только запись исправленного рецепта', async () => {
    const problem = 'Опора K02 ещё не утверждена.';
    const pending = { ...view.states[1], approved: false };
    const { api, render } = await openForm({ ...view, states: [view.states[0], pending], problem });
    render().change({ ...draft, from: ['0', '100'] });
    const invalid = render();
    const reason = texts.frameOrder({ frame: 'K02', frames: view.frames });
    expect(invalid.reasons).toMatchObject({ save: reason, build: reason });
    await invalid.save();
    await invalid.build();
    expect(api.saveStaticRecipe).not.toHaveBeenCalled();
    invalid.change({ ...draft, from: ['0', '99'] });
    const corrected = render();
    expect(corrected.reasons).toMatchObject({ save: null, build: problem });
    await corrected.build();
    expect(api.saveStaticRecipe).not.toHaveBeenCalled();
    api.saveStaticRecipe.mockResolvedValue({ ...view, states: [view.states[0], { ...pending, fromFrame: 99 }], problem, saved: true });
    await corrected.save();
    expect(api.saveStaticRecipe).toHaveBeenCalledExactlyOnceWith(
      '/p',
      'M04-attempt',
      expect.objectContaining({
        states: [
          { frame: 'K01', from_frame: 0 },
          { frame: 'K02', from_frame: 99 }
        ]
      })
    );
    expect(api.buildStatic).not.toHaveBeenCalled();
    expect(render().draft.from).toEqual(['0', '99']);
  });

  it('с готовыми опорами ждёт записи максимального расширения и дробного наезда до сборки', async () => {
    const { api, render } = await openForm();
    const saved = deferred<StaticShotView>();
    api.saveStaticRecipe.mockReturnValueOnce(saved.promise);
    render().change({ ...draft, params: { dilate: '64', push_in: '0.1' } });
    const form = render();
    expect(form.reasons).toMatchObject({ save: null, build: null });
    const building = form.build();
    await settle();
    expect(api.saveStaticRecipe).toHaveBeenCalledExactlyOnceWith('/p', 'M04-attempt', expect.objectContaining({ params: { dilate: 64, push_in: 0.1 } }));
    expect(api.buildStatic).not.toHaveBeenCalled();
    saved.resolve({ ...view, saved: true, params: { dilate: 64, push_in: 0.1 } });
    await building;
    expect(api.buildStatic).toHaveBeenCalledExactlyOnceWith('/p', 'M04-attempt');
  });
});
