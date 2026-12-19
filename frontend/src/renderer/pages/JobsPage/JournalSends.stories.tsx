/** Отправки на странице «Журнал заданий» на локальной модели журнала: фильтры, раскрытие записи и переход к месту в проекте. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { Button } from '@mui/material';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { promptLogTexts as texts } from '@shared/texts/prompt-log';
import { jobsTexts } from '@shared/texts/jobs';
import { navigationTexts } from '@shared/texts/navigation';
import type { PromptLogRecord, PromptLogSummary } from '@shared/types';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { createStoryApi, type StoryOptions } from '../../testing/storybook';
import { AppValueProvider, useApp } from '../../state';
import { JobsPage } from './JobsPage';
import { retryJob } from '../../testing/dialogDraftStories';

const PROJECT = '/mock/Клип у старых ворот';

/** Полная запись по краткой строке: промпт, контекст и ответ задаются явно. */
function record(summary: PromptLogSummary, extra: Partial<PromptLogRecord> = {}): PromptLogRecord {
  return {
    id: summary.id,
    kind: summary.kind,
    title: summary.title,
    executor: summary.executor,
    model: summary.model,
    place: summary.place,
    started_at: summary.startedAt,
    finished_at: summary.finishedAt,
    status: summary.status,
    prompt: '',
    context: '',
    attachments: [],
    response: '',
    error: summary.error,
    paid: null,
    truncated: false,
    ...extra
  };
}

const SCENE: PromptLogSummary = {
  id: 'agent-1',
  kind: 'agent',
  title: 'ai-clip-scene:M02:description',
  executor: 'codex',
  model: '',
  place: { page: 'production', shot: 'M02' },
  startedAt: '2026-11-12T10:05:00.000Z',
  finishedAt: '2026-11-12T10:06:10.000Z',
  status: 'completed',
  error: '',
  paid: false
};
const VIDEO: PromptLogSummary = {
  id: 'paid-1',
  kind: 'video',
  title: 'M02 · Запрос видео',
  executor: 'test',
  model: 'test-video',
  place: { page: 'production', shot: 'M02' },
  startedAt: '2026-11-12T10:20:00.000Z',
  finishedAt: '2026-11-12T10:20:04.000Z',
  status: 'failed',
  error: 'Сервис отклонил запрос до оплаты: недопустимая длительность.',
  paid: true
};
const SCENARIO: PromptLogSummary = {
  id: 'agent-2',
  kind: 'agent',
  title: 'ai-clip-scenario:treatment',
  executor: 'claude',
  model: '',
  place: { page: 'scenario' },
  startedAt: '2026-11-12T09:00:00.000Z',
  finishedAt: null,
  status: 'interrupted',
  error: '',
  paid: false
};
const ENTRIES = [VIDEO, SCENE, SCENARIO];
const RECORDS: Record<string, PromptLogRecord> = {
  [SCENE.id]: record(SCENE, {
    prompt: 'Задача:\nОпиши события плана M02 по порядку.',
    context: '{"shot":"M02"}',
    attachments: [{ path: 'source/pier.png', sha256: 'a'.repeat(64) }],
    response: '{"description":"Герой останавливается у ворот."}'
  }),
  [VIDEO.id]: record(VIDEO, {
    prompt: 'Камера медленно приближается к старым воротам.',
    context: '{"duration":5}',
    paid: { request_sha256: 'b'.repeat(64), generation_id: null, amount: null, unit: null },
    response: '{\n  "status": "prepared"\n}'
  }),
  [SCENARIO.id]: record(SCENARIO, { prompt: 'Задача:\nЧасти песни.' })
};

function options(entries: PromptLogSummary[]): StoryOptions {
  return {
    shell: 'page',
    route: '/jobs',
    app: { state: { packaged: false, problems: [], localDir: '/mock/state', current: PROJECT, history: [], platform: 'linux' } },
    createApi: () => {
      const session = createStoryApi({
        jobs: { list: async () => [] },
        agents: { list: async () => [] },
        diagnostics: { previousSession: async () => null },
        promptLog: {
          list: async (_project, query) =>
            entries.map((send) => ({ ...send, promptMatch: Boolean(query) && RECORDS[send.id].prompt.toLowerCase().includes(query) })),
          get: async (_project, id) => {
            const entry = entries.find((item) => item.id === id);
            return entry ? structuredClone({ ...RECORDS[id], place: entry.place }) : null;
          }
        }
      });
      // Сервис платной записи называется по реестру провайдеров, как в приложении.
      session.onCleanup(registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo));
      return session;
    }
  };
}

const meta = {
  title: 'Страницы/Журнал заданий/Отправки',
  component: JobsPage,
  tags: ['!autodocs'],
  parameters: { songframe: options(ENTRIES), controls: { disable: true } }
} satisfies Meta<typeof JobsPage>;
export default meta;
type Story = StoryObj<typeof meta>;

const body = (canvasElement: HTMLElement) => within(canvasElement.ownerDocument.body);

/** Кнопки копирования уже смонтированы, пока следующая строка ещё перекрывает их при раскрытии. */
async function openedPrompt(screen: ReturnType<typeof body>) {
  const prompt = await screen.findByRole('region', { name: texts.prompt });
  await waitFor(() => expect(prompt.closest('.MuiCollapse-root')).toHaveClass('MuiCollapse-entered'));
  return prompt;
}

export const Journal: Story = {
  name: 'Журнал · фильтры, полная запись и переход к плану',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    await screen.findByText(VIDEO.title);
    // Прерванная отправка прошлого запуска видна с заметным итогом.
    await expect(screen.getByText(texts.statuses.interrupted)).toBeInTheDocument();
    // Служебные имена заданий показаны словами страницы, сервис — по реестру.
    await expect(screen.getByText('M02 · Описание')).toBeInTheDocument();
    await expect(screen.getByText('Сценарий · части')).toBeInTheDocument();
    await expect(screen.getByText(new RegExp(testProviderInfo.title))).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: jobsTexts.filters.errors }));
    await expect(screen.queryByText(texts.title(SCENE.title))).not.toBeInTheDocument();
    await userEvent.type(screen.getByRole('searchbox', { name: jobsTexts.search }), 'приближается');
    await screen.findByText(VIDEO.title);
    await expect(screen.queryByText(texts.title(SCENARIO.title))).not.toBeInTheDocument();
    await userEvent.click(screen.getByText(VIDEO.title));
    await screen.findByText(`${texts.error}: ${VIDEO.error}`);
    await expect(screen.getByRole('region', { name: texts.parameters }).textContent).toBe(RECORDS[VIDEO.id].context);
    await expect(screen.getByRole('region', { name: texts.prompt }).textContent).toBe(RECORDS[VIDEO.id].prompt);
    await expect(screen.getByRole('region', { name: texts.response }).textContent).toBe(RECORDS[VIDEO.id].response);
    await userEvent.click(screen.getByText(VIDEO.title));
    await waitFor(() => expect(screen.queryByRole('region', { name: texts.parameters })).not.toBeInTheDocument());
    await userEvent.clear(screen.getByRole('searchbox', { name: jobsTexts.search }));
    await userEvent.click(screen.getByRole('button', { name: jobsTexts.filters.all }));
    await userEvent.click(await screen.findByText(texts.title(SCENE.title)));
    const prompt = await openedPrompt(screen);
    await expect(prompt.textContent).toBe(RECORDS[SCENE.id].prompt);
    await expect(screen.getByText('source/pier.png', { exact: false })).toBeInTheDocument();
    const link = screen.getByRole('link', { name: texts.openShot({ page: navigationTexts.pages.production, shot: 'M02' }) });
    await userEvent.click(link);
    await waitFor(() => expect(screen.getByTestId('story-route')).toHaveTextContent('/project/production?shot=M02'));
  }
};

export const Empty: Story = {
  name: 'Отправок нет · пояснение',
  tags: ['ci'],
  parameters: { songframe: options([]) },
  play: async ({ canvasElement }) => {
    await body(canvasElement).findByText(jobsTexts.empty);
  }
};

export const Expanded: Story = {
  name: 'Раскрытая запись агента · промпт, контекст, вложения и ответ',
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    await userEvent.click(await screen.findByText(texts.title(SCENE.title)));
    await openedPrompt(screen);
    const response = await screen.findByRole('region', { name: texts.response });
    await expect(response.textContent).toBe(RECORDS[SCENE.id].response);
    await expect(screen.getByRole('region', { name: texts.context }).textContent).toBe(RECORDS[SCENE.id].context);
  }
};

const origins = [
  { ...SCENE, place: { page: 'sources' } },
  { ...VIDEO, place: { page: 'cast' } }
];
export const ReferencePlace: Story = {
  name: 'Референс · возврат к исходникам и прежняя ссылка в кастинг',
  tags: ['ci'],
  parameters: { songframe: options(origins) },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    for (const entry of origins) {
      const page = entry.place.page === 'sources' ? navigationTexts.pages.sources : navigationTexts.pages.cast;
      await userEvent.click(await screen.findByText(texts.title(entry.title)));
      const link = await screen.findByRole('link', { name: texts.open({ page }) });
      await expect(link).toHaveAttribute('href', '/project/' + entry.place.page);
      await userEvent.click(link);
      await waitFor(() => expect(screen.getByTestId('story-route')).toHaveTextContent('/project/' + entry.place.page));
    }
  }
};
const NEXT_PROJECT = '/mock/Другой проект';
const NEXT_ENTRY = { ...VIDEO, title: 'Отправка другого проекта' };

/** Обычный контекст меняет путь поверх того же экземпляра страницы. */
function ProjectSwitch() {
  const app = useApp();
  const [current, setCurrent] = useState(PROJECT);
  return (
    <AppValueProvider value={{ ...app, state: { ...app.state!, current } }}>
      <Button onClick={() => setCurrent(NEXT_PROJECT)}>Открыть другой проект</Button>
      <JobsPage />
    </AppValueProvider>
  );
}

export const SwitchProject: Story = {
  name: 'Смена проекта · раскрывается отправка текущего проекта',
  tags: ['ci'],
  render: () => <ProjectSwitch />,
  parameters: {
    songframe: {
      ...options([VIDEO]),
      createApi: () => ({
        jobs: { list: async () => [] },
        agents: { list: async () => [] },
        diagnostics: { previousSession: async () => null },
        promptLog: {
          list: async (project: string) => structuredClone([project === NEXT_PROJECT ? NEXT_ENTRY : VIDEO]),
          get: async (project: string, id: string) =>
            project === NEXT_PROJECT && id === NEXT_ENTRY.id ? record(NEXT_ENTRY, { prompt: 'Промпт другого проекта' }) : null
        }
      })
    } satisfies StoryOptions
  },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    await expect(await screen.findByText(VIDEO.title)).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Открыть другой проект' }));
    const entry = await screen.findByRole('button', { name: new RegExp(NEXT_ENTRY.title) });
    screen.getByRole('button', { name: jobsTexts.filters.errors }).focus();
    await userEvent.tab();
    await expect(entry).toHaveFocus();
    await expect(entry).toHaveClass('Mui-focusVisible');
    await userEvent.keyboard('{Enter}');
    const prompt = await openedPrompt(screen);
    await expect(prompt.textContent).toBe('Промпт другого проекта');
    await expect(screen.queryByText(VIDEO.title)).not.toBeInTheDocument();
  }
};

const SUBMIT = {
  id: 'tool-1',
  title: 'Получение видео M02',
  project: PROJECT,
  kind: 'submit',
  status: 'failed',
  startedAt: VIDEO.startedAt,
  finishedAt: '2026-11-12T10:21:55.000Z',
  log: 'Файл не получен.',
  code: 1,
  steps: []
} as const;
const SENT: PromptLogSummary = { ...VIDEO, jobId: SUBMIT.id, status: 'completed', error: '' };
const GLOBAL_TITLE = 'Установка модели';

/** Производство сначала получает номер генерации, но скачивание результата может завершиться ошибкой. */
export const Linked: Story = {
  name: 'Задание по ссылке · успешная отправка и ошибка получения видео',
  tags: ['ci'],
  parameters: {
    songframe: {
      ...options([SENT]),
      route: '/jobs?job=tool-1',
      createApi: () => ({
        jobs: {
          list: async () => [
            { ...SUBMIT, steps: [] },
            { ...SUBMIT, steps: [], id: 'global', project: null, title: GLOBAL_TITLE, status: 'running', finishedAt: null, code: null, log: '' }
          ]
        },
        agents: {
          list: async () => [{ ...retryJob, project: PROJECT, id: SCENE.id, task: SCENE.title, startedAt: SCENE.startedAt, status: 'completed', exitCode: 0 }]
        },
        diagnostics: { previousSession: async () => null },
        promptLog: {
          list: async () => [SENT, SCENE],
          get: async (_project, id) =>
            id === SCENE.id
              ? RECORDS[id]
              : record(SENT, {
                  jobId: SUBMIT.id,
                  prompt: 'Камера приближается.',
                  paid: { request_sha256: '', generation_id: 'gen-12', amount: 3, unit: 'credits' }
                })
        }
      })
    } satisfies StoryOptions
  },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    await expect(await screen.findByText('Списано: 3 кредита')).toBeVisible();
    const row = screen.getByRole('button', { name: new RegExp(SUBMIT.title) });
    await expect(row).toHaveTextContent(texts.statuses.failed);
    await expect(row).toHaveTextContent(texts.sendStatus({ status: texts.statuses.completed }));
    await expect(screen.queryByText(VIDEO.title)).not.toBeInTheDocument();
    await expect(screen.getByText(GLOBAL_TITLE)).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: jobsTexts.filters.sent }));
    await expect(screen.queryByText(GLOBAL_TITLE)).not.toBeInTheDocument();
    await userEvent.click(row);
    await userEvent.click(screen.getByRole('button', { name: /M02 · Описание/ }));
    await expect(await screen.findByText('source/pier.png', { exact: false })).toBeVisible();
    await expect(screen.getByText(SCENE.title)).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: jobsTexts.filters.running }));
    await expect(screen.getByText(GLOBAL_TITLE)).toBeVisible();
    await expect(screen.queryByText(SUBMIT.title)).not.toBeInTheDocument();
  }
};
