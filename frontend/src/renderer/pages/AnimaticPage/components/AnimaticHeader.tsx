import { animaticTexts } from '@shared/texts/animatic';
import { commonTexts } from '@shared/texts/common';
import { navigationTexts } from '@shared/texts/navigation';
/** Состояние текущей сборки и команды проверки и сборки. */

import type { ReactElement } from 'react';
import { Box, Button, Chip, Tooltip, Typography } from '@mui/material';
import BuildIcon from '@mui/icons-material/Build';
import RefreshIcon from '@mui/icons-material/Refresh';
import FactCheckIcon from '@mui/icons-material/FactCheck';
import ListAltIcon from '@mui/icons-material/ListAlt';
import { Link } from 'react-router-dom';
import { jobLogRoute } from '../../../components/JobStatus';
import type { AnimaticView } from '@shared/types';
import { DestructiveButton } from '../../../components/DestructiveButton';
import { ActionButton, JobStatus } from '../../../components';

export function AnimaticHeader({
  built,
  running,
  runningJobId = null,
  onRefresh,
  onBuild
}: {
  built: AnimaticView['built'];
  running: boolean;
  /** Идущее задание сборки этого проекта: кнопка рядом с индикатором открывает его журнал. */
  runningJobId?: string | null;
  onRefresh: () => unknown;
  onBuild: (planOnly: boolean) => Promise<void>;
}): ReactElement {
  // Быстрая проба собирается независимо от согласований производства.
  const disabled = running;
  const disabledReason = running ? animaticTexts.buildPending : null;
  return (
    <Box sx={{ display: 'flex', width: '100%', alignItems: 'center', gap: 2, flexWrap: 'wrap' }}>
      <Typography variant="h5">{navigationTexts.pages.animatic}</Typography>
      {running ? (
        <Chip size="small" color="info" label={animaticTexts.header.building} />
      ) : built ? (
        <Chip size="small" color={built.fresh ? 'info' : 'warning'} label={built.fresh ? animaticTexts.header.built : animaticTexts.header.stale} />
      ) : (
        <Chip size="small" variant="outlined" label={animaticTexts.header.notBuilt} />
      )}
      {/* Индикатор сборки в закреплённой панели виден при любой прокрутке. */}
      {running ? <JobStatus running label={animaticTexts.header.buildingStatus} /> : null}
      {running && runningJobId ? (
        <Button component={Link} to={jobLogRoute(runningJobId)} size="small" startIcon={<ListAltIcon />}>
          {commonTexts.job.openLog}
        </Button>
      ) : null}
      <Box sx={{ flex: 1 }} />
      <Button startIcon={<RefreshIcon />} onClick={onRefresh}>
        {commonTexts.refresh}
      </Button>
      <ActionButton
        title={animaticTexts.header.checkHint}
        startIcon={<FactCheckIcon />}
        disabled={disabled}
        disabledReason={disabledReason}
        onClick={() => onBuild(true)}
      >
        {commonTexts.check}
      </ActionButton>
      {built ? (
        // Назначение показывается у доступной кнопки; у выключенной подсказку с причиной даёт сама кнопка.
        <Tooltip title={disabled ? '' : animaticTexts.header.rebuildHint}>
          <span>
            <DestructiveButton
              label={animaticTexts.header.rebuild}
              description={animaticTexts.header.rebuildDescription}
              confirmLabel={animaticTexts.header.rebuild}
              startIcon={<BuildIcon />}
              size="medium"
              disabled={disabled}
              disabledReason={disabledReason}
              onConfirm={() => void onBuild(false)}
            />
          </span>
        </Tooltip>
      ) : (
        <ActionButton
          title={animaticTexts.header.buildHint}
          variant="contained"
          startIcon={<BuildIcon />}
          disabled={disabled}
          disabledReason={disabledReason}
          onClick={() => onBuild(false)}
        >
          {commonTexts.build}
        </ActionButton>
      )}
    </Box>
  );
}
