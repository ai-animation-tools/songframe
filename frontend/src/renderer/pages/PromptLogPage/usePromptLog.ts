/** Список журнала отправок проекта: первое чтение и опрос, пока страница открыта. */
import { useEffect, useRef, useState } from 'react';
import type { PromptLogSummary } from '@shared/types';
import { RequestScope } from '../../hooks/requestScope';
import { useApp } from '../../state';

/** Интервал опроса: выполняющиеся отправки сменяют итог без ручного обновления. */
export const PROMPT_LOG_POLL_MS = 3000;

/** Поколение проекта связывает список и ошибку с тем же источником, что и раскрытие записи. */
interface Snapshot {
  current(): boolean;
  entries: PromptLogSummary[] | null;
  error: string | null;
}

export function usePromptLog(project: string) {
  const { describeError } = useApp();
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const scope = useRef(new RequestScope()).current;
  scope.update(project);

  useEffect(() => {
    if (!project) return;
    const current = scope.capture();
    let entries: PromptLogSummary[] | null = null;
    let timer: ReturnType<typeof setTimeout>;
    const read = async (): Promise<void> => {
      let error: string | null = null;
      try {
        entries = await window.api.promptLog.list(project);
      } catch (reason) {
        error = describeError(reason);
      }
      if (!current()) return;
      setSnapshot({ current, entries, error });
      timer = setTimeout(() => void read(), PROMPT_LOG_POLL_MS);
    };
    void read();
    return () => {
      scope.invalidate();
      clearTimeout(timer);
    };
  }, [describeError, project, scope]);

  const visible = snapshot?.current() ? snapshot : null;
  return { entries: visible?.entries ?? null, error: visible?.error ?? null };
}
