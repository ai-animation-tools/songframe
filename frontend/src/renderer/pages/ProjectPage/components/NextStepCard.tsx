import { projectTexts } from '@shared/texts/project';
/** Следующий шаг и переход к соответствующему разделу проекта. */

import { useApp } from '../../../state';
import { commonTexts } from '@shared/texts/common';
import type { ScenarioWorkflowView } from '@shared/scenario-workflow';
import { useEffect, useState, type ReactElement } from 'react';
import { Button, Paper, Typography } from '@mui/material';
import ArrowForwardIcon from '@mui/icons-material/ArrowForward';
import { useNavigate } from 'react-router-dom';
import type { ProjectStatus } from '@shared/types';
import { nextStep } from '../nextStep';
import { LinkedText } from '../../../components/LinkedText';

export function NextStepCard({ status }: { status: ProjectStatus }): ReactElement {
  const navigate = useNavigate();
  const { describeError } = useApp();
  // После сохранения или возврата точки refresh заменяет status. Ответ по прежнему
  // состоянию не должен уводить автора к уже пройденному шагу.
  const [result, setResult] = useState<{ status: ProjectStatus; view?: ScenarioWorkflowView; error?: string }>();
  const preparing = status.state === 'sourced' || status.state === 'timed';
  useEffect(() => {
    if (!preparing) return;
    let active = true;
    void window.api.scenarioWorkflow.view(status.path).then(
      (view) => {
        if (active) setResult({ status, view });
      },
      (reason) => {
        if (active) setResult({ status, error: describeError(reason) });
      }
    );
    return () => {
      active = false;
    };
  }, [status, preparing, describeError]);
  const step =
    preparing && result?.status !== status
      ? { title: commonTexts.scenario.loading, text: '', action: undefined }
      : preparing && result?.error
        ? { title: projectTexts.nextStep.checkTitle, text: result.error, action: { label: projectTexts.nextStep.toScenario, to: '/project/scenario' } }
        : nextStep(status, result?.view);
  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Typography variant="subtitle2" gutterBottom>
        {projectTexts.nextStep.title}
      </Typography>
      <Typography variant="h6" gutterBottom>
        {step.title}
      </Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
        <LinkedText text={step.text} />
      </Typography>
      {step.action ? (
        <Button variant="contained" startIcon={<ArrowForwardIcon />} onClick={() => navigate(step.action!.to)}>
          {step.action.label}
        </Button>
      ) : null}
    </Paper>
  );
}
