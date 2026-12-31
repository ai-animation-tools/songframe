/**
 * Адаптер группы scenarioWorkflow вызывает Go. Документы предложения проходят
 * через json.RawMessage без изменений, необязательное message появляется только при наличии,
 * отказ Go-сервиса показывается своим текстом. Bindings подменяются целиком: Wails runtime и Go не запускаются.
 */
import { describe, expect, it, vi } from 'vitest';
import type { ScenarioWorkflowStart } from '@shared/scenario-workflow';
import { createApi, type Bindings } from './api';

function bindings(scenarioWorkflow: Record<string, unknown>): Bindings {
  const missing = async () => {
    throw new Error('binding не настроен в тесте');
  };
  return {
    app: missing,
    shell: missing,
    native: missing,
    components: missing,
    jobs: missing,
    projects: missing,
    timing: missing,
    sheets: missing,
    sources: missing,
    savedLooks: missing,
    cast: missing,
    schemes: missing,
    scenario: missing,
    tools: missing,
    checks: missing,
    agents: missing,
    ai: missing,
    videoReview: missing,
    referenceImages: missing,
    environment: missing,
    media: missing,
    production: missing,
    spend: missing,
    animatic: missing,
    promptLog: missing,
    projectHistory: missing,
    montage: missing,
    montageWindow: missing,
    cameraWindow: missing,
    derivedShots: missing,
    effects: missing,
    updates: missing,
    scenarioWorkflow: async () => scenarioWorkflow as never,
    productionWorkflow: missing,
    events: async () => ({ on: () => () => undefined })
  } as Bindings;
}

const view = (proposal: unknown = null, job: unknown = null) => ({
  project: '/клип',
  busy: false,
  canStartTreatment: true,
  canStartScenes: false,
  canStartBounds: false,
  canRevise: false,
  canApproveCurrent: true,
  canApproveScenes: false,
  treatmentApproved: false,
  scenesNeedReview: false,
  changedInputs: ['timing'],
  problems: [],
  proposal,
  job
});

describe('window.api.scenarioWorkflow', () => {
  it('передаёт документы предложения как есть и копирует message только при наличии', async () => {
    const before = { cast: null, treatment: { schema_version: 1, extra: { kept: true } }, scenes: null };
    const proposal = {
      id: 'p',
      jobId: 'job-0',
      pass: 'treatment',
      selectedIds: [],
      status: 'ready',
      warnings: [],
      stale: false,
      before,
      after: before,
      changedIds: []
    };
    const project = '/клип';
    // Причина приходит при чтении предложения. После явного отклонения Go снимает его с рассмотрения.
    const invalid = { ...proposal, status: 'invalid', message: 'Неверный ответ.' };
    const View = vi
      .fn()
      .mockResolvedValueOnce(view(proposal))
      .mockResolvedValueOnce(view(structuredClone(invalid)));
    const Discard = vi.fn(async () => view());
    const Apply = vi.fn();
    const Start = vi.fn();
    const api = createApi(bindings({ View, Discard, Apply, Start }));
    const result = await api.scenarioWorkflow.view(project);
    expect(result.proposal?.before).toBe(before);
    expect(result.proposal).not.toHaveProperty('message');
    await expect(api.scenarioWorkflow.view(project)).resolves.toStrictEqual(view(invalid));
    expect(Discard).not.toHaveBeenCalled();

    await expect(api.scenarioWorkflow.discard(project, invalid.id)).resolves.toStrictEqual(view());
    expect(View.mock.calls).toEqual([[project], [project]]);
    expect(Discard.mock.calls).toEqual([[project, invalid.id]]);
    expect(Apply).not.toHaveBeenCalled();
    expect(Start).not.toHaveBeenCalled();
  });

  it('вызывает методы Go с теми же аргументами', async () => {
    const methods = {
      Start: vi.fn(async () => view()),
      Apply: vi.fn(async () => view()),
      ApproveCurrent: vi.fn(async () => view()),
      ApproveScenes: vi.fn(async () => view())
    };
    const api = createApi(bindings(methods));
    const input: ScenarioWorkflowStart = { project: '/клип', pass: 'revise', note: 'Ветер', selectedIds: ['M03'], checkReportId: 'first', checkIssue: 0 };
    await api.scenarioWorkflow.start(input);
    await api.scenarioWorkflow.apply('/клип', 'p');
    await api.scenarioWorkflow.approveCurrent('/клип');
    await api.scenarioWorkflow.approveScenes('/клип');
    expect(methods.Start).toHaveBeenCalledWith(input, []);
    expect(methods.Apply).toHaveBeenCalledWith('/клип', 'p');
    expect(methods.ApproveCurrent).toHaveBeenCalledWith('/клип');
    expect(methods.ApproveScenes).toHaveBeenCalledWith('/клип');
  });

  it('передаёт доступность, объяснение и запуск предложения границ', async () => {
    const proposal = {
      id: 'bounds-proposal',
      jobId: 'bounds-job',
      pass: 'bounds',
      selectedIds: [],
      status: 'ready',
      warnings: [],
      stale: false,
      before: { cast: null, treatment: null, scenes: { schema_version: 1, preserved: true } },
      after: { cast: null, treatment: null, scenes: { schema_version: 1, preserved: true } },
      changedIds: [],
      explanation: 'Границы уже подходят к разметке.'
    };
    const Start = vi.fn(async () => ({ ...view(proposal), canStartBounds: true }));
    const api = createApi(bindings({ View: async () => ({ ...view(proposal), canStartBounds: true }), Start }));
    const result = await api.scenarioWorkflow.view('/клип');
    expect(result.canStartBounds).toBe(true);
    expect(result.proposal).toMatchObject({ pass: 'bounds', explanation: proposal.explanation, before: proposal.before, after: proposal.after });
    const input: ScenarioWorkflowStart = { project: '/клип', pass: 'bounds' };
    await api.scenarioWorkflow.start(input);
    expect(Start).toHaveBeenCalledWith(input, []);
  });

  it('показывает отказ Go-сервиса его текстом', async () => {
    // Ошибку Go Wails доставляет как RuntimeError с текстом сервиса.
    const error = Object.assign(new Error('Запуск агента сейчас недоступен.'), { name: 'RuntimeError' });
    const api = createApi(bindings({ Start: async () => Promise.reject(error) }));
    await expect(api.scenarioWorkflow.start({ project: '/клип', pass: 'treatment' })).rejects.toMatchObject({ code: 'SERVICE_FAILED', message: error.message });
  });

  it('применение ждёт Go дольше срока оболочки: на большом клипе публикация идёт около минуты', async () => {
    vi.useFakeTimers();
    try {
      let finish: (value: ReturnType<typeof view>) => void = () => undefined;
      const api = createApi(bindings({ Apply: () => new Promise((resolve) => (finish = resolve)) }));
      const applying = api.scenarioWorkflow.apply('/клип', 'p1');
      await vi.advanceTimersByTimeAsync(60_000);
      finish(view());
      await expect(applying).resolves.toMatchObject({ project: '/клип' });
    } finally {
      vi.useRealTimers();
    }
  });

  it('проверка сценария: отчёт передаётся как есть, задание агента — через общий вид', async () => {
    const report = {
      summary: 'Одна проблема.',
      issues: [
        {
          group: 'state',
          severity: 'high',
          shots: ['M08'],
          entities: ['fedor'],
          title: 'Часы на улице',
          problem: 'Где.',
          why: 'Почему.',
          fix: 'Что сделать.',
          changes: [{ shot: 'M08', phase: 'before', entity: 'fedor', property: 'facing', value: 'на дверь' }],
          fixed: false,
          resolved: false
        }
      ]
    };
    const checkView = { status: 'ready', reportId: 'first', canStart: true, reason: null, stale: false, report, message: null, job: null };
    const running = { ...checkView, status: 'running', report: null, canStart: false, reason: 'Занято.' };
    const methods = {
      CheckView: vi.fn(async () => structuredClone(checkView)),
      StartCheck: vi.fn(async () => structuredClone(running)),
      CheckFixPreview: vi.fn(async () => preview),
      ApplyCheckFixes: vi.fn(async () => ({ ...checkView, report: { ...report, issues: [{ ...report.issues[0], fixed: true }] } })),
      ResolveCheckIssue: vi.fn(async () => ({ ...checkView, report: { ...report, issues: [{ ...report.issues[0], resolved: true }] } }))
    };
    const preview = {
      changes: [
        {
          issue: 0,
          shot: 'M08',
          phase: 'before',
          entity: 'fedor',
          entityName: 'Фёдор',
          property: 'facing',
          propertyLabel: 'Взгляд',
          current: 'на часы',
          value: 'на дверь'
        }
      ],
      accepted: [{ id: 'M08', direct: true }],
      stale: []
    };
    const api = createApi(bindings(methods));
    const project = '/клип';
    await expect(api.scenarioWorkflow.checkView(project)).resolves.toStrictEqual(checkView);
    expect(methods.StartCheck).not.toHaveBeenCalled();
    await expect(api.scenarioWorkflow.startCheck(project)).resolves.toStrictEqual(running);
    expect(methods.CheckView.mock.calls).toEqual([[project]]);
    expect(methods.StartCheck.mock.calls).toEqual([[project]]);
    expect(methods.ApplyCheckFixes).not.toHaveBeenCalled();
    expect(methods.ResolveCheckIssue).not.toHaveBeenCalled();
    // К правкам переходим только после получения готового отчёта.
    await expect(api.scenarioWorkflow.checkView(project)).resolves.toStrictEqual(checkView);
    await expect(api.scenarioWorkflow.checkFixPreview('/клип', [0])).resolves.toEqual(preview);
    await expect(api.scenarioWorkflow.applyCheckFixes({ project: '/клип', issues: [0], keep: ['M08'] })).resolves.toMatchObject({
      report: { issues: [{ fixed: true }] }
    });
    expect(methods.CheckFixPreview).toHaveBeenCalledWith('/клип', [0]);
    expect(methods.ApplyCheckFixes).toHaveBeenCalledWith({ project: '/клип', issues: [0], keep: ['M08'] });
    await expect(api.scenarioWorkflow.resolveCheckIssue({ project: '/клип', issue: 0, resolved: true })).resolves.toMatchObject({
      report: { issues: [{ resolved: true }] }
    });
    expect(methods.ResolveCheckIssue).toHaveBeenCalledWith({ project: '/клип', issue: 0, resolved: true });
  });
});

it('передаёт выбор сюжета, историю, замечание и ручной текст через сервис сценария', async () => {
  const edit = {
    project: '/клип',
    id: 'v2',
    logline: 'Путь',
    renames: [{ episodeId: 'A', from: 'Рейс', to: 'Путь' }],
    outline: { summary: 'Утро', episodes: [], questions: [] }
  };
  const history = { draft: 'Снова\nдождь', message: 'Остановка', versions: [{ ...edit, parentId: 'v1', note: 'Утро' }] };
  const methods = {
    SaveRevisionDraft: vi.fn(async () => view({ pass: 'story', history })),
    ApproveStory: vi.fn(async () => view()),
    Start: vi.fn(async () => view())
  };
  const api = createApi(bindings(methods)).scenarioWorkflow;
  expect((await api.saveRevisionDraft(edit.project, 'v1', edit.id, history.draft)).proposal?.history).toEqual(history);
  expect(methods.SaveRevisionDraft).toHaveBeenCalledWith(edit.project, 'v1', edit.id, history.draft);
  const start = { project: edit.project, pass: 'story', revisionId: edit.id } as const;
  await api.start(start);
  expect(methods.Start).toHaveBeenCalledWith(start, []);
  await api.approveStory(edit);
  expect(methods.ApproveStory).toHaveBeenCalledWith(edit);
});

it('передаёт карточки, связи, редакции и выбор по планам без потерь', async () => {
  const cast = { schema_version: 1 as const, properties: {}, entities: [] };
  const edit = {
    project: '/клип',
    id: 'v2',
    cast,
    rejected: ['lamp'],
    bindings: { A: { порт: ['pier', 'boat'] } },
    keep: ['M01'],
    productionVersion: 'current'
  };
  const castStage = {
    storyApproved: true,
    review: 'Изменился выбор изображений.',
    current: cast,
    approved: false,
    problem: '',
    draft: 'Роль',
    message: '',
    locations: ['pier'],
    references: ['hero'],
    versions: [{ ...edit, parentId: 'v1', note: 'Место' }]
  };
  const response = { ...view(), castStage, timingProblem: 'Подтвердите строки песни.' };
  const methods = { View: vi.fn(async () => response), ApproveCast: vi.fn(async () => response) };
  const api = createApi(bindings(methods)).scenarioWorkflow;
  expect(await api.view(edit.project)).toMatchObject({ castStage, timingProblem: response.timingProblem });
  expect((await api.approveCast(edit)).castStage).toEqual(castStage);
  expect(methods.ApproveCast).toHaveBeenCalledWith(edit);
});

it('сохраняет выбор планов и многострочное замечание при остановке, повторяет от выбранной версии', async () => {
  const project = '/клип';
  const plans = {
    draft: 'Сохрани начало.\nИзмени финал.',
    castRequired: '',
    message: 'Остановлено',
    versions: ['v1', 'v2', 'v3'].map((id, i) => ({ id, parentId: i ? 'v' + i : '', note: i ? 'Правка ' + i : '', scenes: { logline: id } }))
  };
  const proposal = { id: 'v2', jobId: 'original', pass: 'scenes', status: 'ready', plans, changedIds: ['M01'] };
  const stopped = view(proposal, { id: 'revision', status: 'cancelled' });
  const methods = {
    View: vi.fn(async () => stopped),
    SaveRevisionDraft: vi.fn(async () => view(proposal)),
    Start: vi.fn(async () => view(proposal)),
    Apply: vi.fn(async () => view())
  };
  const api = createApi(bindings(methods)).scenarioWorkflow;
  await api.saveRevisionDraft(project, 'v3', 'v2', plans.draft);
  expect(methods.SaveRevisionDraft).toHaveBeenCalledWith(project, 'v3', 'v2', plans.draft);
  expect(await api.view(project)).toEqual(stopped);
  const imagePaths = ['props/bag.png', 'heroes/coat.png'];
  await api.start({ project, pass: 'scenes', revisionId: 'v2', imagePaths });
  expect(methods.Start).toHaveBeenCalledWith({ project, pass: 'scenes', revisionId: 'v2' }, imagePaths);
  expect(methods.Apply).not.toHaveBeenCalled();
});
