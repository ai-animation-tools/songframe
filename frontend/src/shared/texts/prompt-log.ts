/** Отправки в журнале заданий: журнал промптов проекта агенту и сервисам генерации. */
import type { PromptLogKind, PromptLogStatus } from '../types';
import { navigationTexts } from './navigation';
import { productionTexts } from './production';

/** Проходы сценария и его проверка в заголовках заданий ai-clip-scenario:<проход>. */
const SCENARIO_PASSES: Record<string, string> = { treatment: 'части', scenes: 'планы', revise: 'доработка', check: 'проверка' };
const STAGE_TITLES: Record<string, string> = productionTexts.planPath.titles;

export const promptLogTexts = {
  /** Заголовок отправки: служебные имена заданий агента — словами страницы. */
  title: (title: string): string => {
    const scene = /^ai-clip-scene:(M\d{2}(?:\.\d+)?):(\w+)$/.exec(title);
    if (scene) return `${scene[1]} · ${STAGE_TITLES[scene[2]] ?? scene[2]}`;
    if (title === 'ai-clip-reference-advice') return `${navigationTexts.pages.cast} · рекомендации по референсам`;
    const scenario = /^ai-clip-scenario:(\w+)$/.exec(title);
    if (scenario) return `${navigationTexts.pages.scenario} · ${SCENARIO_PASSES[scenario[1]] ?? scenario[1]}`;
    return title;
  },
  count: ({ shown, total }: { shown: number; total: number }) => (shown === total ? `записей: ${total}` : `показано ${shown} из ${total}`),
  kinds: {
    agent: 'Агент',
    agent_images: 'Изображения агентом',
    image: 'Запрос изображения',
    video: 'Запрос видео'
  } satisfies Record<PromptLogKind, string>,
  statuses: {
    running: 'Выполняется',
    completed: 'Успешно',
    failed: 'Ошибка',
    cancelled: 'Остановлено',
    interrupted: 'Прервано'
  } satisfies Record<PromptLogStatus, string>,
  paid: 'Платная',
  openProject: ({ project, action }: { project: string; action: string }) => `Открыть проект «${project}» · ${action}`,
  opening: 'Проект открывается.',
  loading: 'Загрузка записи',
  loadFailed: ({ reason }: { reason: string }) => `Не удалось прочитать журнал отправок: ${reason}`,
  missing: 'Запись не найдена: возможно, её удалили из папки проекта.',
  started: ({ at }: { at: string }) => `Начато ${at}`,
  finished: ({ at }: { at: string }) => `завершено ${at}`,
  model: ({ model }: { model: string }) => `модель ${model}`,
  open: ({ page }: { page: string }) => `Открыть в «${page}»`,
  openShot: ({ page, shot }: { page: string; shot: string }) => `Открыть ${shot} в «${page}»`,
  prompt: 'Промпт',
  context: 'Контекст',
  parameters: 'Параметры запроса',
  attachments: 'Вложения',
  response: 'Ответ',
  noResponse: 'Ответа нет',
  error: 'Причина',
  copy: 'Копировать',
  truncated: 'Часть текста обрезана: журнал хранит не больше 256 КиБ на поле.',
  generation: ({ id }: { id: string }) => `Генерация ${id}`,
  amount: ({ text }: { text: string }) => `Списано: ${text}`,
  sendStatus: ({ status }: { status: string }) => `Отправка · ${status}`
} as const;
