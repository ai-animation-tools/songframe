import type { ReactElement } from 'react';
import { Link as RouterLink, useLocation, useNavigate } from 'react-router-dom';
import { Stack, Typography, Link, Box } from '@mui/material';
import EditIcon from '@mui/icons-material/Edit';
import type { ScenarioWorkflowView } from '@shared/scenario-workflow';
import type { ScenesFile } from '@shared/types';
import { scenarioTexts } from '@shared/texts/scenario';
import { sourcesTexts } from '@shared/texts/sources';
import { navigationTexts } from '@shared/texts/navigation';
import { commonTexts } from '@shared/texts/common';
import { ActionButton } from '../../../components/ActionButton';
import { ANCHORS, linkLocation } from '../../../components/linkTargets';
import { hasCastImage, pendingStep, type ScenarioStep } from '../../../scenarioSteps';
import { unsavedDraftsReason } from '../shotNavigation';

const t = scenarioTexts.steps;
const names = { story: scenarioTexts.story.title, cast: navigationTexts.pages.cast, plans: scenarioTexts.workflow.title };

/** Ссылки меняют только якорь. Редакторы остаются открытыми, статус относится к сохранённым данным. */
export function ScenarioSteps({
  saved,
  workflow,
  dirty,
  inputProblem
}: {
  saved: ScenesFile | null;
  workflow: ScenarioWorkflowView | null;
  dirty: boolean;
  inputProblem?: string | null;
}): ReactElement {
  const location = useLocation();
  const navigate = useNavigate();
  const stage = workflow?.castStage;
  const legacy = !saved?.story?.outline && !!saved?.sequences.length;
  const pending = workflow && pendingStep(workflow);
  const statuses: Record<ScenarioStep, string> = {
    story: legacy ? scenarioTexts.story.noStory : !saved?.story?.outline ? t.start : stage?.storyApproved ? t.approved : t.review,
    cast: legacy ? t.legacy : !stage?.storyApproved ? t.awaitStory : stage.approved ? t.castApproved : stage.review ? t.review : t.cast,
    plans: t.blocked
  };
  if (saved?.scenes.length) statuses.plans = workflow?.scenesNeedReview || (stage && !stage.approved) ? t.review : t.saved;
  else if (stage?.approved && !hasCastImage(stage)) statuses.plans = t.materials;
  else if ((stage?.approved || legacy) && workflow?.timingProblem) statuses.plans = t.timing;
  else if (workflow?.canStartScenes && !inputProblem) statuses.plans = t.plansReady;
  if (pending) statuses[pending] = workflow?.proposal?.status === 'running' ? t.running : t.proposal;
  return (
    <Stack spacing={1}>
      <Box component="nav" aria-label={t.title} sx={{ display: 'grid', gridTemplateColumns: 'repeat(3,minmax(0,1fr))', gap: 2 }}>
        {(['story', 'cast', 'plans'] as const).map((step, i) => (
          <Link
            key={step}
            component={RouterLink}
            replace
            to={linkLocation({ path: location.pathname, anchor: ANCHORS[step] }, location)}
            sx={{
              borderBottom: 2,
              borderColor: pending === step ? 'primary.main' : 'divider',
              py: 1,
              px: 1,
              borderRadius: 0.5,
              '&:hover': { bgcolor: 'action.hover' }
            }}
          >
            <Typography component="span" variant="subtitle1">
              {i + 1}. {names[step]}
            </Typography>
            <Typography component="span" display="block" color="text.secondary" variant="body2">
              {workflow ? statuses[step] : commonTexts.scenario.loading}
            </Typography>
          </Link>
        ))}
      </Box>
      <Stack direction="row" spacing={2} sx={{ alignItems: 'center' }}>
        <ActionButton
          startIcon={<EditIcon />}
          disabled={dirty}
          disabledReason={unsavedDraftsReason(dirty)}
          onClick={() => navigate(linkLocation({ path: '/project/sources', anchor: ANCHORS.idea }, location))}
        >
          {sourcesTexts.idea}
        </ActionButton>
        {dirty && (
          <Typography variant="caption" color="text.secondary">
            {t.savedOnly}
          </Typography>
        )}
      </Stack>
    </Stack>
  );
}
