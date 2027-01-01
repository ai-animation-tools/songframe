/** Целая страница «Производство»: настоящий опрос, выбор плана и попытки, путь плана, якоря и переходы ответов на локальной модели API. */
import { sheetTexts } from '@shared/texts/sheets';
import { finalPackage } from '../../testing/deliveryStories';
import { deferred } from '../../testing/hookHarness';
import { withoutSubmission } from '../../testing/productionPlay';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, spyOn, userEvent, waitFor, within } from 'storybook/test';
import { expectImplicitCloseBlocked } from '../../testing/dialogStories';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { generationTexts } from '@shared/texts/generation';
import { commonTexts } from '@shared/texts/common';
import { componentsTexts } from '@shared/texts/components';
import { navigationTexts } from '@shared/texts/navigation';
import { videoReviewTexts } from '@shared/texts/video-review';
import { sourcesTexts } from '@shared/texts/sources';
import { productionTexts } from '@shared/texts/production';
import { savedLooksTexts } from '@shared/texts/saved-looks';
import { mediaProviderInfo } from '@shared/media-providers';
import type { AcceptedKit, ShotProduction } from '@shared/types';
import { ANCHORS } from '../../components/linkTargets';
import { formatClock } from '../../format';
import { keyframePackage } from '../../testing/keyframeStories';
import { PANEL_ORIGIN_PROBLEM } from '../../testing/workflowPanelStories';
import { workflowAgentJob, workflowProposal } from '../../testing/productionWorkflowStories';
import { STORY_IMAGE_PATH, STORY_TRACK_PATH, STORY_VIDEO_PATH } from '../../testing/storybook';
import { brokenPackage, preparedPackage, productionShot } from '../../testing/productionShotStories';
import { receivingPackage, receivedPackage } from '../../testing/resultStories';
import {
  editPackage,
  longPageShots,
  GUIDE_SIZE_ERROR,
  PAGE_ACTION_ERROR,
  PAGE_READ_ERROR,
  PAGE_REVIEW_ERROR,
  packageForShot,
  pageShot,
  ProductionPageStory,
  referencesPackage,
  productionPageOptions,
  type ProductionPageModelOptions
} from '../../testing/productionPageStories';
import { derivedShotTexts } from '@shared/texts/derived-shot';
import { DERIVED_BUILD_FAILURE, derivedPreview } from '../../testing/derivedStories';
import { attemptLabel } from './planPath';
import { emptySpend, spendEntry } from '../../testing/spendStories';

const texts = productionTexts;
const steps = texts.planPath;
const POLL_TIMEOUT = { timeout: 6000 };

/** Небольшой проект: план в работе с вопросом об опоре, производный, запланированный, устаревший и принятые. */
function baseShots(main: Partial<ShotProduction> = {}): ShotProduction[] {
  const waiting = keyframePackage({ keyframeNotes: [], description: 'Герой останавливается у ворот и смотрит на свет в окне.' });
  return [
    pageShot('M01', { title: 'Подъезд к даче', start: 0, end: 6 }),
    pageShot('M02', {
      state: 'progress',
      stageLabel: 'Опоры на согласовании',
      asset: null,
      attention: waiting.pendingDecision!.question,
      packages: [waiting],
      ...main
    }),
    pageShot('M03', { title: 'Ожидание у ворот', start: 17, end: 20, derivedFrom: 'M01', state: 'planned', stageLabel: 'Производный план', asset: null }),
    pageShot('M04', {
      title: 'Свет в окне',
      start: 20,
      end: 25,
      state: 'planned',
      stageLabel: 'Запланирован',
      asset: null,
      regenerateProblem: 'Нет сохранённого запроса для повтора.'
    }),
    pageShot('M05', {
      title: 'Дверь открывается',
      start: 25,
      end: 30,
      state: 'stale',
      stageLabel: 'Постановка изменена',
      staleReason: 'Постановка плана изменилась: требуется новое производство.',
      staleCode: 'scene_changed'
    }),
    pageShot('M06', { title: 'Финальный проход', start: 30, end: 36 })
  ];
}

const options = (model: Partial<ProductionPageModelOptions> = {}, route?: string, workspaceWidth?: number) =>
  productionPageOptions({ shots: () => baseShots(), ...model }, route, workspaceWidth);

const meta = {
  ...withoutSubmission,
  title: 'Страницы/Производство',
  component: ProductionPageStory,
  // Якоря прокручивают документ, диалоги переводят фокус, опрос идёт каждые 1800 мс: сценарии запускаются только в Canvas.
  tags: ['!autodocs'],
  parameters: { songframe: options(), controls: { disable: true } }
} satisfies Meta<typeof ProductionPageStory>;
export default meta;
type Story = StoryObj<typeof meta>;
type Context = Parameters<NonNullable<Story['play']>>[0];

const screenOf = ({ canvasElement }: Context) => within(canvasElement.ownerDocument.body);
const route = (context: Context) => screenOf(context).getByTestId('story-route');
const counts = (context: Context) => screenOf(context).getByTestId('production-model');
const shotHeading = (context: Context, id: string) => screenOf(context).findByRole('heading', { name: id, level: 6 }, POLL_TIMEOUT);
const pageReady = (context: Context) => screenOf(context).findByRole('heading', { name: texts.productionToolbar.heading }, POLL_TIMEOUT);
const readCount = (context: Context) => Number(/Чтений: (\d+)/.exec(counts(context).textContent ?? '')?.[1]);
const selectedCard = (context: Context) => context.canvasElement.ownerDocument.querySelector<HTMLElement>('[aria-current="true"]');
const attemptSelect = (context: Context) => screenOf(context).getByRole('combobox', { name: new RegExp(texts.productionPage.packageLabel) });
const attemptName = (relative: string, stage: string) => texts.productionPage.attemptStage({ relative, stage });
/** Шаг пути: разметка Stepper не задаёт ему роль, поэтому шаг ищется по служебному признаку. */
const planStep = (context: Context, key: string) => context.canvasElement.ownerDocument.querySelector<HTMLElement>(`[data-plan-step="${key}"]`)!;
/** Меню редких действий плана; пункты появляются в отдельном слое поверх страницы. */
async function openMenu(context: Context) {
  await userEvent.click(screenOf(context).getByRole('button', { name: steps.moreActions }));
  return within(await screenOf(context).findByRole('menu'));
}

export const Overview: Story = {
  tags: ['ci'],
  name: 'Обзор · план с вопросом выбран и открыт автоматически',
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M02');
    await expect(selectedCard(context)).toHaveTextContent('M02');
    // Единственная попытка открывается сама; вопрос об опоре виден без ручного выбора.
    await expect(await screen.findByText('Утвердить опору K02?')).toBeInTheDocument();
    await expect(attemptSelect(context)).toHaveTextContent(attemptName(attemptLabel(keyframePackage()), 'Опоры на согласовании'));
    await expect(await screen.findByText(steps.now({ text: steps.frameQuestion({ frame: 'K02' }) }))).toBeInTheDocument();
    await expect(context.canvasElement.ownerDocument.querySelector(`[data-anchor="${ANCHORS.productionWorkflow}"]`)).not.toBeNull();
    await expect(route(context)).toHaveTextContent(/^\/project\/production$/);
    // Текущий шаг открыт, будущий приглушён и не нажимается, пройденный открывается только для чтения.
    await expect(within(planStep(context, 'frames')).getByText('Утвердить опору K02?')).toBeInTheDocument();
    await expect(within(planStep(context, 'prompt')).getByText(steps.after.prompt)).toBeInTheDocument();
    await expect(within(planStep(context, 'prompt')).queryByRole('button')).not.toBeInTheDocument();
    const description = within(planStep(context, 'description'));
    await expect(description.queryByText(/Герой останавливается у ворот/)).not.toBeInTheDocument();
    await userEvent.click(description.getByRole('button', { name: new RegExp(steps.titles.description) }));
    await expect(await description.findByText(/Герой останавливается у ворот/)).toBeInTheDocument();
    await expect(description.queryByRole('button', { name: texts.productionWorkflowPanel.prepare })).not.toBeInTheDocument();
    await userEvent.click(description.getByRole('button', { name: new RegExp(steps.titles.description) }));
    await waitFor(() => expect(description.queryByText(/Герой останавливается у ворот/)).not.toBeInTheDocument());
  }
};

/** Описание принято, опоры ещё создаются: доработка переделает описание, а не опоры. */
const framesInProgress = keyframePackage({
  stage: 'keyframes',
  stageLabel: 'Опоры',
  pendingDecision: null,
  keyframeNotes: [],
  description: 'Герой останавливается у ворот и смотрит на свет в окне.',
  keyframes: keyframePackage().keyframes.map((frame) => ({ ...frame, imagePath: null, approved: false }))
});

export const RevisionInStageStep: Story = {
  tags: ['ci'],
  name: 'Доработка описания · задание и доработка в шаге «Описание», а не в шаге опор',
  parameters: {
    songframe: options({
      shots: () => baseShots({ stageLabel: 'Опоры', attention: null, packages: [framesInProgress] }),
      workflowView: (shot, packageDir) =>
        shot === 'M02' && packageDir
          ? {
              canRevise: true,
              reviseStage: 'description',
              job: workflowAgentJob({
                task: 'ai-clip-scene:M02:description',
                status: 'completed',
                phase: 'done',
                finishedAt: '2026-10-30T09:02:00.000Z',
                exitCode: 0
              }),
              proposal: workflowProposal('description', { status: 'applied' })
            }
          : {}
    })
  },
  play: async (context) => {
    await shotHeading(context, 'M02');
    const frames = within(planStep(context, 'frames'));
    await expect(await frames.findByText('K01', {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Шаг опор не показывает завершённое задание описания и его доработку.
    await expect(frames.queryByText('ai-clip-scene:M02:description')).not.toBeInTheDocument();
    for (const name of Object.values(texts.productionWorkflowPanel.reviseOpenFor)) await expect(frames.queryByRole('button', { name })).not.toBeInTheDocument();
    const description = within(planStep(context, 'description'));
    await expect(description.queryByText('ai-clip-scene:M02:description')).not.toBeInTheDocument();
    await userEvent.click(description.getByRole('button', { name: new RegExp(steps.titles.description) }));
    await expect(await description.findByText('ai-clip-scene:M02:description')).toBeInTheDocument();
    await userEvent.click(description.getByRole('button', { name: texts.productionWorkflowPanel.reviseOpenFor.description }));
    await expect(await description.findByRole('textbox', { name: texts.productionWorkflowPanel.noteFor.description })).toBeInTheDocument();
    await expect(description.getByRole('button', { name: texts.productionWorkflowPanel.revise })).toBeDisabled();
  }
};

export const SceneChangedWithQuestion: Story = {
  tags: ['ci'],
  name: 'Постановка изменена при вопросе об опоре · новая попытка вместо доработки',
  parameters: {
    songframe: options({
      shots: () =>
        baseShots({
          packages: [keyframePackage({ keyframeNotes: [], sceneChanged: true, description: 'Герой останавливается у ворот и смотрит на свет в окне.' })]
        })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M02');
    await screen.findByText('Утвердить опору K02?', {}, POLL_TIMEOUT);
    // Описание неотвеченной попытки не дорабатывается: вместо тупиковой кнопки доработки предлагается новая попытка.
    await expect(screen.queryByRole('button', { name: texts.packageSceneChanged.revise })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: steps.newAttempt }));
    await expect(await within(planStep(context, 'description')).findByRole('button', { name: texts.productionWorkflowPanel.prepare })).toBeEnabled();
    await expect(attemptSelect(context)).toHaveTextContent(texts.productionPage.newPreparation);
    // Прежняя попытка с вопросом остаётся в списке нетронутой.
    await userEvent.click(attemptSelect(context));
    await expect(await screen.findByRole('option', { name: new RegExp(steps.attempt({ number: '1' })) })).toBeInTheDocument();
  }
};

export const FragmentPreview: Story = {
  tags: ['ci'],
  name: 'Фрагмент под музыку · из панели страницы',
  play: async (context) => {
    const screen = screenOf(context);
    const fragment = texts.fragmentPreview;
    await shotHeading(context, 'M02');
    await userEvent.click(screen.getByRole('button', { name: fragment.open }));
    // Вход — в шапке выбранного плана; панель страницы остаётся прежней.
    const dialog = within(await screen.findByRole('dialog', { name: fragment.title }));
    // Диапазон начинается с выбранного плана страницы.
    await expect(dialog.getByRole('combobox', { name: fragment.from })).toHaveTextContent('M02');
    await userEvent.click(dialog.getByRole('combobox', { name: fragment.to }));
    await userEvent.click(await screen.findByRole('option', { name: /^M04/ }));
    await userEvent.click(dialog.getByRole('button', { name: fragment.build }));
    await dialog.findByText(fragment.ready, undefined, POLL_TIMEOUT);
    await expect(dialog.getByLabelText(fragment.video)).toHaveAttribute('src', expect.stringContaining('media/story-video.mp4?v='));
    // Закрытие возвращает к плану; приёмка и попытки не менялись.
    await userEvent.click(dialog.getByRole('button', { name: fragment.close }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: fragment.title })).not.toBeInTheDocument());
    await expect(selectedCard(context)).toHaveTextContent('M02');
    // Повторный вход с другого плана не выдаёт прежний фрагмент за новый диапазон.
    await userEvent.click(screen.getByText('M04', { selector: 'p' }));
    await shotHeading(context, 'M04');
    await userEvent.click(screen.getByRole('button', { name: fragment.open }));
    const reopened = within(await screen.findByRole('dialog', { name: fragment.title }));
    await expect(reopened.getByRole('combobox', { name: fragment.from })).toHaveTextContent('M04');
    await expect(reopened.queryByLabelText(fragment.video)).toBeNull();
    await expect(reopened.queryByText(fragment.ready)).toBeNull();
    await userEvent.click(reopened.getByRole('button', { name: fragment.close }));
  }
};

export const ShotFromQuery: Story = {
  name: 'Адрес ?shot= · выбор плана и новая ссылка на открытой странице',
  args: { links: [{ label: 'Уведомление: открыть M05', to: '/project/production?shot=M05' }] },
  parameters: { songframe: options({}, '/project/production?shot=M04') },
  play: async (context) => {
    const screen = screenOf(context);
    // Без параметра был бы выбран план в работе M02.
    await shotHeading(context, 'M04');
    await expect(selectedCard(context)).toHaveTextContent('M04');
    await userEvent.click(screen.getByRole('button', { name: 'Уведомление: открыть M05' }));
    await waitFor(() => expect(route(context)).toHaveTextContent('/project/production?shot=M05'));
    await shotHeading(context, 'M05');
    await expect(selectedCard(context)).toHaveTextContent('M05');
    // Ручной выбор не переписывает адрес, а следующий опрос не возвращает план из параметра.
    await userEvent.click(screen.getByText('M01', { selector: 'p' }));
    const reads = readCount(context);
    await shotHeading(context, 'M01');
    await waitFor(() => expect(readCount(context)).toBeGreaterThan(reads), POLL_TIMEOUT);
    await expect(screen.getByRole('heading', { name: 'M01', level: 6 })).toBeInTheDocument();
    await expect(selectedCard(context)).toHaveTextContent('M01');
    await expect(route(context)).toHaveTextContent('/project/production?shot=M05');
  }
};

export const KeepAcceptedForScene: Story = {
  tags: ['ci'],
  name: 'Постановка изменена · оставить принятое видео для текущей постановки',
  parameters: { songframe: options({}, '/project/production?shot=M05') },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M05');
    await userEvent.click(await screen.findByRole('button', { name: texts.productionShotCard.keepAccepted }));
    const dialog = within(await screen.findByRole('dialog', { name: texts.productionShotCard.keepAcceptedConfirmTitle }));
    await userEvent.click(dialog.getByRole('button', { name: texts.productionShotCard.keepAcceptedConfirm }));
    await expect(await screen.findByText(texts.useProductionPage.acceptedKept({ shot: 'M05' }))).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('button', { name: texts.productionShotCard.keepAccepted })).not.toBeInTheDocument(), POLL_TIMEOUT);
    await expect(screen.queryByText('Постановка плана изменилась: требуется новое производство.')).not.toBeInTheDocument();
  }
};

export const Anchors: Story = {
  tags: ['ci'],
  name: 'Якоря ?anchor= · подготовка плана и возврат по ссылке',
  parameters: {
    songframe: options(
      { problems: [`Кандидаты M02 готовятся в блоке «${navigationTexts.blocks.productionFrames}».`] },
      `/project/production?shot=M02&anchor=${ANCHORS.productionWorkflow}`
    )
  },
  play: async (context) => {
    const screen = screenOf(context);
    const document = context.canvasElement.ownerDocument;
    const workflow = () => document.querySelector<HTMLElement>(`[data-anchor="${ANCHORS.productionWorkflow}"]`);
    const bar = () => document.querySelector<HTMLElement>('[data-page-action-bar="top"]')!;
    // Цель появляется после первого опроса: фокус, снятие параметра и место под закреплённой панелью.
    await waitFor(() => expect(document.activeElement).toBe(workflow()), POLL_TIMEOUT);
    await waitFor(() => expect(route(context)).toHaveTextContent(/^\/project\/production\?shot=M02$/));
    await waitFor(() => {
      const rect = workflow()!.getBoundingClientRect();
      expect(rect.top).toBeGreaterThanOrEqual(bar().getBoundingClientRect().bottom - 1);
      expect(rect.top).toBeLessThan(window.innerHeight);
    });
    const problems = within(screen.getByText(/Кандидаты M02 готовятся/).closest<HTMLElement>('[role="alert"]')!);
    // Повторный переход к тому же блоку снова переводит фокус.
    await userEvent.click(problems.getByRole('link', { name: `«${navigationTexts.blocks.productionFrames}»` }));
    await waitFor(() => expect(document.activeElement).toBe(workflow()));
    await waitFor(() => expect(route(context)).toHaveTextContent(/^\/project\/production\?shot=M02$/));
    await expect(screen.getByRole('heading', { name: 'M02', level: 6 })).toBeInTheDocument();
  }
};

/** Длинный список: панель действий под шапкой; при двух колонках карточка плана закреплена и прокручивается сама. */
async function checkLongLayout(context: Context, expectTwoColumns: boolean) {
  const document = context.canvasElement.ownerDocument;
  const view = document.defaultView!;
  const heading = await shotHeading(context, 'M18');
  const bar = document.querySelector<HTMLElement>('[data-page-action-bar="top"]')!;
  const header = document.querySelector('header')!;
  // Выбранная из адреса карточка прокручена в видимую часть и не спрятана под панелью.
  await waitFor(() => {
    const rect = selectedCard(context)!.getBoundingClientRect();
    expect(rect.top, 'выбранная карточка под панелью').toBeGreaterThanOrEqual(bar.getBoundingClientRect().bottom - 1);
    expect(rect.bottom, 'выбранная карточка в окне').toBeLessThanOrEqual(view.innerHeight + 1);
  });
  let grid = heading.parentElement;
  while (grid && view.getComputedStyle(grid).display !== 'grid') grid = grid.parentElement;
  const columns = view.getComputedStyle(grid!).gridTemplateColumns.split(' ').length;
  // Число колонок задаёт ширина содержимого контейнера workspace, а не окна.
  let workspace = grid!.parentElement!;
  while (view.getComputedStyle(workspace).containerName !== 'workspace') workspace = workspace.parentElement!;
  const style = view.getComputedStyle(workspace);
  const wide = workspace.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight) >= 1100;
  // Широкая область: список, разделитель и план.
  await expect(columns).toBe(wide ? 3 : 1);
  // Область 1600 px в окне от 1200 px обязана дать две колонки.
  if (expectTwoColumns && view.innerWidth >= 1200) await expect(wide).toBe(true);
  let column = heading.parentElement!;
  while (column.parentElement !== grid) column = column.parentElement!;
  // Середина длинного списка: панель и колонка уже закреплены, конец сетки ещё не выталкивает колонку.
  view.scrollTo({ top: grid!.getBoundingClientRect().top + view.scrollY + grid!.scrollHeight / 2 - view.innerHeight / 2, behavior: 'instant' });
  await waitFor(() => expect(Math.abs(bar.getBoundingClientRect().top - header.getBoundingClientRect().bottom)).toBeLessThanOrEqual(1));
  await expect(screenOf(context).getByRole('button', { name: texts.productionToolbar.refresh })).toBeVisible();
  if (wide) {
    await expect(view.getComputedStyle(column).position).toBe('sticky');
    const rect = column.getBoundingClientRect();
    await expect(Math.abs(rect.top - (bar.getBoundingClientRect().bottom + 16))).toBeLessThanOrEqual(2);
    await expect(rect.bottom, 'колонка плана в окне').toBeLessThanOrEqual(view.innerHeight + 1);
    // Длинное содержимое плана прокручивается внутри колонки, документ остаётся на месте.
    const before = view.scrollY;
    await expect(column.scrollHeight).toBeGreaterThan(column.clientHeight);
    column.scrollTop = column.scrollHeight;
    await waitFor(() => expect(column.scrollTop).toBeGreaterThan(0));
    await expect(view.scrollY).toBe(before);
    // Разделитель расширяет список до предела: карточки планов встают в несколько колонок.
    const handle = screenOf(context).getByRole('separator', { name: commonTexts.listDetail.split });
    const cards = () => view.getComputedStyle(grid!.firstElementChild!.firstElementChild as HTMLElement).gridTemplateColumns.split(' ').length;
    await expect(cards()).toBe(1);
    handle.focus();
    await userEvent.keyboard('{End}');
    await waitFor(() => expect(cards()).toBeGreaterThanOrEqual(2));
    await expect(column.getBoundingClientRect().width).toBeGreaterThanOrEqual(600);
  } else {
    // Одна колонка: план идёт после списка и прокручивается вместе с документом.
    await expect(view.getComputedStyle(column).position).not.toBe('sticky');
    await expect(view.getComputedStyle(column).overflowY).not.toBe('auto');
    await expect(screenOf(context).queryByRole('separator', { name: commonTexts.listDetail.split })).not.toBeInTheDocument();
    await expect(column.getBoundingClientRect().top).toBeGreaterThanOrEqual(grid!.firstElementChild!.getBoundingClientRect().bottom);
  }
  await expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(view.innerWidth);
}

const longOptions = { shots: () => longPageShots() };
export const LongList: Story = {
  name: 'Длинный список и пути · закреплённая панель действий',
  parameters: { songframe: productionPageOptions(longOptions, '/project/production?shot=M18') },
  play: (context) => checkLongLayout(context, false)
};

export const TwoColumns: Story = {
  name: 'Две колонки (область 1600 px) · план закреплён, ширина списка меняется разделителем',
  parameters: { songframe: productionPageOptions(longOptions, '/project/production?shot=M18', 1600) },
  play: (context) => checkLongLayout(context, true)
};

export const Loading: Story = {
  name: 'Загрузка · общий индикатор до первого ответа',
  parameters: { songframe: options({ firstRead: 'delayed' }) },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByRole('progressbar', { name: commonTexts.pageLoading })).toBeInTheDocument();
    await expect(screen.queryByRole('heading', { name: texts.productionToolbar.heading })).not.toBeInTheDocument();
    await pageReady(context);
    await waitFor(() => expect(screen.queryByRole('progressbar', { name: commonTexts.pageLoading })).not.toBeInTheDocument());
    await shotHeading(context, 'M02');
  }
};

export const ReadFailure: Story = {
  tags: ['ci'],
  name: 'Ошибка первого чтения · причина на странице и повтор',
  parameters: { songframe: options({ firstRead: 'failed' }) },
  play: async (context) => {
    const screen = screenOf(context);
    const alert = (await screen.findByText(PAGE_READ_ERROR)).closest('[role="alert"]') as HTMLElement;
    await expect(screen.queryByRole('progressbar', { name: commonTexts.pageLoading })).not.toBeInTheDocument();
    await expect(screen.queryByRole('heading', { name: texts.productionToolbar.heading })).not.toBeInTheDocument();
    await userEvent.click(within(alert).getByRole('button', { name: commonTexts.refresh }));
    await pageReady(context);
    await shotHeading(context, 'M02');
    await expect(readCount(context)).toBeGreaterThanOrEqual(2);
  }
};

const approve = (frame: string) => texts.packageDecision.approve({ frame });
export const ApproveWithRetry: Story = {
  tags: ['ci'],
  name: 'Утверждение опоры · ошибка сохраняет вопрос, повтор с клавиатуры',
  parameters: { songframe: options({ failFirstAction: true }) },
  play: async (context) => {
    const screen = screenOf(context);
    await userEvent.click(await screen.findByRole('button', { name: approve('K02') }, POLL_TIMEOUT));
    // Ошибка видна в уведомлении и в статусе операции пакета.
    await expect(await screen.findAllByText(PAGE_ACTION_ERROR)).not.toHaveLength(0);
    await expect(screen.getByText('Утвердить опору K02?')).toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Утверждено опор: M02:K01.');
    // DisabledHint перемонтирует кнопку при смене причины блокировки: ищем её заново.
    await waitFor(() => expect(screen.getByRole('button', { name: approve('K02') })).toBeEnabled());
    screen.getByRole('button', { name: approve('K02') }).focus();
    await userEvent.keyboard('{Enter}');
    // Следующий снимок задаёт вопрос о K03; комплект плана при этом не принимается.
    await expect(await screen.findByText('Утвердить опору K03?', {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(await screen.findByText(texts.useProductionPage.frameApproved({ frame: 'K02' }))).toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Ответов: 2. Выборов оригинала: 0. Утверждено опор: M02:K01, M02:K02. Приёмок комплекта: 0.');
  }
};

const imageShots = () => baseShots({ stageLabel: 'Результат получен', attention: null, packages: [receivedPackage('image')] });
export const ImageOriginal: Story = {
  tags: ['ci'],
  name: 'Image original · выбор кандидата и отдельное утверждение опоры',
  parameters: { songframe: options({ shots: imageShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    const select = await screen.findAllByRole('button', { name: texts.packageResult.select }, POLL_TIMEOUT);
    await userEvent.click(select[0]);
    // Выбор создаёт только кандидата K02 и вопрос о нём; утверждение — следующий отдельный ответ.
    await expect(await screen.findByText('Утвердить опору K02?', {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(await screen.findByText(texts.useProductionPage.candidateSelected)).toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Выборов оригинала: 1. Утверждено опор: M02:K01. Приёмок комплекта: 0.');
    for (const button of screen.getAllByRole('button', { name: texts.packageResult.select })) await expect(button).toBeDisabled();
    await userEvent.click(screen.getByRole('button', { name: approve('K02') }));
    await expect(await screen.findByText(texts.useProductionPage.frameApproved({ frame: 'K02' }))).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByText('Утвердить опору K02?')).not.toBeInTheDocument());
    await expect(counts(context)).toHaveTextContent('Ответов: 1. Выборов оригинала: 1. Утверждено опор: M02:K01, M02:K02. Приёмок комплекта: 0.');
  }
};

// У плана уже есть принятый комплект: приёмка требует явной замены.
const acceptShots = () => baseShots({ stageLabel: 'Результат получен', attention: null, asset: pageShot('M02').asset, packages: [receivedPackage('video')] });
export const AcceptResult: Story = {
  tags: ['ci'],
  name: 'Приёмка видео · замена комплекта, задание и следующий опрос',
  parameters: { songframe: options({ shots: () => acceptShots().filter((shot) => ['M01', 'M02'].includes(shot.id)) }) },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(texts.productionToolbar.accepted({ completed: 1, total: 2 }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const review = within(await screen.findByRole('region', { name: videoReviewTexts.heading }));
    await waitFor(() => expect(review.getByRole('button', { name: videoReviewTexts.start })).toBeEnabled());
    await userEvent.click(review.getByRole('button', { name: videoReviewTexts.start }));
    await review.findByText(videoReviewTexts.status.preparing);
    await expect(screen.getByRole('button', { name: texts.verdictLabels.accept })).toBeEnabled();
    await review.findByText(videoReviewTexts.status.completed, {}, POLL_TIMEOUT);
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 0. Отправок генерации: 0.');
    await expect(screen.getByText(texts.productionToolbar.accepted({ completed: 1, total: 2 }))).toBeInTheDocument();
    await userEvent.click(await screen.findByRole('button', { name: texts.verdictLabels.accept }));
    const dialog = within(await screen.findByRole('dialog', { name: texts.acceptResultDialog.title({ shot: 'M02' }) }));
    const confirm = dialog.getByRole('button', { name: texts.acceptResultDialog.replace });
    await expect(confirm).toBeDisabled();
    await userEvent.click(dialog.getByRole('checkbox', { name: texts.acceptResultDialog.replaceCheckbox }));
    await expectImplicitCloseBlocked(screen.getByRole('dialog'));
    await expect(dialog.getByRole('checkbox', { name: texts.acceptResultDialog.replaceCheckbox })).toBeChecked();
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 0.');
    // Выключенная кнопка обёрнута подсказкой причины: после отметки ищем заново включённую кнопку.
    await waitFor(() => expect(dialog.getByRole('button', { name: texts.acceptResultDialog.replace })).toBeEnabled());
    await userEvent.click(dialog.getByRole('button', { name: texts.acceptResultDialog.replace }));
    await expect(dialog.getByRole('progressbar', { name: texts.acceptResultDialog.pending })).toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 1.');
    // Ответ запуска ещё не принимает комплект: итог приходит со следующим опросом заданий и производства.
    await expect(await screen.findByText(texts.useProductionPage.jobDone({ title: 'Приёмка M02' }), {}, { timeout: 8000 })).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(await screen.findByText(texts.productionToolbar.accepted({ completed: 2, total: 2 }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Рабочие попытки очищены: выбирать больше нечего, вместо пути — принятый комплект с новым видео.
    await waitFor(() => expect(screen.queryByRole('combobox', { name: new RegExp(texts.productionPage.packageLabel) })).not.toBeInTheDocument());
    await expect(await screen.findByText(steps.finished)).toBeInTheDocument();
    await expect(await screen.findByText(texts.acceptedKit.heading)).toBeInTheDocument();
    await expect(context.canvasElement.ownerDocument.querySelectorAll('[data-plan-step]')).toHaveLength(0);
    await expect(context.canvasElement.ownerDocument.querySelector(`[data-anchor="${ANCHORS.productionWorkflow}"]`)).not.toBeNull();
  }
};

export const KeepPreparedRequest: Story = {
  tags: ['ci'],
  name: 'Приёмка видео · подготовленный запрос соседней попытки остаётся доступен',
  parameters: {
    songframe: options({
      shots: () => {
        const waiting = preparedPackage('02');
        return baseShots({
          asset: pageShot('M02').asset,
          attention: waiting.pendingDecision!.question,
          attentionDir: waiting.dir,
          packages: [receivedPackage('video'), waiting]
        });
      }
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M02');
    await userEvent.click(attemptSelect(context));
    await userEvent.click(await screen.findByRole('option', { name: /Попытка 1/ }));
    await userEvent.click(await screen.findByRole('button', { name: texts.verdictLabels.accept }, POLL_TIMEOUT));
    const form = within(await screen.findByRole('dialog', { name: texts.acceptResultDialog.title({ shot: 'M02' }) }));
    await expect(form.getByText(texts.acceptResultDialog.consequences)).toBeVisible();
    await userEvent.click(form.getByRole('checkbox', { name: texts.acceptResultDialog.replaceCheckbox }));
    await waitFor(() => expect(form.getByRole('button', { name: texts.acceptResultDialog.replace })).toBeEnabled());
    await userEvent.click(form.getByRole('button', { name: texts.acceptResultDialog.replace }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument(), POLL_TIMEOUT);
    await waitFor(() => expect(attemptSelect(context)).toHaveTextContent('Попытка 2'), POLL_TIMEOUT);
    await expect(await screen.findByRole('button', { name: texts.verdictLabels.send })).toBeEnabled();
    await userEvent.click(attemptSelect(context));
    await userEvent.click(await screen.findByRole('option', { name: texts.acceptedKit.heading }));
    await expect(await screen.findByText(texts.productionShotCard.acceptedVideo)).toBeVisible();
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 1. Отправок генерации: 0.');
  }
};

export const RetryAcceptanceAfterPublicationError: Story = {
  tags: ['ci'],
  name: 'Приёмка видео · отказ сохраняет согласие, успешный повтор закрывает окно',
  parameters: { songframe: options({ shots: acceptShots, failFirstAcceptance: true }) },
  play: async (context) => {
    const screen = screenOf(context);
    await userEvent.click(await screen.findByRole('button', { name: texts.verdictLabels.accept }));
    const form = within(await screen.findByRole('dialog', { name: texts.acceptResultDialog.title({ shot: 'M02' }) }));
    await userEvent.click(form.getByRole('checkbox', { name: texts.acceptResultDialog.replaceCheckbox }));
    await userEvent.click(form.getByRole('button', { name: texts.acceptResultDialog.replace }));
    await form.findByText(/Не удалось опубликовать комплект/, {}, POLL_TIMEOUT);
    await expect(form.getByRole('checkbox', { name: texts.acceptResultDialog.replaceCheckbox })).toBeChecked();
    await userEvent.click(form.getByRole('button', { name: texts.acceptResultDialog.replace }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument(), POLL_TIMEOUT);
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 2.');
  }
};

const multipleShots = () =>
  baseShots({
    packages: [keyframePackage({ keyframeNotes: [] }), preparedPackage('02'), preparedPackage('01', 'image', 'plan/awaiting/M02')]
  });
export const MultiplePackages: Story = {
  name: 'Несколько попыток · переход из карточки плана и выбор с клавиатуры',
  parameters: { songframe: options({ shots: multipleShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    // Попытка открывается сама: первая с открытым вопросом.
    const open = await screen.findAllByRole('button', { name: texts.productionShotCard.openPackage }, POLL_TIMEOUT);
    await expect(open).toHaveLength(2);
    await expect(await screen.findByText('Утвердить опору K02?')).toBeInTheDocument();
    const combobox = attemptSelect(context);
    await expect(combobox).toHaveTextContent(attemptName(steps.attempt({ number: '1' }), 'Опоры на согласовании'));
    combobox.focus();
    await userEvent.keyboard('{ArrowDown}');
    await screen.findByRole('listbox');
    await userEvent.keyboard('{ArrowDown}{ArrowDown}{Enter}');
    await waitFor(() => expect(screen.queryByRole('listbox')).not.toBeInTheDocument());
    await expect(combobox).toHaveTextContent(attemptName(steps.attempt({ number: 'M02' }), 'Запрос подготовлен'));
    await expect(await within(planStep(context, 'frames')).findByText('Отправить запрос изображения?')).toBeVisible();
    await expect(screen.getByRole('button', { name: texts.verdictLabels.send })).toBeEnabled();
    await waitFor(() => expect(screen.getAllByRole('button', { name: texts.productionShotCard.openPackage })).toHaveLength(2));
  }
};

export const BrokenFolder: Story = {
  tags: ['ci'],
  name: 'Повреждённая папка без плана · отмена, отказ и повтор удаления',
  parameters: { songframe: options({ broken: () => [brokenPackage({ shot: null, relative: 'plan/awaiting/unknown' })] }) },
  play: async (context) => {
    const screen = screenOf(context);
    const label = texts.productionPage.deleteFolder;
    const discard = spyOn(window.api.production, 'discardAttempt');
    const ask = async () => {
      await userEvent.click(await screen.findByRole('button', { name: label }, POLL_TIMEOUT));
      const dialog = within(await screen.findByRole('dialog', { name: label + '?' }));
      await expect(dialog.getByText(texts.productionPage.deleteFolderDescription({ relative: 'plan/awaiting/unknown' }))).toBeVisible();
      return dialog;
    };
    await expect(await screen.findByText(/Повреждённая папка plan\/awaiting\/unknown/, {}, POLL_TIMEOUT)).toHaveTextContent('workflow.json');
    await userEvent.click((await ask()).getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(discard).not.toHaveBeenCalled();
    const error = 'Не удалось удалить повреждённую папку.';
    discard.mockRejectedValueOnce(new Error(error));
    await userEvent.click((await ask()).getByRole('button', { name: label }));
    await screen.findByText(error);
    // У кнопок в предупреждении и подтверждении одна подпись. Перед повтором ждём закрытия старого диалога.
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await userEvent.click((await ask()).getByRole('button', { name: label }));
    await waitFor(() => expect(screen.queryByText(/Повреждённая папка plan\/awaiting\/unknown/)).not.toBeInTheDocument(), POLL_TIMEOUT);
    await expect(discard).toHaveBeenCalledTimes(2);
    await expect(attemptSelect(context)).toHaveTextContent(steps.attempt({ number: '1' }));
    await expect(counts(context)).toHaveTextContent('Удалений попыток: 0.');
  }
};

export const AttemptMenu: Story = {
  tags: ['ci'],
  name: 'Меню плана · новая попытка, отмена повтора и удаление попытки',
  parameters: { songframe: options({ shots: multipleShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    await screen.findByText('Утвердить опору K02?', {}, POLL_TIMEOUT);
    // Новая попытка возвращает путь к началу, не трогая сохранённые попытки.
    await userEvent.click((await openMenu(context)).getByRole('menuitem', { name: steps.newAttempt }));
    await expect(await within(planStep(context, 'description')).findByRole('button', { name: texts.productionWorkflowPanel.prepare })).toBeEnabled();
    await expect(attemptSelect(context)).toHaveTextContent(texts.productionPage.newPreparation);
    await expect(await screen.findByText(steps.now({ text: steps.prepareDescription }))).toBeInTheDocument();
    await userEvent.click(attemptSelect(context));
    await userEvent.click(await screen.findByRole('option', { name: attemptName(steps.attempt({ number: '1' }), 'Опоры на согласовании') }));
    await screen.findByText('Утвердить опору K02?', {}, POLL_TIMEOUT);
    // Повтор из меню только спрашивает подтверждение: без него ничего не создаётся.
    await userEvent.click((await openMenu(context)).getByRole('menuitem', { name: (name) => name.startsWith(steps.retryFromRequest) }));
    await screen.findByRole('dialog', { name: texts.regenerateDialog.title({ shot: 'M02' }) });
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    // Удаление подтверждается отдельно; затем план открывается по общему правилу.
    await userEvent.click((await openMenu(context)).getByRole('menuitem', { name: (name) => name.startsWith(steps.deleteAttempt) }));
    const dialog = await screen.findByRole('dialog', { name: texts.packageCard.discard });
    await userEvent.click(within(dialog).getByRole('button', { name: texts.packageCard.delete }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Удалений попыток: 1.'));
    await waitFor(() => expect(attemptSelect(context)).not.toHaveTextContent(texts.productionPage.newPreparation), POLL_TIMEOUT);
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  }
};

export const RetryWithFrames: Story = {
  tags: ['ci'],
  name: 'Меню плана · новая попытка с теми же опорами открывается на видеопромпте',
  parameters: { songframe: options({ shots: multipleShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    await screen.findByText('Утвердить опору K02?', {}, POLL_TIMEOUT);
    // Опору первой попытки ещё можно вернуть на месте: пункта нет.
    const menu = await openMenu(context);
    await expect(menu.queryByRole('menuitem', { name: steps.retryWithFrames })).not.toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    await userEvent.click(attemptSelect(context));
    await userEvent.click(await screen.findByRole('option', { name: attemptName(steps.attempt({ number: '2' }), 'Запрос подготовлен') }));
    await userEvent.click((await openMenu(context)).getByRole('menuitem', { name: steps.retryWithFrames }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Попыток с теми же опорами: 1.'));
    await waitFor(
      () => expect(attemptSelect(context)).toHaveTextContent(attemptName(steps.attempt({ number: '4' }), 'Видеопромпт на согласовании')),
      POLL_TIMEOUT
    );
    await expect(screen.getByText(texts.useProductionPage.attemptRetried({ relative: 'plan/batches/M02-attempt-02' }))).toBeInTheDocument();
    // Как Go: перенесённый промпт ждёт на шаге «Видеопромпт» без вопроса и утверждается как есть, без агента.
    const step = within(planStep(context, 'prompt'));
    await expect(await step.findByText(texts.productionWorkflowPanel.carriedFrom({ number: '2' }), {}, POLL_TIMEOUT)).toBeVisible();
    await expect(screen.queryByText('Утвердить видеопромпт?')).not.toBeInTheDocument();
    const approve = await step.findByRole('button', { name: texts.productionWorkflowPanel.approveCarried }, POLL_TIMEOUT);
    await waitFor(() => expect(approve).toBeEnabled(), POLL_TIMEOUT);
    await userEvent.click(approve);
    await waitFor(() => expect(counts(context)).toHaveTextContent('Ответов: 1.'), POLL_TIMEOUT);
    await expect(await screen.findByText(texts.productionWorkflowPanel.carriedApproved, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await waitFor(() => expect(attemptSelect(context)).toHaveTextContent('Видеопромпт утверждён'), POLL_TIMEOUT);
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
    await expect(counts(context)).toHaveTextContent('Запусков агента: нет.');
  }
};

export const RetryFirstFrame: Story = {
  tags: ['ci'],
  name: 'Меню плана · новая попытка только с первой опорой: одна опора, видеопромпт заново, остальные опоры не утверждать',
  parameters: { songframe: options({ shots: multipleShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    await screen.findByText('Утвердить опору K02?', {}, POLL_TIMEOUT);
    // Первая опора утверждена, остальные ещё нет: от них можно отказаться, не утверждая.
    await userEvent.click((await openMenu(context)).getByRole('menuitem', { name: steps.retryFirstFrame }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Попыток с первой опорой: 1.'));
    await waitFor(() => expect(attemptSelect(context)).toHaveTextContent(attemptName(steps.attempt({ number: '4' }), 'Опоры утверждены')), POLL_TIMEOUT);
    await expect(screen.getByText(texts.useProductionPage.attemptFirstFrame({ relative: 'plan/batches/M02-attempt-01' }))).toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  }
};

/** Сборка из опор: обе опоры утверждены, попытка ждёт сборки; видеопромпта и запроса у плана нет. */
const staticShots = () =>
  baseShots({
    staticShot: true,
    // Прежнее принятое видео плана: сборка из опор заменяет его после подтверждения.
    asset: { dir: '/mock/Клип у старых ворот/assets/shots/M02', video: STORY_VIDEO_PATH, original: STORY_VIDEO_PATH },
    stageLabel: 'Опоры утверждены',
    attention: null,
    regenerateProblem: 'M02: план из опор собирается без запроса видео; для новой версии начните новую попытку.',
    packages: [
      keyframePackage({
        keyframeNotes: [],
        stage: 'prompt',
        stageLabel: 'Опоры утверждены',
        pendingDecision: null,
        keyframes: [
          { id: 'K01', role: 'first', time_seconds: 0, imagePath: `${STORY_IMAGE_PATH}?frame=K01`, approved: true },
          { id: 'K02', role: 'middle', time_seconds: 2.5, imagePath: `${STORY_IMAGE_PATH}?frame=K02`, approved: true }
        ]
      })
    ]
  });
/** Настройка смены появляется после утверждения последней опоры на странице плана. */
export const StaticShotLastFrame: Story = {
  tags: ['ci'],
  name: 'Сборка из опор: от выбора второго файла до настроек перехода',
  parameters: {
    songframe: options({
      shots: () => {
        const pkg = noCandidates();
        pkg.keyframes = pkg.keyframes.slice(0, 2);
        return baseShots({ staticShot: true, attention: null, packages: [pkg] });
      }
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await screen.findByText(steps.now({ text: steps.chooseFrame({ frame: 'K02' }) }), {}, POLL_TIMEOUT);
    await expect(screen.queryByTestId('static-shot-panel')).not.toBeInTheDocument();
    const own = await within(planStep(context, 'frames')).findAllByRole('button', { name: texts.frameActions.own });
    await userEvent.click(own[1]);
    const accept = await screen.findByRole('button', { name: approve('K02') }, POLL_TIMEOUT);
    await waitFor(() => expect(accept).toBeEnabled());
    await expect(screen.queryByTestId('static-shot-panel')).not.toBeInTheDocument();
    await userEvent.click(accept);
    const panel = within(await screen.findByTestId('static-shot-panel', {}, POLL_TIMEOUT));
    await expect(screen.getByText(steps.now({ text: steps.assemble }))).toBeInTheDocument();
    await expect(panel.getAllByRole('spinbutton', { name: texts.staticShot.fromFrame })).toHaveLength(2);
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  }
};

export const StaticShotAssembly: Story = {
  tags: ['ci'],
  name: 'Сборка из опор: момент смены, предпросмотр, устаревание и приёмка',
  parameters: { songframe: options({ shots: staticShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    const shotTexts = texts.staticShot;
    let panel = within(await screen.findByTestId('static-shot-panel', {}, POLL_TIMEOUT));
    // Путь сборки из опор: видеопромпта, запроса и генерации нет, текущий шаг — сборка.
    await expect(planStep(context, 'prompt')).toBeNull();
    await expect(planStep(context, 'request')).toBeNull();
    await expect(screen.getByText(steps.now({ text: steps.assemble }))).toBeInTheDocument();
    await expect(screen.getByText(shotTexts.badge)).toBeInTheDocument();
    // Сервис видео плану не нужен: пункта своего видео и повтора по запросу нет.
    const menu = await openMenu(context);
    await expect(menu.queryByRole('menuitem', { name: steps.ownVideo })).not.toBeInTheDocument();
    await expect(menu.queryByRole('menuitem', { name: steps.retryFromRequest })).not.toBeInTheDocument();
    await expect(menu.queryByRole('menuitem', { name: steps.retryFirstFrame })).not.toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    // Без предпросмотра принимать нечего; момент смены по времени опоры: 2,5 с — кадр 75.
    await expect(panel.queryByRole('button', { name: shotTexts.accept })).not.toBeInTheDocument();
    const moment = panel.getAllByRole('spinbutton', { name: shotTexts.fromFrame })[1];
    await expect(moment).toHaveValue(75);
    await expect(panel.getAllByRole('spinbutton', { name: shotTexts.fromFrame })[0]).toHaveAttribute('readonly');
    // Смена позже конца плана не проходит проверку: сборка недоступна с причиной.
    await userEvent.clear(moment);
    await userEvent.type(moment, '900');
    await expect(panel.getByRole('button', { name: shotTexts.build })).toBeDisabled();
    await userEvent.clear(moment);
    await userEvent.type(moment, '60');
    await expect(panel.getByText(shotTexts.fromHint({ seconds: texts.productionSpeechPanel.seconds(2) }))).toBeInTheDocument();
    await expect(panel.getByText(shotTexts.dirty)).toBeInTheDocument();
    // Наезд может закончиться раньше плана: по умолчанию движение идёт весь план.
    await userEvent.click(panel.getByRole('button', { name: shotTexts.params }));
    await expect(panel.getByRole('spinbutton', { name: 'Конец движения камеры, доля плана' })).toHaveValue(1);
    // Сборка сохраняет черновик и запускает задание; предпросмотр появляется после его завершения.
    await userEvent.click(panel.getByRole('button', { name: shotTexts.build }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Сборок из опор: 1.'));
    // Переход к другому плану и обратно во время сборки: панель снова следит за идущим заданием.
    await userEvent.click(screen.getByText('M01', { selector: 'p' }));
    await shotHeading(context, 'M01');
    await userEvent.click(screen.getByText('M02', { selector: 'p' }));
    const reopened = within(await screen.findByTestId('static-shot-panel', {}, POLL_TIMEOUT));
    await waitFor(() => expect(reopened.getByRole('button', { name: shotTexts.build })).toBeDisabled());
    await expect(await reopened.findByText(shotTexts.fresh, {}, { timeout: 8000 })).toBeInTheDocument();
    panel = reopened;
    await expect(panel.queryByText(shotTexts.dirty)).not.toBeInTheDocument();
    // Правка после сборки делает предпросмотр устаревшим: принять его нельзя, пока он не собран заново.
    await userEvent.clear(panel.getAllByRole('spinbutton', { name: shotTexts.fromFrame })[1]);
    await userEvent.type(panel.getAllByRole('spinbutton', { name: shotTexts.fromFrame })[1], '50');
    await expect(panel.getByText(shotTexts.stale)).toBeInTheDocument();
    await expect(panel.getByRole('button', { name: shotTexts.accept })).toBeDisabled();
    await userEvent.click(panel.getByRole('button', { name: commonTexts.resetChanges }));
    await expect(panel.getAllByRole('spinbutton', { name: shotTexts.fromFrame })[1]).toHaveValue(60);
    // У плана уже есть принятое видео: приёмка просит подтвердить замену.
    await waitFor(() => expect(panel.getByRole('button', { name: shotTexts.accept })).toBeEnabled());
    await userEvent.click(panel.getByRole('button', { name: shotTexts.accept }));
    const dialog = within(await screen.findByRole('dialog', { name: shotTexts.replaceTitle }));
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 0.');
    await userEvent.click(dialog.getByRole('button', { name: shotTexts.replace }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Приёмок комплекта: 1.'));
    await expect(await screen.findByText(texts.acceptedKit.heading, {}, { timeout: 8000 })).toBeInTheDocument();
    await expect(context.canvasElement.ownerDocument.querySelectorAll('[data-plan-step]')).toHaveLength(0);
  }
};

export const StaticShotDissolvePan: Story = {
  tags: ['ci'],
  name: 'Сборка из опор: растворение всего кадра у состояния и панорама в параметрах',
  parameters: { songframe: options({ shots: staticShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    const shotTexts = texts.staticShot;
    const panel = within(await screen.findByTestId('static-shot-panel', {}, POLL_TIMEOUT));
    // Растворение есть только у состояний: базовая опора видна сразу.
    const fields = panel.getAllByRole('spinbutton', { name: shotTexts.dissolve });
    await expect(fields).toHaveLength(1);
    const dissolve = fields[0];
    await expect(dissolve).toHaveValue(0);
    await expect(panel.getByText(shotTexts.dissolveOff)).toBeInTheDocument();
    // Секунды переводятся в кадры проекта; растворение дальше конца плана не проходит проверку.
    await userEvent.clear(dissolve);
    await userEvent.type(dissolve, '100');
    await expect(panel.getByRole('button', { name: shotTexts.build })).toBeDisabled();
    await userEvent.clear(dissolve);
    await userEvent.type(dissolve, '1.5');
    await expect(panel.getByText(shotTexts.dissolveOn({ frames: 45 }))).toBeInTheDocument();
    await expect(panel.getByRole('button', { name: shotTexts.build })).toBeEnabled();
    // Панорама — параметры сборки: по умолчанию окно по центру опоры, движения нет.
    await userEvent.click(panel.getByRole('button', { name: shotTexts.params }));
    await expect(panel.getByRole('spinbutton', { name: 'Панорама: начало, доля' })).toHaveValue(0.5);
    await expect(panel.getByRole('spinbutton', { name: 'Панорама: конец, доля' })).toHaveValue(0.5);
    // Сохранённое растворение возвращается из рецепта после перехода к другому плану.
    await userEvent.click(panel.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(panel.queryByText(shotTexts.dirty)).not.toBeInTheDocument());
    await userEvent.click(screen.getByText('M01', { selector: 'p' }));
    await shotHeading(context, 'M01');
    await userEvent.click(screen.getByText('M02', { selector: 'p' }));
    const reopened = within(await screen.findByTestId('static-shot-panel', {}, POLL_TIMEOUT));
    await expect(reopened.getByRole('spinbutton', { name: shotTexts.dissolve })).toHaveValue(1.5);
    // Опора открывается крупно в общей галерее, как на шаге «Опоры».
    await userEvent.click(reopened.getByRole('button', { name: componentsTexts.gallery.openLarge({ label: `K02: ${shotTexts.state({ index: 2 })}` }) }));
    const gallery = within(await screen.findByRole('dialog'));
    await expect(gallery.getByText(new RegExp(shotTexts.galleryKind))).toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  }
};

/** Попытка без вопроса и кандидатов: следующую опору создают или ставят своим файлом. */
const noCandidates = () =>
  keyframePackage({
    keyframeNotes: [],
    pendingDecision: null,
    keyframes: keyframePackage().keyframes.map((frame) => (frame.approved ? frame : { ...frame, imagePath: null }))
  });
export const OwnFrameFile: Story = {
  tags: ['ci'],
  name: 'Свой файл опоры · сразу кандидат и отдельный вопрос об утверждении',
  parameters: { songframe: options({ shots: () => baseShots({ attention: null, packages: [noCandidates()] }) }) },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(steps.now({ text: steps.chooseFrame({ frame: 'K02' }) }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const frames = within(planStep(context, 'frames'));
    const generate = texts.productionFrameGenerationButton.prepareRequest({ frame: 'K02', title: testProviderInfo.title });
    await expect(await screen.findByRole('button', { name: generate })).toBeEnabled();
    const own = await frames.findAllByRole('button', { name: texts.frameActions.own });
    // Первая — замена утверждённой K01 своим файлом, за ней — неутверждённые K02–K04.
    await expect(own).toHaveLength(4);
    await userEvent.click(own[1]);
    // Файл применяется без окна сравнения: решение принимается вопросом у самой опоры.
    await expect(await screen.findByText('Утвердить опору K02?', {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Своих файлов опор: 1.');
    await expect(counts(context)).toHaveTextContent('Утверждено опор: M02:K01.');
    // Вопрос разрешает заменить кандидата K02, но ещё не позволяет подставить файл K03.
    await waitFor(() => expect(screen.getByRole('button', { name: texts.frameActions.other })).toBeEnabled(), POLL_TIMEOUT);
    await expect(frames.getAllByRole('button', { name: texts.frameActions.own })[1]).toBeDisabled();
    await expect(screen.getByRole('button', { name: approve('K02') })).toBeEnabled();
  }
};

/** Принятый M01 со сведениями участка: из него «Взять кадр» берёт кадр для опоры M02. */
function shotFrameShots(): ShotProduction[] {
  return baseShots({ attention: null, packages: [noCandidates()] }).map((shot) =>
    shot.id === 'M01'
      ? {
          ...shot,
          asset: {
            dir: '/mock/assets/shots/M01',
            video: '/mock/story-derived-source-150.mp4',
            original: STORY_VIDEO_PATH,
            edit: {
              fps: 30,
              frames: 102,
              duration: 3.4,
              sourceInterval: [0, 3.4],
              stillAt: null,
              speed: '1',
              speedParts: [],
              holdFirst: 0,
              holdLast: 0,
              note: ''
            }
          }
        }
      : shot
  );
}

export const TakeShotFrame: Story = {
  tags: ['ci'],
  name: 'Взять кадр · кадр принятого плана кандидатом опоры, по умолчанию последний кадр предшественника',
  parameters: { songframe: options({ shots: shotFrameShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    const shotFrame = texts.shotFrame;
    await expect(await screen.findByText(steps.now({ text: steps.chooseFrame({ frame: 'K02' }) }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const frames = within(planStep(context, 'frames'));
    // Первая — у утверждённой K01, за ней — у неутверждённых K02–K04.
    const take = await frames.findAllByRole('button', { name: shotFrame.open });
    await expect(take).toHaveLength(4);
    await userEvent.click(take[1]);
    const dialog = within(await screen.findByRole('dialog', { name: shotFrame.title({ id: 'K02' }) }));
    await expect(dialog.getByRole('combobox', { name: shotFrame.shot })).toHaveTextContent('M01 · Подъезд к даче');
    const number = dialog.getByRole('spinbutton', { name: shotFrame.frame });
    const save = () => dialog.getByRole('button', { name: commonTexts.save });
    await expect(number).toHaveValue(101);
    await expectImplicitCloseBlocked(screen.getByRole('dialog'));
    await userEvent.clear(number);
    await expect(save()).toBeDisabled();
    // Быстрая кнопка восстанавливает поле, даже если его прежняя модель уже хранила последний кадр.
    await userEvent.click(dialog.getByRole('button', { name: shotFrame.last }));
    await waitFor(() => expect(number).toHaveValue(101));
    await expect(save()).toBeEnabled();
    await userEvent.clear(number);
    await userEvent.type(number, '1.5');
    await expect(number).toHaveAttribute('aria-invalid', 'true');
    await expect(dialog.getByText(new RegExp(shotFrame.frameInteger))).toBeVisible();
    await expect(save()).toBeDisabled();
    await expect(counts(context)).toHaveTextContent('Взятых кадров: нет.');
    await userEvent.click(dialog.getByRole('button', { name: shotFrame.first }));
    await expect(number).toHaveValue(0);
    await userEvent.click(save());
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument(), POLL_TIMEOUT);
    await waitFor(() => expect(counts(context)).toHaveTextContent('Взятых кадров: M01:0.'), POLL_TIMEOUT);
    await expect(counts(context)).toHaveTextContent('Своих файлов опор: 1.');
    await expect(await screen.findByText('Утвердить опору K02?', {}, POLL_TIMEOUT)).toBeInTheDocument();
  }
};

const modelError = 'Модель test-text не принимает входные картинки для опоры. В «Генерации изображений» выберите другую модель или «Автоматически по задаче».';

export const FrameModelRefusal: Story = {
  tags: ['ci'],
  name: 'Модель опоры · отказ при подготовке с утверждённой K01',
  parameters: { songframe: options({ shots: () => baseShots({ attention: null, packages: [noCandidates()] }), frameRequestError: modelError }) },
  play: async (context) => {
    const screen = screenOf(context);
    const prepare = await screen.findByRole(
      'button',
      { name: texts.productionFrameGenerationButton.prepareRequest({ frame: 'K02', title: testProviderInfo.title }) },
      POLL_TIMEOUT
    );
    const frames = within(planStep(context, 'frames'));
    await userEvent.click(prepare);
    await expect((await screen.findAllByText(modelError))[0]).toBeVisible();
    await expect(prepare).toBeEnabled();
    await expect(frames.getAllByRole('button', { name: texts.frameActions.own })[1]).toBeEnabled();
    await expect(counts(context)).toHaveTextContent('Утверждено опор: M02:K01.');
    await expect(counts(context)).toHaveTextContent('Созданий опор: 0.');
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  }
};

export const FrameInstruction: Story = {
  tags: ['ci'],
  name: 'Указание к опоре · необязательно, сохраняется замечанием перед созданием',
  parameters: { songframe: options({ shots: () => baseShots({ attention: null, packages: [noCandidates()] }) }) },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(steps.now({ text: steps.chooseFrame({ frame: 'K02' }) }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const frames = within(planStep(context, 'frames'));
    await userEvent.click(await frames.findByRole('button', { name: texts.frameActions.instructionOpen }));
    await userEvent.type(await frames.findByRole('textbox', { name: texts.frameActions.instruction }), 'Иван смотрит в камеру');
    await userEvent.click(
      screen.getByRole('button', { name: texts.productionFrameGenerationButton.prepareRequest({ frame: 'K02', title: testProviderInfo.title }) })
    );
    await waitFor(() => expect(counts(context)).toHaveTextContent('Указаний к опорам: K02/frame: Иван смотрит в камеру. Созданий опор: 1.'), POLL_TIMEOUT);
  }
};

export const LastFrameInstruction: Story = {
  tags: ['ci'],
  name: 'Указание к последней опоре · только к ней, отметка «и следующие» недоступна',
  parameters: {
    songframe: options({
      shots: () =>
        baseShots({
          attention: null,
          packages: [
            keyframePackage({
              keyframeNotes: [],
              pendingDecision: null,
              keyframes: keyframePackage().keyframes.map((frame) => (frame.role === 'last' ? { ...frame, imagePath: null } : { ...frame, approved: true }))
            })
          ]
        })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(steps.now({ text: steps.chooseFrame({ frame: 'K04' }) }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const frames = within(planStep(context, 'frames'));
    await userEvent.click(await frames.findByRole('button', { name: texts.frameActions.instructionOpen }));
    const scope = await frames.findByRole('checkbox', { name: texts.keyframeNoteScopeField.following });
    await expect(scope).not.toBeChecked();
    await expect(scope).toBeDisabled();
    await expect(frames.getByText(texts.keyframeNoteScopeField.lastHint)).toBeInTheDocument();
  }
};

export const CompositionSnapshot: Story = {
  tags: ['ci'],
  name: 'Схема композиции · снимок вида из камеры в шаге опор, выключатель попытки',
  parameters: {
    songframe: options({
      shots: () => baseShots({ attention: null, packages: [noCandidates()] }),
      composition: true,
      workflowView: () => ({ imageProvider: 'codex' })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const composition = productionTexts.composition;
    await expect(await screen.findByText(steps.now({ text: steps.chooseFrame({ frame: 'K02' }) }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const frames = within(planStep(context, 'frames'));
    const toggle = await frames.findByRole('switch', { name: composition.label }, POLL_TIMEOUT);
    await expect(toggle).toBeChecked();
    await expect(frames.getByText(composition.ready)).toBeVisible();
    // Миниатюра снимка открывает общий просмотр изображений.
    await userEvent.click(frames.getByRole('button', { name: componentsTexts.gallery.openLarge({ label: composition.phases.start }) }));
    await expect(await screen.findByRole('dialog')).toBeVisible();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await userEvent.click(toggle);
    await waitFor(() => expect(counts(context)).toHaveTextContent('Схема композиции: выкл.'), POLL_TIMEOUT);
    await expect(await frames.findByText(composition.off)).toBeVisible();
    await expect(frames.queryByRole('button', { name: componentsTexts.gallery.openLarge({ label: composition.phases.start }) })).not.toBeInTheDocument();
  }
};

export const CompositionDrawn: Story = {
  tags: ['ci'],
  name: 'Схема композиции · снимка ещё нет: интерфейс рисует и сохраняет его сам',
  parameters: {
    songframe: options({
      shots: () => baseShots({ attention: null, packages: [noCandidates()] }),
      composition: 'missing',
      workflowView: () => ({ imageProvider: 'codex' })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(steps.now({ text: steps.chooseFrame({ frame: 'K02' }) }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Снимок рисуется WebGL на отдельном холсте и уходит PNG; после сохранения вид отдаёт готовую миниатюру.
    await waitFor(() => expect(counts(context)).toHaveTextContent('Снимков: 1.'), POLL_TIMEOUT);
    const frames = within(planStep(context, 'frames'));
    await expect(await frames.findByText(productionTexts.composition.ready, {}, POLL_TIMEOUT)).toBeVisible();
  }
};

export const CompositionUsed: Story = {
  tags: ['ci'],
  name: 'Схема композиции · опоры приняты: снимок в пройденном шаге без выключателя',
  parameters: {
    songframe: options({
      shots: () =>
        baseShots({
          attention: null,
          packages: [
            {
              ...noCandidates(),
              keyframes: keyframePackage().keyframes.map((frame) => ({
                ...frame,
                imagePath: frame.imagePath ?? `${STORY_IMAGE_PATH}?frame=${frame.id}`,
                approved: true
              }))
            }
          ]
        }),
      composition: true,
      workflowView: () => ({ imageProvider: 'codex' })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const composition = productionTexts.composition;
    await waitFor(() => expect(planStep(context, 'prompt')).not.toBeNull(), POLL_TIMEOUT);
    // Пройденный шаг опор свёрнут: раскрывается щелчком по заголовку.
    await userEvent.click(within(planStep(context, 'frames')).getAllByRole('button')[0]);
    const frames = within(planStep(context, 'frames'));
    await expect(await frames.findByText(composition.usedHint, {}, POLL_TIMEOUT)).toBeVisible();
    await expect(frames.queryByRole('switch', { name: composition.label })).not.toBeInTheDocument();
    await userEvent.click(frames.getByRole('button', { name: componentsTexts.gallery.openLarge({ label: composition.phases.start }) }));
    await expect(await screen.findByRole('dialog')).toBeVisible();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    // Опору сравнивают наложением с другой опорой попытки или со снимком схемы композиции.
    await userEvent.click(frames.getAllByRole('button', { name: new RegExp(`^${componentsTexts.gallery.openLarge({ label: 'K01' })}`) })[0]);
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('combobox', { name: componentsTexts.gallery.compareWith }));
    const listbox = within(await screen.findByRole('listbox'));
    await expect(listbox.getByRole('option', { name: composition.compareLabel({ phase: composition.phases.start }) })).toBeInTheDocument();
    await expect(listbox.getByRole('option', { name: /^K02/ })).toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  }
};

/** Опора возвращена на доработку: подсказка советует создать её заново и уходит, пока опора создаётся. */
const returnedFrame = () => ({
  ...noCandidates(),
  stageLabel: 'Опора возвращена',
  decision: { stage: 'keyframes_review', verdict: 'revise', note: 'Камера ниже, ворота целиком в кадре.' }
});
export const FrameRevisionDuringJob: Story = {
  tags: ['ci'],
  name: 'Возвращённая опора · подсказка скрыта, пока опора создаётся заново',
  parameters: {
    songframe: options({
      shots: () => baseShots({ attention: null, packages: [returnedFrame()] }),
      frameJob: true,
      // Опоры создаёт агент: задание видно в виде попытки, пока оно идёт. Без задания доработка описания доступна.
      workflowView: () => ({ imageProvider: 'codex', canRevise: true })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const notice = texts.packageRevisionNotice;
    await expect(await screen.findByText(notice.frameTitle, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(screen.getByText('Камера ниже, ворота целиком в кадре.')).toBeInTheDocument();
    // Кнопка подсказки называет то, что она открывает: доработку описания. Она появляется, когда вид процесса
    // загружен и доработка доступна, поэтому ждём её, а не только текст подсказки.
    await expect(await screen.findByRole('button', { name: notice.openPreparation }, POLL_TIMEOUT)).toBeEnabled();
    const codex = mediaProviderInfo('codex', 'image')?.title ?? '';
    await userEvent.click(await screen.findByRole('button', { name: texts.productionFrameGenerationButton.create({ frame: 'K02', title: codex }) }));
    const confirmation = within(
      await screen.findByRole('dialog', { name: texts.productionFrameGenerationButton.confirmTitle({ frame: 'K02', title: codex }) })
    );
    await expect(confirmation.getByText(texts.productionFrameGenerationButton.confirmDescription({ frame: 'K02', title: codex }))).toBeVisible();
    await userEvent.click(confirmation.getByRole('button', { name: texts.productionFrameGenerationButton.confirm({ frame: 'K02' }) }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Созданий опор: 1.'), POLL_TIMEOUT);
    // Опора уже создаётся: совет создать её заново и переход к доработке не показываются.
    await waitFor(() => expect(screen.queryByText(notice.frameTitle)).not.toBeInTheDocument(), POLL_TIMEOUT);
    await expect(screen.queryByRole('button', { name: notice.openPreparation })).not.toBeInTheDocument();
  }
};

export const FrameSourceChanged: Story = {
  tags: ['ci'],
  name: 'Стык изменён · одна причина для создания и импорта опоры',
  parameters: {
    songframe: options({
      shots: () => baseShots({ attention: null, packages: [{ ...noCandidates(), problems: [PANEL_ORIGIN_PROBLEM, 'Не удалось прочитать замечания.'] }] }),
      workflowView: () => ({
        imageProvider: 'codex',
        canGenerateFrames: false,
        reasons: { prepare: null, continue: PANEL_ORIGIN_PROBLEM, frames: PANEL_ORIGIN_PROBLEM },
        problems: [PANEL_ORIGIN_PROBLEM, 'Уточните настройки видео.']
      })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(steps.now({ text: steps.framesBlocked }), {}, POLL_TIMEOUT)).toBeVisible();
    const frames = within(planStep(context, 'frames'));
    await expect(screen.getAllByText(/Принятое видео источника кадра/)).toHaveLength(1);
    await expect(frames.getByText(PANEL_ORIGIN_PROBLEM)).toBeVisible();
    await expect(screen.getByText('Не удалось прочитать замечания.')).toBeVisible();
    await expect(frames.getByText('Уточните настройки видео.')).toBeVisible();
    await expect(
      frames.getByRole('button', { name: texts.productionFrameGenerationButton.create({ frame: 'K02', title: mediaProviderInfo('codex', 'image')!.title }) })
    ).toBeDisabled();
    await expect(frames.getAllByRole('button', { name: texts.frameActions.own })[1]).toBeDisabled();
  }
};

/** В попытке все опоры, кроме одной, уже утверждены. */
function limitShots(count: number, next: string): ShotProduction[] {
  const pkg = noCandidates();
  pkg.keyframes = Array.from({ length: count }, (_, index) => {
    const id = `K0${index + 1}`;
    return {
      id,
      role: index === 0 ? 'first' : index === count - 1 ? 'last' : 'middle',
      time_seconds: index,
      approved: id !== next,
      imagePath: id === next ? null : `${STORY_IMAGE_PATH}?frame=${id}`
    };
  });
  return baseShots({ attention: null, packages: [pkg] });
}

const overLimit =
  'Для опоры K02 нужно 6 обязательных картинок (утверждённые опоры — 5, схема композиции — 1), а генератор изображений Codex принимает не больше 5. Отключите схему композиции или загрузите опору кнопкой «Свой файл».';
export const FrameMandatoryLimit: Story = {
  tags: ['ci'],
  name: 'Обязательные картинки сверх лимита · свой файл доступен',
  parameters: {
    songframe: options({
      shots: () => limitShots(6, 'K02'),
      composition: true,
      compositionLimit: overLimit,
      workflowView: () => ({ imageProvider: 'codex' })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(overLimit, {}, POLL_TIMEOUT)).toBeVisible();
    await expect(screen.getByText(steps.now({ text: steps.importFrame({ frame: 'K02' }) }))).toBeVisible();
    const frames = within(planStep(context, 'frames'));
    const button = () =>
      frames.getByRole('button', { name: texts.productionFrameGenerationButton.create({ frame: 'K02', title: mediaProviderInfo('codex', 'image')!.title }) });
    await expect(button()).toBeDisabled();
    const toggle = frames.getByRole('switch', { name: texts.composition.label });
    await userEvent.click(toggle);
    await waitFor(() => expect(button()).toBeEnabled(), POLL_TIMEOUT);
    await expect(screen.getByText(steps.now({ text: steps.chooseFrame({ frame: 'K02' }) }))).toBeVisible();
    await expect(screen.queryByText(overLimit)).not.toBeInTheDocument();
    await userEvent.click(toggle);
    await waitFor(() => expect(button()).toBeDisabled(), POLL_TIMEOUT);
    const file = frames.getAllByRole('button', { name: texts.frameActions.own })[1];
    file.focus();
    await expect(file).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    await expect(await screen.findByText('Утвердить опору K02?', {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Созданий опор: 0.');
    await expect(screen.queryByText(overLimit)).not.toBeInTheDocument();
  }
};

// Два ответа Go для одной карточки. После отключения схемы всё ещё нужны шесть опор.
const withScheme =
  'Для опоры K07 нужно 7 обязательных картинок (утверждённые опоры — 6, схема композиции — 1), а генератор изображений Codex принимает не больше 5. Загрузите опору кнопкой «Свой файл».';
const withoutScheme =
  'Для опоры K07 нужно 6 обязательных картинок (утверждённые опоры — 6), а генератор изображений Codex принимает не больше 5. Загрузите опору кнопкой «Свой файл».';
export const FrameMandatoryImport: Story = {
  tags: ['ci'],
  name: 'Шесть утверждённых опор · для K07 нужен свой файл даже без схемы',
  parameters: {
    songframe: options({
      shots: () => limitShots(7, 'K07'),
      composition: true,
      compositionLimit: withScheme,
      frameLimit: withoutScheme,
      workflowView: () => ({ imageProvider: 'codex' })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(withScheme, {}, POLL_TIMEOUT)).toBeVisible();
    const frames = within(planStep(context, 'frames'));
    const create = texts.productionFrameGenerationButton.create({ frame: 'K07', title: mediaProviderInfo('codex', 'image')?.title ?? '' });
    const now = steps.now({ text: steps.importFrame({ frame: 'K07' }) });
    await expect(frames.getByRole('button', { name: create })).toBeDisabled();
    await expect(screen.getByText(now)).toBeVisible();
    await userEvent.click(frames.getByRole('switch', { name: texts.composition.label }));
    await expect(await frames.findByText(withoutScheme, {}, POLL_TIMEOUT)).toBeVisible();
    await expect(screen.queryByText(withScheme)).not.toBeInTheDocument();
    await expect(frames.getByRole('button', { name: create })).toBeDisabled();
    await expect(screen.getByText(now)).toBeVisible();
    // У первых шести кнопок другое назначение — замена уже утверждённой опоры.
    const file = frames.getAllByRole('button', { name: texts.frameActions.own })[6];
    await expect(file).toBeEnabled();
    file.focus();
    await userEvent.keyboard('{Enter}');
    await expect(await screen.findByRole('button', { name: approve('K07') }, POLL_TIMEOUT)).toBeEnabled();
    await expect(screen.getByText('Утвердить опору K07?')).toBeVisible();
    await expect(screen.queryByText(withoutScheme)).not.toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Своих файлов опор: 1.');
    await expect(counts(context)).toHaveTextContent('Созданий опор: 0.');
  }
};

export const FrameReferencesLimit: Story = {
  tags: ['ci'],
  name: 'Опоры · карточка следующей опоры называет референсы сверх предела генератора',
  parameters: {
    songframe: options({
      shots: () => baseShots({ attention: null, packages: [returnedFrame()] }),
      workflowView: () => ({
        imageProvider: 'codex',
        frameReferences: {
          frame: 'K02',
          limit: 5,
          mandatory: 3,
          total: 3,
          dropped: [{ path: 'source/heroes/hero-back.png', name: 'Герой — hero-back.png' }]
        }
      })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    // Шаг «Опоры» появляется после загрузки вида: сначала ждём предупреждение, затем берём его шаг.
    const alert = await screen.findByTestId('frame-references-limit', {}, POLL_TIMEOUT);
    const frames = within(planStep(context, 'frames'));
    await expect(frames.getByTestId('frame-references-limit')).toBe(alert);
    await expect(alert).toHaveTextContent(texts.inputLimits.referencesTitle({ frame: 'K02', kept: 2, total: 3 }));
    await expect(alert).toHaveTextContent('Герой — hero-back.png');
    await expect(alert).toHaveTextContent(mediaProviderInfo('codex', 'image')?.title ?? '');
    // Создать опору по-прежнему можно: предупреждение не блокирует, а объясняет вход генератора.
    const codex = mediaProviderInfo('codex', 'image')?.title ?? '';
    await expect(await frames.findByRole('button', { name: texts.productionFrameGenerationButton.create({ frame: 'K02', title: codex }) })).toBeEnabled();
  }
};

export const GenerationStep: Story = {
  tags: ['ci'],
  name: 'Шаг генерации · ожидание сервиса, пройденный запрос читается',
  parameters: {
    songframe: options({
      receiving: true,
      shots: () => {
        const pkg = receivingPackage('running');
        Object.assign(pkg.request!, { quotedCredits: 10, priceInfo: 'По таблице от 29.11.2026.' });
        return baseShots({ stageLabel: 'Получение результата', attention: null, packages: [pkg] });
      }
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(steps.now({ text: steps.waitService }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const generation = within(planStep(context, 'generation'));
    await expect(generation.getByRole('progressbar', { name: steps.titles.generation })).toBeInTheDocument();
    await expect(generation.getByText(steps.generationWait)).toBeInTheDocument();
    await expect(generation.queryByRole('button', { name: texts.packageResume.resume })).not.toBeInTheDocument();
    // Запрос уже отправлен: шаг свёрнут в итог, а открытый только показывает материалы.
    const request = within(planStep(context, 'request'));
    const charge = 'Оценка 10 кредитов · Списано 12 кредитов · На 2 кредита больше';
    await expect(request.getByText(steps.requestSummary({ charge }))).toBeInTheDocument();
    await userEvent.click(request.getByRole('button', { name: new RegExp(steps.titles.request) }));
    await expect(await request.findByText('Камера плавно приближается к старым воротам.')).toBeInTheDocument();
    await waitFor(() => expect(request.getByText(charge, { exact: false })).toBeVisible());
    await waitFor(() => expect(request.getByText('По таблице от 29.11.2026.')).toBeVisible());
    await expect(within(planStep(context, 'result')).getByText(steps.after.result)).toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  }
};

/** Опоры и видеопромпт утверждены, запроса ещё нет: следующий шаг собирает приложение без агента. */
function requestReadyShots(): ShotProduction[] {
  const source = preparedPackage();
  const ready = {
    ...source,
    stage: 'prompt_review',
    stageLabel: 'Видеопромпт утверждён',
    request: null,
    pendingDecision: null,
    decision: { stage: 'prompt_review', verdict: 'approve' },
    keyframes: source.keyframes.map((frame) => ({ ...frame, approved: true })),
    prompt: source.prompt ? { ...source.prompt, approved: true } : null
  };
  return baseShots({ stageLabel: ready.stageLabel, attention: null, packages: [ready] });
}

/** Кнопка без знака агента: ни значка выбранного агента, ни общего значка робота. */
async function expectNoAgentIcon(button: HTMLElement): Promise<void> {
  await expect(button.querySelector('img, [data-testid="SmartToyOutlinedIcon"]')).toBeNull();
}

const videoModelError =
  'У провайдера «Тестовый сервис» нет подходящей модели для этого плана. test-video-fast, test-video-short — Модель не примет опоры плана (4): у неё нет входа «Промежуточный кадр». test-video-pro — Модель не даёт разрешение проекта 1080p: доступно 720p.';

export const VideoModelRefusal: Story = {
  tags: ['ci'],
  name: 'Запрос видео · ни одна модель не принимает опоры и разрешение вместе',
  parameters: { songframe: options({ shots: requestReadyShots, videoRequestError: videoModelError }) },
  play: async (context) => {
    const screen = screenOf(context);
    const prepare = await screen.findByRole('button', { name: texts.productionWorkflowPanel.prepareRequest }, POLL_TIMEOUT);
    await userEvent.click(prepare);
    await expect((await screen.findAllByText(videoModelError))[0]).toBeVisible();
    await expect(prepare).toBeEnabled();
    await expect(counts(context)).toHaveTextContent('Утверждено опор: M02:K01, M02:K02, M02:K03, M02:K04.');
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  }
};

export const ResumePreparedRequest: Story = {
  tags: ['ci'],
  name: 'Запрос видео · уход с плана, возврат через «Ждут вашего действия» и отмена оплаты',
  parameters: { songframe: options({ shots: requestReadyShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    await userEvent.click(await screen.findByRole('button', { name: texts.productionWorkflowPanel.prepareRequest }, POLL_TIMEOUT));
    await screen.findByRole('button', { name: texts.verdictLabels.send }, POLL_TIMEOUT);
    await userEvent.click(screen.getByRole('button', { name: /M04/ }));
    await shotHeading(context, 'M04');
    await userEvent.click(screen.getByRole('combobox', { name: new RegExp(texts.productionToolbar.show) }));
    await userEvent.click(await screen.findByRole('option', { name: new RegExp(texts.filterLabels.attention) }));
    await shotHeading(context, 'M02');
    const request = within(planStep(context, 'request'));
    await expect(await request.findByText('test-video-fast')).toBeVisible();
    await userEvent.click(request.getByRole('button', { name: texts.verdictLabels.send }));
    const payment = within(await screen.findByRole('dialog', { name: texts.sendRequestDialog.title }));
    await waitFor(() => expect(payment.getByRole('button', { name: texts.sendRequestDialog.confirm })).toBeEnabled());
    await userEvent.click(payment.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(request.getByRole('button', { name: texts.requestChangeDialog.open })).toBeEnabled();
    await expect(counts(context)).toHaveTextContent('Запросов приложения: test-video-fast.');
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  }
};

export const RequestByApp: Story = {
  tags: ['ci'],
  name: 'Запрос без агента · подготовка приложением и «Изменить» модель и параметры',
  parameters: { songframe: options({ shots: requestReadyShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    const panel = texts.productionWorkflowPanel;
    const change = texts.requestChangeDialog;
    await expect(await screen.findByText(steps.now({ text: steps.prepareRequest }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const step = within(planStep(context, 'request'));
    const prepare = await step.findByRole('button', { name: panel.prepareRequest });
    await expectNoAgentIcon(prepare);
    await userEvent.click(prepare);
    await expect(await screen.findByText(steps.now({ text: steps.sendRequest }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    await waitFor(() => expect(counts(context)).toHaveTextContent('Запросов приложения: test-video-fast.'), POLL_TIMEOUT);
    // На вопросе «Отправить» доработка — «Изменить» без агента, поля замечания нет.
    await expect(step.queryByRole('button', { name: panel.reviseNow })).not.toBeInTheDocument();
    const open = await step.findByRole('button', { name: change.open });
    await expectNoAgentIcon(open);
    await userEvent.click(open);
    const dialog = within(await screen.findByRole('dialog', { name: change.title({ shot: 'M02' }) }));
    const model = await dialog.findByRole('combobox', { name: change.model });
    await expect(model).toHaveTextContent('test-video-fast');
    await expect(dialog.getByText(change.noParameters)).toBeInTheDocument();
    // Без изменений собирать запрос заново незачем.
    await expect(dialog.getByRole('button', { name: change.confirm })).toBeDisabled();
    await userEvent.click(model);
    // Модель, которая план не примет, выключена с причиной.
    await expect(await screen.findByRole('option', { name: /test-video-short/ })).toHaveAttribute('aria-disabled', 'true');
    await userEvent.click(await screen.findByRole('option', { name: 'test-video-pro' }));
    const audio = await dialog.findByRole('combobox', { name: 'enable_audio' });
    await expect(audio).toHaveTextContent(change.no);
    await userEvent.click(audio);
    await userEvent.click(await screen.findByRole('option', { name: change.yes }));
    const prepareRequest = window.api.productionWorkflow.prepareRequest;
    const pending = deferred<void>();
    spyOn(window.api.productionWorkflow, 'prepareRequest').mockImplementationOnce(async (...args) => {
      await pending.promise;
      return prepareRequest(...args);
    });
    try {
      await userEvent.click(dialog.getByRole('button', { name: change.confirm }));
      await expect(await dialog.findByRole('progressbar', { name: change.rebuilding })).toBeVisible();
      await expect(dialog.getByRole('button', { name: commonTexts.cancel })).toBeDisabled();
    } finally {
      pending.resolve();
    }
    await waitFor(() => expect(screen.queryByRole('dialog', { name: change.title({ shot: 'M02' }) })).not.toBeInTheDocument(), POLL_TIMEOUT);
    await waitFor(() => expect(counts(context)).toHaveTextContent('Запросов приложения: test-video-fast, test-video-pro enable_audio=true.'), POLL_TIMEOUT);
    await expect(await screen.findByText(texts.useProductionWorkflow.requestChanged)).toBeInTheDocument();
    // Повторное открытие показывает уже изменённый запрос.
    await userEvent.click(await step.findByRole('button', { name: change.open }));
    const reopened = within(await screen.findByRole('dialog', { name: change.title({ shot: 'M02' }) }));
    await expect(await reopened.findByRole('combobox', { name: change.model })).toHaveTextContent('test-video-pro');
    await expect(reopened.getByRole('combobox', { name: 'enable_audio' })).toHaveTextContent(change.yes);
    await userEvent.click(reopened.getByRole('button', { name: commonTexts.cancel }));
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  }
};

/** Неотправленный запрос видео: в 1080p шаг «Запрос» советует пробу в меньшем разрешении, в 720p совета нет. */
function probeShots(resolution: string): ShotProduction[] {
  const source = preparedPackage();
  const pkg = { ...source, request: { ...source.request!, parameters: { duration: 5, resolution } } };
  return baseShots({ stageLabel: 'Запрос подготовлен', attention: null, packages: [pkg] });
}

export const RequestProbeAdvice: Story = {
  tags: ['ci'],
  name: 'Запрос · совет о пробе перед финальной генерацией',
  parameters: { songframe: options({ shots: () => probeShots('1080p') }) },
  play: async (context) => {
    await waitFor(() => expect(planStep(context, 'request')).not.toBeNull(), POLL_TIMEOUT);
    const step = within(planStep(context, 'request'));
    await expect(await step.findByText(texts.packageRequest.probeTitle, {}, POLL_TIMEOUT)).toBeVisible();
    await expect(step.getByText(texts.packageRequest.probeTitle).closest('[role="alert"]')).not.toHaveTextContent(/720p|дешевле/);
    await expect(step.getByText(texts.packageRequest.probeAdvice)).toBeVisible();
    await expect(step.getByRole('button', { name: texts.requestChangeDialog.open })).toBeEnabled();
  }
};

export const ChooseDraft: Story = {
  tags: ['ci'],
  name: 'Черновик 480p · выбор модели для одной попытки и проверка цены',
  parameters: { songframe: options({ shots: () => probeShots('1080p') }) },
  play: async (context) => {
    const screen = screenOf(context);
    const change = texts.requestChangeDialog;
    const draft = texts.videoDraft;
    await userEvent.click(await screen.findByRole('button', { name: change.open }, POLL_TIMEOUT));
    const form = within(await screen.findByRole('dialog', { name: change.title({ shot: 'M02' }) }));
    await userEvent.click(await form.findByRole('combobox', { name: change.model }));
    await userEvent.click(await screen.findByRole('option', { name: /test-video-draft/ }));
    await expect(form.getByRole('radio', { name: draft.direct })).toBeChecked();
    await userEvent.click(form.getByRole('radio', { name: draft.draft }));
    await waitFor(() => expect(form.getByText(draft.draftHint)).toBeVisible());
    await userEvent.click(form.getByRole('button', { name: change.confirm }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument(), POLL_TIMEOUT);
    const request = within(planStep(context, 'request'));
    await expect(await request.findByText('480p')).toBeVisible();
    await expect(request.getByText('test-video-draft')).toBeVisible();
    await userEvent.click(request.getByRole('button', { name: texts.verdictLabels.send }));
    const payment = within(await screen.findByRole('dialog', { name: texts.sendRequestDialog.title }));
    await waitFor(() => expect(payment.getByText(draft.draftHint)).toBeVisible());
    await waitFor(() => expect(payment.getByRole('button', { name: texts.sendRequestDialog.confirm })).toBeEnabled());
    await userEvent.click(payment.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(request.getByText('480p')).toBeVisible();
  }
};

export const RequestProbeResolution: Story = {
  tags: ['ci'],
  name: 'Запрос · в 720p совета пробы нет',
  parameters: { songframe: options({ shots: () => probeShots('720p') }) },
  play: async (context) => {
    await waitFor(() => expect(planStep(context, 'request')).not.toBeNull(), POLL_TIMEOUT);
    const step = within(planStep(context, 'request'));
    await expect(await step.findByText('720p', {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(step.queryByText(texts.packageRequest.probeTitle)).not.toBeInTheDocument();
  }
};

/** Речевой план у провайдера без липсинка: опора и промпт утверждены, срез речи готов, пакет ещё не собран. */
function manualShots(): ShotProduction[] {
  const source = preparedPackage();
  const ready = {
    ...source,
    stage: 'prompt_review',
    stageLabel: 'Видеопромпт утверждён',
    request: null,
    pendingDecision: null,
    decision: { stage: 'prompt_review', verdict: 'approve' },
    keyframes: source.keyframes.filter((frame) => frame.role === 'first').map((frame) => ({ ...frame, approved: true })),
    prompt: source.prompt ? { ...source.prompt, approved: true } : null,
    speech: { path: `${source.dir}/audio/speech.wav`, recipe: `${source.dir}/audio/audio-recipe.json`, start: 12, end: 17, lines: [] }
  };
  return baseShots({ lipsync: true, stageLabel: ready.stageLabel, attention: null, packages: [ready] });
}

export const ManualGeneration: Story = {
  tags: ['ci'],
  name: 'Ручная генерация · сборка пакета, загрузка видео и вопрос о результате',
  parameters: { songframe: options({ manual: true, shots: manualShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    const manual = texts.manualGeneration;
    await expect(await screen.findByText(steps.now({ text: steps.buildManual }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Вместо запроса и генерации — один шаг ручной генерации; платной отправки нет.
    await expect(planStep(context, 'generation')).toBeNull();
    // Свёрнутый шаг «Речь» называет границы готового среза.
    await expect(
      within(planStep(context, 'speech')).getByText(
        steps.speechSummary({ start: formatClock(12), end: formatClock(17), seconds: texts.productionSpeechPanel.seconds(5) })
      )
    ).toBeInTheDocument();
    const step = within(planStep(context, 'request'));
    await expect(step.getByText(steps.titles.manual)).toBeInTheDocument();
    await userEvent.click(await step.findByRole('button', { name: manual.build }));
    await expect(await step.findByText(manual.built, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(step.getByRole('link', { name: 'https://example.test/avatar' })).toBeInTheDocument();
    await expect(await screen.findByText(steps.now({ text: steps.uploadManual }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    await userEvent.click(step.getByRole('button', { name: new RegExp(manual.zone) }));
    await step.findByText(manual.chosen({ name: STORY_VIDEO_PATH.split('/').pop()! }));
    await userEvent.type(step.getByRole('textbox', { name: new RegExp(manual.source) }), 'Тестовый сервис на сайте');
    await userEvent.type(step.getByRole('spinbutton', { name: manual.cost }), '75');
    await userEvent.click(step.getByRole('button', { name: manual.upload }));
    // После загрузки сразу открывается приёмка; отмена оставляет вопрос о результате открытым.
    const offer = await screen.findByRole('dialog', { name: texts.acceptResultDialog.title({ shot: 'M02' }) }, POLL_TIMEOUT);
    await userEvent.click(within(offer).getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    // Сведения о видео остаются у результата, «Принять» — сразу под ним.
    await expect(await screen.findByText(steps.now({ text: steps.reviewResult }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(await within(planStep(context, 'result')).findByText(/Источник: Тестовый сервис на сайте · Стоимость: 75 кредитов/)).toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
    await expect(counts(context)).toHaveTextContent('Пакетов ручной генерации: 1. Загрузок видео: 1.');
  }
};

// Другая попытка плана с оплаченной генерацией: окно приёмки называет её и цену до нажатия.
const paidSiblingShots = () => {
  const accepted = receivedPackage('video');
  const relative = 'plan/batches/M02-video-attempt-02';
  const dir = accepted.dir.replace(accepted.relative, relative);
  const sibling = {
    ...accepted,
    dir,
    relative,
    resultToken: 'f'.repeat(64),
    request: {
      ...accepted.request!,
      dir: `${dir}/requests/video-01`,
      generationId: 'demo-video-02',
      creditsConsumed: 40,
      downloads: [`${dir}/requests/video-01/original.mp4`]
    }
  };
  return baseShots({ stageLabel: 'Результат получен', attention: null, packages: [sibling, accepted] }).filter((shot) => ['M01', 'M02'].includes(shot.id));
};
export const AcceptNamesPaidSibling: Story = {
  tags: ['ci'],
  name: 'Приёмка видео · другая оплаченная попытка названа с ценой',
  parameters: { songframe: options({ shots: paidSiblingShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    await userEvent.click(await screen.findByRole('button', { name: texts.verdictLabels.accept }, POLL_TIMEOUT));
    const dialog = within(await screen.findByRole('dialog', { name: texts.acceptResultDialog.title({ shot: 'M02' }) }));
    const warning = await dialog.findByTestId('accept-cleanup');
    await expect(warning).toHaveTextContent(texts.acceptResultDialog.cleanupHeading);
    await expect(warning).toHaveTextContent(/Попытка 2: оригинал генерации — 40 кредитов/);
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  }
};

export const StaticPaidCleanup: Story = {
  tags: ['ci'],
  name: 'Сборка из опор · удаление оплаченной попытки при первой приёмке',
  parameters: {
    songframe: options({
      shots: () => {
        const shots = staticShots();
        const shot = shots.find((item) => item.id === 'M02')!;
        shot.asset = null;
        shot.packages.unshift(paidSiblingShots().find((item) => item.id === 'M02')!.packages[0]);
        return shots;
      }
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const t = texts.staticShot;
    const panel = within(await screen.findByTestId('static-shot-panel', {}, POLL_TIMEOUT));
    await userEvent.click(await panel.findByRole('button', { name: t.build }));
    await userEvent.click(await panel.findByRole('button', { name: t.accept }, { timeout: 8000 }));
    const dialog = async () => within(await screen.findByRole('dialog', { name: t.confirmAcceptance({ shot: 'M02' }) }));
    const ask = await dialog();
    await expect(ask.getByTestId('accept-cleanup')).toHaveTextContent(/Попытка 2: оригинал генерации — 40 кредитов/);
    await userEvent.click(ask.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 0.');
    await userEvent.click(panel.getByRole('button', { name: t.accept }));
    await userEvent.click((await dialog()).getByRole('button', { name: t.accept }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Приёмок комплекта: 1.'));
    await expect(await screen.findByText(texts.acceptedKit.heading, {}, POLL_TIMEOUT)).toBeInTheDocument();
  }
};

/** Обычный MP4 без описания генерации. После выбора файла пользователь указывает только источник. */
async function uploadPhoneVideo(context: Context) {
  const screen = screenOf(context);
  const manual = texts.manualGeneration;
  await shotHeading(context, 'M04');
  await userEvent.click(await screen.findByRole('button', { name: texts.ownVideo.open }, POLL_TIMEOUT));
  const dialog = within(await screen.findByRole('dialog', { name: texts.ownVideo.title({ shot: 'M04' }) }));
  await userEvent.click(dialog.getByRole('button', { name: new RegExp(manual.zone) }));
  await dialog.findByText(manual.chosen({ name: STORY_VIDEO_PATH.split('/').pop()! }));
  await userEvent.type(dialog.getByRole('textbox', { name: new RegExp(manual.source) }), 'Телефон');
  await userEvent.click(dialog.getByRole('button', { name: manual.upload }));
  return dialog;
}

export const OwnVideoScenarioReview: Story = {
  name: 'Своё видео · пересмотр сценария оставляет файл и источник в форме',
  parameters: { songframe: options({ scenarioReview: true }, '/project/production?shot=M04') },
  play: async (context) => {
    const dialog = await uploadPhoneVideo(context);
    await expect(await dialog.findByText(/Утвердите кастинг/)).toBeVisible();
    await expect(dialog.getByRole('textbox', { name: new RegExp(texts.manualGeneration.source) })).toHaveValue('Телефон');
    await expect(dialog.getByText(texts.manualGeneration.chosen({ name: STORY_VIDEO_PATH.split('/').pop()! }))).toBeVisible();
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.cancel }));
    await expect(counts(context)).toHaveTextContent('Своих видео: 0.');
  }
};

export const OfflinePhoneVideo: Story = {
  name: 'Без входа · MP4 с телефона без опор и промпта',
  tags: ['ci'],
  parameters: { songframe: options({ offlineVideo: true }, '/project/production?shot=M04') },
  play: async (context) => {
    const screen = screenOf(context);
    await uploadPhoneVideo(context);
    const offer = await screen.findByRole('dialog', { name: texts.acceptResultDialog.title({ shot: 'M04' }) }, POLL_TIMEOUT);
    await userEvent.click(within(offer).getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    const result = within(planStep(context, 'result'));
    await expect(await result.findByText(/Источник: Телефон/)).toBeVisible();
    await expect(result.getByRole('button', { name: texts.verdictLabels.accept })).toBeEnabled();
    await expect(counts(context)).toHaveTextContent('Своих видео: 1.');
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 0. Отправок генерации: 0.');
  }
};

/** Заменяет файл в той же попытке и откладывает приёмку нового ролика. */
async function replaceManualResult(context: Context, shot: string) {
  const screen = screenOf(context);
  const manual = texts.manualGeneration;
  const own = texts.ownVideo;
  const result = within(planStep(context, 'result'));
  await userEvent.click(result.getByRole('button', { name: own.replace }));
  const replace = within(await screen.findByRole('dialog', { name: own.replaceTitle({ shot }) }));
  await expect(replace.getByText(own.replaceIntro)).toBeVisible();
  // Замена файла входы генерации и промпт попытки не меняет: раздела о них нет.
  await expect(replace.queryByRole('button', { name: new RegExp(own.generation.heading) })).not.toBeInTheDocument();
  await userEvent.click(replace.getByRole('button', { name: new RegExp(manual.zone) }));
  await replace.findByText(manual.chosen({ name: STORY_VIDEO_PATH.split('/').pop()! }));
  await userEvent.type(replace.getByRole('textbox', { name: new RegExp(manual.source) }), 'Нужный дубль');
  await waitFor(() => expect(replace.getByRole('button', { name: manual.upload })).toBeEnabled());
  await userEvent.click(replace.getByRole('button', { name: manual.upload }));
  await waitFor(() => expect(counts(context)).toHaveTextContent('Замен видео: 1.'), POLL_TIMEOUT);
  // После замены файла приёмка снова открывается сама; здесь её тоже откладывают.
  const again = await screen.findByRole('dialog', { name: texts.acceptResultDialog.title({ shot }) }, POLL_TIMEOUT);
  await userEvent.click(within(again).getByRole('button', { name: commonTexts.cancel }));
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  await expect(await within(planStep(context, 'result')).findByText(/Источник: Нужный дубль/, {}, POLL_TIMEOUT)).toBeInTheDocument();
}

export const OwnVideo: Story = {
  tags: ['ci'],
  name: 'Своё видео · новая попытка сразу получает результат, приёмка открывается сама',
  parameters: { songframe: options({}, '/project/production?shot=M04') },
  play: async (context) => {
    const screen = screenOf(context);
    const own = texts.ownVideo;
    const manual = texts.manualGeneration;
    await shotHeading(context, 'M04');
    await userEvent.click(await screen.findByRole('button', { name: own.open }, POLL_TIMEOUT));
    const dialog = within(await screen.findByRole('dialog', { name: own.title({ shot: 'M04' }) }));
    await expect(dialog.getByText(own.format)).toBeVisible();
    // Без файла и источника загрузить нечего: причина видна на кнопке.
    const upload = dialog.getByRole('button', { name: manual.upload });
    await expect(upload).toBeDisabled();
    await userEvent.hover(upload.parentElement!);
    await expect(await screen.findByRole('tooltip')).toHaveTextContent(manual.fileRequired);
    await userEvent.click(dialog.getByRole('button', { name: new RegExp(manual.zone) }));
    await dialog.findByText(manual.chosen({ name: STORY_VIDEO_PATH.split('/').pop()! }));
    await userEvent.type(dialog.getByRole('textbox', { name: new RegExp(manual.source) }), 'Сайт сервиса');
    await userEvent.type(dialog.getByRole('spinbutton', { name: manual.cost }), '300');
    // Видео сделано по одной опоре: вход и промпт из раздела «Как сделано видео» уходят в Go вместе с видео.
    await userEvent.click(dialog.getByRole('button', { name: new RegExp(own.generation.heading) }));
    await userEvent.click(await dialog.findByRole('button', { name: new RegExp(`^${own.generation.zone}`) }));
    await expect(await dialog.findByRole('listitem', { name: new RegExp(`^${own.generation.input({ index: 1 })}:`) })).toBeInTheDocument();
    await userEvent.type(dialog.getByRole('textbox', { name: own.generation.prompt }), 'Камера наезжает');
    await waitFor(() => expect(dialog.getByRole('button', { name: manual.upload })).toBeEnabled());
    await userEvent.click(dialog.getByRole('button', { name: manual.upload }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Своих видео: 1. Входов своих видео: first:story-image.png + промпт.'), POLL_TIMEOUT);
    // Загрузка закончена — сразу предлагается приёмка. Отмена не принимает и не снимает вопрос о результате.
    const offer = await screen.findByRole('dialog', { name: texts.acceptResultDialog.title({ shot: 'M04' }) }, POLL_TIMEOUT);
    await userEvent.click(within(offer).getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    // Путь короткий: «Своё видео» и «Результат»; описания, опор и промпта нет.
    await expect(await screen.findByText(steps.now({ text: steps.reviewResult }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(planStep(context, 'description')).toBeNull();
    await expect(planStep(context, 'frames')).toBeNull();
    await expect(planStep(context, 'prompt')).toBeNull();
    await expect(within(planStep(context, 'request')).getByText(steps.titles.ownVideo)).toBeInTheDocument();
    const result = within(planStep(context, 'result'));
    await expect(await result.findByText(/Источник: Сайт сервиса · Стоимость: 300 кредитов/)).toBeInTheDocument();
    // Своё видео не повторяется по запросу и не дорабатывается агентом.
    await expect(result.getByRole('button', { name: texts.verdictLabels.accept })).toBeEnabled();
    await expect(result.getByRole('button', { name: texts.verdictLabels.review })).toBeEnabled();
    await expect(result.queryByRole('button', { name: texts.verdictLabels.retry })).not.toBeInTheDocument();
    await expect(result.queryByRole('button', { name: texts.verdictLabels.revise })).not.toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
    // Решение стоит сразу под загруженным видео, раньше кнопки другого файла.
    const order = result.getByRole('button', { name: texts.verdictLabels.accept }).compareDocumentPosition(result.getByRole('button', { name: own.replace }));
    await expect(order & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // Не то видео: «Загрузить другой файл» до приёмки меняет загруженное, источник берётся из новой формы.
    await replaceManualResult(context, 'M04');
    // Сводка заменённого видео пересобрана под тем же именем: адрес кадра несёт новый токен результата.
    await waitFor(() => {
      const sources = [...planStep(context, 'result').querySelectorAll('img')].map((image) => image.getAttribute('src') ?? '');
      expect(sources.some((source) => source.includes('story-image.png?v='))).toBe(true);
      expect(sources.every((source) => !source.includes('story-image.png') || /\?v=manual-result-\d+$/.test(source))).toBe(true);
    }, POLL_TIMEOUT);
  }
};

export const OwnVideoMenu: Story = {
  name: 'Своё видео · из меню плана с попытками, окно закрывается только отменой',
  parameters: { songframe: options({ manual: true, shots: manualShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    const own = texts.ownVideo;
    await expect(await screen.findByText(steps.now({ text: steps.buildManual }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const menu = await openMenu(context);
    await userEvent.click(menu.getByRole('menuitem', { name: steps.ownVideo }));
    const dialog = await screen.findByRole('dialog', { name: own.title({ shot: 'M02' }) });
    // Окно закрывается только кнопкой отмены: черновик видео не теряется случайным щелчком.
    await expectImplicitCloseBlocked(dialog);
    await userEvent.click(screen.getByRole('button', { name: commonTexts.cancel }));
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Своих видео: 0.');
  }
};

export const SpeechRequest: Story = {
  tags: ['ci'],
  name: 'Речевой план · срез речи повторяется в шаге запроса',
  parameters: { songframe: options({ shots: manualShots }) },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(steps.now({ text: steps.prepareRequest }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const slice = texts.productionSpeechPanel.ready({ start: formatClock(12), end: formatClock(17), seconds: texts.productionSpeechPanel.seconds(5) });
    await expect(within(planStep(context, 'speech')).getByText(/^Срез готов: /)).toBeInTheDocument();
    // Шаг «Речь» свёрнут: тот же срез с плеером виден в запросе, чтобы прослушать его перед отправкой.
    const request = within(planStep(context, 'request'));
    await expect(request.getByText(slice)).toBeInTheDocument();
    await expect(planStep(context, 'request').querySelector('audio')).toHaveAttribute('src', expect.stringContaining('media/'));
  }
};

export const GenerationFailed: Story = {
  tags: ['ci'],
  name: 'Шаг генерации · окончательная ошибка заказа и новая попытка без отправки',
  parameters: {
    songframe: options({
      shots: () => baseShots({ stageLabel: texts.attemptLabels.failed, attention: null, packages: [receivingPackage('failed')] })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await screen.findByText(steps.now({ text: texts.attemptLabels.failed }), {}, POLL_TIMEOUT);
    const generation = within(planStep(context, 'generation'));
    await expect(generation.getByRole('alert')).toHaveTextContent(texts.packageResume.orderFailed);
    await expect(generation.queryByRole('button', { name: texts.packageResume.resume })).not.toBeInTheDocument();
    await userEvent.click((await openMenu(context)).getByRole('menuitem', { name: steps.newAttempt }));
    await screen.findByText(steps.now({ text: steps.prepareDescription }), {}, POLL_TIMEOUT);
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  }
};

export const GenerationInterrupted: Story = {
  tags: ['ci'],
  name: 'Шаг генерации · после перезапуска ждать нечего, результат забирает кнопка',
  parameters: {
    songframe: options({
      shots: () => {
        const pkg = receivingPackage('running');
        Object.assign(pkg.request!, { quotedCredits: 10, creditsConsumed: null });
        return baseShots({ stageLabel: 'Получение результата', attention: null, packages: [pkg] });
      }
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(steps.now({ text: steps.receiveResult }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(within(planStep(context, 'request')).getByText(/Оценка 10 кредитов · Списание неизвестно/)).toBeVisible();
    const generation = within(planStep(context, 'generation'));
    await expect(generation.queryByRole('progressbar')).not.toBeInTheDocument();
    await expect(generation.queryByText(steps.generationWait)).not.toBeInTheDocument();
    await expect(await generation.findByRole('button', { name: texts.packageResume.resume })).toBeInTheDocument();
  }
};

const acceptedOptions = (model: Partial<ProductionPageModelOptions> = {}, extra: Partial<ShotProduction> = {}) =>
  options(
    {
      ...model,
      shots: () => [
        pageShot('M01', {
          ...extra,
          title: 'Подъезд к даче',
          start: 0,
          end: 6,
          asset: {
            dir: '/mock/assets/shots/M01',
            video: '/mock/story-derived-source-150.mp4',
            version: 'accepted-v1',
            original: STORY_VIDEO_PATH,
            originalMedia: '1904×1072, 30/1 FPS, кадров: 120, 4.00 с',
            edit: {
              fps: 30,
              frames: 102,
              duration: 3.4,
              sourceInterval: [0, 3.4],
              stillAt: null,
              speed: '1',
              speedParts: [],
              holdFirst: 0,
              holdLast: 0,
              note: ''
            }
          }
        })
      ]
    },
    '/project/production?shot=M01'
  );
/** Комплект принятого речевого плана с ручной генерацией: источник, примечание, опора, промпт и срез речи. */
const manualKit = (): AcceptedKit => ({
  provider: TEST_PROVIDER,
  generationId: null,
  manualGeneration: {
    source: 'Сайт сервиса',
    original_name: 'avatar_0.mp4',
    attached_at: '2026-11-11T21:08:28Z',
    cost: { amount: 38, unit: 'credits' },
    description: 'Точно следовал инструкции. Попыток: 1.'
  },
  prompt: 'Средний план спереди, камера плавно приближается; губы точно совпадают с исполнением в аудио.',
  images: [{ path: STORY_IMAGE_PATH, role: texts.inputRoles.first }],
  speech: { path: STORY_TRACK_PATH, start: 23.267, end: 27.267 }
});

export const AcceptedWithAttempts: Story = {
  tags: ['ci'],
  name: 'Принятый план · комплект и незавершённые попытки в двух фильтрах',
  parameters: {
    songframe: options(
      {
        acceptedKit: manualKit,
        shots: () => {
          const waiting = keyframePackage();
          const other = keyframePackage({ dir: waiting.dir.replace('01', '02'), relative: 'plan/batches/M02-attempt-02', pendingDecision: null });
          return baseShots({
            state: 'completed',
            asset: productionShot().asset,
            attentionDir: waiting.dir,
            packages: [waiting, other],
            original: 'Под вечер мы вернулись к воротам',
            frameCount: 150,
            primarySubject: 'Фёдор',
            otherParticipants: ['Игорь', 'Старые ворота']
          });
        }
      },
      '/project/production?shot=M02'
    )
  },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M02');
    const filter = async (label: string) => {
      await userEvent.click(screen.getByRole('combobox', { name: new RegExp(texts.productionToolbar.show) }));
      await userEvent.click(await screen.findByRole('option', { name: new RegExp(label) }));
    };
    await filter(texts.filterLabels.completed);
    await expect(attemptSelect(context)).toHaveTextContent(texts.acceptedKit.heading);
    await expect(screen.getByText(/150 кадров/)).toBeVisible();
    await expect(screen.getByText('Главный объект — Фёдор · Также в кадре — Игорь, Старые ворота')).toBeVisible();
    await expect(screen.getByText(texts.productionShotCard.acceptedVideo)).toBeVisible();
    await expect(await screen.findByText(texts.productionShotCard.originalVideo)).toBeVisible();
    await expect(await screen.findByText(manualKit().prompt!, {}, POLL_TIMEOUT)).toBeVisible();
    await userEvent.click(attemptSelect(context));
    await userEvent.click(await screen.findByRole('option', { name: /Попытка 2/ }));
    await expect(attemptSelect(context)).toHaveTextContent('Попытка 2');
    await expect(screen.queryByRole('heading', { name: texts.acceptedKit.heading })).not.toBeInTheDocument();
    await filter(texts.filterLabels.attention);
    await expect(attemptSelect(context)).toHaveTextContent('Попытка 1 ·');
    await expect(await screen.findByText('Утвердить опору K02?')).toBeVisible();
    await userEvent.click(attemptSelect(context));
    await userEvent.click(await screen.findByRole('option', { name: texts.acceptedKit.heading }));
    const reads = readCount(context);
    await waitFor(() => expect(readCount(context)).toBeGreaterThan(reads), POLL_TIMEOUT);
    await expect(attemptSelect(context)).toHaveTextContent(texts.acceptedKit.heading);
    await expect(await screen.findByText(texts.productionShotCard.originalVideo)).toBeVisible();
    await filter(texts.filterLabels.completed);
    await userEvent.click(screen.getByRole('button', { name: /M01/ }));
    await shotHeading(context, 'M01');
    await userEvent.click(screen.getByRole('button', { name: /M02/ }));
    await shotHeading(context, 'M02');
    await expect(attemptSelect(context)).toHaveTextContent(texts.acceptedKit.heading);
  }
};

export const AcceptedPlan: Story = {
  tags: ['ci'],
  name: 'Принятый план · комплект вместо пустых шагов и новая попытка из меню',
  parameters: { songframe: acceptedOptions({ acceptedKit: manualKit }) },
  play: async (context) => {
    const screen = screenOf(context);
    const kit = texts.acceptedKit;
    await expect(await screen.findByText(steps.finished, {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Пакета попытки после приёмки нет: шаги с пустыми итогами не показываются, только принятый комплект.
    await expect(await screen.findByText(kit.heading)).toBeInTheDocument();
    await expect(context.canvasElement.ownerDocument.querySelectorAll('[data-plan-step]')).toHaveLength(0);
    await expect(screen.getAllByRole('button', { name: componentsTexts.videoPlayer.fullscreen })).toHaveLength(2);
    // Два видео нельзя перепутать: у каждого своя подпись.
    await expect(screen.getByText(texts.productionShotCard.acceptedVideo)).toBeInTheDocument();
    await expect(screen.getByText(texts.productionShotCard.originalVideo)).toBeInTheDocument();
    // Под плеерами — параметры оригинала и что взято в принятый участок.
    await expect(screen.getByText('1904×1072, 30/1 FPS, кадров: 120, 4.00 с')).toBeInTheDocument();
    // У принятого участка тот же вид; размер кадра сообщает само видео после загрузки.
    await expect(await screen.findByText(/^\d+×\d+, 30\/1 FPS, кадров: 102, 3\.40 с · участок оригинала 0\.00–3\.40 с$/, {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Как получено видео: источник, стоимость и примечание ручной генерации из комплекта.
    await expect(await screen.findByText(/^Источник: Сайт сервиса · Стоимость: 38 кредитов · Загружено .* из avatar_0\.mp4$/)).toBeInTheDocument();
    await expect(screen.getByText('Точно следовал инструкции. Попыток: 1.')).toBeInTheDocument();
    // Единственная опора — первый кадр; она открывается в общем просмотре изображений, как опоры в пакете попытки.
    const first = kit.image({ index: 1, role: texts.inputRoles.first });
    await expect(screen.getByText(first)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: componentsTexts.gallery.openLarge({ label: first }) }));
    const viewer = await screen.findByRole('dialog');
    await expect(within(viewer).getByRole('img', { name: first })).toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(screen.getByText(/губы точно совпадают с исполнением в аудио/)).toBeInTheDocument();
    await expect(screen.getByRole('button', { name: kit.copy })).toBeEnabled();
    // Срез показан общим блоком среза речи с плеером.
    const speech = texts.productionSpeechPanel.ready({ start: formatClock(23.267), end: formatClock(27.267), seconds: texts.productionSpeechPanel.seconds(4) });
    await expect(screen.getByText(speech)).toBeInTheDocument();
    await userEvent.click((await openMenu(context)).getByRole('menuitem', { name: steps.newAttempt }));
    // Новый заход начинается с описания: принятый комплект не показывается как результат этой попытки.
    await expect(await within(planStep(context, 'description')).findByRole('button', { name: texts.productionWorkflowPanel.prepare })).toBeEnabled();
    await expect(screen.queryByText(kit.heading)).not.toBeInTheDocument();
    await userEvent.click(attemptSelect(context));
    await userEvent.click(await screen.findByRole('option', { name: kit.heading }));
    await expect(await screen.findByText(texts.productionShotCard.originalVideo)).toBeVisible();
  }
};

export const AcceptedPlanFullscreenReturn: Story = {
  tags: ['ci'],
  name: 'Принятый план · быстрый выход из полного экрана сохраняет звук и позицию',
  parameters: { songframe: acceptedOptions({ acceptedKit: manualKit }) },
  play: async (context) => {
    const screen = screenOf(context);
    const accepted = (await screen.findByText(texts.productionShotCard.acceptedVideo)).closest('.MuiChip-root')!.parentElement!;
    const video = accepted.querySelector('video')!;
    await waitFor(() => expect(video.readyState).toBeGreaterThan(0));
    video.currentTime = 1;
    video.volume = 0.6;
    video.muted = true;
    await userEvent.click(within(accepted).getByRole('button', { name: componentsTexts.videoPlayer.fullscreen }));
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: componentsTexts.videoFullscreen.exit }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(video).toMatchObject({ currentTime: 1, muted: true, paused: true });
    await expect(video.volume).toBeCloseTo(0.6);
  }
};

export const AcceptedPlanRecut: Story = {
  tags: ['ci'],
  name: 'Принятый план · «Изменить участок» и «Эффекты» у плеера принятого участка, участок из оригинала комплекта с прежним',
  parameters: { songframe: acceptedOptions({ acceptedKit: manualKit }) },
  play: async (context) => {
    const screen = screenOf(context);
    const dialogTexts = texts.acceptResultDialog;
    await expect(await screen.findByText(texts.acceptedKit.heading, {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Кнопка относится к принятому участку: стоит у его плеера рядом с «Взять текущий кадр», а не у оригинала.
    const recut = screen.getByRole('button', { name: texts.acceptedKit.recut });
    const accepted = screen.getByText(texts.productionShotCard.acceptedVideo).closest('.MuiChip-root')!.parentElement!;
    await expect(within(accepted).getByRole('button', { name: texts.acceptedKit.recut })).toBe(recut);
    await expect(within(recut.parentElement!).getByRole('button', { name: texts.acceptedKit.takeFrame })).toBeInTheDocument();
    // Рядом — переход на «Эффекты» с этим планом.
    await expect(within(recut.parentElement!).getByRole('button', { name: componentsTexts.shot.pages.effects.label })).toBeEnabled();
    const oldVideo = accepted.querySelector('video')!;
    oldVideo.currentTime = 1.2;
    await userEvent.click(recut);
    const dialog = within(await screen.findByRole('dialog'));
    await expect(dialog.getByText(dialogTexts.recutTitle({ shot: 'M01' }))).toBeInTheDocument();
    // Окно открыто с прежним участком комплекта; выбора «целиком» и согласия на замену нет.
    await expect(dialog.getByRole('spinbutton', { name: dialogTexts.cutEnd })).toHaveValue(102);
    await expect(dialog.queryByRole('combobox', { name: dialogTexts.section })).not.toBeInTheDocument();
    await expect(dialog.queryByRole('checkbox')).not.toBeInTheDocument();
    await expect(dialog.getByText(dialogTexts.recutConsequences)).toBeInTheDocument();
    // Окно плана 6 с — 180 кадров: удержание первого кадра и подгонка конца.
    const holdFirst = dialog.getByRole('spinbutton', { name: dialogTexts.holdFirst });
    const end = dialog.getByRole('spinbutton', { name: dialogTexts.cutEnd });
    const fitEnd = dialog.getByRole('button', { name: dialogTexts.fitEnd });
    const confirm = () => dialog.getByRole('button', { name: dialogTexts.recutConfirm });
    const preview = () => dialog.getByRole('button', { name: dialogTexts.preview });
    await userEvent.clear(holdFirst);
    await expect(confirm()).toBeDisabled();
    await userEvent.type(holdFirst, '30');
    await userEvent.click(fitEnd);
    await expect(end).toHaveValue(150);
    await expect(preview()).toBeEnabled();
    await userEvent.clear(end);
    await expect(end).toHaveAttribute('aria-invalid', 'true');
    await expect(preview()).toBeDisabled();
    await expect(confirm()).toBeDisabled();
    await expect(counts(context)).toHaveTextContent('Новых участков: 0');
    // Вторая подгонка возвращает те же 150 кадров, на этот раз заменяя пустую строку.
    await userEvent.click(fitEnd);
    await waitFor(() => expect(end).toHaveValue(150));
    await expect(preview()).toBeEnabled();
    await userEvent.click(preview());
    await expect(await dialog.findByTestId('cut-preview')).toBeInTheDocument();
    await userEvent.click(confirm());
    await expect(confirm()).toBeDisabled();
    await expect(dialog.getByRole('progressbar')).toBeInTheDocument();
    await expect(within(accepted).getByRole('button', { name: texts.acceptedKit.recut, hidden: true })).toBeDisabled();
    await expect(within(accepted).getByRole('button', { name: texts.acceptedKit.takeFrame, hidden: true })).toBeDisabled();
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument(), POLL_TIMEOUT);
    await expect(await screen.findByText(/Новых участков: 1\b/, {}, POLL_TIMEOUT)).toHaveTextContent('"holdFirst":30');
    // После задания новый рецепт, адрес и узел: прежнее currentTime не переезжает в новую версию.
    await expect(await screen.findByText(/участок оригинала 0\.00–5\.00 с/, {}, POLL_TIMEOUT)).toBeInTheDocument();
    const newVideo = screen.getByText(texts.productionShotCard.acceptedVideo).closest('.MuiChip-root')!.parentElement!.querySelector('video')!;
    await expect(newVideo).not.toBe(oldVideo);
    await expect(newVideo.src).toContain('?v=accepted-recut-1');
    await expect(newVideo.currentTime).toBe(0);
    await waitFor(() => expect(screen.getByRole('button', { name: texts.acceptedKit.takeFrame })).toBeEnabled());
    await userEvent.click(screen.getByRole('button', { name: texts.acceptedKit.takeFrame }));
    await expect(await screen.findByText(/Взятых кадров: M01:0\./)).toBeInTheDocument();
    // Перечитанный acceptedKit даёт новую версию опоре, а не только самому видео.
    await waitFor(() =>
      expect(screen.getByRole('img', { name: texts.acceptedKit.image({ index: 1, role: texts.inputRoles.first }) })).toHaveAttribute(
        'src',
        expect.stringContaining('v=accepted-recut-1')
      )
    );
  }
};
// Оригинал комплекта 5,2 с — 156 кадров проекта, окно плана 6 с — 180 кадров.
const kitOriginal = { seconds: 5.2, width: 1920, height: 1080, frameRate: '30/1' };
export const AcceptedPlanRecutOriginalEdges: Story = {
  tags: ['ci'],
  name: 'Принятый план · «Изменить участок» знает длину оригинала комплекта: сводка, кадры границ, конец за оригиналом, «До конца оригинала»',
  parameters: { songframe: acceptedOptions({ acceptedKit: manualKit, kitMedia: () => kitOriginal }) },
  play: async (context) => {
    const screen = screenOf(context);
    const dialogTexts = texts.acceptResultDialog;
    await expect(await screen.findByText(texts.acceptedKit.heading, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: texts.acceptedKit.recut }));
    const dialog = within(await screen.findByRole('dialog'));
    const start = dialog.getByRole('spinbutton', { name: dialogTexts.cutStart });
    const end = dialog.getByRole('spinbutton', { name: dialogTexts.cutEnd });
    // Длина приходит от ffprobe после открытия: сводка оригинала и запись границы «кадр N — S с».
    await expect(await dialog.findByTestId('accept-original')).toHaveTextContent(dialogTexts.original({ frames: 156, seconds: '5,2' }));
    await expect(dialog.getByText(dialogTexts.cutFrame({ frame: 102, seconds: '3,4' }))).toBeInTheDocument();
    // Выбора «целиком» у нового участка нет — и предупреждения о несовпадении длины с окном тоже.
    await expect(dialog.queryByText(/принять его целиком нельзя/)).not.toBeInTheDocument();
    // Конец за оригиналом: итог с последней допустимой границей, новый участок недоступен.
    await userEvent.clear(end);
    await userEvent.type(end, '159');
    await expect(dialog.getByTestId('accept-cut-result')).toHaveTextContent(dialogTexts.beyondOriginal({ frame: 156, seconds: '5,2' }));
    await expect(dialog.getByRole('button', { name: dialogTexts.recutConfirm })).toBeDisabled();
    await userEvent.click(dialog.getByRole('button', { name: dialogTexts.setLastEnd({ frame: 156 }) }));
    await expect(end).toHaveValue(156);
    // С удержанием первого кадра 30 участку нужно 150 кадров: «До конца оригинала» — кадры 6–156.
    await userEvent.clear(dialog.getByRole('spinbutton', { name: dialogTexts.holdFirst }));
    await userEvent.type(dialog.getByRole('spinbutton', { name: dialogTexts.holdFirst }), '30');
    await userEvent.click(dialog.getByRole('button', { name: dialogTexts.toEnd }));
    await expect(start).toHaveValue(6);
    await expect(end).toHaveValue(156);
    await userEvent.click(dialog.getByRole('button', { name: dialogTexts.recutConfirm }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument(), POLL_TIMEOUT);
    await expect(await screen.findByText(/Новых участков: 1\b/, {}, POLL_TIMEOUT)).toHaveTextContent('"cutEnd":5.2');
  }
};
export const AcceptedPlanTakeFrame: Story = {
  tags: ['ci'],
  name: 'Принятый план · «Взять текущий кадр» у плеера принятого участка, без эффектов, и папка с кадром',
  parameters: { songframe: acceptedOptions({ acceptedKit: manualKit }) },
  play: async (context) => {
    const screen = screenOf(context);
    const kit = texts.acceptedKit;
    await expect(await screen.findByText(kit.heading, {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Плеер стоит в начале: берётся кадр 0 принятого видео.
    const take = () => screen.getByRole('button', { name: kit.takeFrame });
    await waitFor(() => expect(take()).toBeEnabled(), POLL_TIMEOUT);
    // Кнопка стоит у плеера «Принятый участок», рядом с его «На весь экран», а не у оригинала.
    const accepted = screen.getByText(texts.productionShotCard.acceptedVideo).closest('.MuiChip-root')!.parentElement!;
    await expect(within(accepted).getByRole('button', { name: kit.takeFrame })).toBe(take());
    await expect(within(take().parentElement!).getByRole('button', { name: componentsTexts.videoPlayer.fullscreen })).toBeInTheDocument();
    await userEvent.click(take());
    const alert = await screen.findByText(/^Кадр 0 \(0,00 с\) принятого участка без эффектов сохранён: \/mock\/Загрузки\/.+\/M01-кадр-0000\.png$/);
    await expect(await screen.findByText(/Взятых кадров: M01:0\./)).toBeInTheDocument();
    // «Открыть папку» сообщения открывает папку кадров клипа, а не комплекта.
    const message = alert.closest('[role="alert"]') as HTMLElement;
    await userEvent.click(within(message).getByRole('button', { name: kit.openFolder }));
    await expect(await screen.findByText(/Открытых папок: \/mock\/Загрузки\//)).toBeInTheDocument();
  }
};
export const AcceptedPlanProposal: Story = {
  tags: ['ci'],
  name: 'Принятый план · предложение новой попытки открыто без выбора в меню',
  parameters: {
    songframe: acceptedOptions(
      {
        acceptedKit: manualKit,
        workflowView: (shot, packageDir) => (shot === 'M01' && !packageDir ? { proposal: workflowProposal('description') } : {})
      },
      { proposal: { stage: 'description', status: 'ready', stale: false, packageDir: null } }
    )
  },
  play: async (context) => {
    const screen = screenOf(context);
    // После перезапуска выбор «Новая подготовка» не запомнен: её открывает само ожидающее предложение.
    const step = await waitFor(() => {
      const element = planStep(context, 'description');
      if (!element) throw new Error('Шаг «Описание» не показан');
      return element;
    }, POLL_TIMEOUT);
    const description = within(step);
    await expect(await description.findByRole('button', { name: texts.productionProposalDialog.open }, POLL_TIMEOUT)).toBeEnabled();
    await expect(screen.queryByText(texts.acceptedKit.heading)).not.toBeInTheDocument();
  }
};

export const AcceptedFinal: Story = {
  tags: ['ci'],
  name: 'Принятый финал · просмотр сохранённого черновика и его промпта',
  parameters: {
    songframe: acceptedOptions({
      acceptedKit: () => ({
        provider: TEST_PROVIDER,
        generationId: 'final-02',
        finalSource: 'draft-01',
        draftPath: STORY_VIDEO_PATH,
        prompt: 'Лодка на закате.',
        images: [],
        speech: null
      })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByLabelText(texts.videoDraft.source('draft-01'), {}, POLL_TIMEOUT)).toBeVisible();
    await expect(screen.getByText(texts.videoDraft.prompt)).toBeVisible();
    await expect(screen.getByText('Лодка на закате.')).toBeVisible();
  }
};

export const AcceptedProviderPlan: Story = {
  tags: ['ci'],
  name: 'Принятый план · сгенерирован сервисом по двум опорам, папка комплекта, расход с отклонённым вариантом',
  parameters: {
    songframe: acceptedOptions({
      acceptedKit: () => ({
        provider: TEST_PROVIDER,
        generationId: 'gen-42',
        prompt: 'Камера плавно приближается к старым воротам.',
        // Роль второй опоры не записана: подпись «Последний кадр» следует из позиции.
        images: [
          { path: '/mock/assets/shots/M01/generation-input-1/story-image.png', role: texts.inputRoles.first },
          { path: '/mock/assets/shots/M01/generation-input-2/story-image.png', role: null }
        ],
        speech: null
      }),
      // Две отправки видео по 13 кредитов, принята вторая: 26 кредитов на 5 с материала.
      spend: (shot) => ({
        ...emptySpend(),
        attempts: 2,
        videos: 2,
        rejected: 1,
        acceptedSeconds: 5,
        entries: [
          spendEntry(shot, { provider: TEST_PROVIDER, amount: 13, unit: 'credits', removed: true }),
          spendEntry(shot, { provider: TEST_PROVIDER, amount: 13, unit: 'credits', accepted: true, removed: true })
        ]
      })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const kit = texts.acceptedKit;
    await expect(await screen.findByText(kit.heading, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(await screen.findByText(kit.provider({ provider: testProviderInfo.title, id: 'gen-42' }))).toBeInTheDocument();
    await expect(screen.getByText('Камера плавно приближается к старым воротам.')).toBeInTheDocument();
    // Без перевода — один текст, без переключателя вариантов.
    await expect(screen.queryByRole('group', { name: texts.promptVariants.view })).not.toBeInTheDocument();
    // Две опоры по порядку входов: первая — первый кадр, последняя — последний; каждая открывается крупно.
    await expect(screen.getByText(kit.images)).toBeInTheDocument();
    const first = kit.image({ index: 1, role: texts.inputRoles.first });
    const last = kit.image({ index: 2, role: texts.inputRoles.last });
    await expect(screen.getByText(first)).toBeInTheDocument();
    await expect(screen.getByText(last)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: componentsTexts.gallery.openLarge({ label: last }) }));
    const viewer = await screen.findByRole('dialog');
    await expect(within(viewer).getByRole('img', { name: last })).toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    // «Открыть папку» показывает папку комплекта плана в файловом менеджере.
    await userEvent.click(screen.getByRole('button', { name: kit.openFolder }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Открытых папок: /mock/assets/shots/M01.'));
    await expect(screen.queryByText(/^Срез речи/)).not.toBeInTheDocument();
    // Расход плана бейджем в карточке: попытки удалены приёмкой, но отправки учтены журналом.
    // Список планов сумм не показывает, только пометки о неполном расходе — здесь их нет.
    const spend = texts.shotSpend;
    await expect(within(screen.getByTestId('shot-spend')).getByText(spend.amount({ amount: 26, unit: 'credits' }))).toBeInTheDocument();
    await expect(screen.getAllByTestId('spend-chips')).toHaveLength(1);
    await userEvent.click(screen.getByRole('button', { name: spend.open }));
    const dialog = within(await screen.findByRole('dialog', { name: spend.title({ shot: 'M01' }) }));
    await expect(dialog.getByText(spend.sends({ attempts: 2, removed: 0, videos: 2, images: 0, manual: 0 }))).toBeInTheDocument();
    await expect(dialog.getByText(spend.acceptedTotal({ seconds: '5,00', rejected: 1 }))).toBeInTheDocument();
    await expect(dialog.getByText(`${spend.perSecond}: ${spend.amount({ amount: 5.2, unit: 'credits' })} (${testProviderInfo.title})`)).toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: spend.close }));
  }
};
export const AcceptedPromptVariants: Story = {
  tags: ['ci'],
  name: 'Принятый план · отправлен перевод видеопромпта, оригинал рядом, копируется показанный',
  parameters: {
    songframe: acceptedOptions({
      acceptedKit: () => ({
        provider: TEST_PROVIDER,
        generationId: 'gen-43',
        prompt: STORY_PROMPT_TRANSLATION,
        promptVariants: { original: STORY_PROMPT_ORIGINAL, translation: STORY_PROMPT_TRANSLATION, selected: 'translation' },
        images: [],
        speech: null
      })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const kit = texts.acceptedKit;
    const variants = texts.promptVariants;
    await expect(await screen.findByText(kit.heading, {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Видео скачано у сервиса: оригинал подписан как оригинал генерации, загруженного файла нет.
    await expect(await screen.findByText(texts.productionShotCard.originalVideo, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(screen.queryByText(texts.productionShotCard.uploadedVideo)).not.toBeInTheDocument();
    // Сначала показан отправленный вариант с отметкой.
    await expect(await screen.findByText(STORY_PROMPT_TRANSLATION)).toBeInTheDocument();
    await expect(screen.getByText(variants.sent({ translation: true }))).toBeInTheDocument();
    const writes: string[] = [];
    const original = navigator.clipboard?.writeText;
    if (navigator.clipboard) navigator.clipboard.writeText = async (text: string) => void writes.push(text);
    try {
      await userEvent.click(screen.getByRole('button', { name: variants.original }));
      await expect(screen.getByText(STORY_PROMPT_ORIGINAL)).toBeInTheDocument();
      await userEvent.click(screen.getByRole('button', { name: kit.copy }));
      await waitFor(() => expect(writes).toEqual([STORY_PROMPT_ORIGINAL]));
    } finally {
      if (navigator.clipboard && original) navigator.clipboard.writeText = original;
    }
  }
};
export const AcceptedOwnVideo: Story = {
  tags: ['ci'],
  name: 'Принятый план · своё видео без опор, промпта и среза речи',
  parameters: {
    songframe: acceptedOptions({
      acceptedKit: () => ({
        provider: 'manual',
        generationId: null,
        ownVideo: true,
        manualGeneration: { source: 'Снято на телефон', original_name: 'phone.mp4', attached_at: '2026-11-12T19:00:00Z', cost: null, description: null },
        prompt: '',
        images: [],
        speech: null
      }),
      // Своё видео без цены: пометка видна и в списке планов, и в карточке.
      spend: (shot) => ({
        ...emptySpend(),
        attempts: 1,
        videos: 1,
        manual: 1,
        acceptedSeconds: 6,
        entries: [spendEntry(shot, { status: 'manual', accepted: true, editable: true, removed: true })]
      })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const kit = texts.acceptedKit;
    await expect(await screen.findByText(kit.heading, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(await screen.findByText(kit.ownVideo)).toBeInTheDocument();
    const chips = screen.getAllByTestId('spend-chips');
    await expect(chips).toHaveLength(2);
    for (const item of chips) await expect(within(item).getByText(texts.shotSpend.chipUnpriced)).toBeInTheDocument();
    await expect(screen.getByText(/^Источник: Снято на телефон · Загружено .* из phone\.mp4$/)).toBeInTheDocument();
    // Оригинал своего видео — загруженный файл, а не генерация.
    await expect(await screen.findByText(texts.productionShotCard.uploadedVideo, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(screen.queryByText(texts.productionShotCard.originalVideo)).not.toBeInTheDocument();
    // Пустые разделы не показываются: опор, промпта и среза у своего видео нет.
    await expect(screen.queryByText(kit.images)).not.toBeInTheDocument();
    await expect(screen.queryByRole('button', { name: new RegExp(texts.inputRoles.first) })).not.toBeInTheDocument();
    await expect(screen.queryByText(kit.prompt)).not.toBeInTheDocument();
    await expect(screen.queryByRole('button', { name: kit.copy })).not.toBeInTheDocument();
    // Папка комплекта открывается и без опор: в ней лежат видео и оригинал.
    await expect(screen.getByRole('button', { name: kit.openFolder })).toBeEnabled();
  }
};
export const AcceptedOwnVideoGenerated: Story = {
  tags: ['ci'],
  name: 'Принятый план · своё видео по одной опоре с промптом, указанными при загрузке',
  parameters: {
    songframe: acceptedOptions({
      acceptedKit: () => ({
        provider: 'manual',
        generationId: null,
        ownVideo: true,
        manualGeneration: { source: 'Сайт сервиса', original_name: 'site.mp4', attached_at: '2026-11-12T19:00:00Z', cost: null, description: null },
        prompt: 'Камера медленно наезжает на героя',
        // Роль, выбранная при загрузке, показывается как записана, а не по позиции единственной опоры.
        images: [{ path: STORY_IMAGE_PATH, role: texts.inputRoles.middle }],
        speech: null
      })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const kit = texts.acceptedKit;
    await expect(await screen.findByText(kit.heading, {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Опора и промпт своего видео показываются, как у обычной генерации; подпись источника их не отрицает.
    await expect(await screen.findByText(kit.ownVideoGenerated)).toBeInTheDocument();
    await expect(screen.queryByText(kit.ownVideo)).not.toBeInTheDocument();
    await expect(screen.getByText(kit.images)).toBeInTheDocument();
    await expect(
      screen.getByRole('button', { name: componentsTexts.gallery.openLarge({ label: kit.image({ index: 1, role: texts.inputRoles.middle }) }) })
    ).toBeInTheDocument();
    await expect(screen.getByText(kit.prompt)).toBeInTheDocument();
    await expect(screen.getByText('Камера медленно наезжает на героя')).toBeInTheDocument();
    await expect(screen.getByRole('button', { name: kit.copy })).toBeInTheDocument();
  }
};
export const AcceptedOwnVideoEdit: Story = {
  tags: ['ci'],
  name: 'Принятый план · своё видео после правки: исходное видео правки и референс',
  parameters: {
    songframe: acceptedOptions({
      acceptedKit: () => ({
        provider: 'manual',
        generationId: null,
        ownVideo: true,
        manualGeneration: { source: 'Сайт сервиса', original_name: 'edit.mp4', attached_at: '2026-11-12T19:00:00Z', cost: null, description: null },
        prompt: 'Поменять погоду за окном',
        editSource: { path: STORY_VIDEO_PATH, role: texts.inputRoles.edit_source },
        images: [{ path: STORY_IMAGE_PATH, role: texts.inputRoles.reference }],
        speech: null
      })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const kit = texts.acceptedKit;
    await expect(await screen.findByText(kit.heading, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(await screen.findByText(kit.ownVideoGenerated)).toBeInTheDocument();
    // Оригинал своего видео — загруженный файл; исходное видео правки несёт бейдж оригинала генерации — один,
    // над его плеером, а не над загруженным видео.
    await expect(await screen.findByText(texts.productionShotCard.uploadedVideo, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(screen.getAllByText(texts.productionShotCard.originalVideo)).toHaveLength(1);
    await expect(screen.getByText(kit.ownEditSourceHint)).toBeInTheDocument();
    // Исходное видео правки — отдельный плеер с подписью роли; референс остаётся среди опор со своей ролью.
    await expect(screen.getByLabelText(texts.inputRoles.edit_source)).toBeInTheDocument();
    await expect(screen.getByText(kit.images)).toBeInTheDocument();
    await expect(
      screen.getByRole('button', { name: componentsTexts.gallery.openLarge({ label: kit.image({ index: 1, role: texts.inputRoles.reference }) }) })
    ).toBeInTheDocument();
  }
};
export const Empty: Story = {
  name: 'Планов ещё нет · переход к сценарию',
  parameters: { songframe: options({ shots: () => [], problems: ['Планов пока нет: утвердите сценарий на странице «Сценарий».'] }) },
  play: async (context) => {
    const screen = screenOf(context);
    await pageReady(context);
    await expect(screen.queryByText(texts.productionPage.chooseShot)).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('link', { name: `«${navigationTexts.pages.scenario}»` }));
    await waitFor(() => expect(route(context)).toHaveTextContent(/^\/project\/scenario$/));
  }
};

/** У двух планов и двух попыток M02 разные ключи отчётов, хотя все медиа принадлежат витрине. */
const reviewShots = () => {
  const first = receivedPackage('video', { previews: true });
  const otherDir = first.dir.replace('attempt-01', 'attempt-02');
  const second = JSON.parse(JSON.stringify(first).replaceAll(first.dir, otherDir)) as typeof first;
  second.relative = first.relative.replace('attempt-01', 'attempt-02');
  return [
    pageShot('M01', { state: 'progress', stageLabel: 'Результат получен', asset: null, attention: null, packages: [packageForShot(first, 'M01')] }),
    pageShot('M02', { state: 'progress', stageLabel: 'Результат получен', asset: null, attention: null, packages: [first, second] })
  ];
};
const reviewPanel = async (context: Context) => within(await screenOf(context).findByRole('region', { name: videoReviewTexts.heading }, POLL_TIMEOUT));
const reviewCounts = (context: Context) => screenOf(context).getByTestId('production-review-model');
/** У карточек есть собственные видео-превью; в этой фикстуре единственный плеер с controls принадлежит оригиналу попытки. */
async function originalVideo(context: Context): Promise<HTMLVideoElement> {
  const videos = context.canvasElement.querySelectorAll<HTMLVideoElement>('video[controls]');
  await expect(videos).toHaveLength(1);
  return videos[0];
}
async function chooseReviewPackage(context: Context, second = false) {
  const screen = screenOf(context);
  const name = attemptName(steps.attempt({ number: second ? '2' : '1' }), receivedPackage('video').stageLabel);
  await userEvent.click(attemptSelect(context));
  await userEvent.click(within(await screen.findByRole('listbox')).getByRole('option', { name }));
  return reviewPanel(context);
}
const reviewOptions = (videoReview: ProductionPageModelOptions['videoReview'] = {}, ffmpegMissing = false) =>
  productionPageOptions({ shots: reviewShots, videoReview, ffmpegMissing }, '/project/production?shot=M02');

export const ManualReviewReplacement: Story = {
  tags: ['ci'],
  name: 'Проверка видео · замена ручного результата в той же попытке',
  parameters: {
    songframe: options(
      {
        shots: () => {
          const pkg = receivedPackage('video', { question: true });
          pkg.request = { ...pkg.request!, mode: 'manual', manualResult: true, generationId: null, downloads: [STORY_VIDEO_PATH] };
          return baseShots({ stageLabel: pkg.stageLabel, packages: [pkg] });
        }
      },
      '/project/production?shot=M02'
    )
  },
  play: async (context) => {
    const panel = await reviewPanel(context);
    await waitFor(() => expect(panel.getByRole('button', { name: videoReviewTexts.start })).toBeEnabled());
    await userEvent.click(panel.getByRole('button', { name: videoReviewTexts.start }));
    await panel.findByText(videoReviewTexts.status.completed, {}, POLL_TIMEOUT);
    const seek = { name: videoReviewTexts.seek({ time: '0:02.50' }) };
    await expect(panel.getByRole('button', seek)).toBeEnabled();
    await replaceManualResult(context, 'M02');

    const updated = await reviewPanel(context);
    await updated.findByText(videoReviewTexts.main.stale, {}, POLL_TIMEOUT);
    await expect(updated.getByRole('button', seek)).toBeDisabled();
    await expect(updated.getByRole('button', { name: videoReviewTexts.repeat })).toBeEnabled();
    await expect(reviewCounts(context)).toHaveTextContent('Проверок видео: 1.');
  }
};

export const VideoReviewPersists: Story = {
  name: 'Проверка видео · отчёт сохраняется при смене попытки и плана',
  tags: ['ci'],
  parameters: { songframe: reviewOptions() },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M02');
    // Вопросов нет: сама открывается последняя попытка.
    await waitFor(() => expect(attemptSelect(context)).toHaveTextContent(steps.attempt({ number: '2' })));
    let panel = await chooseReviewPackage(context);
    await waitFor(() => expect(panel.getByRole('button', { name: videoReviewTexts.start })).toBeEnabled());
    await userEvent.click(panel.getByRole('button', { name: videoReviewTexts.start }));
    await panel.findByText(videoReviewTexts.status.preparing);
    await panel.findByText(videoReviewTexts.status.running, {}, POLL_TIMEOUT);
    await panel.findByText(videoReviewTexts.status.completed, {}, POLL_TIMEOUT);
    const summary = panel.getByText(/^M02: Персонаж и автомобиль/).textContent;
    const video = await originalVideo(context);
    await waitFor(() => expect(video?.duration).toBe(8));
    await userEvent.click(panel.getByRole('button', { name: videoReviewTexts.seek({ time: '0:02.50' }) }));
    await waitFor(() => expect(video?.currentTime).toBeCloseTo(2.5));
    panel = await chooseReviewPackage(context, true);
    await panel.findByText(videoReviewTexts.status.idle);
    await expect(panel.queryByText(summary!)).not.toBeInTheDocument();
    panel = await chooseReviewPackage(context);
    await panel.findByText(summary!);
    await userEvent.click(screen.getByText('M01', { selector: 'p' }));
    await shotHeading(context, 'M01');
    panel = await reviewPanel(context);
    await panel.findByText(videoReviewTexts.status.idle);
    await expect(panel.queryByText(summary!)).not.toBeInTheDocument();
    await userEvent.click(screen.getByText('M02', { selector: 'p' }));
    await shotHeading(context, 'M02');
    panel = await chooseReviewPackage(context);
    await panel.findByText(summary!);
    await expect(panel.getByRole('button', { name: videoReviewTexts.repeat })).toBeEnabled();
    await expect(reviewCounts(context)).toHaveTextContent('Проверок видео: 1. Отмен проверок: 0.');
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 0. Отправок генерации: 0.');
  }
};

export const VideoReviewCancelAndRetry: Story = {
  name: 'Проверка видео · отмена и отдельный повтор',
  tags: ['ci'],
  parameters: { songframe: reviewOptions() },
  play: async (context) => {
    await shotHeading(context, 'M02');
    const panel = await chooseReviewPackage(context);
    const video = (await originalVideo(context)).getAttribute('src');
    await waitFor(() => expect(panel.getByRole('button', { name: videoReviewTexts.start })).toBeEnabled());
    await userEvent.click(panel.getByRole('button', { name: videoReviewTexts.start }));
    await userEvent.click(await panel.findByRole('button', { name: videoReviewTexts.cancel }));
    await panel.findByText(videoReviewTexts.status.cancelled);
    await expect(reviewCounts(context)).toHaveTextContent('Проверок видео: 1. Отмен проверок: 1.');
    await userEvent.click(panel.getByRole('button', { name: videoReviewTexts.repeat }));
    await panel.findByText(videoReviewTexts.status.completed, {}, POLL_TIMEOUT);
    await expect(await originalVideo(context)).toHaveAttribute('src', video);
    await expect(reviewCounts(context)).toHaveTextContent('Проверок видео: 2. Отмен проверок: 1.');
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 0. Отправок генерации: 0.');
  }
};

export const VideoReviewFailureAndRetry: Story = {
  name: 'Проверка видео · ошибка агента и успешный повтор',
  tags: ['ci'],
  parameters: { songframe: reviewOptions({ failFirstRun: true }) },
  play: async (context) => {
    await shotHeading(context, 'M02');
    const panel = await chooseReviewPackage(context);
    await waitFor(() => expect(panel.getByRole('button', { name: videoReviewTexts.start })).toBeEnabled());
    await userEvent.click(panel.getByRole('button', { name: videoReviewTexts.start }));
    await panel.findByText(videoReviewTexts.status.failed, {}, POLL_TIMEOUT);
    await panel.findByText(PAGE_REVIEW_ERROR);
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 0. Отправок генерации: 0.');
    await userEvent.click(panel.getByRole('button', { name: videoReviewTexts.repeat }));
    await panel.findByText(videoReviewTexts.status.completed, {}, POLL_TIMEOUT);
    await expect(panel.queryByText(PAGE_REVIEW_ERROR)).not.toBeInTheDocument();
    await expect(reviewCounts(context)).toHaveTextContent('Проверок видео: 2. Отмен проверок: 0.');
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 0. Отправок генерации: 0.');
  }
};

export const VideoReviewNoFFmpeg: Story = {
  name: 'Проверка видео · без FFmpeg просмотр доступен, анализ заблокирован',
  tags: ['ci'],
  parameters: { songframe: reviewOptions({}, true) },
  play: async (context) => {
    await shotHeading(context, 'M02');
    const panel = await chooseReviewPackage(context);
    const start = await panel.findByRole('button', { name: videoReviewTexts.start });
    await expect(start).toBeDisabled();
    await expect(start).toHaveAttribute('title', expect.stringContaining('Для подготовки кадров нужны FFmpeg и ffprobe'));
    await expect(await originalVideo(context)).toHaveAttribute('src', expect.stringContaining('story-video.mp4'));
    await expect(panel.getByRole('button', { name: videoReviewTexts.refresh })).toBeEnabled();
    await expect(reviewCounts(context)).toHaveTextContent('Проверок видео: 0. Отмен проверок: 0.');
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 0. Отправок генерации: 0.');
  }
};

export const OfflineDownloadedVideo: Story = {
  name: 'Без входа · восстановление после скачивания по номеру',
  tags: ['ci'],
  parameters: {
    songframe: options({
      offlineVideo: true,
      shots: () => baseShots({ attention: null, packages: [receivingPackage('downloaded', { provider: 'kling' })] })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const resume = await screen.findByRole('button', { name: texts.packageResume.resume }, POLL_TIMEOUT);
    await expect(resume).toBeEnabled();
    await expect(screen.queryByRole('button', { name: texts.packageRequest.send })).not.toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 0. Отправок генерации: 0.');
  }
};

export const OfflineHistoryVideo: Story = {
  name: 'Без входа · оригинал из истории заказа без ID ждёт приёмки',
  tags: ['ci'],
  parameters: {
    songframe: options({
      offlineVideo: true,
      shots: () =>
        baseShots({
          stageLabel: 'Исход отправки неизвестен',
          attention: null,
          packages: [receivingPackage('submission_unknown', { unknown: true, provider: 'kling' })]
        })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const upload = await screen.findByRole('button', { name: texts.packageResume.upload }, POLL_TIMEOUT);
    await expect(screen.getByRole('link', { name: /kling\.ai/ })).toHaveAttribute('href', 'https://kling.ai/app/creations');
    await expect(screen.queryByRole('button', { name: texts.packageResume.resume })).not.toBeInTheDocument();
    await userEvent.click(upload);
    await expect(await screen.findByRole('button', { name: texts.verdictLabels.accept }, POLL_TIMEOUT)).toBeEnabled();
    await expect(await originalVideo(context)).toBeVisible();
    await expect(screen.queryByRole('button', { name: texts.packageResume.upload })).not.toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Своих видео: 0.');
    await expect(counts(context)).toHaveTextContent('Приёмок комплекта: 0. Отправок генерации: 0.');
  }
};

export const UnknownSubmissionWarning: Story = {
  name: 'Неизвестный исход отправки · заметное предупреждение о повторном списании',
  tags: ['ci'],
  parameters: {
    songframe: options({
      shots: () =>
        baseShots({ stageLabel: 'Исход отправки неизвестен', attention: null, packages: [receivingPackage('submission_unknown', { unknown: true })] })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await screen.findByText(steps.now({ text: steps.unknownSubmission }), {}, POLL_TIMEOUT);
    await expect(within(planStep(context, 'request')).getByText(texts.attemptLabels.submission_unknown)).toBeInTheDocument();
    await userEvent.click(await screen.findByRole('button', { name: texts.packageResume.notCreated }, POLL_TIMEOUT));
    const dialog = await screen.findByRole('dialog', { name: texts.packageResume.notCreatedTitle });
    await expect(within(dialog).getByRole('alert')).toHaveTextContent(texts.packageResume.duplicateWarning);
    dialog.focus();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
    await expect(screen.getByRole('button', { name: texts.packageResume.notCreated })).toBeEnabled();
  }
};

/** Предел промпта провайдера в историях: короче настоящего, чтобы промпт образца его превышал. */
const STORY_PROMPT_LIMIT = 40;

/** Видеопромпт агента на согласовании длиннее предела провайдера. */
function overLimitShots(): ShotProduction[] {
  const source = preparedPackage();
  const text = 'Камера плавно приближается к старым воротам, свет в окне медленно разгорается.';
  const review = {
    ...source,
    stage: 'prompt_review',
    stageLabel: 'Видеопромпт на согласовании',
    request: null,
    keyframes: source.keyframes.map((frame) => ({ ...frame, approved: true })),
    prompt: { path: `${source.dir}/video-prompt.txt`, approved: false, text },
    pendingDecision: { stage: 'prompt_review', question: 'Утвердить видеопромпт?', options: ['approve', 'revise'], asked_at: '2026-11-12T10:00:00Z' }
  };
  return baseShots({ stageLabel: review.stageLabel, attention: review.pendingDecision.question, packages: [review] });
}

export const PromptOverLimit: Story = {
  tags: ['ci'],
  name: 'Видеопромпт сверх предела · утвердить нельзя, доработка с подсказкой',
  parameters: { songframe: options({ shots: overLimitShots, promptMaxChars: STORY_PROMPT_LIMIT }) },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(texts.promptLimit.title, {}, POLL_TIMEOUT)).toBeInTheDocument();
    const step = within(planStep(context, 'prompt'));
    const chars = Array.from('Камера плавно приближается к старым воротам, свет в окне медленно разгорается.').length;
    const over = { chars, limit: STORY_PROMPT_LIMIT };
    await expect(step.getByText(texts.promptLimit.description({ ...over, provider: testProviderInfo.title }))).toBeInTheDocument();
    // Без перевода нет ни переключателя вариантов, ни отметки отправки.
    await expect(step.queryByRole('group', { name: texts.promptVariants.view })).not.toBeInTheDocument();
    await expect(step.queryByText(texts.promptVariants.selected({ translation: false }))).not.toBeInTheDocument();
    // Утверждение недоступно с причиной; доработка открывает поле с готовым замечанием о сокращении.
    await expect(step.getByRole('button', { name: texts.verdictLabels.approve })).toBeDisabled();
    await userEvent.click(step.getByRole('button', { name: texts.verdictLabels.revise }));
    await expect(step.getByRole('textbox', { name: texts.packageDecision.note })).toHaveValue(texts.promptLimit.reviseNote(over));
    // «Доработать с агентом» записывает ответ только после подтверждения; отказ ничего не записывает.
    await userEvent.click(step.getByRole('button', { name: texts.productionWorkflowPanel.reviseNow }));
    const confirmation = within(await screen.findByRole('dialog', { name: texts.packageDecision.reviseConfirmTitle }));
    await expect(confirmation.getByText(texts.packageDecision.reviseConfirmDescription)).toBeVisible();
    await userEvent.click(confirmation.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(counts(context)).toHaveTextContent('Ответов: 0.');
  }
};

/** Свой промпт вместо промпта агента сверх предела: «Изменить» не ждёт ответа на вопрос о промпте, сохранение утверждает. */
export const OwnPromptOverLimit: Story = {
  tags: ['ci'],
  name: 'Свой видеопромпт · сокращение промпта агента сверх предела',
  parameters: { songframe: options({ shots: overLimitShots, promptMaxChars: STORY_PROMPT_LIMIT }) },
  play: async (context) => {
    const screen = screenOf(context);
    const own = texts.ownPromptDialog;
    await expect(await screen.findByText(texts.promptLimit.title, {}, POLL_TIMEOUT)).toBeInTheDocument();
    const step = within(planStep(context, 'prompt'));
    await userEvent.click(step.getByRole('button', { name: texts.ownDescriptionDialog.edit }));
    const dialog = within(await screen.findByRole('dialog', { name: own.title({ shot: 'M02' }) }));
    const field = dialog.getByRole('textbox', { name: own.prompt });
    const text = 'Камера плавно приближается к старым воротам, свет в окне медленно разгорается.';
    await expect(field).toHaveValue(text);
    // Сверх предела сохранить нельзя: причина та же, что у недоступного утверждения.
    // Кнопка с причиной недоступности обёрнута подсказкой: после смены состояния её ищут заново.
    const save = () => dialog.getByRole('button', { name: texts.ownDescriptionDialog.save });
    await expect(save()).toBeDisabled();
    await expect(dialog.getByText(own.chars({ chars: Array.from(text).length, limit: STORY_PROMPT_LIMIT }))).toBeVisible();
    await userEvent.clear(field);
    await userEvent.type(field, 'Камера приближается к воротам.');
    await expect(dialog.getByText(own.chars({ chars: 30, limit: STORY_PROMPT_LIMIT }))).toBeVisible();
    await waitFor(() => expect(save()).toBeEnabled(), POLL_TIMEOUT);
    await userEvent.click(save());
    await waitFor(() => expect(counts(context)).toHaveTextContent('Своих описаний: промпт 30.'), POLL_TIMEOUT);
    await waitFor(() => expect(counts(context)).toHaveTextContent('Ответов: 1.'), POLL_TIMEOUT);
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await waitFor(() => expect(screen.queryByText(texts.promptLimit.title)).not.toBeInTheDocument(), POLL_TIMEOUT);
  }
};

/** Утверждённый промпт меняется и при подготовленном неотправленном запросе: вопрос об отправке не мешает, запрос соберётся заново. */
export const OwnPromptPreparedRequest: Story = {
  tags: ['ci'],
  name: 'Свой видеопромпт · замена утверждённого при подготовленном запросе',
  parameters: {
    songframe: options({ shots: () => baseShots({ stageLabel: 'Запрос подготовлен', attention: null, packages: [preparedPackage()] }) })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const own = texts.ownPromptDialog;
    await waitFor(() => expect(planStep(context, 'prompt')).not.toBeNull(), POLL_TIMEOUT);
    const step = within(planStep(context, 'prompt'));
    // Пройденный шаг свёрнут: открываем его, чтобы изменить промпт.
    await userEvent.click(await step.findByRole('button', { name: new RegExp(steps.titles.prompt) }, POLL_TIMEOUT));
    const edit = await step.findByRole('button', { name: texts.ownDescriptionDialog.edit }, POLL_TIMEOUT);
    await waitFor(() => expect(edit).toBeEnabled(), POLL_TIMEOUT);
    await userEvent.click(edit);
    const dialog = within(await screen.findByRole('dialog', { name: own.title({ shot: 'M02' }) }));
    const field = dialog.getByRole('textbox', { name: own.prompt });
    await userEvent.clear(field);
    await userEvent.type(field, 'Камера приближается к воротам.');
    await userEvent.click(dialog.getByRole('button', { name: texts.ownDescriptionDialog.save }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Своих описаний: промпт 30.'), POLL_TIMEOUT);
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await waitFor(() => expect(planStep(context, 'prompt')).toHaveTextContent('Камера приближается к воротам.'), POLL_TIMEOUT);
    // Раскрытый шаг прокрутил страницу под закреплённую панель: итог axe проверяет с начала страницы.
    context.canvasElement.ownerDocument.defaultView?.scrollTo({ top: 0 });
  }
};

/**
 * Новая попытка с теми же опорами: видеопромпт попытки 1 перенесён неутверждённым, вопроса и решения нет (как пишет Go
 * RetryWithFrames), следующий этап — видеопромпт.
 */
const STORY_CARRIED_PROMPT = 'Камера медленно приближается к воротам, свет в окне разгорается.';
function carriedPromptShots(): ShotProduction[] {
  const source = preparedPackage('02');
  const carried = {
    ...source,
    stage: 'prompt_review',
    stageLabel: 'Видеопромпт на согласовании',
    retryOf: 'plan/batches/M02-attempt-01',
    request: null,
    keyframes: source.keyframes.map((frame) => ({ ...frame, approved: true })),
    prompt: { path: `${source.dir}/video-prompt.txt`, approved: false, text: STORY_CARRIED_PROMPT },
    pendingDecision: null,
    decision: null
  };
  return baseShots({ stageLabel: carried.stageLabel, attention: null, packages: [carried] });
}

export const CarriedPrompt: Story = {
  tags: ['ci'],
  name: 'Новая попытка с теми же опорами · перенесённый видеопромпт утверждается как есть',
  parameters: {
    songframe: options({ shots: carriedPromptShots, workflowView: () => ({ nextStage: 'prompt' as const, canContinue: true }) })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const panel = texts.productionWorkflowPanel;
    await waitFor(() => expect(planStep(context, 'prompt')).not.toBeNull(), POLL_TIMEOUT);
    const step = within(planStep(context, 'prompt'));
    // Пометка над текстом называет попытку, из которой он перенесён.
    await expect(await step.findByText(panel.carriedFrom({ number: '1' }), {}, POLL_TIMEOUT)).toBeVisible();
    await expect(step.getByText(STORY_CARRIED_PROMPT)).toBeVisible();
    // Главная кнопка одна — утвердить; агент текст только переписывает, своё окно открывает «Изменить».
    const approve = await step.findByRole('button', { name: panel.approveCarried }, POLL_TIMEOUT);
    await waitFor(() => expect(approve).toBeEnabled(), POLL_TIMEOUT);
    await expect(approve).toHaveClass('MuiButton-contained');
    const rewrite = step.getByRole('button', { name: panel.rewriteCarried });
    await expect(rewrite).not.toHaveClass('MuiButton-contained');
    await expect(step.getByRole('button', { name: texts.ownDescriptionDialog.edit })).toBeVisible();
    await expect(step.queryByRole('button', { name: panel.continuePrompt })).not.toBeInTheDocument();
    await expect(step.queryByRole('button', { name: texts.ownDescriptionDialog.writeOwn })).not.toBeInTheDocument();
    // Переписывание агентом предупреждает о замене текста; отказ ничего не запускает.
    await userEvent.click(rewrite);
    const confirmation = within(await screen.findByRole('dialog', { name: panel.rewriteCarriedTitle }));
    await expect(confirmation.getByText(panel.rewriteCarriedDescription)).toBeVisible();
    await userEvent.click(confirmation.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(counts(context)).toHaveTextContent('Ответов: 0.');
  }
};

/** Видеопромпт агента с русским переводом на согласовании: оригинал короче предела провайдера, перевод длиннее. */
const STORY_PROMPT_ORIGINAL = 'Camera slowly pushes in to the old gate.';
const STORY_PROMPT_TRANSLATION = 'Камера медленно приближается к старым воротам, свет в окне разгорается.';
function translatedPromptShots(): ShotProduction[] {
  return overLimitShots().map((shot) => {
    const [review] = shot.packages;
    if (!review?.prompt) return shot;
    const prompt = {
      ...review.prompt,
      text: STORY_PROMPT_ORIGINAL,
      variants: { original: STORY_PROMPT_ORIGINAL, translation: STORY_PROMPT_TRANSLATION, selected: 'original' as const }
    };
    return { ...shot, packages: [{ ...review, prompt }] };
  });
}

/** Переключатель варианта видеопромпта шага: только для чтения, в запрос уходит оригинал. */
function variantToggle(step: ReturnType<typeof within>): ReturnType<typeof within> {
  return within(step.getByRole('group', { name: texts.promptVariants.view }));
}

export const PromptTranslation: Story = {
  tags: ['ci'],
  name: 'Видеопромпт с переводом · переключатель только для чтения, утверждается оригинал',
  parameters: { songframe: options({ shots: translatedPromptShots }) },
  play: async (context) => {
    const variants = texts.promptVariants;
    const step = within(
      await waitFor(() => {
        const found = planStep(context, 'prompt');
        if (!found || !within(found).queryByText(STORY_PROMPT_ORIGINAL)) throw new Error('Видеопромпт ещё не показан.');
        return found;
      }, POLL_TIMEOUT)
    );
    // По умолчанию показан оригинал; отметки «К отправке» нет: выбора отправки нет.
    await expect(variantToggle(step).getByRole('button', { name: variants.original })).toHaveAttribute('aria-pressed', 'true');
    await expect(step.queryByText(variants.selected({ translation: false }))).not.toBeInTheDocument();
    // Переключатель показывает перевод, отметки по-прежнему нет.
    await userEvent.click(variantToggle(step).getByRole('button', { name: variants.translation }));
    await expect(step.getByText(STORY_PROMPT_TRANSLATION)).toBeInTheDocument();
    await expect(step.queryByText(STORY_PROMPT_ORIGINAL)).not.toBeInTheDocument();
    await expect(step.queryByText(variants.selected({ translation: true }))).not.toBeInTheDocument();
    // Утверждение при показанном переводе всё равно утверждает оригинал.
    await userEvent.click(step.getByRole('button', { name: texts.verdictLabels.approve }));
    const done = within(planStep(context, 'prompt')!);
    await userEvent.click(await done.findByRole('button', { name: new RegExp(steps.titles.prompt) }, POLL_TIMEOUT));
    await expect(await done.findByText(STORY_PROMPT_ORIGINAL, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(done.queryByText(variants.selected({ translation: true }))).not.toBeInTheDocument();
    await userEvent.click(variantToggle(done).getByRole('button', { name: variants.translation }));
    await expect(done.getByText(STORY_PROMPT_TRANSLATION)).toBeInTheDocument();
    await expect(done.queryByText(variants.selected({ translation: true }))).not.toBeInTheDocument();
  }
};

export const PromptTranslationOverLimit: Story = {
  tags: ['ci'],
  name: 'Видеопромпт с переводом · предел провайдера проверяется у оригинала',
  parameters: { songframe: options({ shots: translatedPromptShots, promptMaxChars: STORY_PROMPT_LIMIT }) },
  play: async (context) => {
    const screen = screenOf(context);
    const variants = texts.promptVariants;
    const step = within(
      await waitFor(() => {
        const found = planStep(context, 'prompt');
        if (!found || !within(found).queryByRole('group', { name: variants.view })) throw new Error('Переключатель варианта ещё не показан.');
        return found;
      }, POLL_TIMEOUT)
    );
    // Оригинал в пределе: предупреждения нет, утвердить можно.
    await expect(screen.queryByText(texts.promptLimit.title)).not.toBeInTheDocument();
    await expect(step.getByRole('button', { name: texts.verdictLabels.approve })).toBeEnabled();
    // Перевод длиннее предела, но он только для чтения: предупреждения нет, утвердить можно.
    await userEvent.click(variantToggle(step).getByRole('button', { name: variants.translation }));
    await expect(step.getByText(STORY_PROMPT_TRANSLATION)).toBeInTheDocument();
    await expect(screen.queryByText(texts.promptLimit.title)).not.toBeInTheDocument();
    await expect(step.getByRole('button', { name: texts.verdictLabels.approve })).toBeEnabled();
  }
};

/** Попытка, утверждённая раньше с переводом к отправке: отметка предупреждает, что уйдёт перевод. */
function approvedTranslationShots(): ShotProduction[] {
  return translatedPromptShots().map((shot) => {
    const [review] = shot.packages;
    if (!review?.prompt?.variants) return shot;
    const prompt = {
      ...review.prompt,
      approved: true,
      text: STORY_PROMPT_TRANSLATION,
      variants: { ...review.prompt.variants, selected: 'translation' as const }
    };
    const approved = { ...review, stageLabel: texts.main.package.promptApproved, prompt, pendingDecision: null };
    return { ...shot, stageLabel: approved.stageLabel, attention: null, packages: [approved] };
  });
}

export const PromptTranslationApprovedEarlier: Story = {
  tags: ['ci'],
  name: 'Видеопромпт утверждён раньше с переводом · отметка «К отправке: перевод»',
  parameters: { songframe: options({ shots: approvedTranslationShots }) },
  play: async (context) => {
    const variants = texts.promptVariants;
    const step = within(
      await waitFor(() => {
        const found = planStep(context, 'prompt');
        if (!found) throw new Error('Шаг видеопромпта ещё не показан.');
        return found;
      }, POLL_TIMEOUT)
    );
    await userEvent.click(await step.findByRole('button', { name: new RegExp(steps.titles.prompt) }, POLL_TIMEOUT));
    await expect(await step.findByText(variants.selected({ translation: true }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Оригинал к отправке возвращает новое утверждение: своим текстом или доработкой с агентом.
    await expect(step.getByRole('button', { name: texts.ownDescriptionDialog.edit })).toBeEnabled();
    await expect(step.getByRole('button', { name: texts.productionWorkflowPanel.reviseOpenFor.prompt })).toBeEnabled();
    // Раскрытый шаг прокрутил страницу под закреплённую панель: итог axe проверяет с начала страницы.
    context.canvasElement.ownerDocument.defaultView?.scrollTo({ top: 0 });
  }
};

/** Свой видеопромпт утверждён при сохранении, запрос не подготовлен: способ генерации выбирается на шаге «Запрос». */
function approvedPromptShots(): ShotProduction[] {
  return overLimitShots().map((shot) => {
    const [review] = shot.packages;
    if (!review?.prompt) return shot;
    const approved = { ...review, stageLabel: texts.main.package.promptApproved, prompt: { ...review.prompt, approved: true }, pendingDecision: null };
    return { ...shot, stageLabel: approved.stageLabel, attention: null, packages: [approved] };
  });
}

export const MethodAfterApprovedPrompt: Story = {
  tags: ['ci'],
  name: 'Способ генерации после утверждённого промпта · выбор на шаге «Запрос», провайдер только в пределах длины',
  parameters: { songframe: options({ shots: approvedPromptShots, promptMaxChars: STORY_PROMPT_LIMIT }) },
  play: async (context) => {
    const screen = screenOf(context);
    const method = texts.generationMethod;
    const step = within(
      await waitFor(() => {
        const found = planStep(context, 'request');
        if (!found || !within(found).queryByRole('radiogroup')) throw new Error('Выбор способа на шаге «Запрос» ещё не показан.');
        return found;
      }, POLL_TIMEOUT)
    );
    // На шаге «Видеопромпт» выбора уже нет: промпт утверждён.
    await expect(within(planStep(context, 'prompt')).queryByRole('radiogroup')).not.toBeInTheDocument();
    await userEvent.click(step.getByRole('radio', { name: new RegExp(method.manual) }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Способов генерации: manual.'), POLL_TIMEOUT);
    await waitFor(() => expect(step.getByRole('button', { name: texts.manualGeneration.build })).toBeEnabled(), POLL_TIMEOUT);
    // Промпт длиннее предела провайдера: вернуть провайдера нельзя, причина названа.
    await userEvent.click(step.getByRole('radio', { name: new RegExp(method.provider) }));
    await expect(await screen.findByText(/Видеопромпт длиннее предела провайдера/, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Способов генерации: manual.');
  }
};

/** Способ «Вручную вне приложения» для обычного плана: предела промпта нет, пакет из всех опор без звука, видео загружается в попытку. */
export const ManualMethod: Story = {
  tags: ['ci'],
  name: 'Вручную вне приложения · способ попытки, пакет из опор и загрузка видео',
  parameters: { songframe: options({ shots: overLimitShots, promptMaxChars: STORY_PROMPT_LIMIT }) },
  play: async (context) => {
    const screen = screenOf(context);
    const manual = texts.manualGeneration;
    const method = texts.generationMethod;
    await expect(await screen.findByText(texts.promptLimit.title, {}, POLL_TIMEOUT)).toBeInTheDocument();
    const prompt = within(planStep(context, 'prompt'));
    const group = within(prompt.getByRole('radiogroup'));
    await expect(group.getByRole('radio', { name: new RegExp(method.provider) })).toBeChecked();
    await userEvent.click(group.getByRole('radio', { name: new RegExp(method.manual) }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Способов генерации: manual.'), POLL_TIMEOUT);
    // У формы сервиса свои правила: предел провайдера к ручной попытке не относится, промпт утверждается.
    await waitFor(() => expect(screen.queryByText(texts.promptLimit.title)).not.toBeInTheDocument(), POLL_TIMEOUT);
    await waitFor(() => expect(prompt.getByRole('button', { name: texts.verdictLabels.approve })).toBeEnabled(), POLL_TIMEOUT);
    await userEvent.click(prompt.getByRole('button', { name: texts.verdictLabels.approve }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Ответов: 1.'), POLL_TIMEOUT);
    // Вместо запроса — ручная генерация: пакет из всех утверждённых опор, без звука и без платной отправки.
    const step = within(planStep(context, 'request'));
    await expect(await step.findByText(steps.titles.manual, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(step.getByText(manual.descriptionChosen)).toBeInTheDocument();
    // Пакет доступен, когда вид попытки перечитан после утверждения промпта.
    await waitFor(() => expect(step.getByRole('button', { name: manual.build })).toBeEnabled(), POLL_TIMEOUT);
    await userEvent.click(step.getByRole('button', { name: manual.build }));
    await expect(await step.findByText(manual.built, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(step.getByText(manual.genericInstruction)).toBeInTheDocument();
    await expect(step.getByText(manual.input({ role: 'Опора K04', name: '04.png' }))).toBeInTheDocument();
    await expect(step.queryByText(/Срез речи/)).not.toBeInTheDocument();
    await userEvent.click(step.getByRole('button', { name: new RegExp(manual.zone) }));
    await step.findByText(manual.chosen({ name: STORY_VIDEO_PATH.split('/').pop()! }));
    await userEvent.type(step.getByRole('textbox', { name: new RegExp(manual.source) }), 'Свой сервис');
    await userEvent.click(step.getByRole('button', { name: manual.upload }));
    await expect(await screen.findByText(steps.now({ text: steps.reviewResult }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
    await expect(counts(context)).toHaveTextContent('Пакетов ручной генерации: 1. Загрузок видео: 1.');
  }
};

/**
 * Действия утверждённого видеопромпта в шаге «Видеопромпт»: «Изменить» (свой текст) и «Доработать видеопромпт» (агент по
 * замечанию) в одной строке; возврата без агента нет.
 */
async function approvedPromptActions(context: Context): Promise<ReturnType<typeof within>> {
  const panel = texts.productionWorkflowPanel;
  const step = within(
    await waitFor(() => {
      const found = planStep(context, 'prompt');
      if (!found) throw new Error('Шаг «Видеопромпт» ещё не показан.');
      return found;
    }, POLL_TIMEOUT)
  );
  // Пройденный шаг свёрнут: действия видны после раскрытия.
  if (!step.queryByRole('button', { name: texts.ownDescriptionDialog.edit }))
    await userEvent.click(await step.findByRole('button', { name: new RegExp(steps.titles.prompt) }, POLL_TIMEOUT));
  const edit = await step.findByRole('button', { name: texts.ownDescriptionDialog.edit }, POLL_TIMEOUT);
  const revise = await step.findByRole('button', { name: panel.reviseOpenFor.prompt }, POLL_TIMEOUT);
  await expect(edit).toHaveAttribute('title', texts.ownPromptDialog.editHint);
  await expect(revise).toHaveAttribute('title', panel.revisePromptHint);
  // Обе кнопки — в одной строке.
  await expect(edit.parentElement).toBe(revise.parentElement);
  await expect(step.queryByRole('button', { name: texts.packageKeyframes.reopen })).not.toBeInTheDocument();
  await expect(step.getAllByRole('button', { name: panel.reviseOpenFor.prompt })).toHaveLength(1);
  return step;
}

/** «Доработать видеопромпт» открывает поле замечания; агент запускается кнопкой под ним, утверждение до его ответа остаётся. */
async function revisePromptWithAgent(context: Context, step: ReturnType<typeof within>): Promise<void> {
  const panel = texts.productionWorkflowPanel;
  await userEvent.click(step.getByRole('button', { name: panel.reviseOpenFor.prompt }));
  await userEvent.type(await step.findByRole('textbox', { name: panel.noteFor.prompt }, POLL_TIMEOUT), 'убрать титры');
  await userEvent.click(step.getByRole('button', { name: new RegExp(panel.revise) }));
  await waitFor(() => expect(counts(context)).toHaveTextContent('Запусков агента: revise:по умолчанию.'), POLL_TIMEOUT);
  await expect(counts(context)).toHaveTextContent('Ответов: 0.');
}

export const ApprovedPromptActions: Story = {
  tags: ['ci'],
  name: 'Видеопромпт утверждён, запрос не собран · «Изменить» и «Доработать видеопромпт» в строку',
  parameters: { songframe: options({ shots: approvedPromptShots }) },
  play: async (context) => {
    await revisePromptWithAgent(context, await approvedPromptActions(context));
    context.canvasElement.ownerDocument.defaultView?.scrollTo({ top: 0 });
  }
};

export const ApprovedPromptPreparedRequest: Story = {
  tags: ['ci'],
  name: 'Видеопромпт утверждён, запрос подготовлен · те же две кнопки, доработка с агентом при вопросе об отправке',
  parameters: {
    songframe: options({ shots: () => baseShots({ stageLabel: 'Запрос подготовлен', attention: null, packages: [preparedPackage()] }) })
  },
  play: async (context) => {
    await revisePromptWithAgent(context, await approvedPromptActions(context));
    // Шаг ниже по странице прокручивает её: шапка карточки уходит под закреплённую панель, и проверка
    // размера целей axe считала бы частично закрытые кнопки. Итог проверяется с начала страницы.
    context.canvasElement.ownerDocument.defaultView?.scrollTo({ top: 0 });
  }
};

/** Лимит относится к референсам опор. Кадры для просмотра движения учитываются отдельно. */
export const ShotFramesLimit: Story = {
  name: 'Шаг описания · кадры из «Непрерывности» сверх предела названы до запуска агента',
  tags: ['ci'],
  parameters: {
    songframe: options(
      {
        workflowView: () => ({
          droppedShotFrames: {
            limit: 6,
            frames: [
              { shot: 'M01', position: 'first', reason: 'continuity' },
              { shot: 'M01', position: 'last', reason: 'continuity' },
              { shot: 'M02', position: 'last', reason: 'continuity' }
            ]
          }
        })
      },
      '/project/production?shot=M04'
    )
  },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M04');
    const description = within(planStep(context, 'description'));
    const alert = await description.findByTestId('shot-frames-limit', {}, POLL_TIMEOUT);
    await expect(alert).toHaveTextContent(texts.inputLimits.shotFramesTitle);
    await expect(alert).toHaveTextContent('M01 — оба кадра, M02 — последний кадр');
    await expect(alert).toHaveTextContent('не больше 6 кадров других планов');
    await expect(alert).toHaveTextContent('Дополнительные кадры для просмотра движения в этот лимит не входят.');
    // Предупреждение не мешает подготовке: агент получит отобранные кадры, как и раньше.
    await expect(screen.getByRole('button', { name: texts.ownDescriptionDialog.writeOwn })).toBeEnabled();
  }
};

/** Своё описание без агента: «Написать самому» создаёт попытку, сохранение сразу принимает описание. */
export const OwnDescription: Story = {
  name: 'Своё описание · сохранение создаёт попытку и принимает описание',
  tags: ['ci'],
  parameters: { songframe: options({}, '/project/production?shot=M04') },
  play: async (context) => {
    const screen = screenOf(context);
    const own = texts.ownDescriptionDialog;
    await shotHeading(context, 'M04');
    await userEvent.click(await screen.findByRole('button', { name: own.writeOwn }, POLL_TIMEOUT));
    const dialog = within(await screen.findByRole('dialog', { name: own.title({ shot: 'M04' }) }));
    await userEvent.type(dialog.getByLabelText(own.description), 'Свет в окне загорается, герой поднимает голову.');
    // Промпт K01 не обязателен: эту опору пользователь загрузит своим файлом.
    await userEvent.type(dialog.getAllByLabelText(own.prompt)[1], 'Окно светится, герой смотрит вверх.');
    await userEvent.click(dialog.getByRole('button', { name: own.save }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Своих описаний: Свет в окне загорается, герой поднимает голову. (2).'), POLL_TIMEOUT);
    // Принятие — тот же ответ approve на вопрос описания, что и после принятого предложения агента.
    await waitFor(() => expect(counts(context)).toHaveTextContent('Ответов: 1.'), POLL_TIMEOUT);
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    const description = within(planStep(context, 'description'));
    await expect(await description.findByText(steps.descriptionSummary({ frames: 2, seconds: 6 }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Принятое описание можно исправить вручную: пройденный шаг раскрывается и показывает «Изменить».
    await userEvent.click(description.getByRole('button', { name: new RegExp(steps.titles.description) }));
    await expect(await description.findByRole('button', { name: own.edit })).toBeEnabled();
    // Опору без промпта создать нечем: кнопка создания недоступна с причиной, свой файл доступен.
    const frames = within(planStep(context, 'frames'));
    const create = await frames.findByRole('button', { name: /изображения K01/ }, POLL_TIMEOUT);
    await expect(create).toBeDisabled();
    await expect(frames.getByText(texts.frameActions.noPrompt({ id: 'K01' }))).toBeVisible();
    await userEvent.hover(create.parentElement!);
    await expect(await screen.findByRole('tooltip')).toHaveTextContent(texts.frameActions.noPrompt({ id: 'K01' }));
    await expect(frames.queryByRole('button', { name: texts.frameActions.instructionOpen })).not.toBeInTheDocument();
    // «Свой файл» есть у каждой несозданной опоры, первая — у K01.
    await expect(frames.getAllByRole('button', { name: texts.frameActions.own })[0]).toBeEnabled();
  }
};

export const SavedLooksBeforeDescription: Story = {
  tags: ['ci'],
  name: 'Образы героев · вопрос перед описанием «По опорам» о транспорте без образа, предмет держит опора; отмена не открывает редактор',
  parameters: {
    songframe: options(
      {
        savedLooks: {
          heroes: [
            { code: 'hero', name: 'Герой' },
            { code: 'bus', name: 'Автобус', kind: 'vehicle' },
            { code: 'lamp', name: 'Фонарь', kind: 'prop' }
          ],
          looks: [{ id: 'look-1', name: 'Герой' }],
          bindings: { hero: { look: 'look-1' } }
        }
      },
      '/project/production?shot=M04'
    )
  },
  play: async (context) => {
    const screen = screenOf(context);
    await waitFor(() => expect(planStep(context, 'description')).not.toBeNull(), POLL_TIMEOUT);
    const step = () => within(planStep(context, 'description'));
    await userEvent.click(await step().findByRole('button', { name: texts.ownDescriptionDialog.writeOwn }, POLL_TIMEOUT));
    // Спрашивают только о движущейся сущности без образа: у героя образ есть, предмет без образа держит опора.
    let dialog = within(await screen.findByRole('dialog', { name: savedLooksTexts.beforeTitle }));
    await expect(dialog.getByText(`Автобус — ${savedLooksTexts.status.none}`)).toBeInTheDocument();
    await expect(dialog.queryByText(/^Герой —/)).not.toBeInTheDocument();
    await expect(dialog.queryByText(/^Фонарь —/)).not.toBeInTheDocument();
    await expect(dialog.getByRole('button', { name: `${savedLooksTexts.openFromCast}: Автобус` })).toBeEnabled();
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    // Продолжение без образа открывает своё описание.
    await userEvent.click(step().getByRole('button', { name: texts.ownDescriptionDialog.writeOwn }));
    dialog = within(await screen.findByRole('dialog', { name: savedLooksTexts.beforeTitle }));
    await userEvent.click(dialog.getByRole('button', { name: savedLooksTexts.beforeContinueWithout }));
    await expect(await screen.findByRole('dialog', { name: texts.ownDescriptionDialog.title({ shot: 'M04' }) })).toBeInTheDocument();
  }
};

export const SavedLooksAllReady: Story = {
  name: 'Образы героев · у всех сущностей в кадре есть образ: описание без вопроса',
  parameters: {
    songframe: options(
      {
        savedLooks: { heroes: [{ code: 'hero', name: 'Герой' }], looks: [{ id: 'look-1', name: 'Герой' }], bindings: { hero: { look: 'look-1' } } }
      },
      '/project/production?shot=M04'
    )
  },
  play: async (context) => {
    const screen = screenOf(context);
    await waitFor(() => expect(planStep(context, 'description')).not.toBeNull(), POLL_TIMEOUT);
    await userEvent.click(await within(planStep(context, 'description')).findByRole('button', { name: texts.ownDescriptionDialog.writeOwn }, POLL_TIMEOUT));
    await expect(await screen.findByRole('dialog', { name: texts.ownDescriptionDialog.title({ shot: 'M04' }) })).toBeInTheDocument();
    await expect(screen.queryByRole('dialog', { name: savedLooksTexts.beforeTitle })).not.toBeInTheDocument();
  }
};

/** Описание попытки по референсам: способ выбирается до описания, у попытки без опор нет выбора числа опор. */
export const ReferencesMethodChoice: Story = {
  tags: ['ci'],
  name: 'По референсам · выбор способа перед описанием: без числа опор, запуск уходит со способом',
  parameters: { songframe: options({ references: true }, '/project/production?shot=M04') },
  play: async (context) => {
    const choice = texts.referencesMethod;
    await shotHeading(context, 'M04');
    const step = () => within(planStep(context, 'description'));
    // По умолчанию — по опорам (у плана нет попыток): число опор и «Написать самому» на месте, оба способа с пояснением.
    const keyframes = await step().findByRole('radio', { name: new RegExp(choice.keyframes) }, POLL_TIMEOUT);
    await expect(keyframes).toBeChecked();
    await expect(step().getByText(choice.keyframesHint)).toBeInTheDocument();
    await expect(step().getByText(choice.referencesHint)).toBeInTheDocument();
    await expect(step().getByRole('combobox', { name: texts.productionWorkflowPanel.keyframes })).toBeInTheDocument();
    await expect(step().getByRole('button', { name: texts.ownDescriptionDialog.writeOwn })).toBeEnabled();
    await userEvent.click(step().getByRole('radio', { name: new RegExp(choice.references) }));
    await expect(step().getByRole('radio', { name: new RegExp(choice.references) })).toBeChecked();
    await expect(step().queryByRole('combobox', { name: texts.productionWorkflowPanel.keyframes })).not.toBeInTheDocument();
    await expect(step().getByRole('button', { name: texts.ownDescriptionDialog.writeOwn })).toBeEnabled();
    await userEvent.click(step().getByRole('button', { name: texts.productionWorkflowPanel.prepare }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Запусков агента: prepare:references.'), POLL_TIMEOUT);
  }
};

export const VideoGuideMotion: Story = {
  tags: ['ci'],
  name: 'Видео-эталон · отмена, перенос по фото и свой промпт до согласия на оплату',
  parameters: { songframe: options({ videoGuide: true }, '/project/production?shot=M04') },
  play: async (context) => {
    const guide = texts.videoGuide;
    const screen = screenOf(context);
    await shotHeading(context, 'M04');
    const step = () => within(planStep(context, 'description'));
    await userEvent.click(await step().findByRole('radio', { name: new RegExp(texts.referencesMethod.videoGuide) }, POLL_TIMEOUT));
    await expect(step().getByRole('button', { name: texts.ownVideo.open })).toBeVisible();
    const open = async () => {
      await userEvent.click(step().getByRole('button', { name: guide.configure }));
      return within(await screen.findByRole('dialog', { name: guide.title({ shot: 'M04' }) }));
    };
    let dialog = await open();
    await userEvent.click(dialog.getByRole('radio', { name: new RegExp(guide.replace) }));
    await userEvent.click(dialog.getByRole('button', { name: guide.pickVideo }));
    await expect(await dialog.findByLabelText(guide.videoTitle)).toBeVisible();
    await expect(dialog.getByText(GUIDE_SIZE_ERROR)).toBeVisible();
    await userEvent.click(dialog.getByRole('radio', { name: new RegExp(guide.motion) }));
    await expect(dialog.getByText(GUIDE_SIZE_ERROR)).toBeVisible();
    await expect(dialog.getByRole('button', { name: guide.next })).toBeDisabled();
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(counts(context)).toHaveTextContent('Правок: нет.');

    dialog = await open();
    await expect(dialog.queryByLabelText(guide.videoTitle)).not.toBeInTheDocument();
    await userEvent.click(dialog.getByRole('radio', { name: new RegExp(guide.motion) }));
    await expect(dialog.getByRole('radio', { name: guide.motionDirection })).toBeChecked();
    await userEvent.click(dialog.getByRole('radio', { name: guide.imageDirection }));
    await userEvent.click(dialog.getByRole('button', { name: guide.pickVideo }));
    await expect(await dialog.findByText(guide.metadata({ seconds: '8', fps: '30' }))).toBeVisible();
    const end = dialog.getByRole('spinbutton', { name: texts.editVideo.segment.end });
    await expect(end).toHaveValue(5);
    await expect(end).toBeDisabled();
    const start = dialog.getByRole('spinbutton', { name: texts.editVideo.segment.start });
    await userEvent.clear(start);
    await userEvent.type(start, '2');
    await expect(end).toHaveValue(7);
    await userEvent.click(dialog.getByRole('button', { name: guide.pickImage }));
    const phrase = 'Герой повторяет танец, снятый в эталоне.';
    await userEvent.type(dialog.getByRole('textbox', { name: guide.instruction }), phrase);
    await userEvent.click(dialog.getByRole('button', { name: guide.next }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('image_direction 2–7 с, картинок 1, образов 0'), POLL_TIMEOUT);
    await expect(planStep(context, 'description')).toBeNull();
    const prompt = within(planStep(context, 'prompt'));
    await expect(await prompt.findByRole('button', { name: texts.productionWorkflowPanel.continuePrompt }, POLL_TIMEOUT)).toBeEnabled();
    await userEvent.click(prompt.getByRole('button', { name: texts.ownDescriptionDialog.writeOwn }));
    dialog = within(await screen.findByRole('dialog', { name: texts.ownPromptDialog.title({ shot: 'M04' }) }));
    await expect(dialog.getByRole('textbox', { name: texts.ownPromptDialog.prompt })).toHaveValue(phrase);
    await expect(dialog.queryByText(texts.ownPromptDialog.marks.heading)).not.toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: texts.ownDescriptionDialog.save }));
    const request = within(planStep(context, 'request'));
    await userEvent.click(await request.findByRole('button', { name: texts.productionWorkflowPanel.prepareRequest }, POLL_TIMEOUT));
    const payment = await paymentDialog(context);
    await expect(payment.getByLabelText(guide.segment)).toBeVisible();
    await expect(payment.getByLabelText(guide.segment)).toHaveAttribute('src', expect.stringContaining('media/story-video.mp4?v='));
    await expect(payment.getByRole('img')).toBeVisible();
    await expect(payment.getByText(phrase)).toBeInTheDocument();
    await expect(payment.getByText(/motion_control.+test-motion/)).toBeInTheDocument();
    await expect(payment.getByText(/image_direction/)).toBeInTheDocument();
  }
};

export const ShootingAdviceKeyframes: Story = {
  tags: ['ci'],
  name: 'Совет о съёмке · три опоры, ручная смена и подготовка описания',
  parameters: {
    songframe: options(
      {
        references: true,
        shooting: {
          options: [
            { id: 'keyframes:pro', method: 'keyframes', model: 'test-video-pro', keyframeCounts: [1, 2, 3], condition: 'До трёх опор.', unavailable: '' }
          ],
          report: {
            optionId: 'keyframes:pro',
            keyframes: 3,
            reason: 'Промежуточная опора задаёт перевод внимания в глубину.',
            warning: null,
            alternative: null
          }
        }
      },
      '/project/production?shot=M04'
    )
  },
  play: async (context) => {
    const screen = screenOf(context);
    const choice = texts.shootingChoice;
    await shotHeading(context, 'M04');
    const step = within(planStep(context, 'description'));
    const count = () => step.getByRole('combobox', { name: texts.productionWorkflowPanel.keyframes });
    const ask = async () => {
      await userEvent.click(await step.findByRole('button', { name: choice.ask }, POLL_TIMEOUT));
      const confirm = within(await screen.findByRole('dialog', { name: choice.confirmTitle }));
      await userEvent.click(confirm.getByRole('button', { name: choice.ask }));
      await expect(
        await step.findByText(
          choice.withKeyframes(choice.namedOption({ method: texts.referencesMethod.keyframes, model: 'test-video-pro' }), 3),
          {},
          POLL_TIMEOUT
        )
      ).toBeVisible();
    };
    await ask();
    await expect(count()).toHaveTextContent(texts.productionWorkflowPanel.keyframesAuto);
    await userEvent.click(step.getByRole('button', { name: choice.apply }));
    await expect(count()).toHaveTextContent('3');
    await expect(step.getByRole('combobox', { name: choice.model })).toHaveTextContent('test-video-pro');
    await userEvent.click(count());
    await userEvent.click(await screen.findByRole('option', { name: '2' }));
    await expect(count()).toHaveTextContent('2');
    await expect(step.queryByText(choice.applied)).not.toBeInTheDocument();
    await ask();
    await userEvent.click(step.getByRole('button', { name: choice.dismiss }));
    await expect(count()).toHaveTextContent('2');
    await ask();
    await userEvent.click(step.getByRole('button', { name: choice.apply }));
    await userEvent.click(step.getByRole('button', { name: texts.productionWorkflowPanel.prepare }));
    await waitFor(() => expect(screen.getByTestId('production-last-start')).toHaveTextContent('"keyframes":3'), POLL_TIMEOUT);
    await expect(screen.getByTestId('production-last-start')).toHaveTextContent('"shootingModel":"test-video-pro"');
  }
};

export const ShootingAdvice: Story = {
  tags: ['ci'],
  name: 'Способ и модель · отмена, отклонение и применение совета, ручная смена модели',
  parameters: {
    songframe: options(
      {
        references: true,
        shooting: {
          holdFirst: true,
          options: [
            { id: 'keyframes:fast', method: 'keyframes', model: 'test-video-fast', condition: 'Модель принимает две опоры.', unavailable: '' },
            { id: 'references:pro', method: 'references', model: 'test-video-pro', condition: 'Требуется фото локации.', unavailable: '' },
            { id: 'references:fast', method: 'references', model: 'test-video-fast', condition: 'Принимает до трёх фото.', unavailable: '' },
            { id: 'references:short', method: 'references', model: 'test-video-short', condition: '', unavailable: 'Не хватает длительности для окна песни.' }
          ],
          report: {
            optionId: 'references:pro',
            keyframes: null,
            reason: 'При свободной камере проще показать объём комнаты по нескольким ракурсам.',
            warning: 'Точный стык с предыдущим планом может потребовать ручной подгонки.',
            alternative: { optionId: 'keyframes:fast', reason: 'Подойдёт, если важнее точно повторить первый кадр.' }
          }
        }
      },
      '/project/production?shot=M04'
    )
  },
  play: async (context) => {
    const choice = texts.shootingChoice;
    const screen = screenOf(context);
    await shotHeading(context, 'M04');
    const step = () => within(planStep(context, 'description'));
    const model = () => step().getByRole('combobox', { name: choice.model });
    const ask = async () => {
      await userEvent.click(await step().findByRole('button', { name: choice.ask }, POLL_TIMEOUT));
      const confirm = within(await screen.findByRole('dialog', { name: choice.confirmTitle }));
      await userEvent.click(confirm.getByRole('button', { name: choice.ask }));
    };
    await expect(await step().findByRole('combobox', { name: choice.model })).toHaveTextContent(choice.auto);
    await expect(counts(context)).toHaveTextContent('Запусков агента: нет.');
    await ask();
    await userEvent.click(await step().findByRole('button', { name: choice.stop }));
    await expect(await step().findByText(choice.stopped)).toBeVisible();
    await ask();
    await expect(await step().findByText(choice.recommendation, {}, POLL_TIMEOUT)).toBeVisible();
    await expect(step().getByText(/Точный стык/)).toBeVisible();
    await expect(step().getByText(/Подойдёт, если важнее/)).toBeVisible();
    await userEvent.click(step().getByRole('button', { name: choice.dismiss }));
    await expect(model()).toHaveTextContent(choice.auto);
    await expect(step().getByRole('radio', { name: new RegExp(texts.referencesMethod.keyframes) })).toBeChecked();
    await ask();
    await userEvent.click(await step().findByRole('button', { name: choice.apply }, POLL_TIMEOUT));
    await expect(step().getByRole('radio', { name: new RegExp(texts.referencesMethod.references) })).toBeChecked();
    await expect(model()).toHaveTextContent('test-video-pro');
    await expect(step().getByText(choice.applied)).toBeVisible();
    await expect(step().getByText('Требуется фото локации.')).toBeVisible();
    await userEvent.click(model());
    await expect(screen.getByRole('option', { name: /test-video-short.+Не хватает длительности/ })).toHaveAttribute('aria-disabled', 'true');
    await userEvent.click(screen.getByRole('option', { name: /test-video-fast/ }));
    await expect(model()).toHaveTextContent('test-video-fast');
    await expect(step().queryByText(choice.applied)).not.toBeInTheDocument();
    await userEvent.click(step().getByRole('button', { name: texts.productionWorkflowPanel.prepare }));
    await waitFor(() => expect(screen.getByTestId('production-last-start')).toHaveTextContent('"shootingModel":"test-video-fast"'), POLL_TIMEOUT);
    await expect(counts(context)).toHaveTextContent('Запусков агента: prepare:references.');
    await userEvent.click(screen.getByText('M01', { selector: 'p' }));
    await shotHeading(context, 'M01');
    await userEvent.click(screen.getByText('M04', { selector: 'p' }));
    await shotHeading(context, 'M04');
    await expect(await step().findByRole('combobox', { name: choice.model }, POLL_TIMEOUT)).toHaveTextContent(choice.auto);
    await expect(step().getByRole('radio', { name: new RegExp(texts.referencesMethod.keyframes) })).toBeChecked();
  }
};

/** Своё описание по референсам: вместо плана опор — картинки запроса; попытка создаётся способом «По референсам». */
export const ReferencesOwnDescription: Story = {
  tags: ['ci'],
  name: 'По референсам · своё описание с картинками запроса создаёт попытку этого способа',
  parameters: { songframe: options({ references: true }, '/project/production?shot=M04') },
  play: async (context) => {
    const screen = screenOf(context);
    const own = texts.ownDescriptionDialog;
    await shotHeading(context, 'M04');
    const step = () => within(planStep(context, 'description'));
    await userEvent.click(await step().findByRole('radio', { name: new RegExp(texts.referencesMethod.references) }, POLL_TIMEOUT));
    const write = step().getByRole('button', { name: own.writeOwn });
    await expect(write).toHaveAttribute('title', own.writeOwnReferencesHint);
    await userEvent.click(write);
    const dialog = within(await screen.findByRole('dialog', { name: own.title({ shot: 'M04' }) }));
    await expect(dialog.queryByText(own.frames)).not.toBeInTheDocument();
    await userEvent.type(dialog.getByLabelText(own.description), 'Герой проходит через двор к воротам.');
    // Без картинки места Go отклоняет описание: окно остаётся открытым с причиной.
    await userEvent.click(dialog.getByLabelText(own.images));
    await userEvent.click(await screen.findByRole('option', { name: 'source/heroes/story-image.png' }));
    await userEvent.click(dialog.getByRole('button', { name: own.save }));
    await expect(await dialog.findByText(/Среди картинок нет места/, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await userEvent.click(dialog.getByLabelText(own.images));
    await userEvent.click(await screen.findByRole('option', { name: 'source/places/story-image.png' }));
    await userEvent.click(dialog.getByRole('button', { name: own.save }));
    await waitFor(
      () =>
        expect(counts(context)).toHaveTextContent(
          'Своих описаний: Герой проходит через двор к воротам. (references: source/heroes/story-image.png, source/places/story-image.png).'
        ),
      POLL_TIMEOUT
    );
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument(), POLL_TIMEOUT);
    // Принятое описание попытки по референсам тоже исправляется вручную.
    const description = within(planStep(context, 'description'));
    await userEvent.click(await description.findByRole('button', { name: new RegExp(steps.titles.description) }, POLL_TIMEOUT));
    await userEvent.click(await description.findByRole('button', { name: own.edit }));
    const edit = within(await screen.findByRole('dialog', { name: own.title({ shot: 'M04' }) }));
    await expect(edit.getByLabelText(own.description)).toHaveValue('Герой проходит через двор к воротам.');
    await expect(edit.getByAltText(/^R02 · /)).toBeInTheDocument();
  }
};

/** Попытка плана без поддержки референсов провайдером: выбора способа нет, описание как прежде. */
export const ReferencesMethodUnavailable: Story = {
  name: 'По референсам · провайдер не умеет: выбора способа нет',
  parameters: { songframe: options({}, '/project/production?shot=M04') },
  play: async (context) => {
    await shotHeading(context, 'M04');
    const step = within(planStep(context, 'description'));
    await expect(await step.findByRole('button', { name: texts.productionWorkflowPanel.prepare }, POLL_TIMEOUT)).toBeEnabled();
    await expect(step.queryByText(texts.referencesMethod.heading)).not.toBeInTheDocument();
  }
};

function referencesShots(approved: boolean, overrides: Partial<Parameters<typeof referencesPackage>[1]> = {}): ShotProduction[] {
  const attempt = referencesPackage(approved, overrides);
  return baseShots({ stageLabel: attempt.stageLabel, attention: attempt.pendingDecision?.question ?? null, packages: [attempt] });
}

/** Шаг «Референсы»: кандидаты ждут утверждения; убрать, заменить своим файлом и утвердить; последний не убирается. */
export const ReferencesStep: Story = {
  tags: ['ci'],
  name: 'По референсам · шаг «Референсы»: кандидаты, убрать, свой файл и утверждение',
  parameters: { songframe: options({ references: true, shots: () => referencesShots(false) }) },
  play: async (context) => {
    const refs = texts.packageReferences;
    await shotHeading(context, 'M02');
    await expect(await screenOf(context).findByText(steps.now({ text: steps.approveReferences }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const step = () => within(planStep(context, 'references'));
    await expect(planStep(context, 'frames')).toBeNull();
    await expect(await step().findByText(refs.heading({ approved: 0, references: 3 }))).toBeInTheDocument();
    // Название: роль «Начало», «Место: …» или имя сущности из кастинга.
    await expect(await step().findByText(refs.title({ id: 'R01', name: refs.start }))).toBeInTheDocument();
    await expect(await step().findByText(refs.title({ id: 'R02', name: 'Фёдор' }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(step().getByText(refs.title({ id: 'R03', name: refs.placeOf({ name: 'Старые ворота' }) }))).toBeInTheDocument();
    await expect(step().getAllByText(refs.candidate)).toHaveLength(3);
    // Убрать лишний.
    await userEvent.click(step().getAllByRole('button', { name: refs.remove })[2]);
    await waitFor(() => expect(counts(context)).toHaveTextContent('Действий с референсами: убрать R03.'), POLL_TIMEOUT);
    await expect(await step().findByText(refs.heading({ approved: 0, references: 2 }))).toBeInTheDocument();
    // Свой файл заменяет референс и сразу утверждён.
    await userEvent.click(step().getAllByRole('button', { name: refs.own })[1]);
    await waitFor(() => expect(counts(context)).toHaveTextContent('заменить R02'), POLL_TIMEOUT);
    await expect(await step().findByText(refs.heading({ approved: 1, references: 2 }))).toBeInTheDocument();
    await expect(step().getAllByText(refs.approved)).toHaveLength(1);
    await expect(step().getAllByText(refs.candidate)).toHaveLength(1);
    // Утверждение всех открывает видеопромпт.
    await userEvent.click(step().getByRole('button', { name: refs.approve }));
    await expect(await screenOf(context).findByText(steps.now({ text: steps.preparePrompt }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(within(planStep(context, 'references')).queryByRole('button', { name: refs.approve })).not.toBeInTheDocument();
  }
};

/** Один референс: убрать его нельзя, причина в подсказке. */
export const ReferencesLastOne: Story = {
  name: 'По референсам · последний референс не убирается',
  parameters: {
    songframe: options({
      references: true,
      shots: () => {
        const attempt = referencesPackage(false);
        return baseShots({ stageLabel: attempt.stageLabel, attention: null, packages: [{ ...attempt, references: attempt.references!.slice(0, 1) }] });
      }
    })
  },
  play: async (context) => {
    const refs = texts.packageReferences;
    await shotHeading(context, 'M02');
    const remove = await within(planStep(context, 'references')).findByRole('button', { name: refs.remove }, POLL_TIMEOUT);
    await expect(remove).toBeDisabled();
    await userEvent.hover(remove.parentElement!);
    await expect(await screenOf(context).findByRole('tooltip')).toHaveTextContent(refs.lastReason);
  }
};

/** Единственная картинка места: убрать её нельзя, причина в подсказке; героя рядом убрать можно. */
export const ReferencesOnlyPlace: Story = {
  tags: ['ci'],
  name: 'По референсам · единственная картинка места не убирается',
  parameters: {
    songframe: options({
      references: true,
      shots: () => {
        const attempt = referencesPackage(false);
        return baseShots({ stageLabel: attempt.stageLabel, attention: null, packages: [{ ...attempt, references: attempt.references!.slice(1) }] });
      }
    })
  },
  play: async (context) => {
    const refs = texts.packageReferences;
    await shotHeading(context, 'M02');
    const step = within(planStep(context, 'references'));
    // Кнопки доступны после загрузки состояния плана: элементы ищутся заново, пока героя нельзя убрать.
    const removes = () => step.getAllByRole('button', { name: refs.remove });
    await waitFor(() => expect(removes()[0]).toBeEnabled(), POLL_TIMEOUT);
    await expect(removes()[1]).toBeDisabled();
    await userEvent.hover(removes()[1].parentElement!);
    await expect(await screenOf(context).findByRole('tooltip')).toHaveTextContent(refs.placeReason);
    // «Сгенерировать» у картинки места открывает окно генерации с текстом «то же место без людей».
    await userEvent.click(step.getAllByRole('button', { name: refs.generate })[1]);
    const dialog = within(await screenOf(context).findByRole('dialog', {}, POLL_TIMEOUT));
    await expect(await dialog.findByRole('textbox', { name: sourcesTexts.referenceImagePrompt })).toHaveValue(refs.generatePlacePrompt);
  }
};

/** Референсы утверждены: следующий шаг — видеопромпт; способа генерации провайдер/вручную у такой попытки нет. */
export const ReferencesApproved: Story = {
  tags: ['ci'],
  name: 'По референсам · все утверждены: дальше видеопромпт, итог шага и без выбора способа генерации',
  parameters: { songframe: options({ references: true, shots: () => referencesShots(true) }) },
  play: async (context) => {
    await shotHeading(context, 'M02');
    await expect(await screenOf(context).findByText(steps.now({ text: steps.preparePrompt }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const references = within(planStep(context, 'references'));
    await expect(await references.findByText(steps.referencesSummary({ approved: 3, references: 3 }))).toBeInTheDocument();
    await expect(within(planStep(context, 'description')).queryByText(steps.descriptionReferencesSummary({ references: 3, seconds: 5 }))).toBeInTheDocument();
    await expect(
      await within(planStep(context, 'prompt')).findByRole('button', { name: texts.productionWorkflowPanel.continuePrompt }, POLL_TIMEOUT)
    ).toBeEnabled();
    await expect(screenOf(context).queryByText(texts.generationMethod.heading)).not.toBeInTheDocument();
  }
};

/**
 * Решение о полученном видео попытки по опорам: «Принять» отдельно, «Что не так?» — три варианта с последствием под
 * каждым; правка у провайдера без режима правки выключена с причиной, а «Собрать пробу стыков» стоит у видео, вне решения.
 */
function draftResult() {
  const pkg = receivedPackage('video', { question: true });
  pkg.request!.draft = { expireTip: 'до 3 ноября' };
  pkg.request!.parameters.resolution = '480p';
  return pkg;
}

export const OrderFinal: Story = {
  tags: ['ci'],
  name: 'Черновик 480p · заказ финала, отмена оплаты и повторное открытие',
  parameters: { songframe: options({ shots: () => baseShots({ stageLabel: 'Результат получен', packages: [draftResult()], attention: null }) }) },
  play: async (context) => {
    const screen = screenOf(context);
    const draft = texts.videoDraft;
    await shotHeading(context, 'M02');
    const result = within(planStep(context, 'result'));
    await expect(await result.findByText(draft.expires('до 3 ноября'))).toBeVisible();
    await expect(result.queryByRole('button', { name: texts.verdictLabels.accept })).not.toBeInTheDocument();
    await expect(result.queryByRole('button', { name: texts.resultDecision.edit })).not.toBeInTheDocument();
    for (const name of [texts.resultDecision.retry, texts.resultDecision.revise, texts.verdictLabels.review]) {
      await expect(result.getByRole('button', { name })).toBeEnabled();
    }
    await userEvent.click(result.getByRole('button', { name: draft.order }));
    await expect(await screen.findByText(draft.final, {}, POLL_TIMEOUT)).toBeVisible();
    const request = within(planStep(context, 'request'));
    await expect(planStep(context, 'prompt')).toBeNull();
    await expect(request.queryByRole('button', { name: texts.requestChangeDialog.open })).not.toBeInTheDocument();
    await expect(request.queryByText(texts.packageRequest.probeTitle)).not.toBeInTheDocument();
    await expect(request.getByLabelText(draft.source('demo-video-01'))).toBeVisible();
    await userEvent.click(request.getByRole('button', { name: texts.verdictLabels.send }));
    const payment = within(await screen.findByRole('dialog', { name: draft.confirm }));
    await waitFor(() => expect(payment.getByText(draft.finalHint)).toBeVisible());
    await waitFor(() => expect(payment.getByRole('button', { name: texts.sendRequestDialog.confirm })).toBeEnabled());
    await userEvent.click(payment.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await userEvent.click(attemptSelect(context));
    await userEvent.click(await screen.findByRole('option', { name: /Результат получен/ }));
    await userEvent.click(await screen.findByRole('button', { name: draft.order }));
    await expect(await screen.findByText(draft.final)).toBeVisible();
    await userEvent.click(attemptSelect(context));
    await expect(await screen.findAllByRole('option', { name: /Запрос подготовлен/ })).toHaveLength(1);
    await userEvent.keyboard('{Escape}');
  }
};

export const SheetFinalResult: Story = {
  name: 'По листу · начало участка переведённого финала',
  tags: ['ci'],
  parameters: {
    songframe: options({
      resultMedia: { seconds: 10, width: 1920, height: 1080, frameRate: '24/1', sheetStart: 15 },
      shots: () => {
        const pkg = finalPackage(draftResult(), 'downloaded');
        pkg.request!.sheet = { path: '/mock/story-frame-a.png', notes: '' };
        return baseShots({ stageLabel: 'Результат получен', packages: [pkg], attention: null });
      }
    })
  },
  play: async (context) => {
    await shotHeading(context, 'M02');
    await userEvent.click(await within(planStep(context, 'result')).findByRole('button', { name: texts.verdictLabels.accept }));
    const dialog = within(await screenOf(context).findByRole('dialog'));
    await waitFor(() => expect(dialog.getByRole('spinbutton', { name: texts.acceptResultDialog.cutStart })).toHaveValue(15));
  }
};

export const FinalResult: Story = {
  name: 'Финал 1080p · приёмка по решению автора без повтора перевода',
  tags: ['ci'],
  parameters: {
    songframe: options({ shots: () => baseShots({ stageLabel: 'Результат получен', packages: [finalPackage(draftResult(), 'downloaded')], attention: null }) })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M02');
    await expect(await within(planStep(context, 'result')).findByText(texts.videoDraft.final, {}, POLL_TIMEOUT)).toBeVisible();
    const result = within(planStep(context, 'result'));
    await expect(result.queryByRole('button', { name: texts.resultDecision.retry })).not.toBeInTheDocument();
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await userEvent.click(result.getByRole('button', { name: texts.verdictLabels.accept }));
    await expect(await screen.findByRole('dialog', { name: texts.acceptResultDialog.title({ shot: 'M02' }) }, POLL_TIMEOUT)).toBeVisible();
  }
};

export const ResultDecision: Story = {
  tags: ['ci'],
  name: 'Результат · «Принять» отдельно, «Что не так?» с последствиями, правка выключена с причиной',
  parameters: {
    songframe: options({
      shots: () => {
        const attempt = { ...receivedPackage('video', { question: true }), relative: 'plan/batches/M02-attempt-01' };
        return baseShots({ stageLabel: attempt.stageLabel, attention: attempt.pendingDecision?.question ?? null, packages: [attempt] });
      }
    })
  },
  play: async (context) => {
    await shotHeading(context, 'M02');
    const result = within(planStep(context, 'result'));
    const decision = within(await result.findByRole('alert', {}, POLL_TIMEOUT));
    await expect(decision.getByRole('button', { name: texts.verdictLabels.accept })).toBeEnabled();
    await expect(decision.getByText(texts.resultDecision.wrong)).toBeVisible();
    await expect(decision.getByRole('button', { name: texts.resultDecision.edit })).toBeDisabled();
    await expect(decision.getByText(texts.resultDecision.editEffect)).toBeVisible();
    await expect(decision.getByRole('button', { name: texts.resultDecision.retry })).toBeEnabled();
    await expect(decision.getByText(texts.resultDecision.retryEffect({ inputs: 'frames' }))).toBeVisible();
    await expect(decision.getByText(texts.resultDecision.reviseEffect({ references: false }))).toBeVisible();
    await expect(decision.queryByRole('button', { name: texts.verdictLabels.review })).not.toBeInTheDocument();
    await expect(result.getByRole('button', { name: texts.verdictLabels.review })).toBeEnabled();
    // «Переписать постановку» открывает замечание с подсказкой про «Исправить деталь».
    await userEvent.click(decision.getByRole('button', { name: texts.resultDecision.revise }));
    await expect(await decision.findByText(texts.resultDecision.noteHint)).toBeVisible();
  }
};

/** Результат попытки по референсам: повтор называет картинки, а не опоры; проверки видео агентом нет — сравнивать не с чем. */
export const ReferencesResult: Story = {
  tags: ['ci'],
  name: 'По референсам · результат: повтор «те же картинки», без проверки видео агентом',
  parameters: {
    songframe: options({
      references: true,
      shots: () => {
        const received = receivedPackage('video', { question: true });
        const attempt = referencesPackage(true, {
          stage: received.stage,
          stageLabel: received.stageLabel,
          request: received.request,
          pendingDecision: received.pendingDecision,
          resultToken: received.resultToken,
          preview: received.preview
        });
        return baseShots({ stageLabel: attempt.stageLabel, attention: attempt.pendingDecision?.question ?? null, packages: [attempt] });
      }
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M02');
    const result = within(planStep(context, 'result'));
    await expect(await result.findByText(texts.resultDecision.retryEffect({ inputs: 'references' }), {}, POLL_TIMEOUT)).toBeVisible();
    await expect(result.getByText(texts.resultDecision.reviseEffect({ references: true }))).toBeVisible();
    await expect(screen.queryByRole('region', { name: videoReviewTexts.heading })).not.toBeInTheDocument();
  }
};

// Подтверждение открывается из шага запроса. Оценка локальная, отправка из этой модели запрещена.
async function paymentDialog(context: Context) {
  const request = within(planStep(context, 'request'));
  await userEvent.click(request.getByRole('button', { name: texts.verdictLabels.send }));
  const dialog = within(await screenOf(context).findByRole('dialog', { name: texts.sendRequestDialog.title }));
  await waitFor(() => expect(dialog.getByText(`${generationTexts.estimate({ cost: 12, balance: 100 })} По таблице от 29.11.2026.`)).toBeVisible());
  await expect(dialog.getByText(texts.sendRequestDialog.paymentDescription({ providerTitle: testProviderInfo.title }))).toBeVisible();
  await expect(dialog.getByRole('button', { name: texts.sendRequestDialog.confirm })).toBeEnabled();
  await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  return dialog;
}

/** Запрос попытки по референсам: входы image_N подписаны ролью — «Начало» и именем героя или места. */
export const ReferencesRequest: Story = {
  tags: ['ci'],
  name: 'По референсам · запрос: входы подписаны ролью референса',
  parameters: {
    songframe: options({
      references: true,
      shots: () => {
        const source = preparedPackage();
        const attempt = referencesPackage(true, {
          stage: 'request_choice',
          stageLabel: 'Запрос подготовлен',
          prompt: { ...source.prompt!, text: 'Камера плавно приближается к [#R02] у [#R03].', approved: true },
          request: {
            ...source.request!,
            inputs: [
              { slot: 'image_1', role: 'Начало', path: 'references/R01.png', imagePath: '/mock/story-frame-a.png' },
              { slot: 'image_2', role: 'Фёдор', path: 'references/R02.png', imagePath: '/mock/story-frame-square.png' },
              { slot: 'image_3', role: 'Место: Старые ворота', path: 'references/R03.png', imagePath: '/mock/story-frame-b.png' }
            ]
          },
          pendingDecision: source.pendingDecision,
          decision: { stage: 'prompt_review', verdict: 'approve' }
        });
        return baseShots({ stageLabel: attempt.stageLabel, attention: attempt.pendingDecision?.question ?? null, packages: [attempt] });
      }
    })
  },
  play: async (context) => {
    await shotHeading(context, 'M02');
    const step = within(planStep(context, 'request'));
    await expect(await step.findByText('Начало (Изображение 1): references/R01.png', {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(step.getByText('Фёдор (Изображение 2): references/R02.png')).toBeInTheDocument();
    await expect(step.getByText('Место: Старые ворота (Изображение 3): references/R03.png')).toBeInTheDocument();
    const dialog = await paymentDialog(context);
    await expect(dialog.getAllByRole('img').map((image) => image.getAttribute('alt'))).toEqual([
      'Начало (Изображение 1)',
      'Фёдор (Изображение 2)',
      'Место: Старые ворота (Изображение 3)'
    ]);
  }
};

// Правка готового видео: провайдер правит ролики (options.edit), попытка правки идёт путём «Правка» → «Видеопромпт» → «Запрос» → «Генерация» → «Результат».
const editOptions = (model: Partial<ProductionPageModelOptions> = {}) =>
  options({
    edit: {},
    savedLooks: { heroes: [{ code: 'hero', name: 'Фёдор' }], looks: [{ id: '7', name: 'Фёдор в куртке' }], bindings: { hero: { look: '7' } } },
    ...model
  });
const editShots = (attempt: ReturnType<typeof editPackage>): ShotProduction[] =>
  baseShots({ stageLabel: attempt.stageLabel, attention: attempt.pendingDecision?.question ?? null, packages: [attempt] });

/** Попытка правки до видеопромпта: итог шага «Правка», просмотр участка и просьбы, «Подготовить видеопромпт» и метки входов своего промпта. */
export const EditPromptStep: Story = {
  tags: ['ci'],
  name: 'Правка видео · путь попытки: шаг «Правка» для чтения, видеопромпт со своими метками',
  parameters: { songframe: editOptions({ shots: () => editShots(editPackage()) }) },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M02');
    await expect(await screen.findByText(steps.now({ text: steps.preparePrompt }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Нет шагов описания и опор; у шага «Правка» итог — участок, источник и число картинок.
    await expect(planStep(context, 'description')).toBeNull();
    await expect(planStep(context, 'frames')).toBeNull();
    const edit = within(planStep(context, 'edit'));
    await expect(edit.getByText(steps.editSummary({ seconds: '6', from: steps.editFromOriginal, images: 1, looks: 0 }))).toBeVisible();
    await userEvent.click(edit.getByRole('button', { name: new RegExp(steps.titles.edit) }));
    await expect(await edit.findByText(texts.packageEdit.segment({ start: '1', end: '7', seconds: '6' }))).toBeVisible();
    await expect(edit.getByText('Убрать шарф с героя')).toBeVisible();
    await expect(edit.getByLabelText(texts.packageEdit.player)).toBeInTheDocument();
    // Картинка героя подписана его именем из кастинга.
    await expect(await edit.findByText(texts.packageEdit.imageTitle({ id: 'R01', name: 'Фёдор' }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    // Описание, подготовленное агентом, к правке не относится: способа генерации тоже не предлагается.
    await expect(screen.queryByText(texts.generationMethod.heading)).not.toBeInTheDocument();
    const prompt = within(planStep(context, 'prompt'));
    await expect(await prompt.findByRole('button', { name: texts.productionWorkflowPanel.continuePrompt }, POLL_TIMEOUT)).toBeEnabled();
    await userEvent.click(prompt.getByRole('button', { name: texts.ownDescriptionDialog.writeOwn }));
    const own = within(await screen.findByRole('dialog', { name: texts.ownPromptDialog.title({ shot: 'M02' }) }));
    // Метки: исходное видео, картинка правки и герой с образом; метка встаёт в позицию курсора.
    await userEvent.click(own.getByRole('button', { name: texts.ownPromptDialog.marks.video }));
    await userEvent.click(own.getByRole('button', { name: texts.ownPromptDialog.marks.picture({ id: 'R01', name: 'Фёдор' }) }));
    await expect(own.getByRole('textbox', { name: texts.ownPromptDialog.prompt })).toHaveValue('[#V01] [#R01]');
    await userEvent.click(await own.findByRole('button', { name: savedLooksTexts.markLabel({ name: 'Фёдор' }) }, POLL_TIMEOUT));
    await expect(own.getByRole('textbox', { name: texts.ownPromptDialog.prompt })).toHaveValue('[#V01] [#R01] [@hero]');
  }
};

/** Запрос попытки правки: первый вход — исходное видео, плашки пробы нет. */
export const EditRequest: Story = {
  tags: ['ci'],
  name: 'Правка видео · запрос: исходное видео первым входом, без совета о пробе',
  parameters: {
    songframe: editOptions({
      shots: () => {
        const source = preparedPackage();
        return editShots(
          editPackage({
            stage: 'request_choice',
            stageLabel: 'Запрос подготовлен',
            prompt: { ...source.prompt!, text: 'В [#V01] убрать шарф с героя из [#R01].', approved: true },
            request: {
              ...source.request!,
              inputs: [
                { slot: 'video_1', role: 'Исходное видео правки', path: 'inputs/01.mp4', imagePath: STORY_VIDEO_PATH },
                { slot: 'image_1', role: 'Референс', path: 'inputs/02.png', imagePath: STORY_IMAGE_PATH }
              ]
            },
            pendingDecision: source.pendingDecision,
            decision: { stage: 'prompt_review', verdict: 'approve' }
          })
        );
      }
    })
  },
  play: async (context) => {
    await shotHeading(context, 'M02');
    const step = within(planStep(context, 'request'));
    await expect(await step.findByText(/Исходное видео правки.*: inputs\/01\.mp4/, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(step.queryByText(texts.packageRequest.probeTitle)).not.toBeInTheDocument();
    await expect(step.queryByText(/720p/)).not.toBeInTheDocument();
    const dialog = await paymentDialog(context);
    await expect(dialog.getByText('Участок: 1–7 с (6 с)')).toBeVisible();
    await expect(dialog.getByText(/Исходное видео правки.*: inputs\/01\.mp4/)).toBeVisible();
    await expect(dialog.getAllByRole('img')).toHaveLength(1);
    await expect(dialog.getByRole('img', { name: 'Референс (Изображение 1)' })).toBeVisible();
  }
};

/** Результат попытки правки: «Исправить деталь» остаётся, «Доработать» и проверка видео агентом не предлагаются; правка из правки. */
export const EditResultFix: Story = {
  tags: ['ci'],
  name: 'Правка видео · результат: «Исправить деталь» из результата, без «Доработать» и проверки агентом',
  parameters: {
    songframe: editOptions({
      shots: () =>
        editShots({
          ...receivedPackage('video'),
          ...editPackage(),
          request: receivedPackage('video').request,
          stage: 'downloaded',
          stageLabel: 'Результат получен'
        })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M02');
    const result = within(planStep(context, 'result'));
    await expect(await result.findByRole('button', { name: texts.verdictLabels.accept }, POLL_TIMEOUT)).toBeEnabled();
    await expect(result.getByRole('button', { name: texts.verdictLabels.retry })).toBeInTheDocument();
    await expect(result.getByText(texts.resultDecision.retryEffect({ inputs: 'edit' }))).toBeVisible();
    await expect(result.queryByRole('button', { name: texts.resultDecision.revise })).not.toBeInTheDocument();
    await expect(screen.queryByRole('region', { name: videoReviewTexts.heading })).not.toBeInTheDocument();
    // Правка — вариант ряда «Что не так?»; отдельной кнопки под решением нет.
    await expect(result.getAllByRole('button', { name: texts.resultDecision.edit })).toHaveLength(1);
    await userEvent.click(result.getByRole('button', { name: texts.editVideo.open }));
    const dialog = within(await screen.findByRole('dialog', { name: texts.editVideo.title({ shot: 'M02' }) }));
    // У результата исходник один: выбора видео нет, участок — весь оригинал попытки.
    await expect(await dialog.findByText(texts.editVideo.attemptSource)).toBeVisible();
    await expect(dialog.queryByRole('radio')).not.toBeInTheDocument();
    await waitFor(() => expect(dialog.getByRole('spinbutton', { name: texts.editVideo.segment.end })).toHaveValue(8));
    await userEvent.type(dialog.getByRole('textbox', { name: new RegExp(texts.editVideo.request.label) }), 'Сделать небо пасмурным');
    const end = dialog.getByRole('spinbutton', { name: texts.editVideo.segment.end });
    const startEdit = () => dialog.getByRole('button', { name: texts.editVideo.start });
    await expect(startEdit()).toBeEnabled();
    await userEvent.type(end, '9');
    await expect(end).toHaveValue(89);
    await expect(end).toHaveAttribute('aria-invalid', 'true');
    await expect(startEdit()).toBeDisabled();
    await expect(counts(context)).toHaveTextContent('Правок: нет.');
    await userEvent.clear(end);
    await userEvent.type(end, '8');
    await expect(startEdit()).toBeEnabled();
    await userEvent.click(startEdit());
    // Новая попытка открывается на видеопромпте; прежняя не меняется.
    await waitFor(() => expect(counts(context)).toHaveTextContent('Правок: попытка 0–8 с, картинок 0, образов 0: Сделать небо пасмурным.'), POLL_TIMEOUT);
    await expect(await screen.findByText(texts.editVideo.started)).toBeInTheDocument();
    await expect(await screen.findByText(steps.now({ text: steps.preparePrompt }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    const summary = within(planStep(context, 'edit'));
    await expect(
      await summary.findByText(steps.editSummary({ seconds: '8', from: steps.editFromAttempt({ number: '1' }), images: 0, looks: 0 }))
    ).toBeVisible();
  }
};

/** Принятый комплект: «Исправить деталь» рядом с «Изменить участок», выбор видео без значения по умолчанию, новая попытка правки. */
export const EditFromKit: Story = {
  tags: ['ci'],
  name: 'Правка видео · принятый комплект: выбор видео и новая попытка',
  parameters: { songframe: acceptedOptions({ edit: { runMs: 600 } }) },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(texts.acceptedKit.heading, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(screen.getByRole('button', { name: texts.acceptedKit.recut })).toBeInTheDocument();
    await userEvent.click(await screen.findByRole('button', { name: texts.editVideo.open }));
    const dialog = within(await screen.findByRole('dialog', { name: texts.editVideo.title({ shot: 'M01' }) }));
    for (const radio of await dialog.findAllByRole('radio')) await expect(radio).not.toBeChecked();
    await userEvent.click(dialog.getByRole('radio', { name: new RegExp(texts.editVideo.choice.accepted) }));
    await userEvent.type(dialog.getByRole('textbox', { name: new RegExp(texts.editVideo.request.label) }), 'Убрать шарф');
    await userEvent.click(dialog.getByRole('button', { name: texts.editVideo.start }));
    await expect(dialog.getByRole('button', { name: texts.editVideo.start })).toBeDisabled();
    await expect(dialog.getByRole('textbox', { name: new RegExp(texts.editVideo.request.label) })).toHaveValue('Убрать шарф');
    await waitFor(() => expect(counts(context)).toHaveTextContent('Правок: accepted 0–6.5 с, картинок 0, образов 0: Убрать шарф.'), POLL_TIMEOUT);
    await expect(await screen.findByText(steps.now({ text: steps.preparePrompt }), {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(
      within(planStep(context, 'edit')).getByText(steps.editSummary({ seconds: '6,5', from: steps.editFromAccepted, images: 0, looks: 0 }))
    ).toBeVisible();
  }
};

/** Провайдер видео не правит ролики: у принятого комплекта кнопки «Исправить деталь» нет (в решении о результате она выключена с причиной). */
export const EditUnavailable: Story = {
  name: 'Правка видео · у провайдера нет режима правки: кнопки нет',
  parameters: { songframe: acceptedOptions() },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByText(texts.acceptedKit.heading, {}, POLL_TIMEOUT)).toBeInTheDocument();
    await expect(screen.getByRole('button', { name: texts.acceptedKit.recut })).toBeInTheDocument();
    await expect(screen.queryByRole('button', { name: texts.editVideo.open })).not.toBeInTheDocument();
  }
};

/** Предупреждение относится к незавершённой попытке; путь исправления — на шаге описания. */
export const ChangedContinuitySource: Story = {
  tags: ['ci'],
  name: 'Изменён источник картинки · новый запрос остановлен, описание можно доработать',
  parameters: {
    songframe: options({
      shots: () => baseShots({ packages: [{ ...preparedPackage(), problems: [PANEL_ORIGIN_PROBLEM] }] }),
      workflowView: () => ({
        canContinue: false,
        canRevise: true,
        reviseStage: 'description' as const,
        problems: [PANEL_ORIGIN_PROBLEM],
        reasons: { prepare: null, continue: PANEL_ORIGIN_PROBLEM, frames: PANEL_ORIGIN_PROBLEM }
      })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findAllByText(PANEL_ORIGIN_PROBLEM)).not.toHaveLength(0);
    const description = within(planStep(context, 'description'));
    await userEvent.click(await description.findByRole('button', { name: new RegExp(steps.titles.description) }, POLL_TIMEOUT));
    await expect(await description.findByRole('button', { name: texts.productionWorkflowPanel.reviseOpenFor.description })).toBeVisible();
    await userEvent.click(description.getByRole('button', { name: texts.productionWorkflowPanel.reviseOpenFor.description }));
    await expect(await description.findByRole('textbox', { name: texts.productionWorkflowPanel.noteFor.description })).toBeVisible();
  }
};

/** Постоянная ошибка принадлежит карточке плана и переживает другое уведомление. */
export const AcceptedPlanRecutFailure: Story = {
  tags: ['ci'],
  name: 'Принятый план · ошибка нового участка остаётся на странице',
  parameters: { songframe: acceptedOptions({ acceptedKit: manualKit, failRecut: true }) },
  play: async (context) => {
    const screen = screenOf(context);
    await userEvent.click(await screen.findByRole('button', { name: texts.acceptedKit.recut }, POLL_TIMEOUT));
    const dialog = within(await screen.findByRole('dialog'));
    const end = dialog.getByRole('spinbutton', { name: texts.acceptResultDialog.cutEnd });
    await userEvent.clear(end);
    await userEvent.type(end, '179');
    const confirm = () => dialog.getByRole('button', { name: texts.acceptResultDialog.recutConfirm });
    await expect(confirm()).toBeDisabled();
    await expect(counts(context)).toHaveTextContent('Новых участков: 0');
    await userEvent.click(dialog.getByRole('button', { name: texts.acceptResultDialog.fitEnd }));
    await userEvent.click(confirm());
    await dialog.findByText(/Не удалось опубликовать новый участок/, {}, POLL_TIMEOUT);
    await expect(dialog.getByRole('spinbutton', { name: texts.acceptResultDialog.cutEnd })).toHaveValue(180);
    await expect(confirm()).toBeEnabled();
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    const failed = await waitFor(() => {
      const alert = screen.getByText('Участок M01').closest('[role="alert"]') as HTMLElement;
      expect(alert).toHaveTextContent('Не удалось опубликовать новый участок. Прежний комплект сохранён.');
      return alert;
    }, POLL_TIMEOUT);
    // Новое уведомление вытесняет прежнее всплывающее, но ошибка задания остаётся у плана.
    await userEvent.click(screen.getByRole('button', { name: texts.acceptedKit.copy }));
    await expect(failed).toHaveTextContent('Не удалось опубликовать новый участок. Прежний комплект сохранён.');
    await expect(within(failed).getByRole('link', { name: commonTexts.job.openLog })).toBeInTheDocument();
    const accepted = screen.getByText(texts.productionShotCard.acceptedVideo).closest('.MuiChip-root')!.parentElement!;
    await expect(accepted.querySelector('video')!.src).toContain('?v=accepted-v1');
    await expect(screen.getByRole('button', { name: texts.acceptedKit.recut })).toBeEnabled();
  }
};

export const DerivedSourceVersion: Story = {
  tags: ['ci'],
  name: 'Производный план · новая версия источника при открытой странице',
  parameters: { songframe: options({ shots: () => baseShots(), derived: { sourceChangeOnPoll: true } }, '/project/production?shot=M03') },
  play: async (context) => {
    const source = () => context.canvasElement.querySelector('video[aria-label="Принятый клип источника"]') as HTMLVideoElement;
    await waitFor(() => expect(source()?.src).toContain('?v=source-v1'));
    const before = source();
    before.currentTime = 1;
    await waitFor(() => expect(source().src).toContain('?v=source-v2'), POLL_TIMEOUT);
    await expect(source()).not.toBe(before);
    await expect(source().currentTime).toBe(0);
  }
};

export const DerivedTargetConfirmation: Story = {
  tags: ['ci'],
  name: 'Производный план · подтверждение замены показанного целевого комплекта',
  parameters: {
    songframe: options(
      {
        shots: () => baseShots().map((shot) => (shot.id === 'M02' ? { ...shot, derivedFrom: 'M01' } : shot)),
        derived: { view: { preview: derivedPreview(), hasAsset: false, targetExists: true, targetVersion: 'unrecognized-target' } }
      },
      '/project/production?shot=M02'
    )
  },
  play: async (context) => {
    const screen = screenOf(context);
    await userEvent.click(await screen.findByRole('button', { name: derivedShotTexts.replace }, POLL_TIMEOUT));
    const dialog = within(await screen.findByRole('dialog', { name: derivedShotTexts.replaceTitle }));
    await expect(dialog.getByText(derivedShotTexts.replaceDescription({ shot: 'M02' }))).toBeVisible();
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: derivedShotTexts.replaceTitle })).toBeNull());
  }
};

export const DerivedFailedRebuildKeepsPreview: Story = {
  tags: ['ci'],
  name: 'Производный план · сбой пересборки сохраняет последнюю пробу',
  parameters: {
    songframe: options(
      {
        shots: () => baseShots().map((shot) => (shot.id === 'M02' ? { ...shot, derivedFrom: 'M01' } : shot)),
        derived: { view: { preview: derivedPreview(), hasAsset: false }, failBuildOnce: true }
      },
      '/project/production?shot=M02'
    )
  },
  play: async (context) => {
    const screen = screenOf(context);
    const video = () => context.canvasElement.querySelector(`video[aria-label="${derivedShotTexts.previewVideo}"]`) as HTMLVideoElement;
    await screen.findByText(derivedShotTexts.preview, {}, POLL_TIMEOUT);
    const previous = video().src;
    await userEvent.click(await screen.findByRole('button', { name: derivedShotTexts.rebuild }, POLL_TIMEOUT));
    await waitFor(() => expect(screen.getByRole('button', { name: derivedShotTexts.accept })).toBeDisabled(), POLL_TIMEOUT);
    await expect(video().src).toBe(previous);
    await screen.findByText(DERIVED_BUILD_FAILURE, {}, POLL_TIMEOUT);
    await expect(video().src).toBe(previous);
    await waitFor(() => expect(screen.getByRole('button', { name: derivedShotTexts.accept })).toBeEnabled(), POLL_TIMEOUT);
    // Возврат на план вновь читает последнее задание и прежнюю пробу из одной модели API.
    await userEvent.click(screen.getByText('M01', { selector: 'p' }));
    await shotHeading(context, 'M01');
    await userEvent.click(screen.getByText('M02', { selector: 'p' }));
    await screen.findByText(derivedShotTexts.preview, {}, POLL_TIMEOUT);
    await expect(video().src).toBe(previous);
    await expect(await screen.findByText(DERIVED_BUILD_FAILURE, {}, POLL_TIMEOUT)).toBeInTheDocument();
  }
};

/** Отказ повторного чтения остаётся рядом с данными, открытое описание и его текст не сбрасываются. */
export const ReadFailureKeepsDraft: Story = {
  tags: ['ci'],
  name: 'Ошибка опроса · открытое описание переживает отказ и восстановление',
  parameters: { songframe: options({ failReads: [2, 3] }, '/project/production?shot=M04') },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M04');
    await userEvent.click(await screen.findByRole('button', { name: texts.ownDescriptionDialog.writeOwn }));
    const dialog = within(await screen.findByRole('dialog', { name: texts.ownDescriptionDialog.title({ shot: 'M04' }) }));
    const field = dialog.getByLabelText(texts.ownDescriptionDialog.description);
    await userEvent.type(field, 'Этот текст должен остаться');
    await screen.findByText(PAGE_READ_ERROR, {}, POLL_TIMEOUT);
    await expect(field).toHaveValue('Этот текст должен остаться');
    await waitFor(() => expect(screen.queryByText(PAGE_READ_ERROR)).not.toBeInTheDocument(), { timeout: 10000 });
    await expect(field).toHaveValue('Этот текст должен остаться');
  }
};

/** Поздняя загрузка другого плана не закрывает свой текст текущего плана и не открывает чужую приёмку. */
export const UploadCompletionKeepsDraft: Story = {
  tags: ['ci'],
  name: 'Фоновая загрузка · другой план сохраняет своё описание',
  parameters: { songframe: options({ ownVideoMs: 3500 }, '/project/production?shot=M02') },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M02');
    await userEvent.click((await openMenu(context)).getByRole('menuitem', { name: steps.ownVideo }));
    const own = within(await screen.findByRole('dialog', { name: texts.ownVideo.title({ shot: 'M02' }) }));
    await userEvent.click(own.getByRole('button', { name: new RegExp(texts.manualGeneration.zone) }));
    await own.findByText(texts.manualGeneration.chosen({ name: STORY_VIDEO_PATH.split('/').pop()! }));
    await userEvent.type(own.getByRole('textbox', { name: new RegExp(texts.manualGeneration.source) }), 'Своя съёмка');
    await userEvent.click(own.getByRole('button', { name: texts.manualGeneration.upload }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await userEvent.click(screen.getByText('M04', { selector: 'p' }));
    await shotHeading(context, 'M04');
    await userEvent.click(await screen.findByRole('button', { name: texts.ownDescriptionDialog.writeOwn }));
    const dialog = within(await screen.findByRole('dialog', { name: texts.ownDescriptionDialog.title({ shot: 'M04' }) }));
    await userEvent.type(dialog.getByLabelText(texts.ownDescriptionDialog.description), 'Не терять при завершении загрузки');
    const before = readCount(context);
    await waitFor(() => expect(readCount(context)).toBeGreaterThan(before + 2), { timeout: 10000 });
    await expect(selectedCard(context)).toHaveTextContent('M04');
    await expect(dialog.getByLabelText(texts.ownDescriptionDialog.description)).toHaveValue('Не терять при завершении загрузки');
    await expect(screen.queryByRole('dialog', { name: texts.acceptResultDialog.title({ shot: 'M02' }) })).not.toBeInTheDocument();
  }
};

/** Вторая попытка подготовлена позже, но пользователь открыл результат первой. */
function retrySourceStory(fromResult: boolean): Story {
  const firstText = 'Камера остаётся на месте.';
  const lastText = 'Камера движется вправо.';
  return {
    parameters: {
      songframe: options(
        {
          shots: () => {
            const first = receivedPackage('video', { question: true });
            const last = preparedPackage('02');
            first.request!.promptText = firstText;
            first.request!.inputs[0] = {
              slot: 'first_image',
              role: 'first',
              path: 'inputs/story-frame-a.png',
              imagePath: `${first.request!.dir}/inputs/story-frame-a.png`
            };
            last.request!.promptText = lastText;
            last.request!.inputs[0] = {
              slot: 'first_image',
              role: 'first',
              path: 'inputs/story-frame-b.png',
              imagePath: `${last.request!.dir}/inputs/story-frame-b.png`
            };
            return baseShots({ packages: [last, first] });
          }
        },
        '/project/production?shot=M02'
      )
    },
    play: async (context) => {
      const screen = screenOf(context);
      await shotHeading(context, 'M02');
      await userEvent.click(attemptSelect(context));
      const first = steps.attempt({ number: '1' });
      await userEvent.click(await screen.findByRole('option', { name: new RegExp(first) }));
      const retry = () => screen.findByRole('button', { name: texts.resultDecision.retry }, POLL_TIMEOUT);
      const dialog = () => screen.findByRole('dialog', { name: texts.regenerateDialog.title({ shot: 'M02' }) });
      if (fromResult) {
        await userEvent.click(await retry());
        await expect(await dialog()).toHaveTextContent(texts.regenerateDialog.fromResult({ attempt: first }));
        await userEvent.keyboard('{Escape}');
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
        // После отмены ответ уже записан и кнопка повторно открывает окно без записи.
        await userEvent.click(await retry());
      } else {
        await userEvent.click((await openMenu(context)).getByRole('menuitem', { name: steps.retryFromRequest }));
      }
      const confirmation = await dialog();
      await expect(confirmation).toHaveTextContent(fromResult ? texts.regenerateDialog.fromResult({ attempt: first }) : texts.regenerateDialog.fromPlan);
      await userEvent.click(within(confirmation).getByRole('button', { name: texts.regenerateDialog.confirm }));
      await waitFor(() => expect(attemptSelect(context)).toHaveTextContent(steps.attempt({ number: '3' })), POLL_TIMEOUT);
      const request = within(planStep(context, 'request'));
      await expect(await request.findByText(fromResult ? firstText : lastText)).toBeVisible();
      const frame = fromResult ? 'story-frame-a.png' : 'story-frame-b.png';
      await expect(request.getByText(`Первый кадр: inputs/${frame}`)).toBeVisible();
      const payment = await paymentDialog(context);
      await expect(payment.getByText(fromResult ? firstText : lastText)).toBeVisible();
      const image = payment.getByRole('img', { name: 'Первый кадр' }) as HTMLImageElement;
      await waitFor(() => expect(image.naturalWidth).toBeGreaterThan(0));
      await expect(image.src).toContain(frame);
    }
  };
}

export const RetrySelectedResult: Story = {
  ...retrySourceStory(true),
  tags: ['ci'],
  name: 'Источник повтора · результат первой попытки после отмены'
};

export const RetryLatestRequest: Story = {
  ...retrySourceStory(false),
  tags: ['ci'],
  name: 'Источник повтора · меню плана при открытой первой попытке'
};

/** Повтор готовит запрос в исходном плане, пока пользователь пишет описание другого. */
export const RegenerateCompletionKeepsDraft: Story = {
  tags: ['ci'],
  name: 'Фоновый повтор · другой план сохраняет своё описание',
  parameters: { songframe: options({ regenerateMs: 3500, shots: () => baseShots({ packages: [receivedPackage('video')] }) }, '/project/production?shot=M02') },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M02');
    await userEvent.click((await openMenu(context)).getByRole('menuitem', { name: steps.retryFromRequest }));
    const confirm = within(await screen.findByRole('dialog', { name: texts.regenerateDialog.title({ shot: 'M02' }) }));
    await userEvent.click(confirm.getByRole('button', { name: texts.regenerateDialog.confirm }));
    await userEvent.click(screen.getByText('M04', { selector: 'p' }));
    await shotHeading(context, 'M04');
    await userEvent.click(await screen.findByRole('button', { name: texts.ownDescriptionDialog.writeOwn }));
    const dialog = within(await screen.findByRole('dialog', { name: texts.ownDescriptionDialog.title({ shot: 'M04' }) }));
    await userEvent.type(dialog.getByLabelText(texts.ownDescriptionDialog.description), 'Не терять при завершении повтора');
    await screen.findByText(texts.useProductionPage.jobDone({ title: 'Подготовка повтора M02' }), {}, { timeout: 10000 });
    await expect(selectedCard(context)).toHaveTextContent('M04');
    await expect(dialog.getByLabelText(texts.ownDescriptionDialog.description)).toHaveValue('Не терять при завершении повтора');
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  }
};

export const FrameInstructionFailureKeepsInput: Story = {
  name: 'Указание к опоре · отказ записи сохраняет ввод до повторного старта',
  tags: ['ci'],
  parameters: { songframe: options({ failFirstFrameInstruction: true, shots: () => baseShots({ attention: null, packages: [noCandidates()] }) }) },
  play: async (context) => {
    const screen = screenOf(context);
    await screen.findByText(steps.now({ text: steps.chooseFrame({ frame: 'K02' }) }), {}, POLL_TIMEOUT);
    const frames = within(planStep(context, 'frames'));
    await userEvent.click(await frames.findByRole('button', { name: texts.frameActions.instructionOpen }));
    const input = await frames.findByRole('textbox', { name: texts.frameActions.instruction });
    await userEvent.type(input, 'Сохранить жест руки');
    // На время записи выключенную кнопку оборачивает DisabledHint. После отказа у кнопки новый DOM-узел.
    const create = () =>
      frames.getByRole('button', { name: texts.productionFrameGenerationButton.prepareRequest({ frame: 'K02', title: testProviderInfo.title }) });
    await userEvent.click(create());
    await screen.findByText('Не удалось сохранить указание к опоре.');
    await expect(frames.getByRole('textbox', { name: texts.frameActions.instruction })).toHaveValue('Сохранить жест руки');
    await expect(counts(context)).toHaveTextContent('Указаний к опорам: нет. Созданий опор: 0.');
    await userEvent.click(create());
    await waitFor(() => expect(counts(context)).toHaveTextContent('Указаний к опорам: K02/frame: Сохранить жест руки. Созданий опор: 1.'), POLL_TIMEOUT);
  }
};

export const FailedTextRetryKeepsParameters: Story = {
  name: 'Повтор задания описания · параметры из предложения доходят через всю страницу',
  tags: ['ci'],
  parameters: {
    songframe: options({
      shots: () => baseShots({ packages: [], attention: null }),
      workflowView: () => ({
        proposal: workflowProposal('description', { status: 'failed', after: null }),
        job: workflowAgentJob({ status: 'failed' }),
        retry: { action: 'prepare', keyframes: 0, looks: ['story-hero'], method: 'references' }
      })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await userEvent.click(await screen.findByRole('button', { name: commonTexts.retry }));
    await waitFor(
      () =>
        expect(screen.getByTestId('production-last-start')).toHaveTextContent(
          JSON.stringify({ action: 'prepare', keyframes: 0, looks: ['story-hero'], method: 'references' })
        ),
      POLL_TIMEOUT
    );
  }
};

/** Повторный вход на страницу не прячет действие завершения возврата после отказа записи. */
export const InterruptedRequestReset: Story = {
  name: 'Возврат к запросу прерван · действие сохраняется на странице',
  parameters: {
    songframe: options({
      shots: () => {
        const pkg = receivingPackage('prepared', { unknown: true });
        return baseShots({ packages: [{ ...pkg, stage: 'submitted', request: { ...pkg.request!, notCreatedRecovery: true } }] });
      }
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    await expect(await screen.findByRole('button', { name: texts.packageResume.finishReset }, POLL_TIMEOUT)).toBeEnabled();
    await expect(screen.queryByRole('button', { name: texts.packageResume.upload })).not.toBeInTheDocument();
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  }
};

/** Проверяем весь путь до согласия. Платная отправка в модели страницы запрещена. */
export const SheetOrder: Story = {
  tags: ['ci'],
  name: 'По листу · готовый PNG, своё описание и промпт, отмена и повторная сверка заказа',
  parameters: {
    songframe: options({ references: true, workflowView: () => ({ sheetAvailable: true, sheetModel: 'test-video-fast' }) }, '/project/production?shot=M04')
  },
  play: async (context) => {
    const screen = screenOf(context);
    const own = texts.ownDescriptionDialog;
    const sheet = texts.sheet;
    const notes = 'Справа — герой.';
    const prompt = 'The man turns around.';
    await shotHeading(context, 'M04');
    const first = within(planStep(context, 'description'));
    await userEvent.click(await first.findByRole('radio', { name: new RegExp(sheet.method) }, POLL_TIMEOUT));
    await expect(first.getByText(sheet.model('test-video-fast'), { exact: false })).toBeVisible();
    await expect(first.getByRole('button', { name: own.writeOwn })).toBeDisabled();
    await expect(planStep(context, 'frames')).toBeNull();
    await userEvent.click(first.getByRole('button', { name: sheet.pick }));
    await userEvent.type(await first.findByLabelText(sheet.notes), notes);
    await userEvent.click(first.getByRole('button', { name: componentsTexts.gallery.openLarge({ label: sheet.label }) }));
    const gallery = within(await screen.findByRole('dialog'));
    await waitFor(() => expect(gallery.getByRole('img')).toBeVisible());
    await userEvent.click(gallery.getByRole('button', { name: commonTexts.close }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await userEvent.click(first.getByRole('button', { name: own.writeOwn }));
    const description = within(await screen.findByRole('dialog', { name: own.title({ shot: 'M04' }) }));
    await expect(description.queryByText(own.frames)).not.toBeInTheDocument();
    await expect(description.getByLabelText(sheet.notes)).toHaveValue(notes);
    await expect(description.getByLabelText(own.requestSeconds)).toHaveValue(7);
    await userEvent.type(description.getByLabelText(own.description), 'Герой оборачивается.');
    await userEvent.click(description.getByRole('button', { name: own.save }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument(), POLL_TIMEOUT);
    await expect(planStep(context, 'frames')).toBeNull();
    const step = within(planStep(context, 'prompt'));
    await expect(await step.findByText(notes, {}, POLL_TIMEOUT)).toBeVisible();
    await userEvent.click(await step.findByRole('button', { name: own.writeOwn }, POLL_TIMEOUT));
    const video = within(await screen.findByRole('dialog', { name: texts.ownPromptDialog.title({ shot: 'M04' }) }));
    await waitFor(() => expect(video.getByText(notes)).toBeVisible());
    await expect(video.getByText(sheet.promptHint)).toBeVisible();
    await userEvent.type(video.getByRole('textbox', { name: texts.ownPromptDialog.prompt }), prompt);
    await userEvent.click(video.getByRole('button', { name: own.save }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument(), POLL_TIMEOUT);
    const request = within(planStep(context, 'request'));
    await userEvent.click(await request.findByRole('button', { name: texts.productionWorkflowPanel.prepareRequest }, POLL_TIMEOUT));
    await request.findByRole('button', { name: texts.verdictLabels.send }, POLL_TIMEOUT);
    for (let i = 0; i < 2; i++) {
      const payment = await paymentDialog(context);
      await expect(payment.getByText(notes)).toBeVisible();
      await expect(payment.getByText(prompt)).toBeVisible();
      await expect(payment.getByText(/test-video-fast/)).toBeVisible();
      await expect(payment.getByText(sheet.risk, { exact: false })).toHaveTextContent(sheet.duration(7, 5));
      await expect(payment.getByRole('img')).toHaveAttribute('src', expect.stringContaining('story-image.png'));
      await userEvent.click(payment.getByRole('button', { name: commonTexts.cancel }));
      await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    }
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
    await expect(counts(context)).toHaveTextContent('Запусков агента: нет.');
  }
};

export const SheetAgent: Story = {
  name: 'По листу · отсутствие модели не мешает передать лист и комментарий агенту',
  parameters: {
    songframe: options({ workflowView: () => ({ sheetAvailable: true, sheetReason: 'В каталоге нет подходящей модели.' }) }, '/project/production?shot=M04')
  },
  play: async (context) => {
    await shotHeading(context, 'M04');
    const step = within(planStep(context, 'description'));
    await userEvent.click(await step.findByRole('radio', { name: new RegExp(texts.sheet.method) }, POLL_TIMEOUT));
    await expect(step.getByText(/В каталоге нет подходящей модели/)).toBeVisible();
    await userEvent.click(step.getByRole('button', { name: texts.sheet.pick }));
    await userEvent.type(await step.findByLabelText(texts.sheet.notes), 'Фон слева.');
    await userEvent.click(step.getByRole('button', { name: texts.productionWorkflowPanel.prepare }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Запусков агента: prepare:sheet.'), POLL_TIMEOUT);
    const input = JSON.parse(screenOf(context).getByTestId('production-last-start').textContent!);
    await expect(input.sheet).toMatchObject({ path: STORY_IMAGE_PATH, notes: 'Фон слева.' });
    await expect(input).not.toHaveProperty('keyframes');
  }
};

/** Обновляем назначение вместе с PNG. Прежний текст доступен для исправления, но пока не годится для заказа. */
export const ReplaceSheet: Story = {
  name: 'По листу · смена рисунка сохраняет видеопромпт для повторной сверки',
  parameters: {
    songframe: options({
      shots: () =>
        baseShots({
          attention: null,
          packages: [
            keyframePackage({
              stage: 'prompt_review',
              generationMethod: 'sheet',
              sheet: { path: '/mock/story-frame-a.png', notes: 'Герой справа.' },
              keyframes: [],
              keyframeNotes: [],
              description: 'Герой уходит.',
              prompt: { path: 'video-prompt.txt', approved: true, text: 'The man on the right walks away.' },
              pendingDecision: null
            })
          ]
        })
    })
  },
  play: async (context) => {
    const screen = screenOf(context);
    const own = texts.ownDescriptionDialog;
    await shotHeading(context, 'M02');
    const description = within(planStep(context, 'description'));
    await userEvent.click(await description.findByRole('button', { name: new RegExp(steps.titles.description) }, POLL_TIMEOUT));
    await userEvent.click(await description.findByRole('button', { name: own.edit }));
    const edit = within(await screen.findByRole('dialog', { name: own.title({ shot: 'M02' }) }));
    await userEvent.click(edit.getByRole('button', { name: texts.sheet.replace }));
    await waitFor(() => expect(edit.getByAltText(texts.sheet.label)).toHaveAttribute('src', expect.stringContaining('story-image.png')));
    await expect(edit.getByLabelText(own.description)).toHaveValue('Герой уходит.');
    const field = edit.getByLabelText(texts.sheet.notes);
    await userEvent.clear(field);
    await userEvent.type(field, 'Герой слева.');
    await userEvent.click(edit.getByRole('button', { name: own.save }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument(), POLL_TIMEOUT);
    const prompt = within(planStep(context, 'prompt'));
    await expect(await prompt.findByText('Герой слева.', {}, POLL_TIMEOUT)).toBeVisible();
    await expect(screen.queryByRole('button', { name: texts.productionWorkflowPanel.prepareRequest })).not.toBeInTheDocument();
    await userEvent.click(await prompt.findByRole('button', { name: own.edit }));
    const video = within(await screen.findByRole('dialog', { name: texts.ownPromptDialog.title({ shot: 'M02' }) }));
    await expect(video.getByLabelText(texts.ownPromptDialog.prompt)).toHaveValue('The man on the right walks away.');
  }
};

export const SheetComposition: Story = {
  tags: ['ci'],
  name: 'По листу · открыть общую композицию, отменить и применить с назначением панелей',
  parameters: {
    songframe: options(
      { shots: shotFrameShots, references: true, workflowView: () => ({ sheetAvailable: true, sheetModel: 'test-video-fast' }) },
      '/project/production?shot=M04'
    )
  },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M04');
    const step = within(planStep(context, 'description'));
    await userEvent.click(await step.findByRole('radio', { name: new RegExp(texts.sheet.method) }, POLL_TIMEOUT));
    await userEvent.click(step.getByRole('button', { name: sheetTexts.edit }));
    // Обновление состояния заданий не должно даже на один кадр блокировать готовую композицию.
    const choose = await screen.findByRole('button', { name: sheetTexts.chooseComposition }, POLL_TIMEOUT);
    await waitFor(() => expect(choose).toBeEnabled(), POLL_TIMEOUT);
    const reads = readCount(context);
    const changes: MutationRecord[] = [];
    const observer = new MutationObserver((records) => changes.push(...records));
    observer.observe(choose, { attributes: true, attributeFilter: ['disabled'] });
    try {
      await waitFor(() => expect(readCount(context)).toBeGreaterThan(reads), POLL_TIMEOUT);
      await expect(changes).toHaveLength(0);
    } finally {
      observer.disconnect();
    }
    await userEvent.click(await screen.findByRole('button', { name: sheetTexts.sources }, POLL_TIMEOUT));
    const library = within(await screen.findByRole('dialog', { name: sheetTexts.selectSources }));
    await userEvent.click(await library.findByRole('checkbox', { name: /В плане · source\/heroes/ }));
    await userEvent.click(library.getByRole('button', { name: sheetTexts.add }));
    const take = await screen.findByRole('button', { name: texts.shotFrame.open }, POLL_TIMEOUT);
    await waitFor(() => expect(take).toBeEnabled(), POLL_TIMEOUT);
    await userEvent.click(take);
    const frameDialog = await screen.findByRole('dialog', { name: texts.shotFrame.titleSheet });
    await expect(within(frameDialog).getByRole('spinbutton', { name: texts.shotFrame.frame })).toHaveValue(101);
    await userEvent.click(within(frameDialog).getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(frameDialog).not.toBeInTheDocument(), POLL_TIMEOUT);
    await expect(counts(context)).toHaveTextContent('Взятых кадров: M01:101.');
    await expect(screen.getByText(sheetTexts.draft)).toBeVisible();
    const exportButton = await screen.findByRole('button', { name: sheetTexts.chooseComposition }, POLL_TIMEOUT);
    await waitFor(() => expect(exportButton).toBeEnabled(), POLL_TIMEOUT);
    await userEvent.click(exportButton);
    const preview = await screen.findByRole('dialog', { name: sheetTexts.preview }, POLL_TIMEOUT);
    await userEvent.click(within(preview).getByRole('button', { name: sheetTexts.cancel }));
    // Диалог ещё виден во время закрытия. Повторный экспорт должен создать другой просмотр.
    await waitFor(() => expect(preview).not.toBeInTheDocument(), POLL_TIMEOUT);
    await expect(exportButton).toBeEnabled();
    await userEvent.click(exportButton);
    await userEvent.click(await screen.findByRole('button', { name: sheetTexts.apply }, POLL_TIMEOUT));
    const role = await step.findByRole('textbox', { name: sheetTexts.panelRole(0) }, POLL_TIMEOUT);
    await userEvent.type(role, 'Обстановка');
    await userEvent.click(step.getByRole('combobox', { name: sheetTexts.cast }));
    await userEvent.click(await screen.findByRole('option', { name: /Ворота|ворота/ }));
    await userEvent.click(step.getByRole('button', { name: texts.productionWorkflowPanel.prepare }));
    await waitFor(() => expect(counts(context)).toHaveTextContent('Запусков агента: prepare:sheet.'), POLL_TIMEOUT);
    const input = JSON.parse(screen.getByTestId('production-last-start').textContent!);
    await expect(input.sheet.panels).toEqual([
      expect.objectContaining({ source: 'marks.png', role: 'Обстановка', entity: 'gate', x: 0, y: 0, width: 1, height: 1 })
    ]);
  }
};

/** Закрытие диалога имён FrameDuet оставляет редактор открытым до применения областей. */
export const SheetWorkspaceReady: Story = {
  name: 'По листу · разметить четыре области внешнего PNG без нарезки',
  parameters: {
    songframe: options({ references: true, workflowView: () => ({ sheetAvailable: true, sheetModel: 'test-video-fast' }) }, '/project/production?shot=M04')
  },
  play: async (context) => {
    const screen = screenOf(context);
    await shotHeading(context, 'M04');
    const step = within(planStep(context, 'description'));
    await userEvent.click(await step.findByRole('radio', { name: new RegExp(texts.sheet.method) }, POLL_TIMEOUT));
    await userEvent.click(step.getByRole('button', { name: texts.sheet.pick }));
    await userEvent.click(await step.findByRole('button', { name: sheetTexts.mark }, POLL_TIMEOUT));
    const click = async (name: string) => userEvent.click(await screen.findByRole('button', { name }, POLL_TIMEOUT));
    await click('Разделить');
    for (const name of ['Столбцы', 'Строки']) {
      const field = await screen.findByRole('spinbutton', { name }, POLL_TIMEOUT);
      await userEvent.clear(field);
      await userEvent.type(field, '2');
    }
    await click('Разметить сеткой');
    await click('Сохранить все в библиотеку');
    await click('Добавить в библиотеку');
    await click(sheetTexts.useRegions);
    await expect(await step.findByRole('textbox', { name: sheetTexts.panelRole(3) }, POLL_TIMEOUT)).toBeVisible();
    await expect(counts(context)).toHaveTextContent('Запусков агента: нет.');
  }
};

export const WaitingForVideoLink: Story = {
  name: 'Получение видео · ожидание ссылки без обещания версии без логотипа',
  parameters: {
    songframe: options({
      shots: () => baseShots({ attention: null, packages: [receivingPackage('watermark_free_pending')] })
    })
  },
  play: async (context) => {
    await screenOf(context).findByText(steps.now({ text: steps.receiveResult }), {}, POLL_TIMEOUT);
    const request = within(planStep(context, 'request'));
    await userEvent.click(request.getByRole('button', { name: new RegExp(steps.titles.request) }));
    await expect(await request.findByText(/ждём ссылку на результат/)).toBeVisible();
    await expect(counts(context)).toHaveTextContent('Отправок генерации: 0.');
  }
};
