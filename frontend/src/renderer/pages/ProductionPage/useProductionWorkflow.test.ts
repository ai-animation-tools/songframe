/** Проверяем реальные async-обработчики hook: устаревшее чтение не перекрывает новую операцию. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Api } from '@shared/api';
import type { ProductionWorkflowView } from '@shared/production-workflow';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { useProductionWorkflow } from './useProductionWorkflow';

// При открытии запускаются все эффекты. Порядок регистрации фоновых заданий не должен определять, состоится ли опрос.
vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
let harness: HookHarness;
const fixture = vi.hoisted(() => ({
  notify: vi.fn(),
  describeError: (error: unknown) => (error instanceof Error ? error.message : String(error))
}));
vi.mock('../../state', () => ({ useApp: () => ({ notify: fixture.notify, describeError: fixture.describeError }) }));

const api = {
  prepareFinal: vi.fn<Api['productionWorkflow']['prepareFinal']>(),
  view: vi.fn<Api['productionWorkflow']['view']>(),
  start: vi.fn<Api['productionWorkflow']['start']>()
};
const onApplied = vi.fn(async () => undefined);
const view: ProductionWorkflowView = {
  project: '/project',
  shot: 'M02',
  packageDir: '/project/plan/batches/M02',
  busy: false,
  stage: 'prompt_review',
  canPrepare: false,
  canContinue: true,
  canRevise: false,
  canGenerateFrames: false,
  paid: false,
  reasons: { prepare: null, continue: null, frames: null },
  derivedFrom: null,
  framePrompts: [],
  nextFrame: null,
  approvedFrameIds: [],
  problems: [],
  proposal: null,
  job: null
};
function draw() {
  return harness.render(() => useProductionWorkflow('/project', 'M02', '/project/plan/batches/M02', onApplied));
}
beforeEach(() => {
  vi.useFakeTimers();
  harness = new HookHarness();
  vi.clearAllMocks();
  api.view.mockReset().mockResolvedValue(view);
  api.start.mockReset().mockResolvedValue({ ...view, busy: true });
  vi.stubGlobal('window', { api: { productionWorkflow: api } });
  draw();
});
afterEach(() => {
  harness.unmount();
  vi.clearAllTimers();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

// Перед запуском операции убеждаемся, что второй запрос уже ушёл и его ответ попадёт в обработчик опроса.
async function pendingPoll() {
  await settle();
  expect(api.view).toHaveBeenCalledExactlyOnceWith(view.project, view.shot, view.packageDir);
  expect(draw().view).toStrictEqual(view);
  const oldRead = deferred<ProductionWorkflowView>();
  api.view.mockReturnValueOnce(oldRead.promise);
  await vi.advanceTimersByTimeAsync(1500);
  expect(api.view).toHaveBeenCalledTimes(2);
  expect(api.view).toHaveBeenLastCalledWith(view.project, view.shot, view.packageDir);
  return oldRead;
}

it('открывает полученную от Go попытку финала по показанному черновику, не дублирует начатую операцию', async () => {
  const operation = deferred<ProductionWorkflowView>();
  api.prepareFinal.mockReturnValueOnce(operation.promise);
  const selected = draw();
  const first = selected.prepareFinal('shown');
  await expect(selected.prepareFinal('shown')).resolves.toBe(false);
  expect(api.prepareFinal).toHaveBeenCalledExactlyOnceWith(view.project, view.shot, view.packageDir, 'shown');
  const finalDir = '/project/plan/awaiting/M02';
  operation.resolve({ ...view, packageDir: finalDir, stage: 'request_choice' });
  await expect(first).resolves.toBe(true);
  expect(onApplied).toHaveBeenCalledExactlyOnceWith(finalDir);
});

describe('актуальность ошибок опроса производства', () => {
  it('игнорирует позднюю ошибку чтения после успешной операции того же пакета', async () => {
    const oldRead = await pendingPoll();
    await expect(draw().start({ action: 'continue' })).resolves.toBe(true);
    oldRead.reject(new Error('Ошибка старого опроса.'));
    await settle();
    expect(draw().error).toBeNull();
    expect(draw().view).toStrictEqual({ ...view, busy: true });
    expect(api.start).toHaveBeenCalledOnce();
    expect(fixture.notify).not.toHaveBeenCalled();
  });

  it('не подменяет ошибку текущей операции старым ответом опроса', async () => {
    const oldRead = await pendingPoll();
    const mutation = deferred<ProductionWorkflowView>();
    api.start.mockReturnValueOnce(mutation.promise);
    const operation = draw().start({ action: 'continue' });
    oldRead.reject(new Error('Ошибка старого опроса.'));
    await settle();
    expect(draw().error).toBeNull();
    expect(draw().busy).toBe(true);
    const failure = new Error('Ошибка текущей подготовки.');
    mutation.reject(failure);
    await expect(operation).resolves.toBe(false);
    expect(draw().error).toBe(failure.message);
    expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(failure.message, 'error');
    expect(draw().view).toStrictEqual(view);
    expect(draw().busy).toBe(false);
    expect(api.start).toHaveBeenCalledOnce();
    expect(onApplied).not.toHaveBeenCalled();
  });

  it('показывает ошибку актуального чтения, когда новая операция не начиналась', async () => {
    const poll = await pendingPoll();
    const failure = new Error('Не удалось прочитать текущий пакет.');
    poll.reject(failure);
    await settle();
    expect(draw().error).toBe(failure.message);
    expect(draw().view).toStrictEqual(view);
    expect(fixture.notify).not.toHaveBeenCalled();
    api.view.mockResolvedValueOnce({ ...view, busy: true });
    await vi.advanceTimersByTimeAsync(1500);
    expect(api.view).toHaveBeenCalledTimes(3);
    expect(draw().error).toBeNull();
    expect(draw().view?.busy).toBe(true);
    expect(api.start).not.toHaveBeenCalled();
  });
});

/** Явный этап повтора не теряется между панелью и действующим API. */
describe('Производство: передача сохранённого повтора', () => {
  it('передаёт все параметры без подстановки текущего этапа', async () => {
    await settle();
    await expect(
      draw().start({ action: 'revise', note: '  Исходное замечание  ', keyframes: 0, looks: [], method: 'keyframes', stage: 'description' })
    ).resolves.toBe(true);
    expect(api.start).toHaveBeenCalledExactlyOnceWith({
      project: '/project',
      shot: 'M02',
      packageDir: '/project/plan/batches/M02',
      action: 'revise',
      note: '  Исходное замечание  ',
      keyframes: 0,
      looks: [],
      method: 'keyframes',
      stage: 'description'
    });
  });
});
