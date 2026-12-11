/** Настоящий компонент проходит remount и поздние ответы в Node без сети и установки приложения. */
import * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { UpdateView } from '@shared/updates';
import { updatesTexts } from '@shared/texts/updates';
import { HookHarness, deferred, settle } from '../../../testing/hookHarness';
import { AppUpdates } from './AppUpdates';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../../testing/hookHarness')).hookMocks }));
vi.mock('../../../state', () => ({ useApp: () => ({ online: true }) }));
const api = { updates: { view: vi.fn(), check: vi.fn(), download: vi.fn(), install: vi.fn() } };
let harness: HookHarness;
const downloading: UpdateView = { status: 'downloading', currentVersion: '1.0.0', version: '1.1.0', progress: 0.3 };
const ready: UpdateView = { status: 'ready', currentVersion: '1.0.0', version: '1.1.0', installable: false, message: 'Готовый пакет.' };
type Props = { children?: React.ReactNode; onClick?: () => unknown; disabled?: boolean; value?: number };

/** Дерево JSX показывает доступность действий; дочерние MUI-компоненты стенд не исполняет. */
function elements(node: React.ReactNode): React.ReactElement<Props>[] {
  if (Array.isArray(node)) return node.flatMap(elements);
  if (!React.isValidElement<Props>(node)) return [];
  return [node, ...elements(node.props.children)];
}
const render = () => harness.render(AppUpdates);
const button = (label: string) => elements(render()).find((element) => element.props.children === label && element.props.onClick)!;
const hasText = (text: string) => elements(render()).some((element) => element.props.children === text);

beforeEach(() => {
  vi.clearAllMocks();
  vi.useFakeTimers();
  harness = new HookHarness();
  api.updates.view.mockResolvedValue(downloading);
  vi.stubGlobal('window', { api });
});
afterEach(() => {
  harness.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('наблюдение скачивания обновления', () => {
  it.each(['ready', 'error'] as const)('повторный вход во время скачивания восстанавливает опрос до %s', async (status) => {
    const terminal: UpdateView = { ...ready, status, message: status === 'error' ? 'Пакет повреждён.' : ready.message };
    api.updates.view.mockResolvedValueOnce(downloading).mockResolvedValue(terminal);
    render();
    await settle();
    expect(button(updatesTexts.check).props.disabled).toBe(true);
    await vi.advanceTimersByTimeAsync(500);
    expect(hasText(terminal.message!)).toBe(true);
    expect(button(updatesTexts.check).props.disabled).toBe(false);
    expect(api.updates.download).not.toHaveBeenCalled();
    if (status === 'ready') expect(button(updatesTexts.reveal).props.disabled).toBe(false);
    else expect(button(updatesTexts.download).props.disabled).toBe(false);
    await vi.advanceTimersByTimeAsync(1500);
    expect(api.updates.view).toHaveBeenCalledTimes(2);
  });

  it('после ухода получает готовый пакет новым экземпляром, старый poll не применяется', async () => {
    const stale = deferred<UpdateView>();
    api.updates.view.mockResolvedValueOnce(downloading).mockReturnValueOnce(stale.promise).mockResolvedValue(ready);
    render();
    await settle();
    render();
    await vi.advanceTimersByTimeAsync(1500);
    expect(api.updates.view).toHaveBeenCalledTimes(2);
    harness.unmount();
    harness = new HookHarness();
    render();
    await settle();
    stale.resolve(downloading);
    await settle();
    expect(hasText(ready.message!)).toBe(true);
    expect(button(updatesTexts.reveal).props.disabled).toBe(false);
    await vi.advanceTimersByTimeAsync(1000);
    expect(api.updates.view).toHaveBeenCalledTimes(3);
  });

  it('временный отказ опроса сохраняет загрузку до успешного чтения', async () => {
    api.updates.view.mockResolvedValueOnce(downloading).mockRejectedValueOnce(new Error('Временный отказ')).mockResolvedValue(ready);
    render();
    await settle();
    render();
    await vi.advanceTimersByTimeAsync(500);
    expect(button(updatesTexts.check).props.disabled).toBe(true);
    await vi.advanceTimersByTimeAsync(500);
    expect(hasText(ready.message!)).toBe(true);
  });

  it('поздний снимок polling не возвращает downloading после результата действия', async () => {
    const action = deferred<UpdateView>();
    const stale = deferred<UpdateView>();
    api.updates.view.mockResolvedValueOnce({ ...ready, status: 'available' }).mockReturnValueOnce(stale.promise);
    api.updates.download.mockReturnValueOnce(action.promise);
    render();
    await settle();
    button(updatesTexts.download).props.onClick!();
    render();
    await vi.advanceTimersByTimeAsync(500);
    action.resolve(ready);
    await settle();
    expect(hasText(ready.message!)).toBe(true);
    stale.resolve(downloading);
    await settle();
    expect(hasText(ready.message!)).toBe(true);
    expect(button(updatesTexts.reveal).props.disabled).toBe(false);
  });
});
