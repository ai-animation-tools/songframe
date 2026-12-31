import { productionTexts } from '@shared/texts/production';
/** Шапка выбранного плана: что за план, какая попытка и что сейчас; редкие действия — в меню. */
import { useState, type ReactElement } from 'react';
import { Alert, Box, Button, Chip, IconButton, ListItemIcon, ListItemText, Menu, MenuItem, Paper, TextField, Tooltip, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import LooksOneOutlinedIcon from '@mui/icons-material/LooksOneOutlined';
import MoreVertIcon from '@mui/icons-material/MoreVert';
import ReplayIcon from '@mui/icons-material/Replay';
import FolderOpenIcon from '@mui/icons-material/FolderOpen';
import MusicNoteIcon from '@mui/icons-material/MusicNote';
import MusicVideoIcon from '@mui/icons-material/MusicVideo';
import VideoFileOutlinedIcon from '@mui/icons-material/VideoFileOutlined';
import type { BrokenPackage, JobInfo, PackageView, ShotProduction } from '@shared/types';
import DeleteForeverIcon from '@mui/icons-material/DeleteForever';
import TaskAltIcon from '@mui/icons-material/TaskAlt';
import { ActionButton } from '../../../components/ActionButton';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { DestructiveButton } from '../../../components/DestructiveButton';
import { formatClock } from '../../../format';
import { JobStatus } from '../../../components/JobStatus';
import { BUSY_REASON } from '../constants';
import { isPaidAttempt, isQueuedPackage } from '../decisions';
import { ACCEPTED_KIT, attemptLabel, canRetryFirstFrame, canRetryWithFrames, REQUEST_IN_FLIGHT, type PlanTone } from '../planPath';
import { AcceptedAsset } from './AcceptedAsset';
import { DerivedShotNotice } from './DerivedShotNotice';
import { ShotSpendSummary } from './ShotSpendSummary';
import { LinkedText } from '../../../components/LinkedText';
import { ShotPageButton } from '../../../components/ShotPageButton';

const NOW_COLORS: Record<PlanTone, string> = { action: 'primary.main', wait: 'warning.main', done: 'success.main' };

export function ProductionShotCard({
  shot,
  busy,
  operation,
  onRegenerate,
  selectedPackage,
  onOpenPackage,
  broken = [],
  onDiscardBroken,
  now,
  onNewAttempt,
  onOwnVideo,
  onDiscardAttempt,
  onRetryWithFrames,
  onRetryFirstFrame,
  onFragment,
  project,
  onSpendChanged,
  onKeepAccepted
}: {
  shot: ShotProduction;
  busy: boolean;
  operation?: { job?: JobInfo; error?: string; running?: boolean; label?: string };
  onRegenerate(id: string): void;
  /** Текущий выбор пакета: вопросы уже открытого пакета повторно не предлагаются. */
  selectedPackage?: string;
  onOpenPackage?(dir: string): void;
  /** Повреждённые папки этого плана в очереди или batches: без workflow.json они блокируют «Сохранить в очередь». */
  broken?: BrokenPackage[];
  onDiscardBroken?(item: BrokenPackage): void;
  /** Фраза пути плана: что происходит и чей ход. */
  now?: { text: string; tone: PlanTone } | null;
  onNewAttempt?(): void;
  /** Новая попытка с описанием, опорами и срезом речи выбранной; после отправки видео. */
  onRetryWithFrames?(pkg: PackageView): void;
  /** Новая попытка только с первой опорой выбранной: видео снимается с одной опорой. */
  onRetryFirstFrame?(pkg: PackageView): void;
  /** Загрузить своё видео плана новой попыткой без описания, опор и промпта. */
  onOwnVideo?(): void;
  /** Удалить попытку целиком; доступно вне незавершённой отправки. */
  onDiscardAttempt?(pkg: PackageView): void;
  /** Открыть фрагмент под музыку, начиная с этого плана. */
  onFragment?(): void;
  /** Проект плана: с ним карточка показывает расход плана и окно «Расход». */
  project?: string;
  /** Стоимость изменена в окне «Расход»: странице нужно перечитать бейджи. */
  onSpendChanged?(): void;
  /** Принятое видео остаётся в силе для изменённой постановки плана (только при причине scene_changed). */
  onKeepAccepted?(): void;
}): ReactElement {
  const [menu, setMenu] = useState<HTMLElement | null>(null);
  const [confirmDiscard, setConfirmDiscard] = useState(false);
  const [confirmKeep, setConfirmKeep] = useState(false);
  // Вернуть принятие можно только при изменении постановки самого плана: у причин производного плана своя сверка.
  const keepable = shot.state === 'stale' && shot.staleCode === 'scene_changed' && !!onKeepAccepted;
  const attempts = shot.derivedFrom ? [] : shot.packages;
  const showKit = !!shot.asset && !shot.derivedFrom;
  const showNew = selectedPackage === '__new__' || (shot.proposal && !shot.proposal.packageDir);
  const showSelector = attempts.length > 0 || (showKit && showNew);
  const attempt = attempts.find((pkg) => pkg.dir === selectedPackage) ?? null;
  const canDiscard = !!onDiscardAttempt && !!attempt && attempt.stage !== 'accepted' && !REQUEST_IN_FLIGHT.includes(attempt.request?.attemptStatus ?? '');
  const retryFrom = onRetryWithFrames && attempt && canRetryWithFrames(attempt) ? attempt : null;
  // Повтор с первой опорой готовит новый видеопромпт и запрос; план из опор собирается без них.
  const firstFrameFrom = onRetryFirstFrame && attempt && !shot.staticShot && canRetryFirstFrame(attempt) ? attempt : null;
  const paidAttempt = !!attempt && isPaidAttempt(attempt);
  // Видео, загруженное пользователем, удаляется с попыткой, а его стоимость уходит из расхода: подтверждение называет обе.
  const uploadedCost = attempt?.request?.manualGeneration?.cost;
  const uploaded = attempt?.request?.manualGeneration ? { cost: uploadedCost ? productionTexts.manualGeneration.costValue(uploadedCost) : null } : null;
  // План из опор собирается без запроса видео: повторять по сохранённому запросу нечего.
  const canRetry = !shot.derivedFrom && !shot.staticShot && (shot.state === 'completed' || shot.packages.length > 0);
  const waiting = (shot.derivedFrom ? [] : shot.packages).filter((pkg) => pkg.pendingDecision && pkg.dir !== selectedPackage);
  const sending = shot.packages.some((pkg) => ['submission_unknown', 'submitting'].includes(pkg.request?.attemptStatus ?? ''));
  // Несовместимость запроса устраняет пользователь, поэтому она важнее временной занятости.
  const regenerateReason = shot.regenerateProblem ?? (busy ? BUSY_REASON : sending ? productionTexts.productionShotCard.submissionUnknown : null);
  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, flexWrap: 'wrap' }}>
        <Typography variant="h6">{shot.id}</Typography>
        <Typography variant="body2" color="text.secondary">
          {productionTexts.productionShotCard.title({
            title: shot.title,
            start: formatClock(shot.start),
            end: formatClock(shot.end),
            seconds: (shot.end - shot.start).toFixed(2),
            frames: shot.frameCount,
            lipsync: shot.lipsync
          })}
        </Typography>
        {shot.staticShot ? (
          <Tooltip title={productionTexts.staticShot.badgeHint}>
            <Chip size="small" color="info" label={productionTexts.staticShot.badge} />
          </Tooltip>
        ) : null}
        <Box sx={{ flex: 1 }} />
        {/* Постановку плана правят в реестре сцен; переход открывает её редактор у этого же плана. */}
        <ShotPageButton page="scenario" shot={shot.id} size="small" />
        {/* Просмотр плана с соседями под песню: без генерации, поэтому кнопка всегда доступна. */}
        {onFragment ? (
          <Button size="small" variant="outlined" startIcon={<MusicVideoIcon />} title={productionTexts.fragmentPreview.openHint} onClick={onFragment}>
            {productionTexts.fragmentPreview.open}
          </Button>
        ) : null}
        {canRetry || onNewAttempt || retryFrom || firstFrameFrom || onOwnVideo || canDiscard ? (
          <Tooltip title={productionTexts.planPath.moreActions}>
            <IconButton size="small" aria-label={productionTexts.planPath.moreActions} onClick={(event) => setMenu(event.currentTarget)}>
              <MoreVertIcon fontSize="small" />
            </IconButton>
          </Tooltip>
        ) : null}
      </Box>
      <Menu anchorEl={menu} open={!!menu} onClose={() => setMenu(null)}>
        {onNewAttempt ? (
          <MenuItem
            onClick={() => {
              setMenu(null);
              onNewAttempt();
            }}
          >
            <ListItemIcon>
              <AddIcon fontSize="small" />
            </ListItemIcon>
            {productionTexts.planPath.newAttempt}
          </MenuItem>
        ) : null}
        {retryFrom ? (
          <MenuItem
            disabled={busy}
            title={productionTexts.planPath.retryWithFramesHint}
            onClick={() => {
              setMenu(null);
              onRetryWithFrames?.(retryFrom);
            }}
          >
            <ListItemIcon>
              <ContentCopyIcon fontSize="small" />
            </ListItemIcon>
            <ListItemText primary={productionTexts.planPath.retryWithFrames} secondary={busy ? BUSY_REASON : null} />
          </MenuItem>
        ) : null}
        {firstFrameFrom ? (
          <MenuItem
            disabled={busy}
            title={productionTexts.planPath.retryFirstFrameHint}
            onClick={() => {
              setMenu(null);
              onRetryFirstFrame?.(firstFrameFrom);
            }}
          >
            <ListItemIcon>
              <LooksOneOutlinedIcon fontSize="small" />
            </ListItemIcon>
            <ListItemText primary={productionTexts.planPath.retryFirstFrame} secondary={busy ? BUSY_REASON : null} />
          </MenuItem>
        ) : null}
        {onOwnVideo ? (
          <MenuItem
            disabled={busy}
            title={productionTexts.ownVideo.openHint}
            onClick={() => {
              setMenu(null);
              onOwnVideo();
            }}
          >
            <ListItemIcon>
              <VideoFileOutlinedIcon fontSize="small" />
            </ListItemIcon>
            <ListItemText primary={productionTexts.planPath.ownVideo} secondary={busy ? BUSY_REASON : null} />
          </MenuItem>
        ) : null}
        {canRetry ? (
          <MenuItem
            disabled={!!regenerateReason}
            title={productionTexts.productionShotCard.retryHint}
            onClick={() => {
              setMenu(null);
              onRegenerate(shot.id);
            }}
          >
            <ListItemIcon>
              <ReplayIcon fontSize="small" />
            </ListItemIcon>
            <ListItemText
              primary={productionTexts.planPath.retryFromRequest}
              secondary={regenerateReason}
              slotProps={{ secondary: { sx: { whiteSpace: 'normal', maxWidth: 320 } } }}
            />
          </MenuItem>
        ) : null}
        {canDiscard ? (
          <MenuItem
            disabled={busy}
            sx={{ color: 'error.main' }}
            onClick={() => {
              setMenu(null);
              setConfirmDiscard(true);
            }}
          >
            <ListItemIcon sx={{ color: 'inherit' }}>
              <DeleteForeverIcon fontSize="small" />
            </ListItemIcon>
            <ListItemText primary={productionTexts.planPath.deleteAttempt} secondary={busy ? BUSY_REASON : null} />
          </MenuItem>
        ) : null}
      </Menu>
      {attempt ? (
        <ConfirmationDialog
          open={confirmDiscard}
          title={productionTexts.packageCard.discard}
          confirmLabel={productionTexts.packageCard.delete}
          confirmIcon={<DeleteForeverIcon />}
          confirmColor="error"
          onClose={() => setConfirmDiscard(false)}
          onConfirm={() => {
            setConfirmDiscard(false);
            onDiscardAttempt?.(attempt);
          }}
        >
          <Typography variant="body2">{productionTexts.packageCard.discardFolder({ relative: attempt.relative, paid: paidAttempt, uploaded })}</Typography>
        </ConfirmationDialog>
      ) : null}
      {keepable ? (
        <ConfirmationDialog
          open={confirmKeep}
          title={productionTexts.productionShotCard.keepAcceptedConfirmTitle}
          description={productionTexts.productionShotCard.keepAcceptedDescription}
          confirmLabel={productionTexts.productionShotCard.keepAcceptedConfirm}
          confirmIcon={<TaskAltIcon />}
          onClose={() => setConfirmKeep(false)}
          onConfirm={() => {
            setConfirmKeep(false);
            onKeepAccepted?.();
          }}
        />
      ) : null}
      {shot.original ? (
        <Typography variant="body2" color="primary.main" sx={{ mt: 1, display: 'flex', alignItems: 'center', gap: 0.75, fontWeight: 600 }}>
          <MusicNoteIcon fontSize="small" />
          {shot.original}
        </Typography>
      ) : null}
      {shot.primarySubject || shot.otherParticipants?.length ? (
        <Typography variant="body2" sx={{ mt: 0.5, overflowWrap: 'anywhere' }}>
          {[
            shot.primarySubject && productionTexts.productionShotCard.primary(shot.primarySubject),
            shot.otherParticipants?.length ? productionTexts.productionShotCard.participants(shot.otherParticipants, !!shot.primarySubject) : null
          ]
            .filter(Boolean)
            .join(' · ')}
        </Typography>
      ) : null}
      {showSelector || now ? (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, flexWrap: 'wrap', mt: 1.5 }}>
          {showSelector ? (
            <TextField
              select
              size="small"
              label={productionTexts.productionPage.packageLabel}
              value={selectedPackage ?? ''}
              onChange={(event) => onOpenPackage?.(event.target.value)}
              sx={{ minWidth: 240, maxWidth: '100%' }}
            >
              {showKit ? <MenuItem value={ACCEPTED_KIT}>{productionTexts.acceptedKit.heading}</MenuItem> : null}
              {showNew ? <MenuItem value="__new__">{productionTexts.productionPage.newPreparation}</MenuItem> : null}
              {attempts.map((pkg) => (
                <MenuItem key={pkg.dir} value={pkg.dir}>
                  {productionTexts.productionPage.queuedPrefix({ queued: isQueuedPackage(pkg), relative: attemptLabel(pkg), stage: pkg.stageLabel })}
                </MenuItem>
              ))}
            </TextField>
          ) : null}
          {now ? (
            <Typography variant="body2" fontWeight={500} color={NOW_COLORS[now.tone]} role="status">
              {now.text}
            </Typography>
          ) : null}
        </Box>
      ) : null}
      {project && !shot.derivedFrom ? <ShotSpendSummary project={project} shot={shot} onChanged={() => onSpendChanged?.()} /> : null}
      {shot.derivedFrom ? (
        <Box sx={{ mt: 1.5 }}>
          <DerivedShotNotice source={shot.derivedFrom} />
        </Box>
      ) : null}
      {/* Статус задаёт Go по отпечатку постановки; комплект остаётся доступен для просмотра. */}
      {shot.state === 'stale' ? (
        <Alert severity="info" sx={{ mt: 1.5 }}>
          <LinkedText text={shot.staleReason ?? productionTexts.productionShotCard.stale} />
          {keepable ? (
            <Box sx={{ mt: 1 }}>
              <ActionButton
                size="small"
                variant="outlined"
                startIcon={<TaskAltIcon />}
                disabled={busy}
                disabledReason={BUSY_REASON}
                onClick={() => setConfirmKeep(true)}
              >
                {productionTexts.productionShotCard.keepAccepted}
              </ActionButton>
            </Box>
          ) : null}
        </Alert>
      ) : null}
      {broken.map((item) => (
        <Alert
          key={item.dir}
          severity="error"
          sx={{ mt: 1.5 }}
          action={
            onDiscardBroken ? (
              <DestructiveButton
                label={productionTexts.productionShotCard.deleteFolder}
                description={productionTexts.productionShotCard.deleteFolderDescription({ relative: item.relative })}
                confirmLabel={productionTexts.productionShotCard.deleteFolder}
                startIcon={<DeleteForeverIcon />}
                disabled={busy}
                disabledReason={BUSY_REASON}
                onConfirm={() => onDiscardBroken(item)}
              />
            ) : undefined
          }
        >
          {productionTexts.productionShotCard.brokenHint({ relative: item.relative, reason: item.reason })}
        </Alert>
      ))}
      {waiting.map((pkg) => (
        <Alert
          key={pkg.dir}
          severity="info"
          sx={{ mt: 1.5 }}
          action={
            onOpenPackage ? (
              <Button size="small" color="inherit" startIcon={<FolderOpenIcon />} onClick={() => onOpenPackage(pkg.dir)}>
                {productionTexts.productionShotCard.openPackage}
              </Button>
            ) : undefined
          }
        >
          {productionTexts.productionShotCard.pending({ relative: pkg.relative, question: pkg.pendingDecision!.question })}
        </Alert>
      ))}
      {/* У производного плана нет пути: принятый результат показывается здесь, у обычного — в шаге «Результат». */}
      {shot.derivedFrom && shot.asset ? (
        <Box sx={{ mt: 1.5 }}>
          <AcceptedAsset asset={shot.asset} ownVideo={!!shot.asset.ownVideo} />
        </Box>
      ) : null}
      <JobStatus {...operation} />
    </Paper>
  );
}
