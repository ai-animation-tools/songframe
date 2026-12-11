/** Подставные записи и запуск опоры проверяют связь двух владельцев без медиа и приложения. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HookHarness, deferred } from '../../testing/hookHarness';
import { keyframePackage } from '../../testing/keyframeStories';
import { useFrameCreation } from './useFrameCreation';
vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
const notify = vi.hoisted(() => vi.fn());
vi.mock('../../state', () => ({ useApp: () => ({ notify, describeError: String }) }));
let harness: HookHarness;
let pkg: ReturnType<typeof keyframePackage>;
const write = vi.fn();
const generate = vi.fn();
const refresh = vi.fn();
const instruction = { note: 'Сохранить жест руки', scope: 'following' as const };
const draw = () => harness.render(() => useFrameCreation('/synthetic', pkg, generate, refresh));
beforeEach(() => {
  vi.clearAllMocks();
  harness = new HookHarness();
  pkg = keyframePackage();
  write.mockReset().mockResolvedValue(undefined);
  generate.mockReset().mockResolvedValue(false);
  refresh.mockReset().mockResolvedValue(undefined);
  vi.stubGlobal('window', { api: { production: { addKeyframeNote: write } } });
});
afterEach(() => {
  harness.unmount();
  vi.unstubAllGlobals();
});

describe('Производство: подтверждённое указание опоры', () => {
  it('после отказа чтения и запуска повтор не дублирует уже записанное замечание', async () => {
    await expect(draw()('K01', instruction)).resolves.toBe(false);
    // Владелец чтения сохранил старый снимок; повтор работает с тем же объектом.
    generate.mockResolvedValueOnce(true);
    await expect(draw()('K01', instruction)).resolves.toBe(true);
    expect(write).toHaveBeenCalledOnce();
    expect(generate).toHaveBeenCalledTimes(2);
  });
  it('возврат к ранее записанному тексту после правки не создаёт дубликат на старом снимке', async () => {
    await draw()('K01', instruction);
    await draw()('K01', { ...instruction, note: 'Сохранить направление света' });
    await draw()('K01', instruction);
    expect(write).toHaveBeenCalledTimes(2);
  });
  it('ошибка обновления после записи тоже сохраняет подтверждение для повтора', async () => {
    refresh.mockRejectedValueOnce(new Error('Чтение недоступно'));
    await expect(draw()('K01', instruction)).resolves.toBe(false);
    await draw()('K01', instruction);
    expect(write).toHaveBeenCalledOnce();
    expect(generate).toHaveBeenCalledOnce();
  });
  it('новый снимок с действующим указанием сохраняет его, а явное снятие позволяет добавить заново', async () => {
    await draw()('K01', instruction);
    pkg = { ...pkg, keyframeNotes: [{ id: 8, frame: 'K01', ...instruction, active: true }] };
    await draw()('K01', instruction);
    expect(write).toHaveBeenCalledOnce();
    pkg = { ...pkg, keyframeNotes: [] };
    await draw()('K01', instruction);
    expect(write).toHaveBeenCalledTimes(2);
  });
  it('отказ записи не создаёт подтверждения и не запускает опору', async () => {
    write.mockRejectedValueOnce(new Error('Запись недоступна'));
    await expect(draw()('K01', instruction)).resolves.toBe(false);
    expect(generate).not.toHaveBeenCalled();
    await draw()('K01', instruction);
    expect(write).toHaveBeenCalledTimes(2);
  });
  it('после ухода с плана поздняя запись не переключает страницу и не запускает опору', async () => {
    const response = deferred<void>();
    write.mockReturnValueOnce(response.promise);
    const pending = draw()('K01', instruction);
    harness.unmount();
    response.resolve();
    await expect(pending).resolves.toBe(false);
    expect(refresh).not.toHaveBeenCalled();
    expect(generate).not.toHaveBeenCalled();
  });
});
