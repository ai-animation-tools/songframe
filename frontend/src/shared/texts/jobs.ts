import { commonTexts } from './common';

/** Обвязка журнала заданий; журналы программ и содержимое отчётов остаются данными их API. */
export const jobsTexts = {
  copied: ({ title }: { title: string }) => `Журнал задания «${title}» скопирован`,
  reportSaved: ({ path }: { path: string }) => `Отчёт сохранён: ${path}. Отправьте этот файл разработчику.`,
  currentProject: ({ name }: { name: string }) => `Текущий: ${name}`,
  globalJobs: 'Общие задания приложения',
  allProjects: 'Все проекты',
  onlyGlobalJobs: 'Только общие задания приложения',
  savingReport: 'Отчёт уже сохраняется.',
  reportDescription: 'Один текстовый файл с версиями, журналом сбоев и последними заданиями, без настроек и данных входа',
  saveReport: 'Сохранить отчёт для разработчика',
  description:
    'Инструменты и агенты в порядке запуска, новые сверху. Общие задания приложения видны вместе с заданиями выбранного проекта. Статусы обновляются автоматически. Журнал сохраняется между запусками: задания прошлых сеансов отмечены отдельно. Если программа завершилась сбоем, сохраните отчёт для разработчика и отправьте ему файл.',
  saveReportShort: 'Сохранить отчёт',
  previousCrashTitle: 'Прошлый сеанс SongFrame завершился аварийно',
  previousCrash: ({ startedAt, version }: { startedAt: string | null; version: string | null }) =>
    `Сеанс${startedAt ? `, начатый ${startedAt}` : ''}${version ? ` (версия ${version})` : ''}, не дошёл до штатного выхода. Причина не всегда известна: если приложение было остановлено извне, подробностей в журнале нет. Сохраните отчёт для разработчика и отправьте ему файл.`,
  refreshFailed: ({ reason }: { reason: string }) => `Не удалось обновить журнал: ${reason}`,
  agentListReadFailed: ({ reason }: { reason: string }) => `Не удалось прочитать список заданий агентов: ${reason}`,
  agentListReadingReason: 'Список заданий агентов уже загружается.',
  loading: 'Читаем журнал…',
  empty: 'Заданий пока нет.',
  agent: commonTexts.agent.label,
  tool: 'Инструмент',
  globalJob: 'Общее задание приложения',
  readingToolLog: 'Читаем журнал задания…',
  toolLogReadFailed: ({ reason }: { reason: string }) => `Не удалось прочитать журнал задания: ${reason}`,
  toolLogUnavailable: 'Сведения о задании недоступны.',
  copyLog: 'Скопировать журнал'
} as const;
