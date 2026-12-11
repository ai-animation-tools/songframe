import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo } from '@shared/types';
import { HookHarness, deferred, settle } from '../../../testing/hookHarness';
import { useEditBundleCard } from './EditBundleCard';

const fixture = vi.hoisted(() => ({ notify: vi.fn(), describeError: (error: unknown) => String(error) }));
vi.mock('react', async (original) => ({ ...(await original<typeof import('react')>()), ...(await import('../../../testing/hookHarness')).hookMocks }));
vi.mock('../../../state', () => ({ useApp: () => fixture }));
const list = vi.fn(),
  get = vi.fn(),
  listBundles = vi.fn(),
  exportBundle = vi.fn(),
  removeBundle = vi.fn();
let harness: HookHarness;
let project: string;
const draw = () => harness.render(() => useEditBundleCard(project));
const info = (status: JobInfo['status'], project = '/a'): JobInfo => ({
  id: `job-${project}`,
  status,
  project,
  kind: 'tool',
  title: 'Пакет',
  startedAt: '2026-12-10',
  finishedAt: null,
  log: JSON.stringify({ target: '/ready', shots: 4, videos: 3, copied_files: 3 }),
  code: null,
  steps: [{ tool: 'export_edit_bundle', label: 'Пакет', status: status === 'interrupted' ? 'failed' : status, code: null }]
});
beforeEach(() => {
  vi.useFakeTimers();
  vi.resetAllMocks();
  harness = new HookHarness();
  project = '/a';
  list.mockResolvedValue([info('running')]);
  get.mockResolvedValue(info('running'));
  listBundles.mockResolvedValue([]);
  vi.stubGlobal('window', { api: { jobs: { list, get }, production: { listBundles, exportBundle, removeBundle } } });
});
afterEach(() => {
  harness.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('восстановление монтажного пакета', () => {
  it.each([
    { target: '/outside/Папка {монтаж}/кадр} "финал"', eol: '\n', indent: 2 },
    { target: 'D:\\Монтаж\\{пакет}\\кадры', eol: '\r\n', indent: 2 },
    { target: '/outside/пакет} {черновик', eol: '\n', indent: 0 }
  ])('Сводка экспорта: внешний пакет $target из журнала без строки списка открывается по точному пути', async ({ target, eol, indent }) => {
    const old = JSON.stringify({ target: '/old', shots: 1, videos: 1, copied_files: 0 });
    const summary = JSON.stringify({ target, shots: 4, videos: 3, copied_files: 3 }, null, indent).replaceAll('\n', eol);
    const log = ['', '$ Сборка пакета --out ' + target, old, summary, 'Шаг завершился с кодом 0.', ''].join(eol);
    list.mockResolvedValue([{ ...info('done'), log: '' }]);
    get.mockResolvedValue({ ...info('done'), log });
    draw();
    await settle();
    expect(draw().summary).toEqual({ target, shots: 4, videos: 3, copied: 3 });
    expect(draw().bundles).toEqual([]);
    expect(exportBundle).not.toHaveBeenCalled();
  });

  it('Сводка экспорта: обрезанный JSON и чужая запись не становятся путём готового пакета', async () => {
    get.mockResolvedValue({ ...info('done'), log: '  "target": "/truncated",\n  "shots": 4\n}\n{"target": "/not-a-summary"}\n' });
    draw();
    await settle();
    expect(draw().summary).toBeNull();
  });
  it('после remount восстанавливает running и получает terminal, сводку и свежий список', async () => {
    draw();
    await settle();
    expect(draw().job?.status).toBe('running');
    harness.unmount();
    harness = new HookHarness();
    draw();
    await settle();
    get.mockResolvedValue(info('done'));
    listBundles.mockResolvedValue([{ dir: '/ready', shots: 4, videos: 3, copied: true, createdAt: '' }]);
    await vi.advanceTimersByTimeAsync(1500);
    expect(draw().job?.status).toBe('done');
    expect(draw().summary?.target).toBe('/ready');
    expect(draw().bundles).toHaveLength(1);
    expect(fixture.notify).toHaveBeenCalledWith(expect.any(String), 'success');
    expect(exportBundle).not.toHaveBeenCalled();
  });

  it('читает terminal с журналом после завершения вне страницы и игнорирует другие проекты/виды', async () => {
    list.mockResolvedValue([info('running', '/b'), { ...info('running'), id: 'foreign-tool', steps: [{ tool: 'other' }] }, { ...info('done'), log: '' }]);
    get.mockResolvedValue(info('done'));
    draw();
    await settle();
    expect(get).toHaveBeenCalledExactlyOnceWith('job-/a');
    expect(draw().summary?.videos).toBe(3);
  });

  it.each(['failed', 'interrupted'] as const)('показывает terminal %s после возврата', async (status) => {
    get.mockResolvedValue(info(status));
    draw();
    await settle();
    expect(draw().job?.status).toBe(status);
    expect(draw().summary).toBeNull();
    expect(fixture.notify).toHaveBeenCalledWith(expect.any(String), 'error');
  });

  it('поздний список, начатый до запуска, не стирает новое задание', async () => {
    list.mockResolvedValue([]);
    draw();
    await settle();
    const stale = deferred<JobInfo[]>();
    list.mockReturnValueOnce(stale.promise);
    await vi.advanceTimersByTimeAsync(1500);
    exportBundle.mockResolvedValue(info('running'));
    await draw().run();
    stale.resolve([]);
    await settle();
    expect(draw().job?.status).toBe('running');
    expect(exportBundle).toHaveBeenCalledOnce();
  });

  it('не начинает старый poll во время pending запуска и сохраняет принятый running', async () => {
    list.mockResolvedValue([]);
    draw();
    await settle();
    const running = deferred<JobInfo>();
    const stale = deferred<JobInfo[]>();
    exportBundle.mockReturnValueOnce(running.promise);
    list.mockReturnValueOnce(stale.promise);
    const operation = draw().run();
    await vi.advanceTimersByTimeAsync(1500);
    expect(list).toHaveBeenCalledTimes(1);
    running.resolve({ ...info('running'), id: 'new-running' });
    await operation;
    stale.resolve([{ ...info('done'), id: 'old-done' }]);
    await settle();
    expect(draw().job?.id).toBe('new-running');
  });

  it('после удаления внутреннего пакета remount не восстанавливает его готовый job и сводку', async () => {
    const target = '/a/plan/batches/edit-bundle-test';
    const bundle = { dir: target, shots: 4, videos: 3, copied: true, createdAt: '' };
    const done = { ...info('done'), log: JSON.stringify({ target, shots: 4, videos: 3, copied_files: 3 }) };
    list.mockResolvedValue([done]);
    get.mockResolvedValue(done);
    listBundles.mockResolvedValue([bundle]);
    removeBundle.mockResolvedValue(undefined);
    draw();
    await settle();
    expect(draw().summary?.target).toBe(target);
    listBundles.mockResolvedValue([]);
    await draw().removeBundle(bundle);
    expect(draw().summary).toBeNull();
    harness.unmount();
    harness = new HookHarness();
    fixture.notify.mockClear();
    draw();
    await settle();
    expect(draw().job).toBeNull();
    expect(draw().summary).toBeNull();
    expect(fixture.notify).not.toHaveBeenCalled();
  });

  it('сопоставляет внутренний пакет Windows с разделителями из списка Go', async () => {
    project = 'C:\\clips\\sample';
    const target = 'C:/clips/sample/plan/batches/edit-bundle';
    const done = { ...info('done', project), log: JSON.stringify({ target, shots: 4, videos: 3, copied_files: 3 }) };
    list.mockResolvedValue([done]);
    get.mockResolvedValue(done);
    listBundles.mockResolvedValue([{ dir: 'C:\\clips\\sample\\plan\\batches\\edit-bundle', shots: 4, videos: 3, copied: true, createdAt: '' }]);
    draw();
    await settle();
    expect(draw().summary?.target).toBe(target);
  });

  it.each(['/outside/edit-bundle', '/a/plan/batches-other/edit-bundle'])(
    'отсутствие внешнего пакета %s в listBundles не скрывает готовую сводку',
    async (target) => {
      const done = { ...info('done'), log: JSON.stringify({ target, shots: 4, videos: 3, copied_files: 3 }) };
      list.mockResolvedValue([done]);
      get.mockResolvedValue(done);
      listBundles.mockResolvedValue([]);
      draw();
      await settle();
      expect(draw().job?.status).toBe('done');
      expect(draw().summary?.target).toBe(target);
    }
  );

  it('не применяет поздний ответ A→B→A и прекращает опрос после unmount', async () => {
    const late = deferred<JobInfo[]>();
    list.mockReturnValueOnce(late.promise);
    draw();
    project = '/b';
    draw();
    await settle();
    project = '/a';
    draw();
    await settle();
    late.resolve([info('done', '/old')]);
    await settle();
    expect(draw().job?.project).toBe('/a');
    const pending = deferred<JobInfo>();
    get.mockReturnValue(pending.promise);
    await vi.advanceTimersByTimeAsync(1500);
    harness.unmount();
    fixture.notify.mockClear();
    pending.resolve(info('done'));
    await settle();
    await vi.advanceTimersByTimeAsync(3000);
    expect(fixture.notify).not.toHaveBeenCalled();
    expect(vi.getTimerCount()).toBe(0);
  });
});
