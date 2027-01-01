/**
 * Наблюдаемые гарантии адаптера window.api: настоящие ответы bindings без подмены, подключение
 * каждого метода контракта, перевод ошибок Go/транспорта и ограничение ожидания. Bindings Wails
 * подменяются целиком: runtime и Go-сервис не запускаются.
 */
import { afterEach, assert, describe, expect, it, vi } from 'vitest';
import type { AppState, SourcesInput } from '@shared/types';
import { platformTexts } from '@shared/texts/platform';
import { ApiError, createApi, undefinedPaths, withDeadline, type Bindings } from './api';
import { apiSkeleton, ApiStubError, isApiStub } from './api-skeleton';
import { expectApiFailure, serviceFailure } from './api-test-helpers';

const state: AppState = { packaged: true, problems: [], localDir: '/isolated/profile', current: null, history: [], platform: 'linux' };

const fileBase = { url: 'http://127.0.0.1:4100', windows: false };

/** Минимальные bindings: каждый тест задаёт только нужные сервисы, остальные при обращении падают. */
function bindings(
  overrides: {
    FileBase?: () => Promise<typeof fileBase>;
    State?: () => Promise<unknown>;
    on?: (name: string, listener: (event: { data: unknown }) => void) => () => void;
    native?: Record<string, unknown>;
    projects?: Record<string, unknown>;
    sheets?: Record<string, unknown>;
    sources?: Record<string, unknown>;
    timing?: Record<string, unknown>;
    savedLooks?: Record<string, unknown>;
    animatic?: Record<string, unknown>;
    promptLog?: Record<string, unknown>;
    montage?: Record<string, unknown>;
    checks?: Record<string, unknown>;
    schemes?: Record<string, unknown>;
    production?: Record<string, unknown>;
    productionWorkflow?: Record<string, unknown>;
  } = {}
) {
  const service = (methods: Record<string, unknown>) => async () => methods as never;
  const missing = async () => {
    throw new Error('binding не настроен в тесте');
  };
  const b: Bindings = {
    app: service({ State: overrides.State ?? (async () => state), FrontendReady: async () => undefined }),
    shell: service({ FileBase: overrides.FileBase ?? (async () => fileBase) }),
    native: overrides.native ? service(overrides.native) : missing,
    components: missing,
    jobs: missing,
    projects: overrides.projects ? service(overrides.projects) : missing,
    timing: overrides.timing ? service(overrides.timing) : missing,
    sheets: overrides.sheets ? service(overrides.sheets) : missing,
    sources: overrides.sources ? service(overrides.sources) : missing,
    savedLooks: overrides.savedLooks ? service(overrides.savedLooks) : missing,
    cast: missing,
    schemes: overrides.schemes ? service(overrides.schemes) : missing,
    scenario: missing,
    tools: missing,
    checks: overrides.checks ? service(overrides.checks) : missing,
    agents: missing,
    ai: missing,
    scenarioWorkflow: missing,
    productionWorkflow: overrides.productionWorkflow ? service(overrides.productionWorkflow) : missing,
    videoReview: missing,
    referenceImages: missing,
    environment: missing,
    media: missing,
    production: overrides.production ? service(overrides.production) : missing,
    spend: missing,
    animatic: overrides.animatic ? service(overrides.animatic) : missing,
    promptLog: overrides.promptLog ? service(overrides.promptLog) : missing,
    projectHistory: missing,
    montage: overrides.montage ? service(overrides.montage) : missing,
    montageWindow: missing,
    cameraWindow: missing,
    derivedShots: missing,
    effects: missing,
    updates: missing,
    events: async () => ({ on: overrides.on ?? (() => () => undefined) })
  } as Bindings;
  return b;
}

describe('Граница window.api', () => {
  it('передаёт причину непригодности схемы из Go в точку съёмки', async () => {
    const geometryProblems = { hall: 'Схема hall, объект table: нужен центр.' };
    const view = { document: { schema_version: 1, schemes: [] }, damaged: false, geometryProblems };
    const read = vi.fn(async () => structuredClone(view));
    const api = createApi(bindings({ schemes: { View: read } }));
    await expect(api.schemes.view('/project')).resolves.toStrictEqual(view);
    expect(read).toHaveBeenCalledWith('/project');
  });

  it('передаёт версию текста в вид разметки и сохраняет её вместе с формой', async () => {
    const timing = { sha256: 'track', lyrics_sha256: 'lyrics', lines: [] };
    const view = { timing, trackSha256: 'track', lyricsSha256: 'lyrics', problems: [], lyrics: [], duration: 10, trackPath: 'track.mp3' };
    const save = vi.fn(async () => timing);
    const api = createApi(bindings({ timing: { View: async () => view, Save: save } }));
    await expect(api.timing.view('/project')).resolves.toStrictEqual(view);
    const read = await api.timing.view('/project');
    await api.timing.save('/project', read.timing!);
    expect(save).toHaveBeenCalledWith('/project', timing);
  });

  it('отличает повреждённую разметку от отсутствующей', async () => {
    const view = { timing: null, unreadable: true, problems: ['Ошибка чтения'] };
    const api = createApi(bindings({ timing: { View: async () => view } }));
    await expect(api.timing.view('/project')).resolves.toStrictEqual(view);
  });

  it('передаёт состояние прерванной загрузки и согласие на частичный результат', async () => {
    const view = { shots: [{ packages: [{ request: { outputs: 3, attachPending: true } }] }] };
    const attach = vi.fn(async () => ({ kind: 'submit', status: 'running', steps: [] }));
    const api = createApi(bindings({ production: { View: async () => structuredClone(view), AttachResult: attach } }));
    await expect(api.production.view('/p')).resolves.toStrictEqual(view);
    await api.production.attachResult('/p', 'a', ['b'], true);
    expect(attach).toHaveBeenCalledWith('/p', 'a', ['b'], true);
  });

  it('передаёт границу после листа в кадрах проекта', async () => {
    const media = { seconds: 6, width: 1920, height: 1080, frameRate: '24/1', sheetStart: 15 };
    const api = createApi(bindings({ production: { ResultMedia: async () => media } }));
    await expect(api.production.resultMedia('/p', 'a')).resolves.toStrictEqual(media);
  });

  it('передаёт приёмке перечень, показанный перед очисткой', async () => {
    const accept = vi.fn(async () => ({ kind: 'accept', status: 'running', steps: [] }));
    const acceptStatic = vi.fn(accept.getMockImplementation()!);
    const api = createApi(bindings({ production: { Accept: accept, AcceptStatic: acceptStatic } }));
    const expectedCleanup = [{ dir: '/p/b', relative: 'b', paidVideo: true, uploadedVideo: false, paidImages: 0, unknown: true, totals: [] }];
    await api.production.accept('/p', 'M01', '/p/a', { mode: 'full', expectedCleanup });
    expect(accept).toHaveBeenCalledWith('/p', 'M01', '/p/a', { mode: 'full', expectedCleanup });
    await api.production.acceptStatic('/p', 'M01', '/p/a', false, expectedCleanup);
    expect(acceptStatic).toHaveBeenCalledWith('/p', 'M01', '/p/a', false, expectedCleanup);
  });

  it('передаёт причину отказа у результата и различает источники повтора', async () => {
    const dir = '/клип/plan/awaiting/M01';
    const view = { shots: [{ id: 'M01', packages: [{ dir, retryProblem: 'Другой провайдер.' }] }] };
    const regenerate = vi.fn(async () => ({ kind: 'regenerate', status: 'running', steps: [] }));
    const api = createApi(bindings({ production: { View: async () => structuredClone(view), Regenerate: regenerate } }));
    await expect(api.production.view('/клип')).resolves.toStrictEqual(view);
    await api.production.regenerate('/клип', 'M01', dir);
    await api.production.regenerate('/клип', 'M01');
    expect(regenerate.mock.calls).toEqual([
      ['/клип', 'M01', dir],
      ['/клип', 'M01', '']
    ]);
  });

  it('передаёт версию принятого видео из DTO без потери в адаптере', async () => {
    const view = { shots: [{ id: 'M01', asset: { video: '/video.mp4', version: 'accepted-v2' } }], problems: [], broken: [] };
    const api = createApi(bindings({ production: { View: async () => structuredClone(view) } }));
    await expect(api.production.view('/project')).resolves.toStrictEqual(view);
  });

  it('передаёт признак незавершённого возврата из DTO производства', async () => {
    const view = { shots: [{ id: 'M08', packages: [{ request: { attemptStatus: 'prepared', notCreatedRecovery: true } }] }], problems: [], broken: [] };
    const api = createApi(bindings({ production: { View: async () => structuredClone(view) } }));
    await expect(api.production.view('/project')).resolves.toStrictEqual(view);
  });

  afterEach(() => vi.useRealTimers());

  it('возвращает снимок Go без изменения null и массивов и включает fileUrl после первого app.state', async () => {
    const read = vi.fn(async () => structuredClone(state));
    const api = createApi(bindings({ State: read }));
    expectFileUnavailable(api);
    await expect(api.app.state()).resolves.toStrictEqual(state);
    expect(read).toHaveBeenCalledOnce();
    expect(api.shell.fileUrl('/клип\\дубль/трек 1.mp3')).toBe(
      'http://127.0.0.1:4100/file/%D0%BA%D0%BB%D0%B8%D0%BF%5C%D0%B4%D1%83%D0%B1%D0%BB%D1%8C/%D1%82%D1%80%D0%B5%D0%BA%201.mp3'
    );
  });

  /** До получения адреса нельзя строить ссылку на файл даже после отказа при запуске. */
  function expectFileUnavailable(api: ReturnType<typeof createApi>) {
    const url = vi.fn(() => api.shell.fileUrl('/file'));
    expect(url).toThrow(ApiError);
    expect(url.mock.results[0].value).toMatchObject({ method: 'shell.fileUrl', code: 'CONNECTION_FAILED', message: platformTexts.connectionFailed });
  }

  it('подключает к bindings каждый метод каркаса без обращения к сервисам', () => {
    const skeleton = apiSkeleton();
    const services = bindings();
    const app = vi.spyOn(services, 'app');
    const shell = vi.spyOn(services, 'shell');
    const api = createApi(services);
    let methods = 0;
    for (const [group, members] of Object.entries(skeleton)) {
      const connected = api[group as keyof typeof api] as Record<string, unknown>;
      for (const [name, stub] of Object.entries(members)) {
        methods += 1;
        const method = `${group}.${name}`;
        assert(isApiStub(stub), method);
        expect(connected[name], method).toBeTypeOf('function');
        expect(isApiStub(connected[name]), method).toBe(false);

        // Вызываем только заготовку. Даже та же фраза у ApiError не оправдывает пропуск реализации.
        const invoke = vi.fn(stub);
        expect(invoke, method).toThrow(ApiStubError);
        expect(invoke.mock.results[0].value).toMatchObject({ method, message: expect.stringContaining(method) });
      }
    }
    expect(methods).toBeGreaterThan(100);
    expect(app).not.toHaveBeenCalled();
    expect(shell).not.toHaveBeenCalled();
  });

  // Одинаковый текст не позволяет определить источник сбоя. Wails отличает ответ Go по имени RuntimeError.
  const detail = 'Не удалось подготовить папку состояния: путь занят файлом.';
  it.each([
    serviceFailure(detail),
    { cause: new TypeError(detail), code: 'CONNECTION_FAILED', message: platformTexts.connectionFailed },
    { cause: new Error(detail), code: 'CONNECTION_FAILED', message: platformTexts.connectionFailed }
  ] as const)('различает $cause.name при чтении профиля и допускает явный повтор', async (failure) => {
    const base = vi.fn(async () => fileBase);
    const read = vi.fn<() => Promise<unknown>>().mockRejectedValueOnce(failure.cause).mockResolvedValueOnce(structuredClone(state));
    const api = createApi(bindings({ FileBase: base, State: read }));
    await expectApiFailure(api.app.state(), 'app.state', failure);
    expect(read).toHaveBeenCalledOnce();
    expect(base).toHaveBeenCalledOnce();

    await expect(api.app.state()).resolves.toStrictEqual(state);
    expect(read).toHaveBeenCalledTimes(2);
    expect(base).toHaveBeenCalledOnce();
  });

  it('после отказа FileBase повторяет подготовку адреса до первого чтения профиля', async () => {
    const failure = serviceFailure('Медиасервер не запущен.');
    const base = vi.fn(async () => fileBase).mockRejectedValueOnce(failure.cause);
    const read = vi.fn(async () => structuredClone(state));
    const api = createApi(bindings({ FileBase: base, State: read }));
    await expectApiFailure(api.app.state(), 'app.state', failure);
    expect(base).toHaveBeenCalledOnce();
    expect(read).not.toHaveBeenCalled();
    expectFileUnavailable(api);

    await expect(api.app.state()).resolves.toStrictEqual(state);
    expect(base).toHaveBeenCalledTimes(2);
    expect(read).toHaveBeenCalledOnce();
    expect(api.shell.fileUrl('/file')).toBe(`${fileBase.url}/file/file`);
  });

  it('сохраняет TIMEOUT при потере ответа app.state без повторного чтения', async () => {
    vi.useFakeTimers();
    const read = vi.fn(() => new Promise<never>(() => undefined));
    const api = createApi(bindings({ State: read }));
    const assertion = expectApiFailure(api.app.state(), 'app.state', { code: 'TIMEOUT', message: platformTexts.timeout });
    await vi.advanceTimersByTimeAsync(10000);
    await assertion;
    expect(read).toHaveBeenCalledOnce();
    expect(vi.getTimerCount()).toBe(0);
  });

  it('подключает перехват после подписки и подтверждает закрытие только по результату записи', async () => {
    let request!: () => void;
    const finish = vi.fn();
    const guard = vi.fn((active: boolean) => {
      if (active) expect(request).toBeDefined();
    });
    const api = createApi(
      bindings({
        native: { GuardClose: guard, FinishClose: finish },
        on: (name, listener) => {
          expect(name).toBe('native:before-close');
          request = () => listener({ data: null });
          return () => undefined;
        }
      })
    );
    const stop = api.shell.onBeforeClose(vi.fn().mockResolvedValueOnce(false).mockResolvedValue(true));
    await vi.waitFor(() => expect(guard).toHaveBeenCalledWith(true));
    request();
    await vi.waitFor(() => expect(finish).toHaveBeenCalledWith(false));
    request();
    await vi.waitFor(() => expect(finish).toHaveBeenCalledWith(true));
    stop();
    await vi.waitFor(() => expect(guard).toHaveBeenLastCalledWith(false));
  });

  it('переводит событие нативного drop в контракт onFilesDropped и отбрасывает события после отписки', async () => {
    let emit: (event: { data: unknown }) => void = () => undefined;
    const api = createApi(bindings({ on: (_name, listener) => ((emit = listener), () => undefined) }));
    const listener = vi.fn();
    const unsubscribe = api.shell.onFilesDropped(listener);
    // Подписка ставится после отложенного import runtime: ждём один оборот очереди.
    await new Promise((resolve) => setTimeout(resolve, 0));
    emit({ data: { targetID: 'drop-1', paths: ['/диск/трек.mp3'] } });
    expect(listener).toHaveBeenCalledWith({ targetId: 'drop-1', paths: ['/диск/трек.mp3'] });
    unsubscribe();
    emit({ data: { targetID: 'drop-1', paths: [] } });
    expect(listener).toHaveBeenCalledOnce();
  });

  it('ограничивает ожидание потерянного ответа и снимает таймер после успеха', async () => {
    vi.useFakeTimers();
    const pending = withDeadline(() => new Promise<never>(() => undefined), 'app.state', 20);
    const assertion = expect(pending).rejects.toMatchObject({ code: 'TIMEOUT' });
    await vi.advanceTimersByTimeAsync(20);
    await assertion;
    expect(vi.getTimerCount()).toBe(0);
    await expect(withDeadline(async () => state, 'app.state', 20)).resolves.toEqual(state);
    expect(vi.getTimerCount()).toBe(0);
  });

  it('передаёт сброс полей generation (undefined) списком путей, а не теряет его в JSON', async () => {
    const saved = { agentInstructions: '', name: 'Клип', animaticVideo: 'klip.mp4', generation: null };
    const SaveSettings = vi.fn(async () => saved);
    const api = createApi(bindings({ projects: { SaveSettings } }));
    const generation = { video: null, image: { provider: 'test', model: undefined, options: { a: 1, b: undefined } } };
    await expect(api.projects.saveSettings('/клип', { name: 'Клип', animaticVideo: 'klip.mp4', generation })).resolves.toEqual(saved);
    expect(SaveSettings).toHaveBeenCalledWith('/клип', {
      name: 'Клип',
      animaticVideo: 'klip.mp4',
      generation,
      unset: [
        ['image', 'model'],
        ['image', 'options', 'b']
      ]
    });
    expect(undefinedPaths([undefined])).toEqual([]);
    expect(undefinedPaths(null)).toEqual([]);
  });

  it('отдаёт опись исходников и настройки проекта как прочитанный JSON', async () => {
    const manifest = { schema_version: 1, track: null, lyrics: null, idea: null, cover: null, references: [], updated_at: 'x' };
    const view = {
      manifest,
      lyricsText: '',
      ideaText: '',
      coverPath: null,
      trackCoverDataUrl: 'data:image/png;base64,cover',
      referenceFilePaths: {},
      problems: [],
      entityKinds: { marker: 'prop' },
      entityDescriptions: { marker: 'Синий указатель' }
    };
    const api = createApi(bindings({ sources: { View: async () => view } }));
    await expect(api.sources.view('/клип')).resolves.toStrictEqual(view);
  });

  it('сохранение исходников различает отсутствие описания и явную пустую строку', async () => {
    const calls: SourcesInput[] = [];
    const api = createApi(
      bindings({
        sources: {
          Save: async (_project: string, input: SourcesInput) => {
            calls.push(input);
            return {};
          }
        }
      })
    );
    const input: SourcesInput = {
      track: null,
      lyrics: null,
      idea: null,
      cover: null,
      references: [{ id: 'marker', kind: 'prop', name: 'Указатель', short_name: '', prompt: '', files: [] }]
    };
    await api.sources.save('/клип', input);
    expect(Object.hasOwn(calls[0].references[0], 'description')).toBe(false);
    await api.sources.save('/клип', { ...input, references: [{ ...input.references[0], description: '' }] });
    expect(calls[1].references[0].description).toBe('');
  });

  it('передаёт действия сохранённых образов в Go с аргументами по порядку', async () => {
    const view = { supported: true, provider: 'test', rules: null, report: null, error: 'Нет входа.' };
    const calls: unknown[][] = [];
    const record =
      (name: string) =>
      async (...args: unknown[]) => {
        calls.push([name, ...args]);
        return view;
      };
    const api = createApi(
      bindings({
        savedLooks: {
          View: record('View'),
          Create: record('Create'),
          Bind: record('Bind'),
          Unbind: record('Unbind'),
          Remove: record('Remove'),
          Shot: record('Shot')
        }
      })
    );
    const input = { name: 'Герой', description: '', kind: 'character', cover: 'heroes/a.png', extra: ['heroes/b.png'] };
    await expect(api.savedLooks.view('/клип')).resolves.toStrictEqual(view);
    await api.savedLooks.view('/клип', true);
    await api.savedLooks.create('/клип', 'hero', input);
    await api.savedLooks.bind('/клип', 'hero', '7', true);
    await api.savedLooks.unbind('/клип', 'hero');
    await api.savedLooks.remove('/клип', '7');
    await api.savedLooks.shot('/клип', 'M01');
    await api.savedLooks.shot('/клип', 'M01', 'references');
    await api.savedLooks.shot('/клип', 'M01', 'edit');
    await api.savedLooks.shot('/клип', 'M01', 'references', 'test-video-pro');
    expect(calls).toEqual([
      ['View', '/клип', false],
      ['View', '/клип', true],
      ['Create', '/клип', 'hero', input],
      ['Bind', '/клип', 'hero', '7', true],
      ['Unbind', '/клип', 'hero'],
      ['Remove', '/клип', '7'],
      ['Shot', '/клип', 'M01', '', ''],
      ['Shot', '/клип', 'M01', 'references', ''],
      ['Shot', '/клип', 'M01', 'edit', ''],
      ['Shot', '/клип', 'M01', 'references', 'test-video-pro']
    ]);
  });

  it('ответ загрузки своего видео передаётся с новыми полями Go, задание — по контракту', async () => {
    const job = {
      id: 'job-1',
      kind: 'own-video',
      status: 'running',
      title: 'Своё видео',
      project: '/клип',
      createdAt: '',
      updatedAt: '',
      steps: [],
      error: null
    };
    const api = createApi(bindings({ production: { AttachOwnVideo: async () => ({ packageDir: 'plan/batches/M01-01', job, newField: 'новое поле Go' }) } }));
    const started = await api.production.attachOwnVideo('/клип', 'M01', { path: '/видео.mp4' } as never, {} as never);
    expect(started).toHaveProperty('newField', 'новое поле Go');
    expect(started.packageDir).toBe('plan/batches/M01-01');
    expect(started.job).not.toHaveProperty('error');
  });

  it('передаёт фактическую версию источника каталога монтажа без потери DTO', async () => {
    const view = { sources: [{ id: 'M01:accepted', scene: 'M01', path: 'assets/shots/M01/video.mp4', sha256: 'b'.repeat(64), extraField: 'поле Go' }] };
    const api = createApi(bindings({ montage: { View: async () => structuredClone(view) } }));
    await expect(api.montage.view('/клип')).resolves.toEqual(view);
  });

  it('сохраняет привязку фрагмента к диапазону и отдельному файлу задания', async () => {
    const result = {
      job: {
        id: 'fragment-7',
        project: '/клип',
        kind: 'tool',
        title: 'Фрагмент',
        status: 'running',
        startedAt: '',
        finishedAt: null,
        log: '',
        code: null,
        steps: [],
        error: null
      },
      video: 'plan/animatic/.cache/fragment/result-7/fragment.mp4',
      from: 'M02',
      to: 'M04',
      extraField: 'поле Go'
    };
    const fragment = vi.fn(async () => structuredClone(result));
    const api = createApi(bindings({ animatic: { Fragment: fragment } }));
    const actual = await api.animatic.fragment('/клип', 'M02', 'M04');
    expect(actual).toMatchObject({ video: result.video, from: 'M02', to: 'M04', extraField: 'поле Go', job: { id: 'fragment-7' } });
    expect(actual.job).not.toHaveProperty('error');
    expect(fragment).toHaveBeenLastCalledWith('/клип', 'M02', 'M04');
  });

  it('передаёт аниматик и пробы стыков в Go без изменения данных', async () => {
    const view = { built: null, shots: [], cardsFresh: true, problems: [] };
    const calls: unknown[][] = [];
    const api = createApi(
      bindings({
        animatic: {
          View: async (...args: unknown[]) => (calls.push(['view', ...args]), view)
        },
        checks: { ListReviews: async (...args: unknown[]) => (calls.push(['reviews', ...args]), []) }
      })
    );
    await expect(api.animatic.view('/клип')).resolves.toStrictEqual(view);
    expect(api.animatic).not.toHaveProperty('setStatus');
    await expect(api.checks.listReviews('/клип')).resolves.toStrictEqual([]);
    expect(calls).toEqual([
      ['view', '/клип'],
      ['reviews', '/клип']
    ]);
  });
});

describe('Долгие записи производства без ложного deadline', () => {
  const methods = ['keepPackageForScene', 'keepAcceptedForScene', 'fixScenario'] as const;
  type Method = (typeof methods)[number];
  const project = '/synthetic';
  const shot = 'M42';
  const packageDir = 'plan/batches/M42-02';
  const workflow = { shot, framePrompts: [], nextFrame: null, approvedFrameIds: [], proposal: null, job: null };

  afterEach(() => vi.useRealTimers());

  /** Каждый сценарий использует настоящий адаптер; управляемый binding заменяет только ответ Go. */
  function invoke(method: Method, operation: () => Promise<unknown>) {
    const api = createApi(
      bindings({
        production: { KeepPackageForScene: operation, KeepAcceptedForScene: operation },
        productionWorkflow: { FixScenario: operation }
      })
    );
    if (method === 'keepPackageForScene') return api.production.keepPackageForScene(project, packageDir);
    if (method === 'keepAcceptedForScene') return api.production.keepAcceptedForScene(project, shot);
    return api.productionWorkflow.fixScenario(project, shot, undefined, 'refusal-42');
  }

  /** Аргументы проверяются вместе с единственностью вызова: ожидание не перезапускает запись. */
  function argumentsFor(method: Method) {
    if (method === 'keepPackageForScene') return [project, packageDir];
    if (method === 'keepAcceptedForScene') return [project, shot];
    return [project, shot, '', 'refusal-42'];
  }

  it.each(methods)('%s отдаёт поздний успех единственного вызова без промежуточного отказа', async (method) => {
    vi.useFakeTimers();
    let finish!: (value: unknown) => void;
    const binding = vi.fn(
      () =>
        new Promise<unknown>((resolve) => {
          finish = resolve;
        })
    );
    const done = vi.fn();
    const failed = vi.fn();
    const pending = invoke(method, binding).then(done, failed);
    // У Go ещё нет результата даже после двух обычных сроков оболочки.
    await vi.advanceTimersByTimeAsync(20000);
    expect(binding).toHaveBeenCalledExactlyOnceWith(...argumentsFor(method));
    expect(done).not.toHaveBeenCalled();
    expect(failed).not.toHaveBeenCalled();

    const result = method === 'fixScenario' ? workflow : undefined;
    finish(result);
    await pending;
    expect(done).toHaveBeenCalledExactlyOnceWith(result);
    expect(failed).not.toHaveBeenCalled();
    expect(binding).toHaveBeenCalledOnce();
    expect(vi.getTimerCount()).toBe(0);
  });

  it.each(methods.flatMap((method) => ['service', 'transport'].map((failure) => ({ method, failure }))))(
    '$method сохраняет поздний отказ $failure вместо TIMEOUT',
    async ({ method, failure }) => {
      vi.useFakeTimers();
      let reject!: (reason: Error) => void;
      const binding = vi.fn(
        () =>
          new Promise<unknown>((_resolve, fail) => {
            reject = fail;
          })
      );
      const done = vi.fn();
      const failed = vi.fn();
      const pending = invoke(method, binding).then(done, failed);
      await vi.advanceTimersByTimeAsync(20000);
      expect(binding).toHaveBeenCalledExactlyOnceWith(...argumentsFor(method));
      expect(done).not.toHaveBeenCalled();
      expect(failed).not.toHaveBeenCalled();

      const cause = failure === 'service' ? Object.assign(new Error('Запись отклонена Go.'), { name: 'RuntimeError' }) : new TypeError('Failed to fetch');
      reject(cause);
      await pending;
      expect(done).not.toHaveBeenCalled();
      expect(failed).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({
          code: failure === 'service' ? 'SERVICE_FAILED' : 'CONNECTION_FAILED',
          method: method === 'fixScenario' ? `productionWorkflow.${method}` : `production.${method}`,
          message: failure === 'service' ? cause.message : platformTexts.connectionFailed,
          cause
        })
      );
      expect(binding).toHaveBeenCalledOnce();
      expect(vi.getTimerCount()).toBe(0);
    }
  );
});

/** Файловая страховка не освобождает очередь по тайм-ауту, пока binding действительно не завершился. */
it.each(['readDraft', 'writeDraft', 'removeDraft'] as const)('ждёт фактического завершения %s дольше обычного deadline', async (method) => {
  vi.useFakeTimers();
  let finish!: (value: string) => void;
  const binding = vi.fn(
    () =>
      new Promise<string>((resolve) => {
        finish = resolve;
      })
  );
  const api = createApi(bindings({ projects: { ReadDraft: binding, WriteDraft: binding, RemoveDraft: binding } }));
  const done = vi.fn();
  const request = method === 'writeDraft' ? api.projects.writeDraft('/synthetic', 'scenes', '{}') : api.projects[method]('/synthetic', 'scenes');
  const result = request.then(done);
  try {
    await vi.advanceTimersByTimeAsync(20000);
    expect(binding).toHaveBeenCalledOnce();
    expect(done).not.toHaveBeenCalled();
    finish('');
    await result;
    expect(done).toHaveBeenCalledOnce();
  } finally {
    vi.useRealTimers();
  }
});

it('передаёт поиск по промпту, совпадение и номер задания без чтения подробностей', async () => {
  const summary = { id: 'paid-1', jobId: 'tool-1', promptMatch: true };
  const record = { id: summary.id, jobId: summary.jobId, prompt: 'Туман над рекой' };
  const List = vi.fn(async () => [summary]);
  const Get = vi.fn(async () => record);
  const api = createApi(bindings({ promptLog: { List, Get } }));
  await expect(api.promptLog.list('/клип', 'туман')).resolves.toEqual([summary]);
  expect(List).toHaveBeenCalledWith('/клип', 'туман');
  expect(Get).not.toHaveBeenCalled();
  await expect(api.promptLog.get('/клип', summary.id)).resolves.toEqual(record);
  expect(Get).toHaveBeenCalledWith('/клип', summary.id);
});

it('передаёт сеанс редактора, версию правки и экспорт без преобразования документа', async () => {
  const image = { id: 'a', url: 'blob:example', fingerprint: 'v1', name: 'a.png', path: 'originals/a.png', width: 10, height: 20 };
  const session = { document: '{}', generation: 3, hasDraft: true, originals: [image] };
  const Save = vi.fn(async () => undefined);
  const Export = vi.fn(async () => '/tmp/01.png');
  const api = createApi(bindings({ sheets: { Open: async () => session, Import: async () => [image], Save, Export } }));
  expect(await api.sheets.open('clip', 'open')).toEqual(session);
  expect(await api.sheets.import('clip', 3, ['a.png'])).toEqual([image]);
  await api.sheets.save('clip', 3, 2, '{}', true);
  expect(Save).toHaveBeenCalledWith('clip', 3, 2, '{}', true);
  expect(await api.sheets.export('clip', 'sheet.png', 'data', true)).toBe('/tmp/01.png');
  expect(Export).toHaveBeenCalledWith('clip', 'sheet.png', 'data', true);
});
