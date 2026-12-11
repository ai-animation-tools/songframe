import type { JobInfo } from '@shared/types';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { LinkedText } from '../components/LinkedText';
import { describe, expect, it } from 'vitest';
import {
  agentFinishedNotice,
  agentOwnerShowsResult as actualAgentOwnerShowsResult,
  finishedNotice,
  newDerivedResult,
  ownerShowsResult as actualOwnerShowsResult,
  resultOwners,
  ResultOwners,
  routeOf
} from './backgroundJobs';

// Прежние проверки маршрутов исполняются с явно живым наблюдателем этого задания.
function ownerShowsResult(job: Parameters<typeof actualOwnerShowsResult>[0], route: string): boolean {
  const stop = resultOwners.register('/synthetic/alpha', route, 'tool', ['observed']);
  try {
    return actualOwnerShowsResult({ ...job, id: 'observed', project: '/synthetic/alpha' }, route, '/synthetic/alpha');
  } finally {
    stop();
  }
}
function agentOwnerShowsResult(job: Parameters<typeof actualAgentOwnerShowsResult>[0], route: string): boolean {
  const stop = resultOwners.register('/synthetic/alpha', route, 'agent', ['observed']);
  try {
    return actualAgentOwnerShowsResult({ ...job, id: 'observed', project: '/synthetic/alpha' }, route, '/synthetic/alpha');
  } finally {
    stop();
  }
}

describe('общий наблюдатель заданий', () => {
  it('не дублирует итог на странице, которая сообщает сама', () => {
    expect(routeOf('#/project/montage?shots=M01')).toBe('/project/montage');
    expect(ownerShowsResult({ kind: 'submit' }, '/project/production')).toBe(true);
    expect(ownerShowsResult({ kind: 'submit' }, '/project/montage')).toBe(false);
  });
  it('сообщает локальную сборку общим наблюдателем на любой странице, не меняя остальные tool-задания', () => {
    const derived = { kind: 'tool' as const, steps: [{ tool: 'derive_shot' }] as JobInfo['steps'] };
    expect(ownerShowsResult(derived, '/project/production')).toBe(false);
    expect(ownerShowsResult(derived, '/project')).toBe(false);
    expect(ownerShowsResult(derived, '/project/montage')).toBe(false);
    expect(ownerShowsResult({ kind: 'tool' }, '/project/production')).toBe(false);
    expect(ownerShowsResult({ kind: 'tool' }, '/project')).toBe(true);
  });
  it('узнаёт короткое новое задание, пропуская старую завершённую историю и повторный итог', () => {
    const job = {
      status: 'done',
      startedAt: '2026-10-30T10:00:01Z',
      steps: [{ tool: 'derive_shot' }]
    } as JobInfo;
    const started = Date.parse('2026-10-30T10:00:00Z');
    expect(newDerivedResult(job, undefined, started)).toBe(true);
    expect(newDerivedResult(job, 'done', started)).toBe(false);
    expect(newDerivedResult({ ...job, startedAt: '2026-10-29T10:00:00Z' }, undefined, started)).toBe(false);
    expect(newDerivedResult({ ...job, startedAt: '2026-10-29T10:00:00Z' }, 'running', started)).toBe(true);
    expect(newDerivedResult({ ...job, status: 'running' }, undefined, started)).toBe(false);
    expect(newDerivedResult({ ...job, steps: [{ tool: 'check' }] as JobInfo['steps'] }, undefined, started)).toBe(false);
    expect(finishedNotice({ title: 'Приёмка M02', status: 'interrupted', error: 'Сеанс завершён.' })).toEqual({
      message: 'Приёмка M02: не выполнено. Сеанс завершён. Подробности — в журнале заданий.',
      severity: 'error'
    });
  });
  it('называет задание и ведёт в журнал при сбое', () => {
    expect(finishedNotice({ title: 'Отправка M08', status: 'done' })).toEqual({ message: 'Отправка M08: выполнено.', severity: 'success' });
    expect(finishedNotice({ title: 'Отправка M08', status: 'failed', error: 'Нет связи.' }).message).toBe(
      'Отправка M08: не выполнено. Нет связи. Подробности — в журнале заданий.'
    );
  });
  it('сообщает о задании агента вне его страницы', () => {
    expect(agentOwnerShowsResult({ task: 'ai-clip-scenario:scenes' }, '/project/scenario')).toBe(true);
    expect(agentOwnerShowsResult({ task: 'ai-clip-scene:prepare' }, '/jobs')).toBe(false);
    expect(agentOwnerShowsResult({ task: 'Опоры M23: Codex' }, '/project/production')).toBe(true);
    expect(agentFinishedNotice({ task: 'ai-clip-scenario:scenes', status: 'completed' }).message).toContain('«Сценарий»');
    expect(agentFinishedNotice({ task: 'ai-clip-scene:prepare', status: 'failed' }).severity).toBe('error');
  });
});

// Целые сообщения и переходы ожидаются независимо от словарей и таблицы страниц.
describe('сохранение фоновых уведомлений', () => {
  it.each([
    ['completed', 'Агент закончил работу: предложение готово к просмотру.', 'success'],
    ['cancelled', 'Задание агента остановлено.', 'warning'],
    ['failed', 'Задание агента не выполнено. Подробности — в журнале заданий.', 'error']
  ] as const)('сохраняет фразу и ссылку при %s', (status, prefix, severity) => {
    for (const [task, page, route] of [
      ['ai-clip-scenario', 'Сценарий', '/project/scenario'],
      ['ai-clip-scenario:scenes', 'Сценарий', '/project/scenario'],
      ['ai-clip-reference-advice', 'Кастинг', '/project/cast'],
      ['ai-clip-scene:prepare', 'Производство', '/project/production']
    ]) {
      const notice = agentFinishedNotice({ task, status });
      expect(notice).toEqual({ message: `${prefix} Откройте страницу «${page}».`, severity });
      const html = renderToStaticMarkup(createElement(MemoryRouter, { initialEntries: ['/jobs'] }, createElement(LinkedText, { text: notice.message })));
      expect(html).toContain(`href="${route}"`);
      expect(html).toContain(`«${page}»</a>.`);
    }
  });

  it('сохраняет пробелы вокруг отсутствующей и сложной ошибки', () => {
    expect(finishedNotice({ title: 'Запрос «А»', status: 'failed' })).toEqual({
      message: 'Запрос «А»: не выполнено. Подробности — в журнале заданий.',
      severity: 'error'
    });
    expect(finishedNotice({ title: 'Запрос «А»', status: 'failed', error: 'C:\\Клип & <кадр>\nОшибка' }).message).toBe(
      'Запрос «А»: не выполнено. C:\\Клип & <кадр>\nОшибка Подробности — в журнале заданий.'
    );
  });
});

it('итог локальной разметки принадлежит странице таймингов, а не общему tool-маршруту', () => {
  const job = { kind: 'tool' as const, steps: [{ tool: 'align_lyrics' }] as JobInfo['steps'] };
  expect(ownerShowsResult(job, '/project/timing')).toBe(true);
  expect(ownerShowsResult(job, '/project')).toBe(false);
});

it('подготовка вокала сообщает итог на странице таймингов, без маршрута производства', () => {
  const job = { kind: 'tool' as const, steps: [{ tool: 'separate_vocals' }] as JobInfo['steps'] };
  expect(ownerShowsResult(job, '/project/timing')).toBe(true);
  expect(ownerShowsResult(job, '/project')).toBe(false);
});

describe('живой владелец результата', () => {
  it('без регистрации совпадения маршрута недостаточно', () => {
    expect(actualOwnerShowsResult({ id: 'unowned', project: '/synthetic/alpha', kind: 'tool' }, '/project', '/synthetic/alpha')).toBe(false);
    expect(actualAgentOwnerShowsResult({ id: 'unowned', project: '/synthetic/alpha', task: 'ai-clip-scenario' }, '/project/scenario', '/synthetic/alpha')).toBe(
      false
    );
  });
  it('сверяет проект, канал, ID и cleanup каждого экземпляра', () => {
    const owners = new ResultOwners();
    const first = owners.register('A', '/project', 'tool', ['job']);
    const second = owners.register('A', '/project', 'tool', ['job']);
    expect(owners.has('A', '/project', 'tool', 'job')).toBe(true);
    expect(owners.has('B', '/project', 'tool', 'job')).toBe(false);
    expect(owners.has('A', '/project', 'agent', 'job')).toBe(false);
    expect(owners.has('A', '/project', 'tool', 'other')).toBe(false);
    expect(owners.has(null, '/project', 'tool', 'job')).toBe(false);
    first();
    expect(owners.has('A', '/project', 'tool', 'job')).toBe(true);
    second();
    expect(owners.has('A', '/project', 'tool', 'job')).toBe(false);
  });
  it.each(['tool', 'agent'] as const)('проект чужого задания не принадлежит открытому владельцу %s', (channel) => {
    const stop = resultOwners.register('B', '/project/production', channel, ['job']);
    try {
      expect(
        channel === 'tool'
          ? actualOwnerShowsResult({ id: 'job', project: 'A', kind: 'submit' }, '/project/production', 'B')
          : actualAgentOwnerShowsResult({ id: 'job', project: 'A', task: 'ai-clip-scene:prepare' }, '/project/production', 'B')
      ).toBe(false);
    } finally {
      stop();
    }
  });
});
