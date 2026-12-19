/** SSR проверяет текст, ссылки и пустые слоты без запуска проверок среды или входа в провайдеры. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import type { AppState, EnvironmentCheck } from '@shared/types';
import { environmentTexts } from '@shared/texts/environment';
import { commonTexts } from '@shared/texts/common';
import * as actions from '../../components/ActionButton';
import { ApplicationResources } from './components/ApplicationResources';
import { EnvironmentCheckRow, type ProviderLogin } from './components/EnvironmentCheckRow';
import { EnvironmentDiagnostics } from './components/EnvironmentDiagnostics';

const sample = '«Тест» <script> & C:\\путь\\модель';
const check: EnvironmentCheck = { id: 'fixture', label: sample, ok: true, detail: 'Готово', hint: '', productionOnly: false, loginProvider: 'fixture' };
const text = (html: string): string => html.replace(/<style[^>]*>[\s\S]*?<\/style>/g, '').replace(/<[^>]+>/g, '');

// Проверяем доступность именно подписанного действия. В ожидании одновременно видны вход и отмена.
function expectAction(html: string, label: string, disabled: boolean) {
  const button = [...html.matchAll(/<button\b[^>]*>[\s\S]*?<\/button>/g)].find(([markup]) => text(markup) === label);
  expect(button, label).toBeDefined();
  expect(button![0].includes('disabled=""')).toBe(disabled);
}

function row(login: Partial<ProviderLogin> = {}, result: Partial<EnvironmentCheck> = {}): string {
  return renderToStaticMarkup(
    createElement(EnvironmentCheckRow, {
      check: { ...check, ...result },
      category: 'core',
      logins: { fixture: { status: 'authenticated', loggingIn: true, offline: false, onLogin: vi.fn(), ...login } }
    })
  );
}

describe('тексты среды', () => {
  it('сохраняет целые фразы диагностики и спецсимволы параметров', () => {
    expect(environmentTexts.authCheckFailed(sample)).toBe('Не удалось проверить вход: «Тест» <script> & C:\\путь\\модель');
    expect(environmentTexts.checksMissing(sample)).toBe('Проверка среды завершена. Не найдено: «Тест» <script> & C:\\путь\\модель.');
    expect(environmentTexts.checkFailed(sample)).toBe('Не удалось проверить среду: «Тест» <script> & C:\\путь\\модель');
    expect(environmentTexts.checkInterrupted(sample)).toBe(
      'Не удалось завершить проверку: «Тест» <script> & C:\\путь\\модель. Показаны последние доступные результаты.'
    );
    expect(environmentTexts.missingCore(sample)).toBe('Без этого приложение работает не полностью: «Тест» <script> & C:\\путь\\модель.');
    expect(environmentTexts.missingProduction(sample)).toBe(
      'Просмотр и редактирование работают. Не найдены локальные зависимости: «Тест» <script> & C:\\путь\\модель.'
    );
    expect(environmentTexts.checking(sample)).toBe('«Тест» <script> & C:\\путь\\модель: выполняется проверка');
    expect(environmentTexts.elapsed('1,5')).toBe('Время проверки: 1,5 с');
    expect(environmentTexts.checkElapsed('0,0')).toBe('· 0,0 с');
  });

  it('сохраняет условную ссылку входа, точный текст вокруг неё и экранирование URL', () => {
    const html = row({ authorizeUrl: 'https://example.test/login?a=1&b=%22', onCancel: vi.fn() });
    expect(html).toContain('href="https://example.test/login?a=1&amp;b=%22" target="_blank" rel="noreferrer"');
    // Провайдер ждёт подтверждения 300 секунд. Подпись в минутах должна сохранить срок после редактуры.
    expect(environmentTexts.loginWaiting.match(/\d+/g)).toEqual(['5']);
    const invitation = environmentTexts.browserNotOpened.replace('{link}', environmentTexts.openLogin);
    expect(text(html)).toContain(environmentTexts.loginWaiting + invitation);
    expect(html).toContain(`>${environmentTexts.openLogin}</a>`);
    expectAction(html, environmentTexts.cancelLogin, false);
    expectAction(html, environmentTexts.changeAccount, true);
    const withoutUrl = row();
    expect(text(withoutUrl)).toContain(environmentTexts.loginWaiting);
    expect(text(withoutUrl)).not.toContain(invitation);
    expect(withoutUrl).not.toContain('href=');
    expect(text(withoutUrl)).not.toContain(environmentTexts.cancelLogin);
    const finished = row({ loggingIn: false, authorizeUrl: 'https://example.test', onCancel: vi.fn() });
    expect(text(finished)).not.toContain(environmentTexts.loginWaiting);
    expect(text(finished)).not.toContain(environmentTexts.cancelLogin);
    expect(finished).not.toContain('href=');
    expect(html).not.toContain('<script>');
    expect(html).toContain('«Тест» &lt;script&gt; &amp; C:\\путь\\модель');
  });

  it.each([
    { status: 'unauthenticated', loggingIn: false },
    { status: 'unknown', loggingIn: false, onCheck: vi.fn() },
    { status: 'authenticated', loggingIn: true, authorizeUrl: 'https://example.test/login', onCancel: vi.fn() }
  ] satisfies Partial<ProviderLogin>[])('не оборачивает блочные действия входа в абзац: $status', (login) => {
    const html = row(login);
    // Проверяем HTML после рендера MUI: JSX-фрагмент сам по себе не отменяет стандартный тег p.
    const secondary = html.match(/<(\w+)\b[^>]*class="[^"]*\bMuiListItemText-secondary\b[^"]*"/);
    expect(secondary?.[1]).toBe('div');
    expect(html).toContain('<button');
    if (login.authorizeUrl) {
      expect(html).toContain('href="https://example.test/login"');
      expectAction(html, environmentTexts.cancelLogin, false);
    }
  });

  it.each([
    ['checking', environmentTexts.checkingLogin],
    ['authenticated', environmentTexts.changeAccount],
    ['unauthenticated', environmentTexts.login],
    ['unknown', environmentTexts.checkLogin]
  ] as const)('статус %s определяет доступное действие и обработчик', async (status, label) => {
    const onCheck = vi.fn();
    const onLogin = vi.fn();
    const action = vi.spyOn(actions, 'ActionButton');
    try {
      const html = row({ status, loggingIn: false, onCheck, onLogin });
      expectAction(html, label, status === 'checking');
      if (status === 'checking') expect(html).toContain(environmentTexts.waitForAuth);
      else await action.mock.lastCall![0].onClick!({} as never);
      expect(onCheck).toHaveBeenCalledTimes(status === 'unknown' ? 1 : 0);
      expect(onLogin).toHaveBeenCalledTimes(status === 'authenticated' || status === 'unauthenticated' ? 1 : 0);
    } finally {
      action.mockRestore();
    }
  });

  it('объясняет запрет входа до завершения проверки, при отказе и без сети', () => {
    const login = { status: 'unauthenticated', loggingIn: false } as const;
    for (const [html, reason] of [
      [row({ ...login, offline: true }), commonTexts.network.actionOffline],
      [row(login, { status: 'running' }), environmentTexts.waitForEnvironment],
      [row(login, { ok: false }), environmentTexts.fixCheckProblem]
    ]) {
      expectAction(html, environmentTexts.login, true);
      expect(html).toContain(reason);
    }
    const unknown = row({ status: 'unknown', loggingIn: false });
    expectAction(unknown, environmentTexts.checkLogin, true);
    expect(unknown).toContain(environmentTexts.repeatEnvironment);
  });

  it('показывает проверяемую строку и её время с точностью до десятой секунды', () => {
    expect(row({}, { status: 'running' })).toContain('aria-label="«Тест» &lt;script&gt; &amp; C:\\путь\\модель: выполняется проверка"');
    const diagnostic = (elapsedMs: number) =>
      text(renderToStaticMarkup(createElement(EnvironmentCheckRow, { check: { ...check, elapsedMs }, category: 'core' })));
    expect(diagnostic(1500)).toContain('· 1,5 с');
    expect(diagnostic(0)).toContain('· 0,0 с');
    expect(text(row({}, { elapsedMs: 1500 }))).not.toContain('· 1,5 с');
  });

  it('оставляет отсутствующий локальный путь пустым, а заданный безопасно выводит', () => {
    const empty = text(renderToStaticMarkup(createElement(ApplicationResources, { state: null })));
    expect(empty).toContain('Определяем ресурсы…Локальное состояние (текущий проект, история): ');
    expect(empty).not.toContain('undefined');
    expect(empty).not.toContain('{path}');
    const html = renderToStaticMarkup(createElement(ApplicationResources, { state: { localDir: sample, packaged: true } as AppState }));
    expect(text(html)).toContain('Локальное состояние (текущий проект, история): «Тест» &lt;script&gt; &amp; C:\\путь\\модель');
    expect(html).not.toContain('<script>');
  });

  it('экранирует ошибки и разделяет основные и производственные зависимости', () => {
    const diagnostics = (checks: EnvironmentCheck[], error: string | null = null) =>
      renderToStaticMarkup(createElement(EnvironmentDiagnostics, { checks, loading: false, error }));
    const failed = { ...check, ok: false };
    const html = diagnostics([failed], sample);
    // В самом словаре целые фразы уже проверены выше. Здесь важны выбор сообщения и точная передача данных.
    const escaped = renderToStaticMarkup(sample);
    expect(text(html)).toContain(environmentTexts.checkInterrupted(escaped));
    expect(text(html)).toContain(environmentTexts.missingCore(escaped));
    expect(text(html)).not.toContain(environmentTexts.missingProduction(escaped));
    expect(html).not.toContain('<script>');
    const production = diagnostics([{ ...failed, productionOnly: true }]);
    expect(text(production)).toContain(environmentTexts.missingProduction(escaped));
    expect(production).toContain('MuiAlert-standardWarning');
    expect(production).not.toContain('MuiAlert-standardError');
    const pending = diagnostics([{ ...failed, status: 'pending' }]);
    expect(pending).not.toContain('role="alert"');
    expect(text(diagnostics([check], sample))).not.toContain(environmentTexts.resourcesAvailable);
    expect(text(diagnostics([check]))).toContain(environmentTexts.resourcesAvailable);
  });
});
