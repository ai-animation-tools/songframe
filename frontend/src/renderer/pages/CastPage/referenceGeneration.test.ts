import type * as React from 'react';
import { isValidElement, type ReactElement, type ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { CastFile, CastView } from '@shared/types';
import { castTexts } from '@shared/texts/cast';
import { commonTexts } from '@shared/texts/common';
import { sourcesTexts } from '@shared/texts/sources';
import { CastPage } from './CastPage';
import { CastEntityCard } from './components/CastEntityCard';
import { ImageGenerateButton } from '../../components/ImageGenerateButton';
import { ImageGenerateDialog } from '../../components/ImageGenerateDialog';
import { ReferenceTargetChangedError } from '../../hooks/useImageGeneration';

const fixture = vi.hoisted(() => ({
  project: '/project-a',
  states: [] as unknown[],
  refs: [] as { current: unknown }[],
  stateIndex: 0,
  refIndex: 0,
  notify: vi.fn(),
  refresh: vi.fn(),
  describeError: (error: unknown) => (error instanceof Error ? error.message : String(error))
}));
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
  useEffect: vi.fn(),
  useCallback: (value: unknown) => value,
  useMemo: (calculate: () => unknown) => calculate()
}));
vi.mock('react-router-dom', () => ({
  useSearchParams: () => [new URLSearchParams(), vi.fn()],
  useNavigate: () => vi.fn(),
  useLocation: () => ({ pathname: '/project/cast', search: '', hash: '' })
}));
vi.mock('../../components/PageLoader', () => ({ usePageLoading: vi.fn() }));
vi.mock('../../state', () => ({
  useApp: () => ({
    state: { current: fixture.project },
    aiAccess: { image: { selected: true, available: true, provider: 'test' } },
    refresh: fixture.refresh,
    notify: fixture.notify,
    describeError: fixture.describeError
  })
}));

const cast: CastFile = {
  schema_version: 1,
  properties: {},
  entities: [
    { id: 'hero', kind: 'character', name: 'Герой', short_name: '', role: 'Водитель', appearance: 'Красная куртка', images: [], initial_state: {} },
    { id: 'world', kind: 'world', name: 'Мир сцены', short_name: '', role: '', appearance: 'Осень', images: [], initial_state: {} }
  ]
};
const view: CastView = { cast, manifest: null, imagePaths: {}, problems: [] };
const api = { view: vi.fn(), attach: vi.fn(), close: vi.fn() };
type Node = ReactElement<Record<string, unknown>>;
function nodes(value: ReactNode): ReactElement[] {
  if (Array.isArray(value)) return value.flatMap(nodes);
  if (!isValidElement(value)) return [];
  const node = value as Node;
  return [node, ...nodes(node.props.children as ReactNode)];
}
function RenderPage() {
  fixture.stateIndex = fixture.refIndex = 0;
  return nodes(CastPage());
}
function cards() {
  return RenderPage().filter((node): node is ReactElement<React.ComponentProps<typeof CastEntityCard>> => node.type === CastEntityCard);
}
/** Проверяем действие после передачи причины через карточку до самой кнопки. */
function generationButtons() {
  return cards().map((card) => {
    const content = CastEntityCard(card.props);
    const button = nodes(content).find((node) => node.type === ImageGenerateButton);
    if (!button) throw new Error('В карточке нет кнопки генерации');
    const { disabled, disabledReason } = (ImageGenerateButton(button.props as React.ComponentProps<typeof ImageGenerateButton>) as Node).props;
    return { disabled, disabledReason };
  });
}
function generation() {
  const dialog = RenderPage().find((node) => node.type === ImageGenerateDialog);
  if (!dialog) throw new Error('Нет диалога генерации сущности');
  return dialog.props as React.ComponentProps<typeof ImageGenerateDialog>;
}

/** До успешной привязки нельзя закрыть оригинал или заменить введённые данные ответом сервиса. */
function expectNoPublication() {
  expect(api.view).not.toHaveBeenCalled();
  expect(api.close).not.toHaveBeenCalled();
  expect(fixture.refresh).not.toHaveBeenCalled();
  expect(fixture.notify).not.toHaveBeenCalled();
  expect(cards().map((node) => node.props.entity)).toStrictEqual(cast.entities);
}

function expectPublication() {
  expect(api.view).toHaveBeenCalledExactlyOnceWith('/project-a');
  expect(fixture.refresh).toHaveBeenCalledTimes(1);
  expect(api.close).toHaveBeenCalledExactlyOnceWith('accepted');
  expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(castTexts.imageAttached, 'success');
}

beforeEach(() => {
  fixture.project = '/project-a';
  fixture.refs = [];
  fixture.states = [null, null, view, JSON.parse(JSON.stringify(cast)), false, null, null];
  vi.clearAllMocks();
  api.view.mockResolvedValue(view);
  api.attach.mockResolvedValue(undefined);
  api.close.mockResolvedValue(undefined);
  vi.stubGlobal('window', {
    api: {
      cast: { view: api.view },
      referenceImages: { attach: api.attach, close: api.close },
      // Провайдер видео без сохранённых образов: статусов образов на карточках нет.
      savedLooks: { view: async () => ({ supported: false, provider: '', rules: null, report: null, error: '' }) }
    }
  });
});

describe('генерация для сохранённой сущности кастинга', () => {
  it('объясняет общее описание только при совпадении кода с референсом исходников', () => {
    const manifest: NonNullable<CastView['manifest']> = {
      schema_version: 1,
      track: null,
      lyrics: null,
      idea: null,
      cover: null,
      references: [{ id: 'hero', kind: 'character', name: 'Герой', short_name: '', description: 'Красная куртка', files: [], prompt: null }],
      updated_at: '2026-11-01T12:00:00Z'
    };
    fixture.states[2] = { ...view, manifest };
    expect(cards().map((node) => node.props.hasSharedDescription)).toEqual([true, false]);
    fixture.states[2] = view;
    expect(cards().map((node) => node.props.hasSharedDescription)).toEqual([false, false]);
  });

  it('прикладывает только сохранённые изображения выбранной сущности, включая основной вид', () => {
    const saved = structuredClone(cast);
    saved.entities[0].images = ['characters/hero.png', 'characters/hero-profile.jpg'];
    saved.entities[1].images = ['references/world.png'];
    fixture.states[2] = { ...view, cast: saved };
    fixture.states[3] = structuredClone(saved);
    cards()[0].props.onGenerate();
    expect(generation().referenceInput).toEqual({
      images: [
        { path: '/project-a/source/characters/hero.png', label: 'Другое' },
        { path: '/project-a/source/characters/hero-profile.jpg', label: 'Другое' }
      ]
    });
  });

  it('находит примечания по пути, сохраняя выбранное подмножество, порядок и нейтральные подписи', () => {
    const saved = structuredClone(cast);
    saved.entities[0].images = ['characters/hero-profile.jpg', 'characters/hero.png', 'external/image.png'];
    const files = [
      { path: 'characters/hero.png', view: 'front' as const, note: 'Сохранить лицо', sha256: 'a'.repeat(64), bytes: 10 },
      { path: 'characters/hero-profile.jpg', view: 'side' as const, note: '  Сохранить силуэт  ', sha256: 'b'.repeat(64), bytes: 20 },
      { path: 'characters/unused.png', view: 'back' as const, note: 'Не выбирать', sha256: 'c'.repeat(64), bytes: 30 }
    ];
    fixture.states[2] = {
      ...view,
      cast: saved,
      manifest: { references: [{ id: 'hero', name: 'Герой', files }] }
    };
    fixture.states[3] = structuredClone(saved);
    cards()[0].props.onGenerate();
    expect(generation().referenceInput).toEqual({
      images: [
        { path: '/project-a/source/characters/hero-profile.jpg', label: 'Сбоку', note: 'Сохранить силуэт' },
        { path: '/project-a/source/characters/hero.png', label: 'Спереди', note: 'Сохранить лицо' },
        { path: '/project-a/source/external/image.png', label: 'Другое' }
      ]
    });
  });

  it('пустые изображения не мешают генерации сохранённой сущности, включая мир; правки требуют Save', () => {
    expect(generationButtons()).toEqual(Array(2).fill({ disabled: false, disabledReason: null }));
    const edited = structuredClone(cast);
    edited.entities[0].appearance = 'Синяя куртка';
    fixture.states[3] = edited;
    expect(generationButtons()).toEqual(Array(2).fill({ disabled: true, disabledReason: castTexts.imageGenerationSaveFirst }));
    fixture.states[4] = true;
    expect(generationButtons()).toEqual(Array(2).fill({ disabled: true, disabledReason: commonTexts.operationPending }));
  });

  it('передаёт имя и внешность без сюжетной роли и прикрепляет результат только выбранной сущности', async () => {
    cards()[0].props.onGenerate();
    const props = generation();
    expect(props.target).toBe('Герой');
    expect(props.initialPrompt).toBe('Создай изображение референса для музыкального клипа. Объект: Герой.');
    expect(props.referenceDescription).toBe('Красная куртка');
    expect(props.referenceDescription).not.toContain('Водитель');
    expect(cards()[0].props.entity.role).toBe('Водитель');
    await props.onAccepted({
      id: 'accepted',
      path: '/tmp/full.png',
      prompt: 'Герой'
    });
    expect(api.attach).toHaveBeenCalledExactlyOnceWith('accepted', 'hero', undefined);
    expectPublication();
  });

  it('ошибка привязки не закрывает диалог и позволяет повторить тот же accept callback', async () => {
    const failure = new Error('Не удалось сохранить');
    api.attach.mockRejectedValueOnce(failure);
    cards()[0].props.onGenerate();
    const { onAccepted: accept } = generation();
    const result = { id: 'accepted', path: '/tmp/full.png', prompt: 'Герой', view: 'side' as const };
    const before = { ...result };
    await expect(accept(result)).rejects.toBe(failure);
    expect(result).toStrictEqual(before);
    expect(generation().target).toBe(cast.entities[0].name);
    expect(api.attach).toHaveBeenCalledExactlyOnceWith('accepted', 'hero', 'side');
    expectNoPublication();
    await accept(result);
    expect(api.attach.mock.calls).toEqual([
      ['accepted', 'hero', 'side'],
      ['accepted', 'hero', 'side']
    ]);
    expectPublication();
  });

  it('скрывает диалог при смене проекта и отклоняет callback прежнего объекта', async () => {
    cards()[0].props.onGenerate();
    const props = generation();
    // Возврат к той же папке не восстанавливает право старого окна записать результат.
    for (const project of ['/project-b', '/project-a']) {
      fixture.project = project;
      const page = RenderPage();
      if (project === '/project-b') expect(page.some((node) => node.type === ImageGenerateDialog)).toBe(false);
      const result = { id: 'accepted', path: '/tmp/full.png' };
      const before = { ...result };
      const pending = props.onAccepted(result);
      await expect(pending).rejects.toBeInstanceOf(ReferenceTargetChangedError);
      await expect(pending).rejects.toHaveProperty('message', sourcesTexts.referenceTargetChanged);
      expect(result).toStrictEqual(before);
      expect(api.attach).not.toHaveBeenCalled();
      expectNoPublication();
    }
  });

  it('после смены проекта не публикует поздний успех уже начатой привязки', async () => {
    cards()[0].props.onGenerate();
    const pending = generation().onAccepted({ id: 'accepted', path: '/tmp/full.png' });
    fixture.project = '/project-b';
    RenderPage();
    await pending;
    expect(api.attach).toHaveBeenCalledExactlyOnceWith('accepted', 'hero', undefined);
    expectNoPublication();
  });
});
