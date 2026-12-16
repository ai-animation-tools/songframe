/** Словарь свойств: проверка кода, перестановка, очистка перед сохранением и признак правок. */
import type * as React from 'react';
import { isValidElement, type ReactElement, type ReactNode } from 'react';
import { TextField } from '@mui/material';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { CastEntity, CastFile, CastView } from '@shared/types';
import { castTexts } from '@shared/texts/cast';
import { commonTexts } from '@shared/texts/common';
import { HookHarness, settle } from '../../testing/hookHarness';
import { ActionButton } from '../../components/ActionButton';
import { CastPage } from './CastPage';
import { CastEmptyState, CastPropertiesEditor, CastToolbar } from './components';
import { CastPropertyAddForm } from './components/CastPropertyAddForm';
import { moveItem } from '../../moveItem';
import { cleanProperties, dictionaryKinds, dictionaryProblem, patchProperty, propertyKeyProblem, propertyUsage, propertyValues } from './properties';

const entity = (id: string, kind: string, initial_state: Record<string, string> = {}): CastEntity => ({
  id,
  kind,
  name: id,
  short_name: id,
  role: '',
  appearance: '',
  images: [],
  initial_state
});

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
vi.mock('react-router-dom', () => ({
  useSearchParams: () => [new URLSearchParams(), vi.fn()],
  useNavigate: () => vi.fn(),
  useLocation: () => ({ pathname: '/project/cast', search: '', hash: '' })
}));
vi.mock('../../components/PageLoader', () => ({ usePageLoading: vi.fn() }));
const app = vi.hoisted(() => ({ state: { current: '/project' }, notify: vi.fn(), refresh: vi.fn(), describeError: String }));
vi.mock('../../state', () => ({ useApp: () => app }));

/** Обходим возвращённое дерево без запуска дочерних эффектов. Обработчики принадлежат форме и странице. */
function elements(node: ReactNode): ReactElement<Record<string, unknown>>[] {
  if (Array.isArray(node)) return node.flatMap(elements);
  if (!isValidElement<Record<string, unknown>>(node)) return [];
  return [node, ...elements(node.props.children as ReactNode)];
}

/** Проверяем запрет на кнопке и при прямой отправке формы с клавиатуры, сохраняя ввод между попытками. */
function addForm() {
  const harness = new HookHarness();
  const onAdd = vi.fn();
  const render = () => {
    const tree = harness.render(() => CastPropertyAddForm({ existingKeys: ['helmet'], onAdd }));
    const nodes = elements(tree);
    const field = (label: string) => nodes.find((node) => node.type === TextField && node.props.label === label)!.props;
    const code = field(castTexts.newPropertyCode);
    const caption = field(commonTexts.label);
    const button = nodes.find((node) => node.type === ActionButton)!.props;
    const change = (input: typeof code, value: string) => (input.onChange as (event: unknown) => void)({ target: { value } });
    return {
      code,
      caption,
      button,
      enter(key: string, label: string) {
        change(code, key);
        change(caption, label);
      },
      submit() {
        const preventDefault = vi.fn();
        (nodes[0].props.onSubmit as (event: unknown) => void)({ preventDefault });
        expect(preventDefault).toHaveBeenCalledOnce();
      }
    };
  };
  return { render, onAdd };
}

describe('проверка кода при добавлении свойства', () => {
  const taken = castTexts.propertyCodeTaken({ key: 'helmet' });
  it.each([
    ['', castTexts.propertyCodeRequired],
    ['Helmet', castTexts.propertyCodeInvalid],
    ['1st', castTexts.propertyCodeInvalid],
    ['шлем', castTexts.propertyCodeInvalid],
    ['hat-2', castTexts.propertyCodeInvalid],
    ['helmet', taken]
  ])('отклоняет код «%s» и оставляет введённые значения', (key, reason) => {
    expect(propertyKeyProblem(key, ['helmet'])).toBe(reason);
    const { render, onAdd } = addForm();
    const label = 'Шлем';
    render().enter(key, label);
    const form = render();
    expect(form.button).toMatchObject({ type: 'submit', disabled: true, disabledReason: reason });
    expect(form.code).toMatchObject({ error: !!key, helperText: key ? reason : castTexts.newPropertyCodeHint });
    if (key === 'helmet') expect(reason).toContain(key);
    form.submit();
    expect(onAdd).not.toHaveBeenCalled();
    expect(render().code.value).toBe(key);
    expect(render().caption.value).toBe(label);
  });

  it('требует подпись, принимает свободный код с цифрой и очищает поля только после добавления', () => {
    const { render, onAdd } = addForm();
    const key = 'helmet_2';
    expect(propertyKeyProblem(key, ['helmet'])).toBeNull();
    render().enter(key, '  ');
    const missing = render();
    expect(missing.button).toMatchObject({ disabled: true, disabledReason: castTexts.enterPropertyLabel });
    missing.submit();
    expect(onAdd).not.toHaveBeenCalled();
    expect(render().code.value).toBe(key);
    const label = 'Шлем';
    render().enter(key, `  ${label}  `);
    const valid = render();
    expect(valid.button).toMatchObject({ disabled: false, disabledReason: null });
    valid.submit();
    expect(onAdd).toHaveBeenCalledExactlyOnceWith(key, label);
    const reset = render();
    expect([reset.code.value, reset.caption.value]).toEqual(['', '']);
    expect(reset.button.disabled).toBe(true);
  });
});

describe('moveItem', () => {
  it('переставляет на соседнюю позицию и не выходит за границы', () => {
    expect(moveItem(['a', 'b', 'c'], 0, 1)).toEqual(['b', 'a', 'c']);
    expect(moveItem(['a', 'b', 'c'], 2, -1)).toEqual(['a', 'c', 'b']);
    expect(moveItem(['a', 'b', 'c'], 0, -1)).toEqual(['a', 'b', 'c']);
    expect(moveItem(['a', 'b', 'c'], 2, 1)).toEqual(['a', 'b', 'c']);
  });
});

describe('patchProperty', () => {
  it('убирает очищенные необязательные поля и сохраняет порядок полей', () => {
    const saved = { key: 'contact', label: 'Опора', hint: 'На чём стоит', values: ['пол'], checklist: 'Опора: {value}?' };
    expect(patchProperty(saved, { hint: '', values: [], checklist: '' })).toEqual({ key: 'contact', label: 'Опора' });
    // Возврат прежнего значения совпадает с сохранённым и по сериализации: признак правок гаснет.
    const restored = patchProperty(patchProperty(saved, { hint: '' }), { hint: 'На чём стоит' });
    expect(JSON.stringify(restored)).toBe(JSON.stringify(saved));
  });
});

describe('cleanProperties', () => {
  it('обрезает пробелы, убирает пустые и повторные варианты', () => {
    expect(
      cleanProperties({ character: [{ key: 'pose', label: ' Поза ', hint: '  ', values: [' сидит', 'сидит', ''], checklist: ' Поза: {value}? ' }] })
    ).toEqual({
      character: [{ key: 'pose', label: 'Поза', values: ['сидит'], checklist: 'Поза: {value}?' }]
    });
    expect(propertyValues([' a ', 'a', '', 'b'])).toEqual(['a', 'b']);
  });
});

describe('словарь на странице кастинга', () => {
  const kind = 'Персонаж & тип';
  const label = 'Поза';
  const pose = { key: 'pose', label };
  const manifest: NonNullable<CastView['manifest']> = {
    schema_version: 1,
    track: null,
    lyrics: null,
    idea: null,
    cover: null,
    references: [],
    updated_at: '',
    kinds: [{ id: 'character', label: kind, dir: 'heroes' }]
  };
  const cast: CastFile = { schema_version: 1, entities: [entity('hero', 'character')], properties: {} };
  const view: CastView = { cast, manifest, imagePaths: {}, problems: [] };
  const api = { view: vi.fn(), saveImpact: vi.fn(), save: vi.fn(), saveKeeping: vi.fn(), init: vi.fn() };
  let harness: HookHarness;
  const render = () => elements(harness.render(CastPage));
  function propsOf<P>(component: (props: P) => ReactElement): P {
    const node = render().find((element) => element.type === component);
    if (!isValidElement<P>(node)) throw new Error(`На странице нет ${component.name}`);
    return node.props;
  }
  const editor = () => propsOf(CastPropertiesEditor);
  const toolbar = () => propsOf(CastToolbar);

  beforeEach(() => {
    harness = new HookHarness();
    vi.clearAllMocks();
    api.view.mockResolvedValue(structuredClone(view));
    api.saveImpact.mockResolvedValue({ shots: [], productionVersion: 'current' });
    vi.stubGlobal('window', { api: { cast: api, savedLooks: { view: async () => ({ supported: false }) } } });
  });
  afterEach(() => {
    harness.unmount();
    vi.unstubAllGlobals();
  });

  it.each([false, true])('отличает отсутствие файла от ошибки чтения (ошибка — %s)', async (damaged) => {
    api.view.mockResolvedValueOnce({ ...view, cast: null, problems: damaged ? ['read-error'] : [] });
    render();
    await settle();
    expect(propsOf(CastEmptyState).hasReadProblem).toBe(damaged);
    expect(toolbar()).toMatchObject({ hasCast: false, hasManifest: true, dirty: false });
    expect(api.init).not.toHaveBeenCalled();
    expect(api.save).not.toHaveBeenCalled();
  });

  // При нескольких ошибках важны тип и первая строка. Код одного типа разрешён у другого.
  const keyProblem = (name: string, problem: string) => castTexts.dictionaryKeyProblem({ kind, name, problem });
  const missingLabel = castTexts.dictionaryLabelProblem({ kind, key: pose.key });
  it.each([
    { title: 'нет кода и подписи', list: [{ key: '', label: '' }], reason: keyProblem('', castTexts.propertyCodeRequired) },
    { title: 'нет подписи', list: [{ key: pose.key, label: '' }], reason: missingLabel },
    { title: 'только пробелы', list: [{ key: pose.key, label: ' ' }], reason: missingLabel },
    { title: 'дубль', list: [pose, { ...pose, label: 'Вторая поза' }], reason: keyProblem(label, castTexts.propertyCodeTaken({ key: pose.key })) },
    { title: 'неверный код', list: [{ key: 'Pose', label }], reason: keyProblem(label, castTexts.propertyCodeInvalid) }
  ])('не начинает оценку и запись, если в словаре $title', async ({ list, reason }) => {
    render();
    await settle();
    const draft = { character: structuredClone(list) };
    editor().onChange(draft);
    expect(reason).toContain(kind);
    const first = list[0];
    if (first.key) expect(reason).toContain(first.label.trim() || first.key);
    expect(dictionaryProblem(draft, () => kind)).toBe(reason);
    expect(editor().problem).toBe(reason);
    const actions = toolbar();
    expect(actions).toMatchObject({ dirty: true, saveBlockedReason: reason });
    await actions.onSave();
    expect(api.saveImpact).not.toHaveBeenCalled();
    expect(api.init).not.toHaveBeenCalled();
    expect(api.save).not.toHaveBeenCalled();
    expect(api.saveKeeping).not.toHaveBeenCalled();
    expect(api.view).toHaveBeenCalledExactlyOnceWith(app.state.current);
    expect(app.refresh).not.toHaveBeenCalled();
    expect(app.notify).not.toHaveBeenCalled();
    expect(editor().properties).toStrictEqual({ character: list });
  });

  it('снимает запрет после исправления и записывает проверенный словарь с версией оценки', async () => {
    render();
    await settle();
    editor().onChange({ character: [{ key: pose.key, label: '' }] });
    expect(toolbar().saveBlockedReason).toBe(missingLabel);
    editor().onChange({ character: [{ key: pose.key, label: ` ${label} ` }], prop: [pose] });
    const expected = { ...cast, properties: { character: [pose], prop: [pose] } };
    expect(dictionaryProblem(expected.properties, String)).toBeNull();
    const actions = toolbar();
    expect(actions).toMatchObject({ dirty: true, saveBlockedReason: null });
    api.view.mockResolvedValueOnce({ ...view, cast: structuredClone(expected) });
    await actions.onSave();
    expect(api.saveImpact).toHaveBeenCalledExactlyOnceWith(app.state.current, expected);
    expect(api.save).toHaveBeenCalledExactlyOnceWith(app.state.current, expected, 'current');
    expect(api.saveKeeping).not.toHaveBeenCalled();
    expect(api.view).toHaveBeenCalledTimes(2);
    expect(toolbar().dirty).toBe(false);
    expect(editor().properties).toStrictEqual(expected.properties);
  });
});

describe('dictionaryKinds и propertyUsage', () => {
  it('ставит типы страницы первыми и добавляет прочие из словаря и сущностей', () => {
    const entities = [entity('hero', 'character', { pose: 'сидит' }), entity('boat', 'boat'), entity('world', 'world')];
    expect(dictionaryKinds(['character', 'vehicle', 'world'], { character: [], world: [], prop: [] }, entities)).toEqual([
      'character',
      'world',
      'prop',
      'boat'
    ]);
    expect(propertyUsage(entities, 'character', 'pose')).toBe(1);
    expect(propertyUsage(entities, 'boat', 'pose')).toBe(0);
  });
});
