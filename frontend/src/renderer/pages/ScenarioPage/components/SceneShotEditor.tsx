import { scenarioTexts } from '@shared/texts/scenario';
import { useState, type ReactElement, type ReactNode } from 'react';
import {
  Accordion,
  AccordionDetails,
  AccordionSummary,
  Divider,
  IconButton,
  Menu,
  ToggleButton,
  ToggleButtonGroup,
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
import ExpandMore from '@mui/icons-material/ExpandMore';
import MoreHoriz from '@mui/icons-material/MoreHoriz';
import MovieOutlined from '@mui/icons-material/MovieOutlined';
import CameraAltOutlined from '@mui/icons-material/CameraAltOutlined';
import LinkOutlined from '@mui/icons-material/LinkOutlined';
import Schedule from '@mui/icons-material/Schedule';
import GroupsOutlined from '@mui/icons-material/GroupsOutlined';
import type { ScenarioBrief } from '../types';
import { ViewpointBlock } from './ViewpointBlock';
import { withReferences } from '@shared/viewpoint';

const noop = (): void => undefined;

/**
 * Редактирует постановку плана, референсы и границу с соседним планом. Принятый в производстве план
 * (locked) показывается только для чтения, пока автор не откроет его кнопкой «Снимать заново» (onUnlock, после
 * подтверждения); граница и объединение закрыты и тогда, когда сдвигают
 * следующий принятый план (nextLocked). Деление и объединение подтверждаются окном с итогом: где режется план и какие
 * строки песни достаются половинам, какие коды исчезают и когда стоит проверить длительность видео.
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
  reading,
  setReading,
  children,
  brief,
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
  /** Порог предупреждения при объединении в секундах. null отключает проверку длины. */
  maxVideoSeconds?: number | null;
  /** Кастинг: локации для точки съёмки. */
  cast?: CastFile | null;
  /** Схемы локаций для мини-схемы точки съёмки; читаются при первом раскрытии блока. */
  reading: boolean;
  setReading(reading: boolean): void;
  children: ReactNode;
  brief: ScenarioBrief;
  schemes?: ReturnType<typeof useSchemesOnDemand> | null;
}): ReactElement {
  const [menu, setMenu] = useState<HTMLElement | null>(null);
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
  const t = scenarioTexts.shot;
  const visible = shot.references.filter((id) => id !== '—').map((id) => referenceOptions.find((o) => o.id === id) ?? { id, label: id });
  const primary = shot.card.primary_reference === '—' ? '' : shot.card.primary_reference;
  const separate = primary && !shot.references.includes(primary);
  const label = (option: EntityOption) =>
    referenceOptions.some((o) => o.id !== option.id && o.label === option.label) ? `${option.label} (${option.id})` : option.label;
  const mergeReason = last ? t.mergeLastReason : locked ? neighbourReason : nextLocked ? scenarioTexts.accepted.mergeReason({ shot: nextLocked }) : null;
  const method =
    [
      shot.lipsync && scenarioTexts.fields.lipsync,
      shot.static_shot && scenarioTexts.fields.staticShot,
      shot.derived_from && t.derived({ shot: shot.derived_from.shot })
    ]
      .filter(Boolean)
      .join(' · ') || t.generation;
  const sections = [
    { key: 'action', title: scenarioTexts.fields.action, icon: <MovieOutlined />, hint: t.actionPlaceholder },
    { key: 'camera', title: scenarioTexts.fields.camera, icon: <CameraAltOutlined />, hint: t.cameraPlaceholder },
    { key: 'continuity', title: t.continuity, icon: <LinkOutlined />, hint: undefined }
  ] as const;
  const heading = (icon: ReactNode, title: string) => (
    <Typography
      component="h3"
      sx={{ display: 'flex', gap: 1, alignItems: 'center', fontSize: 18, fontWeight: 600, '& svg': { color: 'primary.main', fontSize: 21 } }}
    >
      {icon}
      {title}
    </Typography>
  );
  return (
    <Box sx={{ containerType: 'inline-size' }}>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap', mb: 1.5 }}>
        <Typography variant="h6">{shot.id}</Typography>
        <Typography variant="body2" color="text.secondary">
          {scenarioTexts.shot.timing({
            start: formatClock(shot.start_frame / scenes.fps),
            end: formatClock(shot.end_frame_exclusive / scenes.fps),
            seconds: ((shot.end_frame_exclusive - shot.start_frame) / scenes.fps).toFixed(2),
            frames: shot.end_frame_exclusive - shot.start_frame
          })}
        </Typography>

        <Stack direction="row" spacing={0.75} sx={{ ml: 'auto', alignItems: 'center' }}>
          <ToggleButtonGroup
            sx={{ '& .MuiToggleButton-root': { textTransform: 'none' } }}
            size="small"
            exclusive
            value={reading ? 'read' : 'edit'}
            onChange={(_, mode) => {
              if (mode) setReading(mode === 'read');
            }}
          >
            <ToggleButton value="edit">{t.edit}</ToggleButton>
            <ToggleButton value="read">{t.read}</ToggleButton>
          </ToggleButtonGroup>
          <ShotPageButton page="production" shot={shot.id} disabledReason={leaveReason} />
          {!reading && (
            <Tooltip title={t.actions}>
              <IconButton aria-label={t.actions} aria-haspopup="menu" onClick={(e) => setMenu(e.currentTarget)}>
                <MoreHoriz />
              </IconButton>
            </Tooltip>
          )}
        </Stack>
        <Menu anchorEl={menu} open={!!menu} onClose={() => setMenu(null)}>
          <MenuItem
            disabled={locked}
            onClick={() => {
              setMenu(null);
              if (plan) setDialog('split');
              else split(null);
            }}
          >
            <CallSplitIcon fontSize="small" sx={{ mr: 1 }} />
            {t.split}
          </MenuItem>
          <MenuItem
            disabled={!!mergeReason}
            onClick={() => {
              setMenu(null);
              setDialog('merge');
            }}
          >
            <CallMergeIcon fontSize="small" sx={{ mr: 1 }} />
            {t.mergeNext}
          </MenuItem>
          {mergeReason && (
            <Typography component="li" role="presentation" variant="body2" color="text.secondary" sx={{ maxWidth: 330, px: 2, py: 1 }}>
              {mergeReason}
            </Typography>
          )}
        </Menu>
      </Box>
      {reading && (
        <Paper variant="outlined" sx={{ p: 3, overflowWrap: 'anywhere' }}>
          <Stack spacing={2} sx={{ maxWidth: '82ch', mx: 'auto' }}>
            <Typography color="text.secondary">
              {scenes.sequences.find((part) => part.id === shot.sequence)?.title || shot.sequence} · {method}
            </Typography>
            <Typography sx={{ fontStyle: 'italic' }}>{shot.original}</Typography>
            {sections.map(({ key, title, icon }) => (
              <Box key={key}>
                {heading(icon, title)}
                <Typography sx={{ whiteSpace: 'pre-wrap', lineHeight: 1.65, mt: 0.5 }}>{shot[key] || scenarioTexts.brief.unspecified}</Typography>
              </Box>
            ))}
            {shot.notes && <Typography color="text.secondary">{shot.notes}</Typography>}
            <Box>
              {heading(<GroupsOutlined />, t.frame)}
              <Typography>{visible.map(label).join(', ') || t.emptyFrame}</Typography>
            </Box>
            {brief &&
              [brief.before, brief.after].map((frame, i) => (
                <Box key={i}>
                  <Typography fontWeight={600}>{i ? scenarioTexts.state.afterHeading : scenarioTexts.state.beforeHeading}</Typography>
                  <Typography>{frame.paragraph || scenarioTexts.brief.unspecified}</Typography>
                </Box>
              ))}
          </Stack>
        </Paper>
      )}
      {/* Чтение не сбрасывает промежуточный набор числа и состояние редактора камеры. */}
      <Box hidden={reading}>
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

        <Box
          sx={{
            display: 'grid',
            gap: 2,
            alignItems: 'start',
            gridTemplateAreas: '"story" "meta" "states"',
            gridTemplateColumns: 'minmax(0,1fr)',
            '@container (min-width: 710px)': { gridTemplateAreas: '"story meta" "states meta"', gridTemplateColumns: 'minmax(0,1fr) clamp(270px,30cqw,350px)' },
            '@container (min-width: 1400px)': { gridTemplateAreas: '"story meta states"', gridTemplateColumns: 'minmax(0,1.3fr) 340px minmax(0,1fr)' },
            '&:has([data-viewpoint] [aria-expanded="true"])': {
              gridTemplateAreas: '"story story" "states meta"',
              gridTemplateColumns: 'minmax(0,1fr) min(320px,40%)'
            }
          }}
        >
          <Paper variant="outlined" sx={{ gridArea: 'story', p: 2, minWidth: 0 }}>
            <Stack spacing={2} divider={<Divider />}>
              {sections.map(({ key, title, icon, hint }) => (
                <Stack key={key} spacing={1}>
                  {heading(icon, title)}
                  <TextField
                    fullWidth
                    multiline
                    minRows={2}
                    size="small"
                    disabled={locked}
                    slotProps={{ htmlInput: { 'aria-label': title }, input: { sx: { fontSize: 16, lineHeight: 1.5 } } }}
                    value={shot[key]}
                    {...marked(shot[key])}
                    onChange={(e) => updateShot({ [key]: e.target.value })}
                    placeholder={hint}
                  />
                  {key === 'camera' && (
                    <Box data-viewpoint="">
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
                        sources={scenes.scenes.flatMap((scene) =>
                          scene.id !== shot.id && scene.viewpoint ? [{ shot: scene.id, viewpoint: scene.viewpoint }] : []
                        )}
                        onChange={(viewpoint) => updateShot({ viewpoint })}
                      />
                    </Box>
                  )}
                </Stack>
              ))}
            </Stack>
          </Paper>
          <Stack
            spacing={2}
            sx={{
              gridArea: 'meta',
              minWidth: 0,
              '& .MuiInputLabel-root': {
                position: 'static',
                transform: 'none',
                color: 'text.primary',
                fontSize: 14,
                fontWeight: 600,
                mb: 0.5,
                maxWidth: '100%',
                whiteSpace: 'normal'
              },
              '& .MuiOutlinedInput-notchedOutline legend': { display: 'none' },
              '& .MuiOutlinedInput-notchedOutline': { top: 0 }
            }}
          >
            <Paper variant="outlined" sx={{ p: 2 }}>
              <Stack spacing={1.5}>
                {heading(<Schedule />, t.song)}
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
                <TextField
                  size="small"
                  disabled={locked}
                  multiline
                  label={scenarioTexts.shot.original}
                  value={shot.original}
                  {...marked(shot.original)}
                  onChange={(e) => updateShot({ original: e.target.value })}
                />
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
              </Stack>
            </Paper>
            <Paper variant="outlined" sx={{ p: 2 }}>
              <Stack spacing={1.5}>
                {heading(<GroupsOutlined />, t.frame)}
                <Autocomplete
                  sx={{ minWidth: 0 }}
                  multiple
                  size="small"
                  disabled={locked}
                  options={referenceOptions}
                  getOptionKey={(o) => o.id}
                  getOptionLabel={label}
                  isOptionEqualToValue={(a, b) => a.id === b.id}
                  value={visible}
                  onChange={(_e, value) => {
                    const ids = value.map((v) => v.id);
                    // Убранный из референсов герой уходит и с карты точки съёмки: иначе он остаётся точкой без строки.
                    const viewpoint = shot.viewpoint && withReferences(shot.viewpoint, ids);
                    updateShot({
                      references: ids,
                      ...(viewpoint !== shot.viewpoint ? { viewpoint } : {}),
                      ...(primary && !separate && !ids.includes(primary) ? { card: { ...shot.card, primary_reference: '' } } : {})
                    });
                  }}
                  renderInput={(params) => <TextField {...params} label={scenarioTexts.shot.references} />}
                />
                <TextField
                  select
                  size="small"
                  disabled={locked}
                  sx={{ minWidth: 0 }}
                  label={scenarioTexts.shot.primaryReference}
                  slotProps={{ inputLabel: { shrink: true }, select: { displayEmpty: true } }}
                  value={primary}
                  onChange={(e) => updateShot({ card: { ...shot.card, primary_reference: e.target.value } })}
                >
                  <MenuItem value="">{t.noPrimary}</MenuItem>
                  {separate && (
                    <MenuItem value={primary} disabled>
                      {referenceOptions.find((o) => o.id === primary)?.label ?? primary}
                    </MenuItem>
                  )}
                  {visible.map((o) => (
                    <MenuItem key={o.id} value={o.id}>
                      {label(o)}
                    </MenuItem>
                  ))}
                </TextField>

                <Accordion disableGutters elevation={0}>
                  <AccordionSummary expandIcon={<ExpandMore />} sx={{ px: 0 }}>
                    <Box>
                      <Typography fontWeight={600}>{t.method}</Typography>
                      <Typography variant="body2" color="text.secondary">
                        {method}
                      </Typography>
                    </Box>
                  </AccordionSummary>
                  <AccordionDetails sx={{ p: 0 }}>
                    <Stack spacing={1}>
                      {/* Липсинк и сборка из опор взаимоисключающие: у недоступной галочки подсказка называет
            причину (describeChild: подсказка описывает поле, а не заменяет его имя); обёртка нужна,
            чтобы подсказка показывалась у выключенного поля. */}
                      <Tooltip describeChild title={shot.static_shot ? scenarioTexts.shot.lipsyncStaticReason : ''}>
                        <FormControlLabel
                          sx={{ flex: '0 0 auto', mr: 0 }}
                          control={
                            <Checkbox
                              disabled={locked || Boolean(shot.static_shot)}
                              checked={shot.lipsync}
                              onChange={(e) => updateShot({ lipsync: e.target.checked })}
                            />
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
                        <Box sx={{ minWidth: 0 }}>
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
                                  {scenarioTexts.shot.sourceOption({
                                    id: item.id,
                                    title: item.title,
                                    derived: item.derived_from ? item.derived_from.shot : null
                                  })}
                                </MenuItem>
                              ))}
                          </TextField>
                        </Box>
                      </Tooltip>
                    </Stack>
                  </AccordionDetails>
                </Accordion>
              </Stack>
            </Paper>
          </Stack>
          <Box sx={{ gridArea: 'states', minWidth: 0 }}>{children}</Box>
        </Box>
      </Box>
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
    </Box>
  );
}
