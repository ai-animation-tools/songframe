/** Ошибки окна доходят до журнала сбоев, а уведомление о сбое ведёт на страницу журнала. */
import { describe, expect, it, vi } from 'vitest';
import type { Api } from '@shared/api';
import { linkSegments } from './components/linkTargets';
import { CRASH_NOTICE, installErrorReporting } from './diagnostics';

describe('Перехват ошибок renderer', () => {
  it('передаёт ошибку и отклонённое обещание в журнал сбоев приложения', () => {
    const target = new EventTarget();
    const reportRendererError = vi.fn();
    installErrorReporting(Object.assign(target, { api: { diagnostics: { reportRendererError } } as unknown as Api }));

    const error = new TypeError('нет свойства');
    const reason = 'Отказ API: M02\nподробности';
    const event = Object.assign(new Event('error'), { error, message: error.message, filename: 'app.js', lineno: 3, colno: 7 });
    target.dispatchEvent(event);
    target.dispatchEvent(Object.assign(new Event('unhandledrejection'), { reason }));

    // Если окно не передало объект ошибки, остаётся сообщение самого события.
    const message = 'Script error.';
    target.dispatchEvent(Object.assign(new Event('error'), { message }));
    expect(reportRendererError.mock.calls).toEqual([
      [{ kind: 'error', message: error.toString(), stack: error.stack, source: 'app.js:3:7' }],
      [{ kind: 'unhandledrejection', message: reason }],
      [{ kind: 'error', message }]
    ]);
  });

  it('уведомление об аварийном сеансе ссылается на «Журнал заданий»', () => {
    expect(linkSegments(CRASH_NOTICE).find((segment) => segment.target)?.target).toEqual({ path: '/jobs' });
  });
});
