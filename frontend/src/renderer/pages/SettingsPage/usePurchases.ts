/** Покупки для курса в долларах: чтение при открытии и сохранение списка целиком; ответ Go заменяет список. */
import { useCallback, useEffect, useRef, useState } from 'react';
import type { SpendPurchase } from '@shared/types';
import { useApp } from '../../state';

export function usePurchases() {
  const { describeError } = useApp();
  const [list, setList] = useState<SpendPurchase[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const alive = useRef(true);

  useEffect(() => {
    alive.current = true;
    setLoading(true);
    setLoadError(null);
    window.api.spend
      .purchases()
      .then((value) => {
        if (!alive.current) return;
        setList(value);
        setLoading(false);
      })
      .catch((error) => {
        if (!alive.current) return;
        setLoadError(describeError(error));
        setLoading(false);
      });
    return () => {
      alive.current = false;
    };
  }, [describeError]);

  /** Сохраняет список целиком; возвращает текст ошибки или null. */
  const save = useCallback(
    async (next: SpendPurchase[]): Promise<string | null> => {
      setSaving(true);
      try {
        const saved = await window.api.spend.savePurchases(next);
        if (alive.current) setList(saved);
        return null;
      } catch (error) {
        return describeError(error);
      } finally {
        if (alive.current) setSaving(false);
      }
    },
    [describeError]
  );

  return { list, loading, loadError, saving, save };
}
