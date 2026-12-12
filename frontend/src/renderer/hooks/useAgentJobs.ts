/** Подписка на проект либо весь журнал; промпты не восстанавливаются из истории автоматически. */
import { useEffect, useRef, useState } from 'react';
import type { AgentJob } from '@shared/agents';
import { useApp } from '../state';
import { applyAgentEvent, mergeAgentJobs } from './agentEvents';

export function useAgentJobs(project?: string) {
  const [jobs, setJobs] = useState<AgentJob[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const observer = useRef<{ load: () => Promise<void>; merge: (job: AgentJob) => void } | null>(null);
  const { describeError, notify } = useApp();
  useEffect(() => {
    let active = true;
    let known: AgentJob[] = [];
    type Update = (value: AgentJob[]) => AgentJob[];
    let pending: Update[] | null = null;
    setJobs([]);
    setError(null);
    const show = (next: AgentJob[]): void => {
      known = next;
      setJobs(next);
    };
    const update = (apply: Update): void => {
      pending?.push(apply);
      show(apply(known));
    };
    // События видны сразу, даже если чтение списка откажет. При чтении сохраняем также
    // события без снимка, чтобы применить их к ещё неизвестным заданиям из list.
    const unsubscribe = window.api.agents.onEvent((event) => {
      if (!active || (project !== undefined && event.project !== project)) return;
      update((value) => applyAgentEvent(value, event));
    });
    const load = async (): Promise<void> => {
      if (!active || pending) return;
      const base = known;
      const updates: Update[] = [];
      pending = updates;
      setLoading(true);
      try {
        const value = await window.api.agents.list(project);
        if (!active) return;
        // Сначала берём свежую версию каждого задания, затем применяем события и ответы
        // отмены, прибывшие во время чтения. Проверка sequence исключает повтор приращения.
        show(updates.reduce((jobs, apply) => apply(jobs), mergeAgentJobs(value, base)));
        setError(null);
      } catch (reason) {
        if (active) setError(describeError(reason));
      } finally {
        pending = null;
        if (active) {
          setLoading(false);
        }
      }
    };
    observer.current = { load, merge: (job) => update((value) => mergeAgentJobs(value, [job])) };
    void load();
    return () => {
      active = false;
      unsubscribe();
      observer.current = null;
    };
  }, [project, describeError]);

  const cancel = async (id: string): Promise<void> => {
    const owner = observer.current;
    if (!owner) return;
    try {
      const job = await window.api.agents.cancel(id);
      if (observer.current === owner) owner.merge(job);
    } catch (reason) {
      if (observer.current === owner) notify(describeError(reason), 'error');
    }
  };
  return { jobs, error, loading, retry: () => void observer.current?.load(), cancel };
}
