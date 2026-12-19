/** Проверяем загрузку профиля и аккаунта на локальной модели настроек. Ответы приходят в заданном тестом порядке. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AgentAccountResult, AgentSettings } from '@shared/agents';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { settingsStoryApi } from '../../testing/settingsStories';
import { useAgentSettings } from './useAgentSettings';
import { useAgentAccount } from './useAgentAccount';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
const app = {
  online: true,
  notify: vi.fn(),
  describeError: String,
  setAgentProvider: vi.fn(),
  invalidateAiAccess: vi.fn(),
  refreshAiAccess: vi.fn(async () => undefined)
};
vi.mock('../../state', () => ({ useApp: () => app }));

const codex = { provider: 'codex', model: 'model-a' } as const;
const claude = { provider: 'claude', model: 'model-b' } as const;

// Локальная модель различает выбранного агента и сохранённые профили. Вызовы API считаем отдельно от итогового состояния.
function localAgents() {
  const agents = settingsStoryApi({ agent: codex, profiles: { codex, claude } }).agents!;
  return {
    ...agents,
    getProviderSettings: vi.fn(agents.getProviderSettings!),
    saveSettings: vi.fn(agents.saveSettings!),
    check: vi.fn(agents.check!),
    models: vi.fn(agents.models!),
    account: vi.fn(agents.account!)
  };
}
let agents: ReturnType<typeof localAgents>;
let harness: HookHarness;
beforeEach(() => {
  vi.clearAllMocks();
  app.online = true;
  agents = localAgents();
  harness = new HookHarness();
  vi.stubGlobal('window', { api: { agents } });
});
afterEach(() => {
  harness.unmount();
  vi.unstubAllGlobals();
});

describe('защита профиля при смене агента', () => {
  const form = () =>
    harness.render(() => {
      const state = useAgentSettings();
      const account = useAgentAccount(state.settings, !state.loading && !state.profileLoading && !state.profileError && !state.loadError);
      return { ...state, check: account.refresh };
    });

  it('до чтения и после отказа не проверяет и не записывает пустой профиль', async () => {
    const read = deferred<AgentSettings | null>();
    agents.getProviderSettings.mockReturnValueOnce(read.promise);
    form();
    await settle();
    form().change({ provider: 'claude' });
    agents.account.mockClear();
    agents.models.mockClear();
    expect(agents.getProviderSettings).toHaveBeenCalledExactlyOnceWith('claude');
    expect(form().profileLoading).toBe(true);
    await form().save();
    form().check();
    const reason = new Error('Чтение прервано');
    read.reject(reason);
    await settle();
    expect(form()).toMatchObject({ profileLoading: false, profileError: String(reason) });
    await form().save();
    form().check();
    expect(agents.check).not.toHaveBeenCalled();
    expect(agents.account).not.toHaveBeenCalled();
    expect(agents.models).not.toHaveBeenCalled();
    expect(agents.saveSettings).not.toHaveBeenCalled();
    expect(app.invalidateAiAccess).not.toHaveBeenCalled();
    expect(await agents.getSettings!()).toEqual(codex);
    expect(await agents.getProviderSettings('claude')).toEqual(claude);
  });

  it.each(['ответ', 'ошибка'])('после возврата к первому агенту прежний результат игнорируется (%s)', async (outcome) => {
    const read = deferred<AgentSettings | null>();
    agents.getProviderSettings.mockReturnValueOnce(read.promise);
    form();
    await settle();
    form().change({ provider: 'claude' });
    form().change({ provider: 'codex' });
    await settle();
    const draft = { ...codex, model: 'changed' };
    form().change(draft);
    if (outcome === 'ответ') read.resolve(claude);
    else read.reject(new Error('Поздний отказ'));
    await settle();
    expect(form()).toMatchObject({ settings: draft, profileLoading: false, profileError: null });
    expect(agents.saveSettings).not.toHaveBeenCalled();
    // Второе нажатие и смена агента приходят до следующей отрисовки формы.
    const current = form();
    const saving = current.save();
    current.change(claude);
    await Promise.all([saving, current.save()]);
    expect(agents.saveSettings).toHaveBeenCalledExactlyOnceWith(draft);
    expect(agents.getProviderSettings.mock.calls).toEqual([['claude'], ['codex']]);
    expect(form()).toMatchObject({ settings: draft, saving: false });
    expect(await agents.getSettings!()).toEqual(draft);
    expect(await agents.getProviderSettings('claude')).toEqual(claude);
  });
});

describe('сведения аккаунта принадлежат текущему профилю', () => {
  const show = (settings: AgentSettings, ready = true) => harness.render(() => useAgentAccount(settings, ready));

  it.each(['ответ', 'ошибка'])('не показывает поздние сведения после смены агента (%s)', async (outcome) => {
    const read = deferred<AgentAccountResult>();
    const old = await agents.account(codex);
    agents.account.mockClear().mockReturnValueOnce(read.promise);
    show(codex, false);
    expect(agents.account).not.toHaveBeenCalled();
    show(codex);
    expect(show(claude)).toMatchObject({ result: null, loading: true });
    await settle();
    if (outcome === 'ответ') read.resolve(old);
    else read.reject(new Error('Служебное сообщение'));
    await settle();
    expect(show({ ...claude, model: 'changed' })).toMatchObject({ result: { provider: 'claude' }, loading: false, failed: false });
    expect(agents.account.mock.calls).toEqual([[{ provider: 'codex' }], [{ provider: 'claude' }]]);
    expect(agents.saveSettings).not.toHaveBeenCalled();
  });

  it('проверяет через аккаунт один раз, обновляет каталог и доступ, не записывает модель черновика', async () => {
    show(codex);
    await settle();
    const draft = { ...codex, model: 'draft' };
    const manual = show(draft);
    expect(agents.account).toHaveBeenCalledOnce();
    expect(agents.models).toHaveBeenCalledOnce();
    agents.account.mockClear();
    agents.models.mockClear();
    manual.refresh();
    show(draft).refresh();
    await settle();
    expect(show(draft).result?.diagnostic.authorization).toBe('authenticated');
    expect(agents.account).toHaveBeenCalledExactlyOnceWith({ provider: 'codex' });
    expect(agents.check).not.toHaveBeenCalled();
    expect(agents.models).toHaveBeenCalledExactlyOnceWith({ provider: 'codex' });
    expect(app.refreshAiAccess).toHaveBeenCalledOnce();
    expect(agents.saveSettings).not.toHaveBeenCalled();
    expect(await agents.getSettings!()).toEqual(codex);
  });

  it('без сети проверяет только программу, после подключения автоматически запрашивает аккаунт и каталог', async () => {
    app.online = false;
    show(codex).refresh();
    await settle();
    expect(show(codex)).toMatchObject({ result: null, local: { authorization: 'authenticated' }, loading: false });
    expect(agents.check).toHaveBeenCalledExactlyOnceWith({ provider: 'codex' });
    expect(agents.account).not.toHaveBeenCalled();
    expect(agents.models).not.toHaveBeenCalled();
    expect(app.refreshAiAccess).not.toHaveBeenCalled();
    app.online = true;
    expect(show(codex)).toMatchObject({ result: null, local: null, loading: true });
    await settle();
    expect(show(codex).result?.provider).toBe('codex');
    expect(agents.account).toHaveBeenCalledOnce();
    expect(agents.models).toHaveBeenCalledOnce();
    app.online = false;
    expect(show(codex)).toMatchObject({ result: null, local: null, loading: false });
  });

  it('при обновлении сразу скрывает прежние данные и позволяет повторить чтение после ошибки', async () => {
    show(codex);
    await settle();
    const first = show(codex);
    expect(first.result?.provider).toBe('codex');
    agents.account.mockRejectedValueOnce(new Error('Служебное сообщение'));
    first.refresh();
    expect(show(codex)).toMatchObject({ result: null, loading: true });
    await settle();
    const failed = show(codex);
    expect(failed).toMatchObject({ result: null, loading: false, failed: true });
    failed.refresh();
    show(codex);
    await settle();
    expect(show(codex)).toMatchObject({ result: first.result, loading: false, failed: false });
    expect(agents.account).toHaveBeenCalledTimes(3);
    expect(agents.saveSettings).not.toHaveBeenCalled();
  });
});
