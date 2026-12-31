/** Локальная модель панели сохраняет предложения отдельно от пакета; реальный hook продолжает штатный опрос. */
import { productionTexts } from '@shared/texts/production';
import { useCallback, useEffect, useState, useSyncExternalStore, type ReactElement } from 'react';
import { Button, Stack, Typography } from '@mui/material';
import RefreshIcon from '@mui/icons-material/Refresh';
import SwapHorizIcon from '@mui/icons-material/SwapHoriz';
import type { Api } from '@shared/api';
import type { PackageKeyframe, PackageView } from '@shared/types';
import type { ProductionScenarioProblem, ProductionWorkflowView } from '@shared/production-workflow';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_AGENT_PROVIDER, testAgentProviderInfo } from '@shared/testing/media-provider';
import { FrameActions } from '../pages/ProductionPage/components/FrameActions';
import { ProductionWorkflowPanel } from '../pages/ProductionPage/components/ProductionWorkflowPanel';
import { useProductionWorkflow } from '../pages/ProductionPage/useProductionWorkflow';
import { storyAccess } from './commonStories';
import { createStoryApi, STORY_IMAGE_PATH, type StoryOptions } from './storybook';
import { WORKFLOW_STORY_PACKAGE, WORKFLOW_STORY_PROJECT, workflowAgentJob, workflowProposal, workflowView } from './productionWorkflowStories';

/** Панель и действия опор над настоящим hook: на странице их так же собирает путь плана. */
function PanelHost({
  shot,
  packageDir,
  decisionToken,
  decision,
  questionOpen,
  onBusyChange,
  onApplied,
  onWriteOwn
}: {
  shot: string;
  packageDir: string | undefined;
  decisionToken: string;
  decision: PackageView['decision'];
  questionOpen?: boolean;
  onBusyChange(busy: boolean): void;
  onApplied(packageDir: string | null): Promise<void>;
  /** Открытие своего текста: на странице его редактор открывает путь плана. */
  onWriteOwn(): void;
}): ReactElement {
  const workflow = useProductionWorkflow(WORKFLOW_STORY_PROJECT, shot, packageDir, onApplied);
  const [reviseOpen, setReviseOpen] = useState(true);
  const { busy } = workflow;
  useEffect(() => onBusyChange(busy), [busy, onBusyChange]);
  const view = workflow.view;
  return (
    <Stack spacing={1.5}>
      {packageDir && view?.framePrompts.length ? (
        <Stack direction="row" spacing={2}>
          {view.framePrompts.map((frame) => (
            <FrameActions
              key={frame.id}
              frame={{ id: frame.id, role: frame.role, time_seconds: frame.timeSeconds, approved: view.approvedFrameIds.includes(frame.id) } as PackageKeyframe}
              view={view}
              busy={workflow.busy}
              onGenerate={() => workflow.generateFrames()}
              onImport={workflow.importFrames}
            />
          ))}
        </Stack>
      ) : null}
      <ProductionWorkflowPanel
        workflow={workflow}
        packageDir={packageDir}
        decisionToken={decisionToken}
        decision={decision}
        packageBusy={false}
        questionOpen={questionOpen}
        reviseOpen={reviseOpen}
        onReviseOpen={setReviseOpen}
        onAcceptProposal={() =>
          view?.proposal?.stage === 'description' || view?.proposal?.stage === 'prompt' ? workflow.apply({ verdict: 'approve', note: '' }) : workflow.apply()
        }
        onReviseProposal={() => Promise.resolve(false)}
        onWriteOwn={onWriteOwn}
      />
    </Stack>
  );
}

export type WorkflowPanelMode =
  | 'empty'
  /** Речевой план ручной генерации: описание всегда с одной опорой. */
  | 'manual'
  | 'loading'
  | 'readFailure'
  | 'ready'
  | 'readyPrompt'
  | 'sheetPrompt'
  | 'applyFailure'
  | 'invalid'
  | 'stale'
  | 'refused'
  /** Отказ описания со списком противоречий сценария: одно исправляется значением, другое только объяснено. */
  | 'conflicts'
  | 'failedJob'
  | 'revision'
  /** Источник картинки изменился, описание доступно при открытом вопросе запроса. */
  | 'originChanged'
  | 'paid'
  | 'derived'
  | 'blocked'
  | 'offline'
  | 'missing'
  | 'late'
  | 'frames'
  | 'next';
/** Итог отказа со списком противоречий. */
export const WORKFLOW_CONFLICTS_REASON = 'Три противоречия с действием и точкой съёмки: первый кадр не подготовить.';
/** Противоречия отказа: значение врезки с исправлением, поле постановки и точка съёмки без него. */
export const WORKFLOW_CONFLICTS: ProductionScenarioProblem[] = [
  {
    phase: 'before',
    entity: 'mira',
    entityName: 'Мира',
    property: 'position',
    propertyLabel: 'Положение',
    current: 'В машине на водительском месте',
    source: { shot: null, phase: null },
    conflict: 'Действие: «Мира выходит из подъезда к машине» — на первом кадре она ещё не в машине.',
    fix: 'У подъезда, в нескольких шагах от машины'
  },
  { field: 'camera', conflict: 'Камера «из салона» не видит подъезд, откуда выходит Мира.' },
  {
    field: 'viewpoint',
    conflict:
      '«Действие»: «Мира останавливается у края крыльца» — по точке съёмки крыльцо под нижним краем кадра, Мира в 4 м видна по пояс. Подвиньте камеру на карте «Точки съёмки» дальше или ниже, чтобы крыльцо попало в кадр.'
  }
];
/** Смена принятого источника останавливает только продолжение незавершённой попытки. */
export const PANEL_ORIGIN_PROBLEM =
  'Принятое видео источника кадра «Последний кадр плана M01» изменено или недоступно. Доработайте описание перед подготовкой нового запроса.';
export const PANEL_SAVED_NOTE = 'Сохранить свет слева, убрать лишнее движение камеры.';
interface PanelModel {
  mode: WorkflowPanelMode;
  shot: string;
  dir: string | undefined;
  question: number;
  view: ProductionWorkflowView;
  starts: number;
  /** Число опор последнего запуска: undefined — поле не передано, 0 — «авто». */
  keyframes: number | undefined;
  applies: number;
  discards: number;
  /** Сколько раз исправления отказа внесены в сценарий. */
  fixes: number;
  callbacks: number;
  busy: boolean;
  busySeen: boolean;
  saved: string;
  note: string;
  reads: number;
  lateFinished: boolean;
  images: Record<string, string>;
  jobFault: number;
  /** Сколько раз открыт свой текст без агента. */
  ownOpens: number;
  breakJob(): void;
  subscribe(listener: () => void): () => void;
  revision(): number;
  publish(): void;
  reset(): void;
  switchContext(): void;
  release(): void;
}
const models = new WeakMap<Api, PanelModel>();

export function workflowPanelOptions(mode: WorkflowPanelMode = 'empty', generateFrame?: string): StoryOptions {
  return {
    app: {
      online: mode !== 'offline',
      agentProvider: mode === 'missing' ? null : 'codex',
      aiAccess:
        mode === 'missing'
          ? { ...storyAccess, agent: { ...storyAccess.agent, selected: false, available: false, message: 'Выберите агента на странице «Настройки».' } }
          : { ...storyAccess, image: { ...storyAccess.image, provider: TEST_AGENT_PROVIDER } }
    },
    createApi: () => {
      const listeners = new Set<() => void>();
      const pending = new Set<() => void>();
      let version = 0;
      let generation = 0;
      let disposed = false;
      let failedRead = false;
      let failedApply = false;
      let running = false;
      const snapshot = () => structuredClone(model.view);
      const initial = (): ProductionWorkflowView => {
        const ready = ['ready', 'applyFailure', 'invalid', 'stale', 'refused', 'conflicts'].includes(mode);
        const hasPackage = ['revision', 'paid', 'frames', 'next', 'originChanged', 'readyPrompt', 'sheetPrompt'].includes(mode);
        const view = workflowView({ packageDir: hasPackage ? WORKFLOW_STORY_PACKAGE : null, imageProvider: TEST_AGENT_PROVIDER });
        if (ready) {
          view.canPrepare = mode === 'invalid' || mode === 'refused' || mode === 'conflicts';
          view.proposal = workflowProposal(
            'description',
            mode === 'invalid'
              ? { status: 'invalid', after: null, message: 'В ответе нет плана опор.', agentText: '{"description":"Без опор"}' }
              : mode === 'refused'
                ? { status: 'invalid', refused: true, after: null, agentText: 'Положение машины противоречит утверждённой сцене: уточните постановку.' }
                : mode === 'conflicts'
                  ? { status: 'invalid', refused: true, after: null, agentText: WORKFLOW_CONFLICTS_REASON, problems: WORKFLOW_CONFLICTS }
                  : { stale: mode === 'stale' }
          );
          view.job = workflowAgentJob({ status: 'completed', exitCode: 0 });
        }
        if (mode === 'readyPrompt' || mode === 'sheetPrompt') {
          view.canPrepare = false;
          view.stage = 'keyframes_review';
          view.proposal = workflowProposal('prompt');
          if (mode === 'sheetPrompt') {
            view.generationMethod = 'sheet';
            view.sheet = { path: STORY_IMAGE_PATH, notes: 'Слева — место.' };
            view.stage = 'description_review';
            view.proposal.after = { stage: 'prompt', schemaVersion: 1, prompt: 'A man at the gate.', translation: 'Мужчина у ворот.' };
          }
          view.job = workflowAgentJob({ id: view.proposal.jobId, status: 'completed', exitCode: 0 });
        }
        if (mode === 'manual') Object.assign(view, { manual: true, singleFrame: true });
        if (mode === 'failedJob') {
          view.job = workflowAgentJob({ status: 'failed', exitCode: 1, message: 'Программа завершилась до ответа.' });
          view.retry = { action: 'prepare', keyframes: 3, looks: ['story-hero'], method: 'keyframes' };
        }
        if (mode === 'originChanged')
          Object.assign(view, {
            stage: 'request_choice',
            nextStage: 'request',
            canPrepare: false,
            canContinue: false,
            canRevise: true,
            reviseStage: 'description',
            problems: [PANEL_ORIGIN_PROBLEM],
            reasons: { ...view.reasons, continue: PANEL_ORIGIN_PROBLEM }
          });
        if (mode === 'revision') Object.assign(view, { canRevise: true, canPrepare: false, stage: 'needs_revision' });
        // Как в Go: отправленная попытка не продолжается, но возврат с замечанием остаётся.
        if (mode === 'paid') Object.assign(view, { paid: true, canPrepare: false, canRevise: true, stage: 'submitted' });
        if (mode === 'next')
          Object.assign(view, {
            canPrepare: false,
            canContinue: true,
            nextStage: 'prompt',
            stage: 'prompt_review',
            reasons: { ...view.reasons, continue: null }
          });
        if (mode === 'derived' || mode === 'blocked') {
          view.canPrepare = false;
          view.reasons.prepare =
            mode === 'derived'
              ? 'План собирается из материала M01. Измените производный план на странице «Сценарий».'
              : 'Согласуйте сценарий на странице «Сценарий».';
          view.derivedFrom = mode === 'derived' ? 'M01' : null;
          view.problems = [view.reasons.prepare];
        }
        if (mode === 'frames') {
          const proposal = workflowProposal().after;
          Object.assign(view, {
            canPrepare: false,
            canGenerateFrames: !generateFrame,
            stage: 'keyframes_review',
            nextFrame: 'K02',
            approvedFrameIds: ['K01'],
            framePrompts: proposal?.stage === 'description' ? proposal.keyframes : [],
            reasons: { ...view.reasons, frames: null, generateFrame }
          });
        }
        return view;
      };
      const model: PanelModel = {
        mode,
        shot: 'M02',
        dir: undefined,
        question: 1,
        view: workflowView(),
        starts: 0,
        keyframes: undefined,
        applies: 0,
        discards: 0,
        fixes: 0,
        callbacks: 0,
        busy: false,
        busySeen: false,
        saved: '',
        note: '',
        reads: 0,
        lateFinished: false,
        images: {},
        jobFault: 0,
        ownOpens: 0,
        breakJob() {
          model.jobFault++;
          model.view = {
            ...model.view,
            job:
              model.jobFault === 1
                ? null
                : workflowAgentJob(model.jobFault === 2 ? { id: 'other-job', status: 'completed', exitCode: 0 } : { status: 'running' })
          };
          model.publish();
        },
        subscribe(listener) {
          listeners.add(listener);
          return () => {
            listeners.delete(listener);
          };
        },
        revision: () => version,
        publish() {
          version++;
          listeners.forEach((listener) => listener());
        },
        reset() {
          generation++;
          pending.forEach((resolve) => resolve());
          pending.clear();
          failedRead = false;
          failedApply = false;
          running = false;
          model.shot = 'M02';
          model.view = initial();
          model.dir = model.view.packageDir ?? undefined;
          model.question = 1;
          model.starts = 0;
          model.keyframes = undefined;
          model.applies = 0;
          model.discards = 0;
          model.callbacks = 0;
          model.busy = false;
          model.busySeen = false;
          model.saved = '';
          model.note = '';
          model.reads = 0;
          model.lateFinished = false;
          model.images = mode === 'frames' ? { K01: `${STORY_IMAGE_PATH}?frame=K01` } : {};
          model.jobFault = 0;
          model.ownOpens = 0;
          model.publish();
        },
        switchContext() {
          model.shot = 'M03';
          model.dir = `${WORKFLOW_STORY_PROJECT}/plan/batches/M03-attempt-02`;
          model.view = workflowView({ shot: model.shot, packageDir: model.dir, canPrepare: false, problems: ['Выбран новый пакет M03.'] });
          model.publish();
        },
        release() {
          pending.forEach((resolve) => resolve());
          pending.clear();
        }
      };
      model.reset();
      const validate = (project: string, shot: string, dir: string | undefined): void => {
        if (disposed || project !== WORKFLOW_STORY_PROJECT || shot !== model.shot || dir !== model.dir) throw new Error('Контекст предложения изменился.');
      };
      const hasPending = (): boolean => !!model.view.proposal && ['running', 'ready'].includes(model.view.proposal.status);
      const complete = (): void => {
        running = false;
        model.view = {
          ...model.view,
          busy: false,
          proposal: workflowProposal(model.mode === 'frames' ? 'frames' : 'description', {
            id: model.view.proposal?.id,
            jobId: `job-${model.mode === 'frames' ? 'frames' : 'description'}-${model.starts}`,
            ...(model.mode === 'frames'
              ? { after: { schemaVersion: 1 as const, stage: 'frames' as const, images: [{ id: 'K02', path: STORY_IMAGE_PATH }] } }
              : {})
          }),
          job: workflowAgentJob({ id: `job-${model.mode === 'frames' ? 'frames' : 'description'}-${model.starts}`, status: 'completed', exitCode: 0 })
        };
        model.publish();
      };
      const wait = () => new Promise<void>((resolve) => pending.add(resolve));
      const session = createStoryApi({
        productionWorkflow: {
          view: async (project, shot, dir) => {
            validate(project, shot, dir);
            model.reads++;
            model.publish();
            if (mode === 'readFailure' && !failedRead) {
              failedRead = true;
              throw new Error('Не удалось прочитать пакет. Опрос повторит чтение.');
            }
            if ((mode === 'loading' || mode === 'late') && model.reads === 1) {
              const saved = snapshot();
              const epoch = generation;
              await wait();
              if (epoch !== generation) throw new Error('Модель сброшена.');
              model.lateFinished = true;
              model.publish();
              return mode === 'late' ? { ...saved, proposal: workflowProposal('description', { id: 'late-old-proposal' }) } : saved;
            }
            if (running) complete();
            return snapshot();
          },
          start: async (input) => {
            validate(input.project, input.shot, input.packageDir);
            if (
              model.view.busy ||
              model.view.paid ||
              hasPending() ||
              !(input.action === 'prepare'
                ? model.view.canPrepare
                : input.action === 'revise'
                  ? model.view.canRevise && !!input.note?.trim()
                  : model.view.canContinue)
            )
              throw new Error('Подготовка этого этапа недоступна.');
            model.starts++;
            model.keyframes = input.keyframes;
            model.note = input.note ?? '';
            running = true;
            const { project: _project, shot: _shot, packageDir: _packageDir, ...retry } = input;
            model.view = {
              ...model.view,
              retry,
              busy: true,
              canPrepare: false,
              proposal: workflowProposal('description', {
                id: `proposal-description-${model.starts}`,
                jobId: `job-description-${model.starts}`,
                status: 'running',
                after: null
              }),
              job: workflowAgentJob({ id: `job-description-${model.starts}` })
            };
            model.publish();
            return snapshot();
          },
          apply: async (project, shot, dir, id) => {
            validate(project, shot, dir);
            const proposal = model.view.proposal;
            if (model.view.busy || proposal?.id !== id || proposal.status !== 'ready' || proposal.stale || !proposal.after)
              throw new Error('Предложение больше нельзя применить.');
            if (
              proposal.jobId &&
              (!model.view.job || model.view.job.id !== proposal.jobId || model.view.job.status !== 'completed' || model.view.job.exitCode !== 0)
            )
              throw new Error('Нет успешно завершённого задания этого предложения.');
            model.applies++;
            model.publish();
            if (mode === 'applyFailure' && !failedApply) {
              failedApply = true;
              throw new Error('Не удалось записать пакет. Предложение и материалы сохранены.');
            }
            const after = proposal.after;
            if (after.stage === 'frames') {
              for (const image of after.images) {
                if (model.view.approvedFrameIds.includes(image.id)) throw new Error('Утверждённую опору нельзя заменить без возврата.');
                model.images[image.id] = image.path;
              }
            }
            model.saved =
              after.stage === 'description'
                ? after.description
                : after.stage === 'prompt'
                  ? after.prompt
                  : after.stage === 'frames'
                    ? `Кандидат ${after.images[0]?.id}; K01 сохранена` +
                      (after.images.some(({ id }) => !model.view.approvedFrameIds.includes(id)) ? '. Согласование требуется отдельно' : '')
                    : 'Материалы сохранены';
            model.view = {
              ...model.view,
              packageDir: dir ?? WORKFLOW_STORY_PACKAGE,
              stage: after.stage === 'frames' ? 'keyframes_review' : after.stage === 'prompt' ? 'prompt_review' : 'description_review',
              proposal: null,
              canPrepare: false,
              canGenerateFrames: false,
              nextFrame: null
            };
            model.publish();
            return snapshot();
          },
          applyAnswered: async (project, shot, dir, id, verdict, note) => {
            const stage = model.view.proposal?.stage;
            if ((stage !== 'description' && stage !== 'prompt') || verdict !== 'approve' || note)
              throw new Error('В этой истории утверждается только готовый текст.');
            await session.api.productionWorkflow.apply(project, shot, dir, id);
            model.saved += stage === 'description' ? '. Описание утверждено' : '. Видеопромпт утверждён';
            model.publish();
            return snapshot();
          },
          fixScenario: async (project, shot, dir, id) => {
            validate(project, shot, dir);
            const proposal = model.view.proposal;
            if (model.view.busy || !proposal || proposal.id !== id || !proposal.problems?.length) throw new Error('Исправлять нечего.');
            model.fixes++;
            // Как в Go: исправления записаны в сценарий, отказ отклонён, план снова можно подготовить.
            model.view = { ...model.view, proposal: null, canPrepare: true };
            model.publish();
            return snapshot();
          },
          discard: async (project, shot, dir, id) => {
            validate(project, shot, dir);
            if (model.view.busy || !model.view.proposal || model.view.proposal.id !== id) throw new Error('Предложение уже изменилось.');
            model.discards++;
            model.view = {
              ...model.view,
              proposal: null,
              canPrepare: ['ready', 'applyFailure', 'stale'].includes(mode) || initial().canPrepare,
              canGenerateFrames: initial().canGenerateFrames
            };
            model.publish();
            return snapshot();
          },
          generateFrames: async (project, shot, dir) => {
            validate(project, shot, dir);
            if (!model.view.canGenerateFrames || model.view.busy || hasPending() || model.view.nextFrame !== 'K02')
              throw new Error('Нет следующей доступной опоры.');
            model.starts++;
            running = true;
            model.view = {
              ...model.view,
              busy: true,
              canGenerateFrames: false,
              proposal: workflowProposal('frames', {
                id: `proposal-frames-${model.starts}`,
                jobId: `job-frames-${model.starts}`,
                status: 'running',
                after: null
              }),
              job: workflowAgentJob({ id: `job-frames-${model.starts}`, task: 'Кандидат K02' })
            };
            model.publish();
            return snapshot();
          },
          importFrames: async (project, shot, dir, images) => {
            validate(project, shot, dir);
            if (model.view.reasons.frames || model.view.busy || hasPending() || images.length !== 1 || images[0]?.id !== 'K02' || !images[0].path)
              throw new Error('Импорт доступен только для неутверждённой K02.');
            model.view = {
              ...model.view,
              canGenerateFrames: false,
              proposal: workflowProposal('frames', { jobId: '', after: { schemaVersion: 1, stage: 'frames', images } })
            };
            model.publish();
            return snapshot();
          }
        },
        agents: {
          cancel: async (id) => {
            if (!model.view.job || model.view.job.id !== id || model.view.job.status !== 'running') throw new Error('Задание уже завершено.');
            running = false;
            const job = { ...model.view.job, status: 'cancelled' as const };
            model.view = {
              ...model.view,
              busy: false,
              canPrepare: initial().canPrepare,
              canGenerateFrames: initial().canGenerateFrames,
              proposal: workflowProposal(mode === 'frames' ? 'frames' : 'description', {
                id: model.view.proposal?.id,
                jobId: job.id,
                status: 'cancelled',
                message: productionTexts.main.workflow.jobCancelled,
                after: null
              }),
              job
            };
            model.publish();
            return job;
          }
        },
        dialog: { pickFiles: async () => [STORY_IMAGE_PATH] }
      });
      models.set(session.api, model);
      session.onCleanup(registerMediaProviderForTests(TEST_AGENT_PROVIDER, testAgentProviderInfo));
      session.onCleanup(() => {
        disposed = true;
        generation++;
        model.release();
        listeners.clear();
        models.delete(session.api);
      });
      return session;
    }
  };
}

/** Стабильные callbacks показывают занятость и обновление пакета, не перезапуская опрос при каждой отрисовке. */
export function WorkflowPanelStory() {
  const model = models.get(window.api);
  if (!model) throw new Error('Для панели нужна локальная API-сессия.');
  useSyncExternalStore(model.subscribe, model.revision);
  const [epoch, setEpoch] = useState(0);
  const onBusyChange = useCallback(
    (busy: boolean) => {
      if (model.busy === busy) return;
      model.busy = busy;
      model.busySeen ||= busy;
      model.publish();
    },
    [model]
  );
  const onApplied = useCallback(
    async (dir: string | null) => {
      model.callbacks++;
      model.dir = dir ?? undefined;
      model.publish();
    },
    [model]
  );
  const decision: PackageView['decision'] =
    model.mode === 'revision'
      ? {
          stage: model.question === 3 ? 'keyframes_review' : 'description_review',
          verdict: 'revise',
          note: model.question === 1 ? PANEL_SAVED_NOTE : 'Новое замечание для другого вопроса.',
          at: '2026-10-30T09:00:00.000Z'
        }
      : null;
  return (
    <Stack spacing={2}>
      <PanelHost
        key={epoch}
        shot={model.shot}
        packageDir={model.dir}
        decisionToken={`question-${model.question}`}
        decision={decision}
        questionOpen={model.mode === 'originChanged'}
        onBusyChange={onBusyChange}
        onApplied={onApplied}
        onWriteOwn={() => {
          model.ownOpens++;
          model.publish();
        }}
      />
      <Typography data-testid="workflow-counts">
        Запусков: {model.starts}. Применений: {model.applies}. Отклонений: {model.discards}. Обновлений пакета: {model.callbacks}. Текст запуска:{' '}
        {model.note || 'нет'}. Исправлений сценария: {model.fixes}.
      </Typography>
      <Typography data-testid="workflow-keyframes">
        Опор при запуске: {model.keyframes === undefined ? 'не передано' : model.keyframes === 0 ? 'авто' : model.keyframes}.
      </Typography>
      <Typography data-testid="workflow-own">Открытий своего текста: {model.ownOpens}.</Typography>
      <Typography data-testid="workflow-busy">
        Занятость: {model.busy ? 'да' : 'нет'}. Занятость наблюдалась: {model.busySeen ? 'да' : 'нет'}.
      </Typography>
      <Typography data-testid="workflow-saved">{model.saved ? `Сохранено: ${model.saved}.` : 'Исходные материалы сохранены.'}</Typography>
      {model.mode === 'frames' && (
        <Typography data-testid="workflow-frames">
          {Object.entries(model.images)
            .map(([id, path]) => `${id}: ${model.view.approvedFrameIds.includes(id) ? 'утверждена' : 'кандидат'}; ${path}`)
            .join(' | ')}
        </Typography>
      )}
      {model.note && <Typography data-testid="workflow-note">Отправленное замечание: {model.note}</Typography>}
      {model.lateFinished && <Typography data-testid="workflow-late">Поздний ответ получен.</Typography>}
      <Stack direction="row" useFlexGap flexWrap="wrap" spacing={1}>
        {model.mode === 'ready' && (
          <Button startIcon={<SwapHorizIcon />} onClick={model.breakJob}>
            Повредить результат задания
          </Button>
        )}
        {model.mode === 'late' && (
          <Button startIcon={<SwapHorizIcon />} onClick={model.switchContext}>
            Выбрать M03 и другой пакет
          </Button>
        )}
        {['loading', 'late'].includes(model.mode) && (
          <Button startIcon={<RefreshIcon />} onClick={model.release}>
            Завершить отложенное чтение
          </Button>
        )}
        {model.mode === 'revision' && (
          <Button
            startIcon={<SwapHorizIcon />}
            onClick={() => {
              model.question++;
              model.publish();
            }}
          >
            Показать другой вопрос
          </Button>
        )}
        <Button
          startIcon={<RefreshIcon />}
          onClick={() => {
            model.reset();
            setEpoch((value) => value + 1);
          }}
        >
          Сбросить модель
        </Button>
      </Stack>
    </Stack>
  );
}
