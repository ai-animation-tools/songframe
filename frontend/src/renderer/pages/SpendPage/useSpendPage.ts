/** Данные страницы «Расход»: первое чтение и перечитывание после правок; поздний ответ прежнего проекта отбрасывается. */
import { useCallback, useEffect, useRef, useState } from 'react';
import type { SpendPage } from '@shared/types';
import { useApp } from '../../state';

export function useSpendPage(project: string): { page: SpendPage | null; error: string | null; reload(): Promise<void> } {
  const { describeError } = useApp();
  const [page, setPage] = useState<SpendPage | null>(null);
  const [error, setError] = useState<string | null>(null);
  // Номер запроса: ответ устаревшего запроса не заменяет более свежий.
  const latest = useRef(0);

  const reload = useCallback(async () => {
    const id = ++latest.current;
    try {
      const next = await window.api.spend.page(project);
      if (id === latest.current) {
        setPage(next);
        setError(null);
      }
    } catch (reason) {
      if (id === latest.current) setError(describeError(reason));
    }
  }, [project, describeError]);

  useEffect(() => {
    setPage(null);
    void reload();
    // Ответ после ухода со страницы или смены проекта уже никому не нужен.
    const counter = latest;
    return () => {
      counter.current++;
    };
  }, [reload]);

  return { page, error, reload };
}
