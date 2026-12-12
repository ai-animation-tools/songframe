import { useCallback, useEffect, useMemo, useState } from 'react';
import type { SchemesFile } from '@shared/schemes';
import { useApp } from '../../state';

/**
 * Схемы локаций для блока «Точка съёмки»: успешный результат остаётся на странице, а после
 * ошибки очередное открытие снова запрашивает схемы. Раскрытые блок и карта делят один запрос.
 */
export function useSchemesOnDemand(): { schemes: SchemesFile | null; error: string | null; loaded: boolean; request(): void } {
  const { state, describeError } = useApp();
  const project = state?.current ?? '';
  // При A → B → A новый владелец A не принимает ответы первого посещения.
  const owner = useMemo(() => ({ project, pending: null as object | null, loaded: false }), [project]);
  const [result, setResult] = useState<{ owner: typeof owner; schemes: SchemesFile | null; error: string | null; loaded: boolean } | null>(null);
  useEffect(
    () => () => {
      owner.pending = null;
    },
    [owner]
  );
  const request = useCallback(() => {
    if (!owner.project || owner.pending || owner.loaded) return;
    const pending = {};
    owner.pending = pending;
    const read = async (): Promise<void> => {
      try {
        const view = await window.api.schemes.view(owner.project);
        if (owner.pending !== pending) return;
        owner.loaded = !view.damaged;
        setResult({
          owner,
          schemes: view.damaged ? null : view.document,
          error: view.damaged ? view.problems.join(' ') : null,
          loaded: owner.loaded
        });
      } catch (error) {
        if (owner.pending === pending) setResult({ owner, schemes: null, error: describeError(error), loaded: false });
      } finally {
        if (owner.pending === pending) owner.pending = null;
      }
    };
    void read();
  }, [owner, describeError]);
  const current = result?.owner === owner ? result : null;
  return { schemes: current?.schemes ?? null, error: current?.error ?? null, loaded: current?.loaded ?? false, request };
}
