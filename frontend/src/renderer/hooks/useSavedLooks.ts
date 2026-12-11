import { useCallback, useEffect, useRef, useState } from 'react';
import type { SavedLooksView } from '@shared/saved-looks';
import { useApp } from '../state';

/**
 * Сохранённые образы проекта: статусы загружаются сами при открытии страницы и при смене revision (после
 * сохранения исходников меняются снимки, а с ними — «устарел»), без ручной кнопки проверки. Действия окна
 * образа возвращают новое состояние целиком. Go держит библиотеку аккаунта в памяти, поэтому смена revision
 * не ходит к провайдеру; refresh — явное обновление по кнопке. Общий для «Исходников» и «Кастинга».
 */
export function useSavedLooks(project: string | null, revision?: string) {
  const { describeError } = useApp();
  const [view, setView] = useState<SavedLooksView | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const generation = useRef(0);

  /** Запрашивает состояние; refresh — заставить Go обновить библиотеку аккаунта у провайдера. */
  const load = useCallback(
    (target: string, refresh: boolean) => {
      const current = ++generation.current;
      setLoading(true);
      setLoadError(null);
      window.api.savedLooks
        .view(target, refresh)
        .then((next) => {
          if (generation.current === current) setView(next);
        })
        .catch((reason: unknown) => {
          if (generation.current === current) setLoadError(describeError(reason));
        })
        .finally(() => {
          if (generation.current === current) setLoading(false);
        });
    },
    [describeError]
  );

  useEffect(() => {
    // Вид принадлежит проекту; смена revision того же проекта сохраняет его до нового ответа.
    setView(null);
    setLoading(false);
    setLoadError(null);
  }, [project]);

  useEffect(() => {
    if (!project) {
      generation.current++;
      return;
    }
    load(project, false);
    return () => {
      // Поздний ответ после смены проекта или размонтирования не перекрывает новое состояние.
      // eslint-disable-next-line react-hooks/exhaustive-deps -- счётчик поколений ответов, а не узел DOM: увеличивается его текущее значение.
      generation.current++;
    };
  }, [project, revision, load]);

  /** Явное обновление списка образов аккаунта у провайдера (кнопка «Обновить»). */
  const refresh = useCallback(() => {
    if (project) load(project, true);
  }, [project, load]);

  /** Выполняет действие окна образа и принимает его итог; ошибка — текстом для окна, состояние прежнее. */
  const run = useCallback(
    async (action: (project: string) => Promise<SavedLooksView>): Promise<string | null> => {
      if (!project) return null;
      // Действие заменяет прежнее чтение, включая его индикатор и ошибку: отсечённый finally их не очистит.
      // Занятость самого действия показывает окно образа, а loading относится только к чтению библиотеки.
      const current = ++generation.current;
      setLoading(false);
      setLoadError(null);
      try {
        const next = await action(project);
        if (generation.current === current) setView(next);
        return null;
      } catch (reason) {
        return describeError(reason);
      }
    },
    [project, describeError]
  );

  return { view, loading, loadError, run, refresh };
}
