import { productionTexts } from '@shared/texts/production';
/** Что мешает всему пути попытки: возврат с замечанием, очередь, смена постановки и проблемы материалов. */
import type { ReactElement } from 'react';
import { Alert, Box, Chip } from '@mui/material';
import { SCENE_CHANGED } from '@shared/production-labels';
import type { PackageView } from '@shared/types';
import { LinkedText } from '../../../components/LinkedText';
import { BUSY_REASON, VERDICT_LABELS } from '../constants';
import { isQueuedPackage } from '../decisions';
import { PackageRevisionNotice } from './PackageRevisionNotice';
import { PackageSceneChanged } from './PackageSceneChanged';

export function PackageNotices({
  pkg,
  shownProblem,
  busy,
  busyReason = BUSY_REASON,
  frameRunning = false,
  canOpenRevision = true,
  onKeepForScene,
  onOpenRevision,
  onNewAttempt
}: {
  pkg: PackageView;
  /** Эту причину уже показывает текущий шаг над опорами. */
  shownProblem?: string | null;
  busy: boolean;
  busyReason?: string;
  /** Идёт создание опоры этой попытки: подсказка о возвращённой опоре скрыта. */
  frameRunning?: boolean;
  /** Блок доработки сейчас открывается: пока агент работает или его предложение ждёт ответа, доработки нет,
   * и кнопка перехода к ней в пояснении возврата не показывается, чтобы не нажиматься вхолостую. */
  canOpenRevision?: boolean;
  onKeepForScene(): void;
  onOpenRevision(focusNote?: boolean): void;
  /** Новая попытка с описания: решение предупреждения о постановке при открытом вопросе попытки. */
  onNewAttempt?(): void;
}): ReactElement {
  // Проблема устаревшей постановки показывается отдельным блоком с выбором действия.
  const problems = pkg.problems.filter((problem) => problem !== shownProblem && !(pkg.sceneChanged && problem === SCENE_CHANGED));
  const returned = !pkg.pendingDecision && pkg.decision?.verdict === 'revise';
  const lastAnswer = pkg.decision && !returned ? (VERDICT_LABELS[pkg.decision.verdict ?? '']?.label ?? pkg.decision.verdict) : null;
  return (
    <>
      {pkg.retryOf || pkg.waitReason || lastAnswer ? (
        <Box sx={{ display: 'flex', gap: 1, flexWrap: 'wrap', alignItems: 'center' }}>
          {pkg.retryOf ? <Chip size="small" variant="outlined" label={productionTexts.packageCard.retry({ attempt: pkg.retryOf.split('/').pop() })} /> : null}
          {pkg.waitReason ? <Chip size="small" variant="outlined" color="warning" label={pkg.waitReason} /> : null}
          {lastAnswer ? (
            <Chip size="small" variant="outlined" label={productionTexts.packageCard.lastAnswer({ label: lastAnswer, note: pkg.decision?.note })} />
          ) : null}
        </Box>
      ) : null}
      <PackageRevisionNotice pkg={pkg} frameRunning={frameRunning} onOpenRevision={canOpenRevision ? onOpenRevision : undefined} />
      {isQueuedPackage(pkg) ? <Alert severity="info">{productionTexts.packageCard.queued}</Alert> : null}
      {pkg.sceneChanged ? (
        <PackageSceneChanged
          pkg={pkg}
          busy={busy}
          busyReason={busyReason}
          onKeep={onKeepForScene}
          onOpenRevision={() => onOpenRevision(true)}
          onNewAttempt={onNewAttempt}
        />
      ) : null}
      {problems.length ? (
        <Alert severity="warning">
          <LinkedText text={problems.join(' ')} />
        </Alert>
      ) : null}
    </>
  );
}
