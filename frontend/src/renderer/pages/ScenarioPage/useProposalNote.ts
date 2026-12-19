import { useEffect, useState } from 'react';
import { useApp } from '../../state';
import type { useScenarioWorkflow } from './useScenarioWorkflow';

/** Оба диалога перемонтируются по id редакции. Опрос не меняет текст ввода.
 * Пока пишется предыдущая версия, следующая ждёт её, даже при выходе. */
export function useProposalNote(
  project: string,
  id: string | undefined,
  draft: string | undefined,
  pending: boolean,
  save: ReturnType<typeof useScenarioWorkflow>['saveRevision']
) {
  const { notify } = useApp();
  const [note, showNote] = useState(draft ?? '');
  const [saving, setSaving] = useState(false);
  const [editor] = useState(() => {
    const state = {
      text: note,
      saved: note,
      writing: null as Promise<boolean> | null,
      leaving: null as Promise<boolean> | null,
      pending: false,
      timer: undefined as ReturnType<typeof setTimeout> | undefined
    };
    // После автосохранения вид родителя ещё старый. При явном переходе
    // обновляем его через workflow вместе с выбором редакции.
    const flush = async (selected?: string, currentDraft?: string): Promise<boolean> => {
      clearTimeout(state.timer);
      if (!id) return true;
      while (state.writing) {
        const previous = state.writing;
        const latest = state.text;
        if (!(await previous) && latest === state.text && !selected) return false;
      }
      const text = state.text;
      if (text === state.saved && (!selected || (selected === id && text === (currentDraft ?? '')))) return true;
      const write = async () => {
        try {
          if (selected) {
            if (!(await save(id, selected, text))) return false;
          } else {
            await window.api.scenarioWorkflow.saveRevisionDraft(project, id, id, text);
          }
          state.saved = text;
          return true;
        } catch (reason) {
          notify(String(reason), 'warning');
          return false;
        }
      };
      state.writing = write();
      const ok = await state.writing;
      state.writing = null;
      return ok;
    };
    const leave = (selected?: string, currentDraft?: string) => {
      if (state.leaving) return state.leaving;
      setSaving(true);
      state.leaving = flush(selected, currentDraft).then((ok) => {
        // При ответе главному окну ввод остаётся закрытым до выхода Wails.
        if (selected || !ok) {
          state.leaving = null;
          setSaving(false);
        }
        return ok;
      });
      return state.leaving;
    };
    return { state, flush, leave };
  });
  useEffect(() => {
    editor.state.pending = pending;
    if (pending) clearTimeout(editor.state.timer);
  }, [editor, pending]);
  useEffect(() => {
    if (!id) return;
    const stop = window.api.shell.onBeforeClose(() => editor.leave());
    return () => {
      // Применение и отклонение убирают саму редакцию. Запоздалой записью
      // нельзя менять выбор после этих действий или запуска доработки.
      const { leaving, pending, writing } = editor.state;
      const finish = leaving ?? (pending ? writing : editor.flush());
      if (finish) void finish.finally(stop);
      else stop();
    };
  }, [editor, id]);
  const setNote = (value: string) => {
    if (pending || editor.state.leaving) return;
    editor.state.text = value;
    clearTimeout(editor.state.timer);
    editor.state.timer = setTimeout(() => void editor.flush(), 500);
    showNote(value);
  };
  return { note, setNote, saving, saveNote: (selected = id) => editor.leave(selected, draft) };
}
