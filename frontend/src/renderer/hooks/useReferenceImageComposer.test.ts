import type * as React from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  EVEN_LIGHT_PROMPT,
  PLAIN_BACKGROUND_PROMPT,
  REFERENCE_VIEW_PROMPTS,
  WHOLE_OBJECT_PROMPT,
  defaultReferenceOptions,
  plainBackgroundByDefault,
  type ReferenceImageContext,
  type ReferenceImageContextDrafts
} from '@shared/reference-image-generation';
import { DEFAULT_REFERENCE_SECTIONS, composeReferencePrompt, useReferenceImageComposer } from './useReferenceImageComposer';

const fixture = vi.hoisted(() => ({
  states: [] as unknown[],
  refs: [] as { current: unknown }[],
  stateIndex: 0,
  refIndex: 0,
  effectIndex: 0,
  effects: [] as { deps: readonly unknown[]; cleanup?: () => void }[],
  pending: [] as (() => void)[],
  describeError: (failure: unknown) => (failure instanceof Error ? failure.message : String(failure))
}));
// Стенд исполняет эффекты и поздние ответы чтения, не создавая DOM и не вызывая настоящий API.
vi.mock('react', async (original) => ({
  ...(await original<typeof React>()),
  useState: (initial: unknown) => {
    const index = fixture.stateIndex++;
    if (!(index in fixture.states)) fixture.states[index] = typeof initial === 'function' ? initial() : initial;
    return [
      fixture.states[index],
      (value: unknown) => {
        fixture.states[index] = typeof value === 'function' ? value(fixture.states[index]) : value;
      }
    ];
  },
  useRef: (initial: unknown) => fixture.refs[fixture.refIndex++] ?? (fixture.refs[fixture.refIndex - 1] = { current: initial }),
  useEffect: (effect: () => (() => void) | void, deps: readonly unknown[]) => {
    const index = fixture.effectIndex++;
    const old = fixture.effects[index];
    if (!old || deps.some((value, n) => !Object.is(value, old.deps[n])))
      fixture.pending.push(() => {
        old?.cleanup?.();
        fixture.effects[index] = { deps, cleanup: effect() ?? undefined };
      });
  }
}));
vi.mock('../state', () => ({ useApp: () => ({ describeError: fixture.describeError }) }));
const context: ReferenceImageContext = {
  clipName: 'Название для исключения',
  idea: 'Длинная идея клипа',
  lyrics: '[Куплет 1]\nТекст песни',
  visualStyle: 'Объёмный 3D, мягкий свет'
};
const api = vi.fn();
function RenderHook(drafts?: ReferenceImageContextDrafts, enabled = true, supportNotes = '') {
  fixture.stateIndex = fixture.refIndex = fixture.effectIndex = 0;
  const value = useReferenceImageComposer({ enabled, project: '/project', basePrompt: 'Нарисуй героя.', description: 'Красная куртка', supportNotes, drafts });
  for (const effect of fixture.pending.splice(0)) effect();
  return value;
}
async function settle() {
  await new Promise((resolve) => setTimeout(resolve, 0));
  return RenderHook();
}
beforeEach(() => {
  fixture.states = [];
  fixture.refs = [];
  fixture.effects = [];
  fixture.pending = [];
  vi.clearAllMocks();
  api.mockResolvedValue(context);
  vi.stubGlobal('window', { api: { referenceImages: { context: api } } });
});

describe('конструктор полного промпта референса', () => {
  it('по умолчанию включает только описание, а визуальные правила и остальные разделы требуют явного выбора', async () => {
    RenderHook();
    const value = await settle();
    expect(value.prompt).toBe('Нарисуй героя.\n\nОписание объекта:\nКрасная куртка');
    for (const hidden of [context.clipName, context.idea, context.lyrics, context.visualStyle]) expect(value.prompt).not.toContain(hidden);
    value.change('visualStyle', true);
    expect(RenderHook().prompt).toContain(`Общие визуальные правила:\n${context.visualStyle}`);
    RenderHook().change('visualStyle', false);
    RenderHook().change('idea', true);
    const changed = RenderHook();
    expect(changed.prompt).toContain(context.idea);
    expect(changed.prompt).not.toContain(context.visualStyle);
    expect(changed.prompt).not.toContain(context.lyrics);
  });

  it('поздний context не перезаписывает ручной текст; переключатели ждут явной пересборки', async () => {
    let finish!: (value: ReferenceImageContext) => void;
    api.mockReturnValueOnce(
      new Promise<ReferenceImageContext>((resolve) => {
        finish = resolve;
      })
    );
    RenderHook().edit('  Ровно мой текст\n');
    expect(RenderHook().ready).toBe(true);
    finish(context);
    await settle();
    expect(RenderHook().prompt).toBe('  Ровно мой текст\n');
    RenderHook().change('lyrics', true);
    expect(RenderHook().prompt).toBe('  Ровно мой текст\n');
    expect(RenderHook().sections.lyrics).toBe(false);
    RenderHook().rebuild();
    expect(RenderHook().manual).toBe(false);
    expect(RenderHook().prompt).toContain('Красная куртка');
    expect(RenderHook().prompt).not.toContain(context.visualStyle);
    expect(RenderHook().prompt).not.toContain('Ровно мой текст');
  });

  it('ошибка optional context оставляет ручной режим, а повтор чтения сохраняет ручные правки', async () => {
    const failure = new Error('Не прочитан файл песни');
    api.mockRejectedValueOnce(failure);
    RenderHook();
    const failed = await settle();
    expect(failed).toMatchObject({ error: failure.message, loading: false, ready: false, manual: false, withoutClipContext: false, context: null });
    expect(api).toHaveBeenCalledExactlyOnceWith('/project', undefined);
    // Вручную введённый текст принадлежит пользователю и после восстановления разделов клипа.
    failed.withoutContext();
    const prompt = 'Точный самостоятельный промпт';
    RenderHook().edit(prompt);
    const edited = RenderHook();
    expect(edited).toMatchObject({ ready: true, manual: true, prompt });
    expect(api).toHaveBeenCalledTimes(1);
    edited.retry();
    RenderHook();
    const restored = await settle();
    expect(api).toHaveBeenCalledTimes(2);
    expect(api).toHaveBeenLastCalledWith('/project', undefined);
    expect(restored).toMatchObject({ error: null, loading: false, ready: true, manual: true, withoutClipContext: false, context, prompt });
  });

  it('без контекста конструктор остаётся живым, а успешный повтор возвращает разделы клипа', async () => {
    api.mockRejectedValueOnce(new Error('Не прочитан сценарий'));
    RenderHook();
    await settle();
    RenderHook().withoutContext();
    let value = RenderHook();
    expect(value.manual).toBe(false);
    expect(value.ready).toBe(true);
    expect(value.withoutClipContext).toBe(true);
    expect(value.prompt).toContain('Красная куртка');
    value.change('description', false);
    expect(RenderHook().prompt).not.toContain('Красная куртка');
    RenderHook().changeOptions({ evenLight: true });
    expect(RenderHook().prompt).toContain(EVEN_LIGHT_PROMPT);
    // Ручная правка и «Собрать заново» работают и без контекста клипа.
    RenderHook().edit('Свой текст');
    expect(RenderHook().manual).toBe(true);
    RenderHook().rebuild();
    value = RenderHook();
    expect(value.manual).toBe(false);
    expect(value.prompt).toContain(EVEN_LIGHT_PROMPT);
    RenderHook().retry();
    RenderHook();
    await settle();
    value = RenderHook();
    expect(value.withoutClipContext).toBe(false);
    expect(value.context).toEqual(context);
    value.change('visualStyle', true);
    expect(RenderHook().prompt).toContain(context.visualStyle);
  });

  it('читает текущие черновики отдельным API и не перечитывает их при каждом render', async () => {
    const drafts = { idea: 'Черновик идеи', lyrics: 'Черновик песни' };
    RenderHook(drafts);
    await new Promise((resolve) => setTimeout(resolve, 0));
    RenderHook({ ...drafts });
    RenderHook({ ...drafts });
    expect(api).toHaveBeenCalledExactlyOnceWith('/project', drafts);
  });

  it('режим обложки не читает контекст референса', () => {
    RenderHook(undefined, false);
    expect(api).not.toHaveBeenCalled();
  });
});

// Ручной итог остаётся окончательным даже после смены списка изображений или позднего чтения контекста.
it('включает примечания только явно и обновляет их при смене опор, сохраняя ручную редактуру', async () => {
  const note = 'Опора 1 (Спереди):\nСохранить лицо';
  RenderHook(undefined, true, note);
  await new Promise((resolve) => setTimeout(resolve, 0));
  let value = RenderHook(undefined, true, note);
  expect(value.sections.supportNotes).toBe(false);
  expect(value.prompt).not.toContain('Сохранить лицо');
  value.change('supportNotes', true);
  value = RenderHook(undefined, true, note);
  expect(value.prompt).toContain('Примечания к выбранным опорам:\n' + note);
  RenderHook(undefined, true, '');
  value = RenderHook(undefined, true, '');
  expect(value.prompt).not.toContain('Сохранить лицо');
  value.edit('  Мой окончательный текст\n');
  RenderHook(undefined, true, note);
  value = RenderHook(undefined, true, note);
  expect(value.prompt).toBe('  Мой окончательный текст\n');
  value.rebuild();
  expect(RenderHook(undefined, true, note).prompt).toContain(note);
  RenderHook(undefined, true, note).change('supportNotes', false);
  expect(RenderHook(undefined, true, note).prompt).not.toContain(note);
});

describe('параметры изображения референса', () => {
  const base = 'Создай изображение референса. Объект: дом.';
  const object = defaultReferenceOptions('character');

  it('у объектов включены, у локации, стиля и мира выключены, ракурс не задан', () => {
    expect(['character', 'vehicle', 'prop', 'animal', undefined].map(plainBackgroundByDefault)).toEqual([true, true, true, true, true]);
    expect(['location', 'style', 'world'].map(plainBackgroundByDefault)).toEqual([false, false, false]);
    expect(object).toEqual({ plainBackground: true, wholeObject: true, evenLight: true, view: null });
    expect(defaultReferenceOptions('location')).toEqual({ plainBackground: false, wholeObject: false, evenLight: false, view: null });
  });

  it('идут сразу за объектом: ракурс, целиком, фон, свет', () => {
    const prompt = composeReferencePrompt(base, 'Красная крыша', null, DEFAULT_REFERENCE_SECTIONS, '', { ...object, view: 'side' });
    const lines = [REFERENCE_VIEW_PROMPTS.side, WHOLE_OBJECT_PROMPT, PLAIN_BACKGROUND_PROMPT, EVEN_LIGHT_PROMPT].join('\n');
    expect(prompt.startsWith(`${base}\n\n${lines}\n\n`)).toBe(true);
  });

  it('снятый параметр не попадает в промпт, а у крупного плана лица нет «целиком»', () => {
    const off = composeReferencePrompt(base, '', null, DEFAULT_REFERENCE_SECTIONS, '', { ...object, plainBackground: false, evenLight: false });
    expect(off).not.toContain(PLAIN_BACKGROUND_PROMPT);
    expect(off).not.toContain(EVEN_LIGHT_PROMPT);
    const face = composeReferencePrompt(base, '', null, DEFAULT_REFERENCE_SECTIONS, '', { ...object, view: 'face' });
    expect(face).toContain(REFERENCE_VIEW_PROMPTS.face);
    expect(face).not.toContain(WHOLE_OBJECT_PROMPT);
    expect(composeReferencePrompt(base, '', null, DEFAULT_REFERENCE_SECTIONS)).toBe(base);
  });
});
