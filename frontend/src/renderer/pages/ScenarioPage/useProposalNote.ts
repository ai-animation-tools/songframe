import { useEffect, useState } from 'react';
import { useApp } from '../../state';
import type { useScenarioWorkflow } from './useScenarioWorkflow';

/** Замечание сохраняется после паузы ввода и перед сменой версии или закрытием.
 * Опрос задания не должен заменять ещё не записанный авторский текст. */
export function useProposalNote(
  project: string,
  id: string | undefined,
  draft: string | undefined,
  pending: boolean,
  save: ReturnType<typeof useScenarioWorkflow>['saveRevision']
) {
  const { notify } = useApp();
  const [note, setNote] = useState(draft ?? '');
  const saveNote = async (selected = id) => !id || !selected || (selected === id && note === draft) || save(id, selected, note);
  useEffect(() => {
    if (!id || pending || note === draft) return;
    const timer = setTimeout(() => {
      void window.api.scenarioWorkflow.saveRevisionDraft(project, id, id, note).catch((reason) => notify(String(reason), 'warning'));
    }, 500);
    return () => clearTimeout(timer);
  }, [project, id, draft, note, pending, notify]);
  return { note, setNote, saveNote };
}
