/** Отправки выбранных проектов. Отказ одного журнала не скрывает остальные. */
import { useEffect, useRef, useState } from 'react';
import type { PromptLogSummary } from '@shared/types';
import { RequestScope } from '../../hooks/requestScope';
import { useApp } from '../../state';

export const PROMPT_LOG_POLL_MS = 3000;

export interface ProjectLog {
  project: string;
  entries: PromptLogSummary[];
  error: string | null;
}

interface Snapshot {
  current(): boolean;
  logs: ProjectLog[];
}

export function usePromptLog(projects: string[], query: string) {
  const { describeError } = useApp();
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const scope = useRef(new RequestScope()).current;
  // Опрос заданий создаёт новый массив даже при прежнем наборе путей.
  const paths = projects.join('\0');
  scope.update(JSON.stringify([paths, query]));

  useEffect(() => {
    if (!paths) return;
    const current = scope.capture();
    const timers = new Map<string, ReturnType<typeof setTimeout>>();
    const results = new Map<string, ProjectLog>();
    const read = async (project: string): Promise<void> => {
      let entries = results.get(project)?.entries ?? [];
      let error: string | null = null;
      try {
        entries = await window.api.promptLog.list(project, query);
      } catch (reason) {
        error = describeError(reason);
      }
      if (!current()) return;
      results.set(project, { project, entries, error });
      setSnapshot({ current, logs: [...results.values()] });
      timers.set(
        project,
        setTimeout(() => void read(project), PROMPT_LOG_POLL_MS)
      );
    };
    for (const project of paths.split('\0')) {
      // Не перечитываем все JSON на каждое нажатие клавиши.
      if (query)
        timers.set(
          project,
          setTimeout(() => void read(project), 250)
        );
      else void read(project);
    }
    return () => {
      scope.invalidate();
      timers.forEach(clearTimeout);
    };
  }, [describeError, paths, query, scope]);

  const logs = snapshot?.current() ? snapshot.logs : [];
  return { logs, loading: logs.length < projects.length };
}
