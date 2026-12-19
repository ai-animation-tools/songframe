/** SSR проверяет контракт отображения без обращения к CLI или настоящим персональным данным. */
import { createElement, type ComponentProps } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { AgentAccountResult } from '@shared/agents';
import { agentTitle } from '@shared/agent-providers';
import { settingsTexts as labels } from '@shared/texts/settings';
import { AgentAccountPanel } from './AgentAccountPanel';

function account(overrides: Partial<AgentAccountResult> = {}): AgentAccountResult {
  return {
    provider: 'codex',
    checkedAt: '2026-10-25T12:00:00Z',
    diagnostic: { availability: 'available', authorization: 'unknown', message: 'Служебный вывод не показывать' },
    email: null,
    organization: null,
    authenticationMethod: null,
    plan: null,
    subscriptionStatus: null,
    subscriptionExpiresAt: null,
    limits: null,
    credits: null,
    ...overrides
  };
}

type PanelState = Partial<Pick<ComponentProps<typeof AgentAccountPanel>, 'loading' | 'failed'>>;

function render(result: AgentAccountResult | null, { loading = false, failed = false }: PanelState = {}): string {
  return renderToStaticMarkup(createElement(AgentAccountPanel, { provider: result?.provider ?? 'codex', result, loading, failed, online: true, local: null }));
}

function fieldValue(html: string, label: string): string | undefined {
  // Удаляем только стили SSR, чтобы проверить семантическую пару названия и значения независимо от Emotion className.
  const markup = html.replace(/<style[^>]*>[\s\S]*?<\/style>/g, '');
  const escapedLabel = label.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return new RegExp(`<dt\\b[^>]*>${escapedLabel}</dt><dd\\b[^>]*>([^<]*)</dd>`).exec(markup)?.[1];
}

describe('сведения об аккаунте CLI', () => {
  it.each([
    ['codex', 'https://chatgpt.com/codex/settings/usage', 'Личный кабинет Codex'],
    ['claude', 'https://claude.ai/settings/usage', 'Личный кабинет Claude Code']
  ] as const)('показывает ссылку на личный кабинет %s до загрузки сведений', (provider, url, label) => {
    const html = render(account({ provider }), { loading: true });
    expect(html).toContain(`href="${url}"`);
    expect(html).toContain(label);
    expect(html.indexOf(label)).toBeLessThan(html.indexOf(`aria-label="${labels.checkingAgent}"`));
  });

  it('подписывает каждое неизвестное поле и не угадывает аккаунт или тариф', () => {
    const result = account();
    const html = render(result);
    expect(labels.unknownAccount.trim()).not.toBe('');
    expect(html).not.toContain(result.diagnostic.message);
    for (const label of [
      labels.email,
      labels.organization,
      labels.authenticationMethod,
      labels.plan,
      labels.subscriptionStatus,
      labels.subscriptionExpires,
      labels.credits
    ]) {
      expect(fieldValue(html, label), label).toBe(labels.unknownAccount);
    }
    expect(html).toContain(labels.limitsUnknown);
    expect(html).toContain(labels.authorizationUnknown);
    expect(html).not.toContain('role="progressbar"');

    expect(html).not.toContain('личный');
    expect(html).not.toContain('корпоративный');
    expect(html).not.toContain('color:#d32f2f');
  });

  it('показывает подтверждённые поля, нулевые кредиты и нулевое использование', () => {
    const html = render(
      account({
        diagnostic: { availability: 'available', authorization: 'authenticated', message: 'Проверка' },
        email: 'fixture@example.test',
        organization: 'Тестовая организация',
        authenticationMethod: 'chatgpt',
        plan: 'plus',
        subscriptionStatus: 'active',
        credits: '0',
        limits: [{ label: 'Основной', usedPercent: 0, windowMinutes: 0, resetsAt: 0 }]
      })
    );
    for (const text of ['fixture@example.test', 'Тестовая организация', '1970']) {
      expect(html).toContain(text);
    }
    for (const [label, value] of [
      [labels.authenticationMethod, 'chatgpt'],
      [labels.plan, 'plus'],
      [labels.subscriptionStatus, 'active'],
      [labels.credits, '0'],
      [labels.limit, 'Основной'],
      [labels.used, '0%']
    ]) {
      expect(fieldValue(html, label), label).toBe(value);
    }
    expect(html).toContain(labels.remaining('100%'));
    expect(html).toContain('aria-valuenow="100"');
    expect(html).toContain('font-weight:600');
    expect(fieldValue(html, labels.window)).toBe(labels.minutes(0));
    expect(html).not.toContain('color:#d32f2f');
  });

  it('не теряет исчерпанный лимит, а неизвестный сброс и окно подписывает явно', () => {
    const label = 'Неделя';
    const html = render(account({ limits: [{ label, usedPercent: 100, windowMinutes: null, resetsAt: null }] }));
    expect(fieldValue(html, labels.limit)).toBe(label);
    expect(fieldValue(html, labels.used)).toBe('100%');
    expect(html).toContain(labels.remaining(labels.limitExhausted('0%')));
    expect(html).toContain('aria-valuenow="0"');
    expect(html).toContain('color:#d32f2f');
    expect(fieldValue(html, labels.window)).toBe(labels.unknownAccount);
    expect(html).toContain(labels.resets(labels.unknownAccount));
  });

  it('выравнивает все строки лимитов по той же сетке, что и поля аккаунта', () => {
    const html = render(account({ limits: [{ label: 'Основной', usedPercent: 22, windowMinutes: 300, resetsAt: null }] })).replace(
      /<style[^>]*>[\s\S]*?<\/style>/g,
      ''
    );
    const rowClass = (label: string): string | undefined => new RegExp(`<div class="([^"]+)"><dt\\b[^>]*>${label}</dt>`).exec(html)?.[1];
    const accountClass = rowClass(labels.organization);
    expect(accountClass).toBeDefined();
    for (const label of [labels.limit, labels.used, labels.window]) {
      expect(rowClass(label), label).toBe(accountClass);
    }
    expect(fieldValue(html, labels.used)).toBe('22%');
    expect(html).toContain(labels.remaining('78%'));
    expect(html).toContain('aria-valuenow="78"');
  });

  it.each([
    [74.9, null, '25,1%'],
    [75, '#e65100', labels.limitRunningOut('25%')],
    [89.9, '#e65100', labels.limitRunningOut('10,1%')],
    [90, '#d32f2f', labels.limitAlmostExhausted('10%')],
    [99, '#d32f2f', labels.limitAlmostExhausted('1%')]
  ] as const)('подсвечивает остаток при использовании %s%%', (usedPercent, color, value) => {
    const html = render(account({ limits: [{ label: 'Основной', usedPercent, windowMinutes: 300, resetsAt: null }] }));
    expect(html.includes('color:#e65100')).toBe(color === '#e65100');
    expect(html.includes('color:#d32f2f')).toBe(color === '#d32f2f');
    expect(html).toContain(labels.remaining(value));
  });

  it.each(['not_found', 'error'] as const)('при недоступности CLI (%s) показывает статус без сведений аккаунта', (availability) => {
    const result = account({ diagnostic: { availability, authorization: 'unknown', message: 'Служебный вывод' } });
    const html = render(result);
    expect(html).toContain('role="status"');
    expect(html).toContain(labels.agentStatus(availability === 'not_found' ? labels.notFound : labels.notRunning));
    expect(html).not.toContain('<dl');
    expect(html).not.toContain(result.diagnostic.message);
  });

  it('при чтении скрывает прежние данные', () => {
    const email = 'old@example.test';
    const message = 'Предупреждение прежнего аккаунта';
    const html = render(account({ email, message }), { loading: true });
    expect(html).toContain(`aria-label="${labels.checkingAgent}"`);
    expect(html).not.toContain(email);
    expect(html).not.toContain(message);
    expect(html).not.toContain('<dl');
  });

  it('после ошибки сообщает о возможности повторной проверки без отдельной кнопки обновления', () => {
    const html = render(null, { failed: true });
    expect(html).toContain('MuiAlert-standardWarning');
    expect(html).toContain(labels.checkFailed);
    expect(html).not.toContain('<dl');
    expect(html).not.toContain('<button');
  });

  it('выводит предупреждение приложения без служебной диагностики CLI', () => {
    const message = 'Сведения получены частично.';
    const result = account({ message });
    const html = render(result);
    expect(html).toContain('role="alert"');
    expect(html).toContain('MuiAlert-standardWarning');
    expect(html).toContain(message);
    expect(html).not.toContain(result.diagnostic.message);
  });

  it('красным выделяет подтверждённое отсутствие входа', () => {
    const html = render(account({ diagnostic: { availability: 'available', authorization: 'unauthenticated', message: 'Служебный вывод' } }));
    expect(html).toContain(labels.unauthenticated);
    expect(html).toContain('color:#d32f2f');
  });

  it('красным выделяет явный запрет использования и не выводит его из нулевого кредита или неизвестного статуса', () => {
    for (const provider of ['codex', 'claude'] as const) {
      const blocked = render(account({ provider, usageAllowed: false }));
      expect(blocked).toContain(labels.usageRestricted(agentTitle(provider)));
      expect(blocked).toContain('MuiAlert-standardError');
    }
    for (const usageAllowed of [undefined, null, true]) {
      const html = render(account({ usageAllowed, credits: '0', subscriptionStatus: null }));
      expect(fieldValue(html, labels.credits)).toBe('0');
      expect(html).not.toContain('role="alert"');
      expect(html).not.toContain('color:#d32f2f');
    }
  });
});
