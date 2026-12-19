/** Вкладки «Инструментов» и сводка готовности локальных компонентов. */
export const toolsTexts = {
  overview: 'Обзор',
  diagnostics: 'Диагностика',
  models: 'Модели разметки',
  ready: 'Готовы к работе',
  missing: 'Нужна установка',
  install: 'К установке',
  manage: 'Версии и установка',
  state: ({ name, status }: { name: string; status: string }) => `${status} · ${name}`
} as const;
