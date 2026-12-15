/** Настоящая страница восстанавливает наблюдение на синтетических ответах без плеера, моделей и Wails. */
import * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo, TimingView } from '@shared/types';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { LinkedText } from '../../components/LinkedText';
import { timingEditorTexts } from '@shared/texts/timing-editor';
import { timingTexts } from '@shared/texts/timing';
import { TimingBoundaryField } from './components/TimingBoundaryField';
import { TimingPage } from './TimingPage';
import { resultOwners } from '../../hooks/backgroundJobs';
import { emptyTiming, timingJobSeverity } from './timing';
import { TimingLyricsEditor } from './components/TimingLyricsEditor';
import { TimingToolbar } from './components';

vi.mock('react', async (original) => {
  const mocks = (await import('../../testing/hookHarness')).hookMocks;
  return { ...(await original<typeof React>()), ...mocks, useLayoutEffect: mocks.useEffect };
});
vi.mock('../../components/PageLoader', () => ({ usePageLoading: vi.fn() }));
vi.mock('../../components/headerHeight', () => ({ useHeaderHeight: () => 0 }));
vi.mock('./useTimingPlayer', () => ({
  useTimingPlayer: () => ({ duration: 10, time: 0, playLine: vi.fn(), scrollTo: vi.fn(), sections: [], stopLine: vi.fn(), selectionIds: [] })
}));
const notify = vi.fn();
const refresh = vi.fn();
const context = { state: { current: '/synthetic/alpha' }, notify, refresh, describeError: (reason: unknown) => String(reason) };
vi.mock('../../state', () => ({ useApp: () => context }));
const api = { timing: { view: vi.fn(), start: vi.fn(), save: vi.fn<typeof window.api.timing.save>() }, jobs: { list: vi.fn(), get: vi.fn() } };
let harness: HookHarness;
const view = (note = ''): TimingView => ({
  trackPath: null,
  trackSha256: null,
  lyricsSha256: null,
  duration: 10,
  lyrics: [{ number: 1, text: 'Текст синтетической песни', header: false }],
  problems: [],
  timing: { ...emptyTiming(10), status: 'Готово', lines: [{ id: 1, source_line: 1, start: 1, end: 3, verified: false, note }], sections: [] }
});
const job = (status: JobInfo['status']): JobInfo => ({
  id: 'timing-alpha',
  project: '/synthetic/alpha',
  kind: 'tool',
  title: 'Разметка',
  status,
  startedAt: '2026-12-11T00:00:00Z',
  finishedAt: null,
  log: '',
  code: null,
  steps: [{ tool: 'align_lyrics', label: 'Разметка', status: status === 'running' ? 'running' : 'done', code: null }]
});
const render = () => harness.render(TimingPage);

/** Читаем props реальных дочерних блоков, не исполняя их DOM и аудиоэффекты. */
function props<T>(node: React.ReactNode, type: unknown): T | undefined {
  if (Array.isArray(node)) {
    for (const child of node) {
      const found = props<T>(child, type);
      if (found) return found;
    }
  } else if (React.isValidElement<{ children?: React.ReactNode }>(node)) {
    if (node.type === type) return node.props as T;
    return props<T>(node.props.children, type);
  }
}
const editor = () => props<React.ComponentProps<typeof TimingLyricsEditor>>(render(), TimingLyricsEditor)!;
const toolbar = () => props<React.ComponentProps<typeof TimingToolbar>>(render(), TimingToolbar)!;

beforeEach(() => {
  vi.clearAllMocks();
  vi.useFakeTimers();
  harness = new HookHarness();
  context.state.current = '/synthetic/alpha';
  api.jobs.list.mockResolvedValue([]);
  api.timing.view.mockResolvedValue(view());
  vi.stubGlobal('window', { api, addEventListener: vi.fn(), removeEventListener: vi.fn() });
});
afterEach(() => {
  harness.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('первичное наблюдение разметки', () => {
  it('terminal первого списка читается до документа с готовым результатом', async () => {
    const listed = deferred<JobInfo[]>();
    api.jobs.list.mockReturnValueOnce(listed.promise);
    render();
    await settle();
    expect(api.timing.view).not.toHaveBeenCalled();
    api.timing.view.mockResolvedValue(view('Готовый результат'));
    listed.resolve([job('done')]);
    await settle();
    expect(editor().rows[0].note).toBe('Готовый результат');
    expect(api.timing.start).not.toHaveBeenCalled();
  });

  it('отказ списка не запрещает обычное чтение документа', async () => {
    api.jobs.list.mockRejectedValueOnce(new Error('Нет списка'));
    render();
    await settle();
    expect(editor().rows).toHaveLength(1);
    expect(api.timing.view).toHaveBeenCalledTimes(1);
  });

  it('замеченное running переживает terminal во время старого view', async () => {
    const old = deferred<TimingView>();
    api.jobs.list.mockResolvedValueOnce([job('running')]);
    api.timing.view.mockReturnValueOnce(old.promise).mockResolvedValue(view('Готовая разметка'));
    api.jobs.get.mockResolvedValue(job('done'));
    render();
    await settle();
    render();
    await vi.advanceTimersByTimeAsync(750);
    render();
    await settle();
    render();
    old.resolve(view('Старое чтение'));
    await settle();
    expect(editor().rows[0].note).toBe('Готовая разметка');
    expect(api.timing.start).not.toHaveBeenCalled();
    expect(notify).toHaveBeenCalledTimes(1);
  });

  it('поздний отказ начального view не закрывает уже прочитанный terminal-результат', async () => {
    const old = deferred<TimingView>();
    api.jobs.list.mockResolvedValueOnce([job('running')]);
    api.timing.view.mockReturnValueOnce(old.promise).mockResolvedValue(view('Готовая разметка'));
    api.jobs.get.mockResolvedValue(job('done'));
    render();
    await settle();
    render();
    await vi.advanceTimersByTimeAsync(750);
    render();
    await settle();
    render();
    old.reject(new Error('Прежнее чтение не удалось'));
    await settle();
    expect(editor()?.rows[0].note).toBe('Готовая разметка');
    expect(notify).toHaveBeenCalledTimes(1);
  });

  it('отозванный список не продолжает загрузку после unmount', async () => {
    const listed = deferred<JobInfo[]>();
    api.jobs.list.mockReturnValueOnce(listed.promise);
    render();
    harness.unmount();
    listed.resolve([job('done')]);
    await settle();
    expect(api.timing.view).not.toHaveBeenCalled();
    expect(notify).not.toHaveBeenCalled();
  });

  it('поздний view первой A не заменяет документ после A → B → A', async () => {
    const old = deferred<TimingView>();
    api.timing.view.mockReturnValueOnce(old.promise);
    render();
    await settle();
    context.state.current = '/synthetic/beta';
    render();
    await settle();
    context.state.current = '/synthetic/alpha';
    api.timing.view.mockResolvedValue(view('Новая A'));
    render();
    await settle();
    old.resolve(view('Прежняя A'));
    await settle();
    expect(editor().rows[0].note).toBe('Новая A');
  });

  it('позднее чтение terminal первой A не уведомляет после A → B → A', async () => {
    api.jobs.list.mockResolvedValueOnce([job('running')]).mockResolvedValue([]);
    render();
    await settle();
    render();
    const old = deferred<TimingView>();
    api.timing.view.mockReturnValueOnce(old.promise);
    api.jobs.get.mockResolvedValue(job('done'));
    await vi.advanceTimersByTimeAsync(750);
    render();
    await settle();
    context.state.current = '/synthetic/beta';
    render();
    await settle();
    context.state.current = '/synthetic/alpha';
    api.timing.view.mockResolvedValue(view('Новая A'));
    render();
    await settle();
    old.resolve(view('Старый terminal A'));
    await settle();
    expect(editor().rows[0].note).toBe('Новая A');
    expect(notify).not.toHaveBeenCalled();
    expect(refresh).not.toHaveBeenCalled();
  });

  it('регистрирует только прочитанное задание и отзывает владельца при уходе', async () => {
    api.jobs.list.mockResolvedValueOnce([job('running')]);
    render();
    await settle();
    render();
    expect(resultOwners.has('/synthetic/alpha', '/project/timing', 'tool', 'timing-alpha')).toBe(true);
    expect(resultOwners.has('/synthetic/beta', '/project/timing', 'tool', 'timing-alpha')).toBe(false);
    harness.unmount();
    expect(resultOwners.has('/synthetic/alpha', '/project/timing', 'tool', 'timing-alpha')).toBe(false);
  });

  it('ошибка документа оставляет общий итог доступным', async () => {
    api.jobs.list.mockResolvedValueOnce([job('running')]);
    api.timing.view.mockRejectedValueOnce(new Error('Документ недоступен'));
    render();
    await settle();
    render();
    expect(resultOwners.has('/synthetic/alpha', '/project/timing', 'tool', 'timing-alpha')).toBe(false);
  });

  it('позднее чтение не отменяет заметку, введённую во время ожидания', async () => {
    render();
    await settle();
    const old = deferred<TimingView>();
    api.timing.view.mockReturnValueOnce(old.promise);
    const read = toolbar().onDiscard();
    editor().onUpdate(1, { note: 'Ручная заметка' });
    old.resolve(view('Прежняя заметка'));
    await read;
    await settle();
    expect(editor().rows[0].note).toBe('Ручная заметка');
    expect(toolbar().dirty).toBe(true);
  });
});

describe('уведомления о завершении разметки и подготовки вокала', () => {
  it.each(['same', 'Редактура', 'Different wording'])('одна фраза у разных причин — %s', (error) => {
    const failed = { ...job('failed'), code: -1, error };
    expect(timingJobSeverity({ ...failed, cancelledByUser: true })).toBe('info');
    expect(timingJobSeverity(failed)).toBe('error');
    expect(timingJobSeverity({ ...job('interrupted'), error })).toBe('error');
  });
});

describe('проверка границ строки', () => {
  // В таблице проверка выполняется при потере фокуса. Редактор страницы оставляет ввод до явной записи.
  it.each([
    { raw: '0.99', max: 4, valid: false },
    { raw: '4.01', max: 4, valid: false },
    { raw: '', max: Infinity, valid: false },
    { raw: '1', max: 4, valid: true },
    { raw: '4', max: 4, valid: true },
    { raw: '12', max: Infinity, valid: true }
  ])('проверяет ввод $raw при верхней границе $max', ({ raw, max, valid }) => {
    const onCommit = vi.fn();
    const bounds = { min: 1, max };
    const field = () =>
      harness.render(() => TimingBoundaryField({ value: 2, label: timingTexts.lineEnd({ id: 1 }), onCommit, ...bounds })).props as {
        value: string;
        onChange(event: { target: { value: string } }): void;
        onBlur(): void;
      };
    field().onChange({ target: { value: raw } });
    expect(field().value).toBe(raw);
    expect(onCommit).not.toHaveBeenCalled();
    field().onBlur();
    expect(field()).toMatchObject({
      value: valid ? raw : '2',
      error: !valid,
      helperText: valid ? '' : timingTexts.invalidBoundary(bounds)
    });
    if (valid) expect(onCommit).toHaveBeenCalledExactlyOnceWith(Number(raw));
    else expect(onCommit).not.toHaveBeenCalled();
  });

  it.each([
    ['', timingEditorTexts.partial({ number: 1 })],
    ['не время', timingEditorTexts.invalid({ number: 1 })],
    ['0,9', timingTexts.main.lineTooShort({ id: 1, minLength: '0,3' })],
    ['4,5', timingTexts.main.overlappingLines({ first: 1, second: 2 })]
  ])('оставляет ввод %j и заметку до исправления, затем записывает один раз', async (raw, problem) => {
    const note = 'Не потерять тихий вход';
    const initial = view(note);
    initial.trackPath = 'source/track.mp3';
    const second = { id: 2, source_line: 2, start: 4, end: 6, verified: false, note: '' };
    initial.lyrics.push({ number: 2, text: 'Продолжение', header: false });
    initial.timing!.lines.push(second);
    const before = structuredClone(initial);
    api.timing.view.mockResolvedValueOnce(initial);
    api.timing.save.mockImplementation((_project, payload) => Promise.resolve(payload));
    render();
    await settle();
    editor().onInput(1, 'end', raw);
    await toolbar().onSave();
    expect(notify).toHaveBeenLastCalledWith(timingTexts.saveValidationFailed, 'error');
    expect(props<React.ComponentProps<typeof LinkedText>>(render(), LinkedText)?.text).toBe(problem);
    expect(api.timing.save).not.toHaveBeenCalled();
    expect(refresh).not.toHaveBeenCalled();
    expect(initial).toStrictEqual(before);
    expect(toolbar()).toMatchObject({ dirty: true, busy: false });
    expect(editor().drafts).toEqual({ 1: { end: raw } });
    expect(editor().rows[0].note).toBe(note);

    editor().onInput(1, 'end', '3,75');
    await toolbar().onSave();
    expect(api.timing.save).toHaveBeenCalledExactlyOnceWith(context.state.current, expect.anything());
    const saved = api.timing.save.mock.calls[0][1];
    // Порядок при записи задаёт Go. В форме сверяем состав и границы по физическим номерам.
    expect([...saved.lines].sort((a, b) => a.source_line - b.source_line)).toEqual([{ ...before.timing!.lines[0], end: 3.75 }, second]);
    expect(props(render(), LinkedText)).toBeUndefined();
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(editor().drafts).toEqual({});
    expect(toolbar().dirty).toBe(false);
  });
});
