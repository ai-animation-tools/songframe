/** SSR проверяет доступность сохранения до загрузки профилей; настоящие API и эффекты не запускаются. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { commonTexts } from '@shared/texts/common';
import { settingsTexts } from '@shared/texts/settings';
import { agentTitle } from '@shared/agent-providers';
import { AgentSettingsSection } from './components/AgentSettingsSection';
import { SettingsPage } from './SettingsPage';
import { useAgentSettings } from './useAgentSettings';
import { useInstalledAgents } from './useInstalledAgents';

vi.mock('../../state', () => ({
  useApp: () => ({ notify: vi.fn(), describeError: String, agentProvider: 'codex', online: true }),
  useOptionalApp: () => null
}));
vi.mock('./useAgentSettings', () => ({ useAgentSettings: vi.fn() }));
vi.mock('./useInstalledAgents', () => ({ useInstalledAgents: vi.fn() }));

beforeEach(() => {
  vi.mocked(useInstalledAgents).mockReturnValue({ claude: true, codex: true });
  vi.mocked(useAgentSettings).mockReturnValue({
    settings: { provider: 'codex', model: 'text-model' },
    loading: false,
    profileLoading: false,
    loadError: null,
    profileError: null,
    saving: false,
    change: vi.fn(),
    save: vi.fn()
  });
});

// Во время автоматического чтения разрешены сохранение и правка, но не повторная проверка.
function expectProfileActions(html: string, reason: string | null) {
  const buttons = [...html.matchAll(/<button\b[^>]*>[\s\S]*?<\/button>/g)].map(([button]) => button);
  for (const label of [settingsTexts.saveAgent, reason ? settingsTexts.checkAgentAndLimits : commonTexts.checking]) {
    const button = buttons.find((markup) => markup.endsWith(renderToStaticMarkup(label) + '</button>'));
    expect(button, label).toBeDefined();
    expect(button!.includes('disabled=""')).toBe(!!reason || label === commonTexts.checking);
    if (reason) expect(button).toContain(reason);
    else if (label === commonTexts.checking) expect(button).toContain(commonTexts.waitForCheck);
  }
  const input = html.match(/<input[^>]*role="combobox"[^>]*>/)?.[0];
  expect(input?.includes('disabled=""')).toBe(!!reason);
  expect(html.includes(settingsTexts.accountTitle)).toBe(!reason);
}

describe('сохранение профиля до загрузки', () => {
  const render = () => renderToStaticMarkup(createElement(MemoryRouter, null, createElement(AgentSettingsSection)));

  it('до ответа профиль недоступен для записи и проверки', () => {
    vi.mocked(useAgentSettings).mockReturnValue({ ...vi.mocked(useAgentSettings)(), profileLoading: true });
    const html = render();
    expect(html).toContain(`aria-label="${settingsTexts.loadingProfile}"`);
    expectProfileActions(html, settingsTexts.profileLoading);
  });

  it('не разрешает затереть профиль после ошибки его загрузки', () => {
    const profileError = 'Профиль не прочитан';
    vi.mocked(useAgentSettings).mockReturnValue({ ...vi.mocked(useAgentSettings)(), profileError });
    const html = render();
    expect(html).toContain(profileError);
    expect(html).toContain('MuiAlert-standardError');
    expectProfileActions(html, settingsTexts.profileFailed);
  });

  it('во время автоматической проверки разрешает правку и сохранение', () => {
    expectProfileActions(render(), null);
  });
});

describe('CLI находится только автоматически', () => {
  it.each([null, { provider: 'claude' as const }, { provider: 'codex' as const, model: 'text-model' }])('не показывает выбор пути к CLI для %s', (settings) => {
    vi.mocked(useAgentSettings).mockReturnValue({ ...vi.mocked(useAgentSettings)(), settings });
    const html = renderToStaticMarkup(createElement(MemoryRouter, null, createElement(SettingsPage)));
    expect(html).not.toContain('Путь к');
    expect(html).not.toContain('Выбрать файл');
    expect(html).not.toContain('Найти автоматически');
  });

  it('без агента не показывает поле модели', () => {
    vi.mocked(useAgentSettings).mockReturnValue({ ...vi.mocked(useAgentSettings)(), settings: null });
    const html = renderToStaticMarkup(createElement(MemoryRouter, null, createElement(SettingsPage)));
    expect(html).not.toContain('role="combobox"');
    expect(html).not.toContain('модель по умолчанию');
  });

  it('показывает сохранённую модель в поле со списком', () => {
    const html = renderToStaticMarkup(createElement(MemoryRouter, null, createElement(SettingsPage)));
    expect(html).toContain('Модель');
    expect(html).toMatch(/<input[^>]*value="text-model"/);
    expect(html).toContain('role="combobox"');
  });
});

describe('Выбор только найденных агентов', () => {
  const radioDisabled = (html: string, provider: string): boolean => {
    const radio = [...html.matchAll(/<input[^>]*type="radio"[^>]*>/g)].find(([tag]) => tag.includes(`value="${provider}"`));
    expect(radio, provider).toBeDefined();
    return radio![0].includes('disabled=""');
  };

  it('блокирует ненайденного агента и подписывает причину', () => {
    vi.mocked(useInstalledAgents).mockReturnValue({ claude: false, codex: true });
    const html = renderToStaticMarkup(createElement(MemoryRouter, null, createElement(SettingsPage)));
    expect(radioDisabled(html, 'claude')).toBe(true);
    expect(radioDisabled(html, 'codex')).toBe(false);
    expect(html).toContain(settingsTexts.agentMissing(agentTitle('claude')));
  });

  it('пока идёт проверка, выбор агента доступен: он не ждёт ответа программ', () => {
    vi.mocked(useInstalledAgents).mockReturnValue(null);
    const html = renderToStaticMarkup(createElement(MemoryRouter, null, createElement(SettingsPage)));
    expect(radioDisabled(html, 'claude')).toBe(false);
    expect(radioDisabled(html, 'codex')).toBe(false);
    expect(radioDisabled(html, '')).toBe(false);
  });
});
