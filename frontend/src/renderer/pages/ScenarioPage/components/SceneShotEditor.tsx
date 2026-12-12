import { scenarioTexts } from '@shared/texts/scenario';
import { useState, type ReactElement, type ReactNode } from 'react';
import {
  Alert,
  AlertTitle,
  Autocomplete,
  Button,
  Box,
  Checkbox,
  FormControlLabel,
  MenuItem,
  Paper,
  Stack,
  TextField,
  Tooltip,
  Typography
} from '@mui/material';
import CallMergeIcon from '@mui/icons-material/CallMerge';
import CallSplitIcon from '@mui/icons-material/CallSplit';
import LockOpenOutlinedIcon from '@mui/icons-material/LockOpenOutlined';
import type { CastFile, LyricsLine, SceneShot, ScenesFile, TimingLine } from '@shared/types';
import type { useSchemesOnDemand } from '../useSchemesOnDemand';
import { MIN_SHOT_FRAMES, hasFillMarker, nextShotId, splitPlan, type SplitPlan } from '@shared/scene-editing';
import { NumberField } from '../../../components/NumberField';
import { formatClock } from '../../../format';
import type { EntityOption } from '../types';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { MergeShotsDialog } from './MergeShotsDialog';
import { ShotPageButton } from '../../../components/ShotPageButton';
import { ActionButton } from '../../../components/ActionButton';
import { ViewpointBlock } from './ViewpointBlock';
import { withReferences } from '@shared/viewpoint';

const noop = (): void => undefined;

/**
 * Редактирует постановку плана, референсы и границу с соседним планом. Принятый в производстве план
 * (locked) показывается только для чтения, пока автор не откроет его кнопкой «Снимать заново» (onUnlock, после
 * подтверждения); граница и объединение закрыты и тогда, когда сдвигают
 * следующий принятый план (nextLocked). Деление и объединение подтверждаются окном с итогом: где режется план и какие
 * строки песни достаются половинам, какие коды исчезают и не длиннее ли объединённый план предела запроса видео.
 */
export function SceneShotEditor({
  resetKey,
  onNumberValidityChange,
  shot,
  shotIndex,
  scenes,
  referenceOptions,
  leaveReason,
  saveButton,
  busy = false,
  locked = false,
  nextLocked = null,
  onUnlock,
  updateShot,
  setBoundary,
  split,
  merge,
  lines = [],
  lyrics = [],
  acceptedShots = [],
  maxVideoSeconds = null,
  cast = null,
  schemes = null
}: {
  /** Общая граница сохранённой основы и отмены черновика. */
  resetKey?: object | null;
  onNumberValidityChange?(key: string, valid: boolean): void;
  shot: SceneShot;
  shotIndex: number;
  scenes: ScenesFile;
  referenceOptions: EntityOption[];
  /** Уход на «Производство» сбросит несохранённые черновики страницы: тогда переход недоступен. */
  leaveReason: string | null;
  /** Кнопка «Сохранить» сценария для шапки окна точки съёмки во весь экран. */
  saveButton?: ReactNode;
  /** Запись сценария блокирует правки и в Portal, и в отдельном окне камеры. */
  busy?: boolean;
  /** План принят в производстве: постановка закрыта для правки. */
  locked?: boolean;
  /** ID следующего плана, если он принят: граница и объединение изменили бы его. */
  nextLocked?: string | null;
  /** Открыть принятый план для правки в черновике; последствия решает окно сохранения. Нет — кнопки нет. */
  onUnlock?: () => void;
  updateShot(patch: Partial<SceneShot>): void;
  setBoundary(frames: number): void;
  split(plan: SplitPlan | null): void;
  merge(count: number): void;
  /** Разметка песни: деление идёт по началу строки внутри плана. */
  lines?: readonly TimingLine[];
  lyrics?: readonly LyricsLine[];
  /** Принятые планы: объединение заканчивается перед первым из них. */
  acceptedShots?: readonly string[];
  /** Предел одного запроса видео у провайдера проекта, секунды; null — не проверяется. */
  maxVideoSeconds?: number | null;
  /** Кастинг: локации для точки съёмки. */
  cast?: CastFile | null;
  /** Схемы локаций для мини-схемы точки съёмки; читаются при первом раскрытии блока. */
  schemes?: ReturnType<typeof useSchemesOnDemand> | null;
}): ReactElement {
  const [dialog, setDialog] = useState<'split' | 'merge' | 'unlock' | null>(null);
  const plan = splitPlan(shot, lines, lyrics, scenes.fps);
  // Код новой половины тот же, что даст splitShot.
  const splitId = nextShotId(scenes.scenes, shot.id);
  const last = shotIndex >= scenes.scenes.length - 1;
  // Пределы границы — те же, что у setBoundary (useSceneDraft): не ближе MIN_SHOT_FRAMES к началу плана и к концу следующего.
  // Число вне них поле не отдаёт наверх: иначе первая набранная цифра («4» у плана с началом на 79 с) прижималась бы к пределу
  // и переписывала набор. Округление наружу до сотых: показанное поле значение (сотые) у самого предела не считается ошибкой.
  const following = last ? null : scenes.scenes[shotIndex + 1];
  const boundaryMin = Math.floor(((shot.start_frame + MIN_SHOT_FRAMES) / scenes.fps) * 100) / 100;
  const boundaryMax = following ? Math.ceil(((following.end_frame_exclusive - MIN_SHOT_FRAMES) / scenes.fps) * 100) / 100 : undefined;
  // Поле с пометкой ЗАПОЛНИТЬ подсвечивается ошибкой и объясняет, что сделать: так видно, что осталось свести после
  // объединения или деления.
  const marked = (value: string, hint?: string) =>
    hasFillMarker(value) ? { error: true, helperText: scenarioTexts.shot.fillMarker } : hint ? { helperText: hint } : {};
  // Что мешает менять границу и объединять со следующим: последний план, принятый этот или следующий.
  const neighbourReason = locked
    ? scenarioTexts.accepted.lockedTitle({ shot: shot.id })
    : nextLocked
      ? scenarioTexts.accepted.boundaryReason({ shot: nextLocked })
      : null;
  // Почему сборка из опор недоступна: при липсинке и у производного плана; null — доступен.
  const staticShotReason = shot.lipsync ? scenarioTexts.shot.staticShotLipsyncReason : shot.derived_from ? scenarioTexts.shot.staticShotDerivedReason : null;
  return (
    <Paper variant="outlined" sx={{ p: 2, minWidth: 0 }}>
      {locked ? (
        <Alert
          severity="info"
          sx={{ mb: 1.5 }}
          action={
            onUnlock ? (
              <Button color="inherit" size="small" startIcon={<LockOpenOutlinedIcon />} onClick={() => setDialog('unlock')} sx={{ whiteSpace: 'nowrap' }}>
                {scenarioTexts.accepted.unlock}
              </Button>
            ) : undefined
          }
        >
          <AlertTitle>{scenarioTexts.accepted.lockedTitle({ shot: shot.id })}</AlertTitle>
          {scenarioTexts.accepted.lockedHint}
        </Alert>
      ) : null}
      <ConfirmationDialog
        open={dialog === 'unlock' && locked && !!onUnlock}
        title={scenarioTexts.accepted.unlockTitle({ shot: shot.id })}
        description={scenarioTexts.accepted.unlockDescription}
        confirmLabel={scenarioTexts.accepted.unlock}
        confirmIcon={<LockOpenOutlinedIcon />}
        confirmColor="warning"
        onClose={() => setDialog(null)}
        onConfirm={() => {
          setDialog(null);
          onUnlock?.();
        }}
      />
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, flexWrap: 'wrap', mb: 1.5 }}>
        <Typography variant="h6">{shot.id}</Typography>
        <Typography variant="body2" color="text.secondary">
          {scenarioTexts.shot.timing({
            start: formatClock(shot.start_frame / scenes.fps),
            end: formatClock(shot.end_frame_exclusive / scenes.fps),
            seconds: ((shot.end_frame_exclusive - shot.start_frame) / scenes.fps).toFixed(2),
            frames: shot.end_frame_exclusive - shot.start_frame
          })}
        </Typography>
      </Box>
      <Box sx={{ display: 'grid', gridTemplateColumns: { xs: 'minmax(0, 1fr)', md: 'repeat(3, minmax(0, 1fr))' }, '& > *': { minWidth: 0 }, gap: 1.5 }}>
        <TextField
          select
          size="small"
          disabled={locked}
          label={scenarioTexts.fields.part}
          value={shot.sequence}
          onChange={(e) => updateShot({ sequence: e.target.value })}
        >
          {scenes.sequences.map((s) => (
            <MenuItem key={s.id} value={s.id}>
              {s.title || s.id}
            </MenuItem>
          ))}
        </TextField>
        <NumberField
          key={shot.id}
          resetKey={resetKey}
          onValidityChange={(valid) => onNumberValidityChange?.(`${shot.id}:boundary`, valid)}
          label={scenarioTexts.shot.nextBoundary}
          value={Math.round((shot.end_frame_exclusive / scenes.fps) * 100) / 100}
          onChange={(seconds) => seconds !== undefined && setBoundary(seconds * scenes.fps)}
          min={boundaryMin}
          max={boundaryMax}
          disabled={last || !!neighbourReason}
          helperText={!last && neighbourReason ? neighbourReason : scenarioTexts.shot.boundaryHint}
          // Причина блокировки читается и у закрытого поля: приглушённый цвет disabled не проходит по контрасту.
          helperTextSx={{ '&.Mui-disabled': { color: 'text.secondary' } }}
        />
        <TextField
          size="small"
          disabled={locked}
          label={scenarioTexts.shot.original}
          value={shot.original}
          {...marked(shot.original)}
          onChange={(e) => updateShot({ original: e.target.value })}
        />
      </Box>
      <TextField
        fullWidth
        multiline
        minRows={2}
        disabled={locked}
        label={scenarioTexts.fields.camera}
        value={shot.camera}
        {...marked(shot.camera)}
        onChange={(e) => updateShot({ camera: e.target.value })}
        sx={{ mt: 1.5 }}
        placeholder={scenarioTexts.shot.cameraPlaceholder}
      />
      <ViewpointBlock
        key={shot.id}
        resetKey={resetKey}
        shot={shot.id}
        viewpoint={shot.viewpoint}
        references={shot.references}
        locked={locked}
        dirty={!!leaveReason}
        saveButton={saveButton}
        busy={busy}
        cast={cast}
        schemes={schemes?.schemes ?? null}
        geometryProblems={schemes?.geometryProblems}
        schemesError={schemes?.error ?? null}
        requestSchemes={schemes?.request ?? noop}
        sources={scenes.scenes.flatMap((scene) => (scene.id !== shot.id && scene.viewpoint ? [{ shot: scene.id, viewpoint: scene.viewpoint }] : []))}
        onChange={(viewpoint) => updateShot({ viewpoint })}
      />
      <TextField
        fullWidth
        multiline
        minRows={2}
        disabled={locked}
        label={scenarioTexts.fields.action}
        value={shot.action}
        {...marked(shot.action)}
        onChange={(e) => updateShot({ action: e.target.value })}
        sx={{ mt: 1.5 }}
        placeholder={scenarioTexts.shot.actionPlaceholder}
      />
      <TextField
        fullWidth
        multiline
        minRows={2}
        disabled={locked}
        label={scenarioTexts.shot.continuity}
        value={shot.continuity}
        {...marked(shot.continuity)}
        onChange={(e) => updateShot({ continuity: e.target.value })}
        sx={{ mt: 1.5 }}
      />
      {/* Строка переносится: на широком окне все поля в ряд, на узком выбор источника уходит вниз,
          не растягиваясь во всю ширину. */}
      <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1.5, mt: 1.5, alignItems: 'center' }}>
        <Autocomplete
          sx={{ flex: '2 1 210px', minWidth: 0 }}
          multiple
          size="small"
          disabled={locked}
          options={referenceOptions}
          getOptionLabel={(o) => o.label}
          value={referenceOptions.filter((o) => shot.references.includes(o.id))}
          onChange={(_e, value) => {
            const ids = value.map((v) => v.id);
            // Убранный из референсов герой уходит и с карты точки съёмки: иначе он остаётся точкой без строки.
            const viewpoint = shot.viewpoint && withReferences(shot.viewpoint, ids);
            updateShot({
              references: ids.length ? ids : ['—'],
              ...(viewpoint !== shot.viewpoint ? { viewpoint } : {}),
              card: {
                primary_reference: ids.includes(shot.card.primary_reference) ? shot.card.primary_reference : (ids[0] ?? shot.card.primary_reference)
              }
            });
          }}
          renderInput={(params) => <TextField {...params} label={scenarioTexts.shot.references} />}
        />
        <TextField
          select
          size="small"
          disabled={locked}
          sx={{ flex: '1 1 130px', minWidth: 0 }}
          label={scenarioTexts.shot.primaryReference}
          value={shot.card.primary_reference}
          onChange={(e) => updateShot({ card: { primary_reference: e.target.value } })}
        >
          {referenceOptions.map((o) => (
            <MenuItem key={o.id} value={o.id}>
              {o.label}
            </MenuItem>
          ))}
        </TextField>
        {/* Липсинк и сборка из опор взаимоисключающие: у недоступной галочки подсказка называет
            причину (describeChild: подсказка описывает поле, а не заменяет его имя); обёртка нужна,
            чтобы подсказка показывалась у выключенного поля. */}
        <Tooltip describeChild title={shot.static_shot ? scenarioTexts.shot.lipsyncStaticReason : ''}>
          <FormControlLabel
            sx={{ flex: '0 0 auto', mr: 0 }}
            control={
              <Checkbox disabled={locked || Boolean(shot.static_shot)} checked={shot.lipsync} onChange={(e) => updateShot({ lipsync: e.target.checked })} />
            }
            label={scenarioTexts.fields.lipsync}
          />
        </Tooltip>
        <Tooltip describeChild title={staticShotReason ?? scenarioTexts.shot.staticShotHint}>
          <FormControlLabel
            sx={{ flex: '0 0 auto', mr: 0 }}
            control={
              <Checkbox
                disabled={locked || staticShotReason !== null}
                checked={Boolean(shot.static_shot)}
                onChange={(e) => updateShot({ static_shot: e.target.checked ? true : undefined })}
              />
            }
            label={scenarioTexts.fields.staticShot}
          />
        </Tooltip>
        {/* Подсказка о производном плане длинная для поля в строке, поэтому всплывает над ним;
            обёртка нужна, чтобы она показывалась и у закрытого поля принятого плана. */}
        <Tooltip title={shot.static_shot ? scenarioTexts.shot.derivedStaticReason : scenarioTexts.shot.derivedHint}>
          <Box sx={{ flex: '1 1 205px', minWidth: 0, maxWidth: 360 }}>
            <TextField
              select
              fullWidth
              size="small"
              disabled={locked || Boolean(shot.static_shot)}
              label={scenarioTexts.fields.derivedFrom}
              value={shot.derived_from?.shot ?? ''}
              onChange={(e) => updateShot({ derived_from: e.target.value ? { shot: e.target.value } : undefined })}
            >
              <MenuItem value="">{scenarioTexts.shot.ownGeneration}</MenuItem>
              {scenes.scenes
                .filter((item) => item.id !== shot.id)
                .map((item) => (
                  <MenuItem key={item.id} value={item.id}>
                    {scenarioTexts.shot.sourceOption({ id: item.id, title: item.title, derived: item.derived_from ? item.derived_from.shot : null })}
                  </MenuItem>
                ))}
            </TextField>
          </Box>
        </Tooltip>
      </Box>
      {/* Парные действия границ плана стоят рядом внизу карточки; оба подтверждаются окном с итогом. Последним — переход к производству плана. */}
      <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap sx={{ mt: 1.5 }}>
        <ActionButton
          variant="outlined"
          size="small"
          startIcon={<CallSplitIcon />}
          disabled={locked}
          disabledReason={scenarioTexts.accepted.lockedTitle({ shot: shot.id })}
          onClick={() => (plan ? setDialog('split') : split(null))}
        >
          {scenarioTexts.shot.split}
        </ActionButton>
        <ActionButton
          variant="outlined"
          size="small"
          color="warning"
          startIcon={<CallMergeIcon />}
          disabled={last || !!neighbourReason}
          disabledReason={
            last ? scenarioTexts.shot.mergeLastReason : locked ? neighbourReason : nextLocked ? scenarioTexts.accepted.mergeReason({ shot: nextLocked }) : null
          }
          onClick={() => setDialog('merge')}
        >
          {scenarioTexts.shot.mergeNext}
        </ActionButton>
        <ShotPageButton page="production" shot={shot.id} disabledReason={leaveReason} />
      </Stack>
      {plan ? (
        <ConfirmationDialog
          open={dialog === 'split'}
          title={scenarioTexts.shot.splitTitle({ shot: shot.id })}
          onClose={() => setDialog(null)}
          onConfirm={() => {
            setDialog(null);
            split(plan);
          }}
          confirmLabel={scenarioTexts.shot.splitConfirm}
          confirmIcon={<CallSplitIcon />}
        >
          <Stack spacing={1} sx={{ pt: 1 }}>
            <Typography variant="body2">
              {plan.byLine
                ? scenarioTexts.shot.splitByLine({ shot: shot.id, at: formatClock(plan.at / scenes.fps), id: splitId, first: plan.first, second: plan.second })
                : scenarioTexts.shot.splitMiddle({ shot: shot.id, at: formatClock(plan.at / scenes.fps), id: splitId })}
            </Typography>
            <Typography variant="body2" color="text.secondary">
              {scenarioTexts.shot.splitRest({ shot: shot.id, id: splitId })}
            </Typography>
          </Stack>
        </ConfirmationDialog>
      ) : null}
      {dialog === 'merge' ? (
        <MergeShotsDialog
          key={shot.id}
          open
          scenes={scenes}
          shotIndex={shotIndex}
          acceptedShots={acceptedShots}
          maxSeconds={maxVideoSeconds}
          onClose={() => setDialog(null)}
          onConfirm={(count) => {
            setDialog(null);
            merge(count);
          }}
        />
      ) : null}
    </Paper>
  );
}
