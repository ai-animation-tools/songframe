/** Аккаунт читается для текущего CLI; модель и сохранение формы не меняют источник его лимитов. */
import { useCallback, useEffect, useRef, useState } from 'react';
import type { AgentAccountResult, AgentCheckResult, AgentSettings } from '@shared/agents';
import { RequestScope } from '../../hooks/requestScope';
import { useApp } from '../../state';
import { useAgentModels } from './useAgentModels';

interface Snapshot {
  current(): boolean;
  result?: AgentAccountResult;
  local?: AgentCheckResult;
  loading?: boolean;
  failed?: boolean;
}

export function useAgentAccount(settings: AgentSettings | null, ready: boolean) {
  const { online, refreshAiAccess, notify, describeError } = useApp();
  const provider = ready ? settings?.provider : undefined;
  const models = useAgentModels(provider, online);
  const scope = useRef(new RequestScope()).current;
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);

  // Инвалидация при render сразу скрывает прежний аккаунт, в том числе при A → B → A.
  scope.update(JSON.stringify([online, provider]));
  const read = useCallback(async () => {
    if (!provider) return;
    scope.invalidate();
    const current = scope.capture();
    setSnapshot({ current, loading: true });
    try {
      // Сетевая проверка уже содержит диагностику CLI и может уточнить статус входа по ответу сервера.
      const data = online ? { result: await window.api.agents.account({ provider }) } : { local: await window.api.agents.check({ provider }) };
      if (current()) setSnapshot({ current, ...data });
    } catch {
      // Текст ошибки CLI может содержать служебный вывод или личные данные.
      if (current()) setSnapshot({ current, failed: true });
    }
  }, [online, provider, scope]);

  useEffect(() => {
    if (online) void read();
    return () => scope.invalidate();
  }, [online, read, scope]);

  const visible = snapshot?.current() ? snapshot : null;
  const loading = visible?.loading ?? (!!provider && online && !visible);
  return {
    result: visible?.result ?? null,
    local: visible?.local ?? null,
    loading,
    failed: visible?.failed ?? false,
    models,
    refresh: (): void => {
      if (!provider || loading) return;
      void read();
      if (online) {
        // После установки или входа каталог и доступ сохранённого агента могли измениться.
        models.refresh();
        void refreshAiAccess().catch((error) => notify(describeError(error), 'error'));
      }
    }
  };
}
