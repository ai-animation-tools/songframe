import { scenarioTexts } from '@shared/texts/scenario';
import { useCallback, useEffect, useRef, useState } from 'react';
import type { ScenarioIssueSource, ScenarioPass, ScenarioWorkflowView, StoryEdit, CastEdit } from '@shared/scenario-workflow';
import { useApp } from '../../state';
import { useJobResultOwner } from '../../hooks/backgroundJobs';
import { proposalNotice } from './workflowNotice';

/** Опрос восстанавливает предложение после перезапуска и не затрагивает черновики редакторов. */
export function useScenarioWorkflow(project: string, onApplied: (pass: ScenarioPass) => Promise<void>) {
  const { describeError, notify } = useApp();
  const [view, setView] = useState<ScenarioWorkflowView | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [pollError, setPollError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);
  const [pollingRevision, setPollingRevision] = useState(0);

  useJobResultOwner(project, '/project/scenario', view?.job?.project === project && !pollError ? [view.job.id] : [], 'agent');
  const generation = useRef(0);
  const applying = useRef(false);
  const lastProposal = useRef<ScenarioWorkflowView['proposal']>(null);

  useEffect(() => {
    generation.current++;
    setView(null);
    setError(null);
    setPollError(null);
  }, [project]);

  // Задание завершается позже, когда пользователь может быть далеко внизу страницы: итог показывает общий Snackbar.
  useEffect(() => {
    const next = view?.proposal ?? null;
    const notice = proposalNotice(lastProposal.current, next);
    lastProposal.current = next;
    if (notice) notify(notice.message, notice.severity);
  }, [view, notify]);

  useEffect(() => {
    let active = true;
    let reading = false;
    // Опрос после сохранения замечания может начаться уже во время следующего Start.
    // Только смена проекта или новая операция отменяет прежние ответы.
    const revision = generation.current;
    const read = async (): Promise<void> => {
      if (reading || applying.current) return;
      reading = true;
      try {
        const next = await window.api.scenarioWorkflow.view(project);
        if (active && generation.current === revision) {
          setView((current) => (JSON.stringify(current) === JSON.stringify(next) ? current : next));
          setPollError(null);
        }
      } catch (reason) {
        if (active && generation.current === revision) setPollError(describeError(reason));
      } finally {
        reading = false;
      }
    };
    void read();
    // Постоянный опрос также ловит завершение, пришедшее раньше подписки или ответа start.
    const timer = setInterval(() => void read(), 700);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [project, describeError, pollingRevision]);

  const execute = useCallback(
    async (operation: () => Promise<ScenarioWorkflowView>, pass?: ScenarioPass, success?: string): Promise<boolean> => {
      if (applying.current) return false;
      applying.current = true;
      const revision = ++generation.current;
      setPending(true);
      setError(null);
      setPollError(null);
      try {
        const next = await operation();
        // Ответ старого проекта не должен появляться после переключения папки клипа.
        if (generation.current !== revision) return false;
        setView(next);
        if (pass) await onApplied(pass);
        if (success) notify(success, 'success');
        return true;
      } catch (reason) {
        setError(describeError(reason));
        return false;
      } finally {
        applying.current = false;
        setPending(false);
        setPollingRevision((value) => value + 1);
      }
    },
    [describeError, notify, onApplied]
  );

  return {
    view,
    error: error ?? pollError,
    pending,
    busy: pending || !!view?.busy,
    start: (pass: ScenarioPass, note?: string, selectedIds?: string[], source?: ScenarioIssueSource) =>
      execute(() => window.api.scenarioWorkflow.start({ project, pass, note, selectedIds, ...source })),
    startStory: (fromScenario = false, revisionId?: string) =>
      execute(() => window.api.scenarioWorkflow.start({ project, pass: 'story', fromScenario, revisionId })),
    startPlans: (imagePaths: string[], revisionId?: string) =>
      execute(() => window.api.scenarioWorkflow.start({ project, pass: 'scenes', revisionId, imagePaths })),
    startCast: (imagePaths: string[], revisionId?: string) =>
      execute(() => window.api.scenarioWorkflow.start({ project, pass: 'cast', revisionId, imagePaths })),
    approveCast: (edit: Omit<CastEdit, 'project'>) =>
      execute(() => window.api.scenarioWorkflow.approveCast({ project, ...edit }), 'cast', scenarioTexts.casting.approved),
    saveRevision: (id: string, selected: string, note: string) => execute(() => window.api.scenarioWorkflow.saveRevisionDraft(project, id, selected, note)),
    approveStory: (id: string, text: Omit<StoryEdit, 'project' | 'id'>) =>
      execute(() => window.api.scenarioWorkflow.approveStory({ project, id, ...text }), 'story', scenarioTexts.story.approved),
    approve: () => execute(() => window.api.scenarioWorkflow.approveCurrent(project), undefined, scenarioTexts.workflow.treatmentApproved),
    approveScenes: () => execute(() => window.api.scenarioWorkflow.approveScenes(project), undefined, scenarioTexts.workflow.scenesApproved),
    apply: () => {
      const proposal = view?.proposal;
      return proposal
        ? execute(() => window.api.scenarioWorkflow.apply(project, proposal.id), proposal.pass, scenarioTexts.notice.proposalApplied)
        : Promise.resolve(false);
    },
    discard: () => {
      const proposal = view?.proposal;
      return proposal
        ? execute(() => window.api.scenarioWorkflow.discard(project, proposal.id), undefined, scenarioTexts.notice.proposalDiscarded)
        : Promise.resolve(false);
    },
    cancel: async (id: string): Promise<void> => {
      await execute(async () => {
        await window.api.agents.cancel(id);
        return window.api.scenarioWorkflow.view(project);
      });
    }
  };
}
