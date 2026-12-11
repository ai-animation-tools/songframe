/** Создание опоры сохраняет введённое указание до старта и помнит подтверждённую запись при отказе чтения. */
import { useEffect, useRef } from 'react';
import type { PackageView } from '@shared/types';
import { useApp } from '../../state';
import type { FrameInstruction } from './components/FrameActions';

/** Подтверждение относится к исходному снимку попытки: новый снимок снова сообщает действительность заметок. */
interface SavedInstruction extends FrameInstruction {
  pkg: PackageView;
  frame: string;
}

/** Публикацией замечания владеет production, запуском — productionworkflow; hook связывает только их ответы. */
export function useFrameCreation(
  project: string,
  pkg: PackageView | null | undefined,
  generate: () => Promise<boolean>,
  onApplied: (dir: string) => Promise<void>
) {
  const { notify, describeError } = useApp();
  const saved = useRef<SavedInstruction[]>([]);
  if (saved.current.length && saved.current[0].pkg !== pkg) saved.current = [];
  const active = useRef(true);
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  return async (frame: string, instruction?: FrameInstruction): Promise<boolean> => {
    if (!active.current) return false;
    try {
      if (instruction && pkg) {
        const persisted = pkg.keyframeNotes.some(
          (item) => item.active && item.frame === frame && item.note === instruction.note && item.scope === instruction.scope
        );
        // Отказ перечитывания оставляет тот же снимок: подтверждённое Go замечание второй раз не записываем.
        // Новый снимок без действующего замечания разрешает добавить его заново, например после явного снятия.
        const confirmed = saved.current.some(
          (remembered) => remembered.pkg === pkg && remembered.frame === frame && remembered.note === instruction.note && remembered.scope === instruction.scope
        );
        if (!persisted && !confirmed) {
          await window.api.production.addKeyframeNote(project, pkg.dir, frame, instruction.note, instruction.scope);
          saved.current.push({ ...instruction, pkg, frame });
        }
        if (!active.current) return false;
        await onApplied(pkg.dir);
      }
      if (!active.current) return false;
      return await generate();
    } catch (reason) {
      if (active.current) notify(describeError(reason), 'error');
      return false;
    }
  };
}
