import { scenarioTexts } from '@shared/texts/scenario';
import { useEffect, useMemo, useState, type ReactElement, type ReactNode } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Accordion,
  AccordionDetails,
  AccordionSummary,
  Alert,
  Box,
  Button,
  Chip,
  Divider,
  Menu,
  MenuItem,
  Paper,
  Slider,
  Stack,
  TextField,
  ToggleButton,
  ToggleButtonGroup,
  Tooltip,
  Typography
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import CenterFocusStrongIcon from '@mui/icons-material/CenterFocusStrong';
import ClearIcon from '@mui/icons-material/Clear';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import CropFreeIcon from '@mui/icons-material/CropFree';
import EditIcon from '@mui/icons-material/Edit';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import MapIcon from '@mui/icons-material/Map';
import LocationOffIcon from '@mui/icons-material/LocationOff';
import RestartAltIcon from '@mui/icons-material/RestartAlt';
import StarIcon from '@mui/icons-material/Star';
import VideocamIcon from '@mui/icons-material/Videocam';
import type { CastEntity, CastFile } from '@shared/types';
import type { Scheme, SchemeShape, SchemesFile } from '@shared/schemes';
import { formatMetres } from '@shared/scheme-canvas';
import {
  SIZE_FOV,
  VIEWPOINT_SIDES,
  VIEWPOINT_SIZES,
  angleFrom,
  cameraHeight,
  createViewpoint,
  heightMoves,
  distance,
  footprintView,
  inFrame,
  linkedShapes,
  lookHeading,
  moves,
  ownTilt,
  pathPoint,
  removePoint,
  setLead,
  setCameraHeight,
  setHeading,
  setTilt,
  setPoint,
  sideFromPoints,
  syncSide,
  targetPath,
  tiltMoves,
  viewpointFov,
  withFov,
  withoutHeading,
  withoutPoints,
  withoutTilt,
  viewpointFromShot,
  MAX_TILT,
  setFacing,
  setPose,
  subjectFacing,
  subjectPose,
  VIEWPOINT_POSES,
  type SceneViewpoint,
  type ViewpointPose,
  type ViewpointPath,
  type ViewpointPhase,
  type ViewpointSide,
  type ViewpointSize,
  type ViewpointTarget
} from '@shared/viewpoint';
import { ActionButton } from '../../../components/ActionButton';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { FullscreenEditorDialog } from '../../../components/FullscreenEditorDialog';
import { LinkedText } from '../../../components/LinkedText';
import { SchemePreview } from '../../../components/SchemePreview';
import { useApp } from '../../../state';
import { ViewpointAgentFacts } from './ViewpointAgentFacts';
import { useThemeMode } from '../../../theme';
import { useDetachedCamera } from '../useDetachedCamera';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import CloseIcon from '@mui/icons-material/Close';
import PushPinIcon from '@mui/icons-material/PushPin';
import { ActionIconButton } from '../../../components/ActionIconButton';
import { castVehicles, isVehicle, lookPitch, type FigureHeights, type FigureVehicles } from '@shared/viewpoint-camera';
import { castEntityRoute } from '../../../components/castRoutes';

const texts = scenarioTexts.viewpoint;

/** Наименьшая высота мини-схемы в окне карты, px. */
const MIN_MAP_HEIGHT = 320;

/** Референс плана, нарисованный на схеме локации объектами: имя и фигуры. */
interface LinkedReference {
  id: string;
  name: string;
  shapes: SchemeShape[];
}
/** Ширина колонок строки камеры или героя: имя и состояние, px. */
/** Колонка строк камеры и героев слева от карты, px. */
const ROWS_WIDTH = 300;
/** Колонка полей камеры справа от карты, px. */
const FIELDS_WIDTH = 340;

/** Бейдж заголовка: «С юга · Общий · на схеме» или «не задана». */
export function viewpointBadge(viewpoint: SceneViewpoint | undefined): string {
  if (!viewpoint) return texts.badgeUnset;
  return texts.badge({ side: texts.sides[viewpoint.side], size: texts.sizes[viewpoint.size], placed: !!viewpoint.camera || !!viewpoint.subjects?.length });
}

/** Ключ цели для переключателя: «camera» или ID сущности. */
const targetKey = (target: ViewpointTarget): string => (target === 'camera' ? 'camera' : target.entity);
const targetOf = (key: string): ViewpointTarget => (key === 'camera' ? 'camera' : { entity: key });

/** Метры с одним знаком для подписей. */
const metres = (value: number): string => formatMetres(Math.round(value * 10) / 10);
/** Наклон в градусах для подписи: целое со знаком «−» вниз. */
const degrees = (value: number): string => (value < 0 ? `−${Math.abs(value)}` : `${value}`);
/** Наклон камеры на кадре phase в целых градусах: свой или по главному герою. */
const tiltDegrees = (viewpoint: SceneViewpoint, phase: ViewpointPhase, heights: FigureHeights, vehicles: FigureVehicles): number =>
  ownTilt(viewpoint, phase) ?? Math.round((lookPitch(viewpoint, phase, heights, vehicles) * 180) / Math.PI);
/** Метки ползунка наклона: отвесно вниз, наискось, горизонт и вверх. */
const TILT_MARKS = [-MAX_TILT, -45, 0, 45, MAX_TILT].map((value) => ({ value, label: `${degrees(value)}°` }));

/** Координата для числового поля: метры схемы с точностью до сантиметра. */
const coordinate = (value: number): number => Math.round(value * 100) / 100;
/** Направление камеры на кадре phase для числового поля: целые градусы [0, 360), нет — у камеры сверху. */
const headingValue = (viewpoint: SceneViewpoint, phase: ViewpointPhase): number | undefined => {
  const heading = lookHeading(viewpoint, phase);
  return heading === null ? undefined : ((Math.round(heading) % 360) + 360) % 360;
};

/** Состояние пути под мини-схемой: не на схеме, стоит или на сколько движется. */
const pathState = (path: ViewpointPath | undefined): string =>
  !path ? texts.notPlaced : moves(path) ? texts.movesBy({ metres: metres(distance(path.start, path.end!)) }) : texts.still;

/**
 * Числовое поле точки съёмки: своя строка ввода, число применяется по уходу из поля или Enter, чтобы промежуточные
 * «1» и «0» не обрезались до границы. Внешняя смена значения (крупность, край сектора, кнопка высоты) переписывает
 * строку. optional — пустая строка применяется как «нет значения» (onCommit(undefined)); иначе пустая возвращает прежнее.
 */
function CommitNumberField({
  label,
  value,
  disabled,
  helperText,
  optional = false,
  step = 1,
  width = 190,
  onCommit
}: {
  label: string;
  value: number | undefined;
  disabled: boolean;
  helperText: string;
  optional?: boolean;
  step?: number;
  width?: number;
  onCommit(value: number | undefined): void;
}): ReactElement {
  const shown = value === undefined ? '' : String(value);
  const [text, setText] = useState(shown);
  useEffect(() => setText(shown), [shown]);
  const commit = (): void => {
    const number = Number(text);
    if (!text.trim() && optional) onCommit(undefined);
    else if (text.trim() && Number.isFinite(number)) onCommit(number);
    else setText(shown);
  };
  return (
    <TextField
      size="small"
      type="number"
      label={label}
      value={text}
      disabled={disabled}
      helperText={helperText}
      onChange={(event) => setText(event.target.value)}
      onBlur={commit}
      onKeyDown={(event) => {
        if (event.key === 'Enter') commit();
      }}
      sx={{ width }}
      // Подсказка читается и у закрытого поля: приглушённый цвет disabled не проходит по контрасту.
      slotProps={{ htmlInput: { step }, formHelperText: { sx: { '&.Mui-disabled': { color: 'text.secondary' } } } }}
    />
  );
}

/** Подсказки высоты камеры, м: типовые точки съёмки в порядке подъёма. */
const HEIGHT_PRESETS = [
  { key: 'ground', metres: 0.3 },
  { key: 'waist', metres: 1 },
  { key: 'eyes', metres: 1.6 },
  { key: 'overhead', metres: 2.5 },
  { key: 'drone', metres: 10 }
] as const;

/**
 * Расстановка на схеме: что ставить щелчком (камера или герой, первый или последний кадр), мини-схема, строки
 * состояния камеры, героев и нарисованных на схеме референсов. Живёт в окне карты во весь экран; вид из камеры —
 * в отдельном окне (кнопка в шапке карты).
 */
function ViewpointPlacement({
  viewpoint,
  scheme,
  heroes,
  linked,
  nameOf,
  heights,
  vehicles,
  editable,
  height,
  place,
  cameraFields,
  agentFacts,
  update
}: {
  viewpoint: SceneViewpoint;
  scheme: Scheme;
  heroes: readonly CastEntity[];
  /** Рост сущностей кастинга: фигуры вида из камеры и отметка «рост не задан». */
  heights: FigureHeights;
  /** Машины среди героев: у стоящей — поле «куда смотрит передом». */
  vehicles: FigureVehicles;
  /** Референсы плана, нарисованные на схеме объектами: только строки состояния. */
  linked: readonly LinkedReference[];
  nameOf(id: string): string;
  editable: boolean;
  height: number;
  /** Локация и сторона: над картой. */
  place: ReactNode;
  /** Крупность, угол обзора и высота камеры: свёрнутая панель справа от карты. */
  cameraFields: ReactNode;
  /** Панель «Что получит агент» под полями камеры. */
  agentFacts: ReactNode;
  update(next: SceneViewpoint): void;
}): ReactElement {
  const navigate = useNavigate();
  const [target, setTarget] = useState<ViewpointTarget>('camera');
  const [phase, setPhase] = useState<ViewpointPhase>('start');
  const camera = viewpoint.camera;
  const fov = viewpointFov(viewpoint);
  const startHeading = lookHeading(viewpoint, 'start');
  const endHeading = lookHeading(viewpoint, 'end');
  // Прицел может повернуться за героями, даже если точка камеры и её ручное направление не менялись.
  const turns = startHeading !== null && endHeading !== null && angleFrom(startHeading, endHeading) !== 0;
  const showEndHeading = turns || viewpoint.heading?.end !== undefined;

  const pathRow = (key: string, name: string, path: ViewpointPath | undefined, lead: boolean | null): ReactElement => {
    const rowTarget = targetOf(key);
    const fromCamera = path && camera && key !== 'camera' ? texts.fromCamera({ metres: metres(distance(camera.start, path.start)) }) : null;
    // Герой вне угла обзора на первом кадре или, если кто-то движется, на последнем.
    const lastDiffers = moves(camera) || moves(path) || viewpoint.heading?.end !== undefined;
    // Герой без роста в кастинге: фигура условная — заметная отметка со ссылкой на сущность.
    const unmeasured = key !== 'camera' && !!path && heights[key] === undefined;
    const outOf =
      key === 'camera' || !path
        ? null
        : inFrame(viewpoint, 'start', path.start) === false
          ? 'start'
          : lastDiffers && inFrame(viewpoint, 'end', pathPoint(path, 'end')!) === false
            ? 'end'
            : null;
    const actions =
      editable && path ? (
        <Stack direction="row" sx={{ flexShrink: 0 }}>
          {lead === false ? (
            <ActionIconButton aria-label={texts.makeLead} size="small" onClick={() => update(setLead(viewpoint, key))}>
              <StarIcon fontSize="small" />
            </ActionIconButton>
          ) : null}
          {key === 'camera' && viewpoint.heading ? (
            <ActionIconButton aria-label={texts.headingAuto} size="small" onClick={() => update(withoutHeading(viewpoint))}>
              <CenterFocusStrongIcon fontSize="small" />
            </ActionIconButton>
          ) : null}
          {path.end ? (
            <ActionIconButton aria-label={texts.removeEnd} size="small" onClick={() => update(removePoint(viewpoint, rowTarget, 'end'))}>
              <PushPinIcon fontSize="small" />
            </ActionIconButton>
          ) : null}
          <ActionIconButton aria-label={texts.removeTarget} size="small" color="error" onClick={() => update(removePoint(viewpoint, rowTarget, 'start'))}>
            <LocationOffIcon fontSize="small" />
          </ActionIconButton>
        </Stack>
      ) : null;
    return (
      // Узкая колонка слева от карты: имя и кнопки-значки в первой строке, состояние под ними.
      <Stack key={key} spacing={0.25} data-viewpoint-row={key}>
        <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center', minHeight: 30 }}>
          <Typography variant="body2" fontWeight={600} noWrap sx={{ flex: 1, minWidth: 0 }}>
            {name}
          </Typography>
          {actions}
        </Stack>
        <Stack direction="row" spacing={0.5} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap', minWidth: 0 }}>
          {lead ? <Chip size="small" variant="outlined" icon={<StarIcon color="secondary" />} label={texts.lead} /> : null}
          {unmeasured ? (
            <Tooltip title={texts.heightUnknownHint}>
              <Chip
                size="small"
                color="warning"
                variant="outlined"
                label={texts.heightUnknown}
                onClick={() => navigate(castEntityRoute(key))}
                data-height-unknown={key}
              />
            </Tooltip>
          ) : null}
          {outOf ? (
            <Tooltip title={texts.outOfFrameHint}>
              <Chip size="small" color="warning" icon={<CropFreeIcon />} label={texts.outOfFrame({ end: outOf === 'end' })} data-out-of-frame={outOf} />
            </Tooltip>
          ) : null}
          <Typography variant="body2" color="text.secondary">
            {[pathState(path), fromCamera, key === 'camera' && path && viewpoint.heading ? texts.headingOwn : null].filter(Boolean).join(' · ')}
          </Typography>
        </Stack>
        {editable && path ? coordinateFields(key, rowTarget, path) : null}
      </Stack>
    );
  };

  // Числовой ввод места (и у камеры — направления): точные значения, рассчитанные по фактам кадра, без подгонки мышью.
  // Запись идёт теми же setPoint и setHeading, что щелчок и перетаскивание на схеме, поэтому ограничения схемы и
  // пересчёт стороны общие. Поля конца пути видны у движущихся и всегда, пока выбран «Последний кадр»: рядом стоящий
  // переключатель кадра читается как относящийся и к числам, и ввод конца не должен молча затирать начало. Пока конца
  // нет, поле показывает место первого кадра, а ввод создаёт конец так же, как щелчок по схеме на последнем кадре.
  const coordinateFields = (key: string, rowTarget: ViewpointTarget, path: ViewpointPath): ReactElement => {
    const field = (label: string, value: number | undefined, commit: (value: number) => void, step = 0.1): ReactElement => (
      <CommitNumberField
        key={label}
        label={label}
        value={value}
        disabled={false}
        helperText=""
        step={step}
        width={118}
        onCommit={(next) => next !== undefined && commit(next)}
      />
    );
    const point = (pointPhase: ViewpointPhase, axis: 0 | 1, value: number): void => {
      const current = pointPhase === 'end' ? (path.end ?? path.start) : path.start;
      update(setPoint(viewpoint, rowTarget, pointPhase, axis === 0 ? [value, current[1]] : [current[0], value]));
    };
    const end = path.end ?? (phase === 'end' ? path.start : null);
    const showLastHeadingField = key === 'camera' && (phase === 'end' || moves(camera) || showEndHeading);
    // Стоящая машина: куда она смотрит передом — по нему её коробка стоит на виде из камеры и в фактах кадра.
    // У едущей направление следует из хода; пустое поле возвращает «передом к камере».
    const subjectIndex = viewpoint.subjects?.findIndex((subject) => subject.entity === key) ?? -1;
    const facingField =
      subjectIndex >= 0 && isVehicle(vehicles, key) && !moves(path) ? (
        <CommitNumberField
          label={texts.facingField}
          value={Math.round(subjectFacing(viewpoint, subjectIndex, 'start')) % 360}
          disabled={false}
          helperText=""
          optional
          step={1}
          width={150}
          onCommit={(next) => update(setFacing(viewpoint, key, next))}
        />
      ) : null;
    // Поза человека: сидящий — цилиндр в три четверти роста на виде из камеры и в фактах кадра. Поле конца — как у
    // места: у того, кто садится или встаёт, и всегда, пока выбран «Последний кадр».
    const subject = subjectIndex >= 0 && !isVehicle(vehicles, key) ? viewpoint.subjects![subjectIndex] : null;
    const poseField = (posePhase: ViewpointPhase): ReactElement => (
      <TextField
        select
        size="small"
        label={posePhase === 'start' ? texts.poseField : texts.poseFieldEnd}
        value={subjectPose(subject!, posePhase)}
        onChange={(event) => update(setPose(viewpoint, key, posePhase, event.target.value as ViewpointPose))}
        sx={{ width: 118 }}
        data-viewpoint-pose={posePhase}
      >
        {VIEWPOINT_POSES.map((pose) => (
          <MenuItem key={pose} value={pose}>
            {texts.poses[pose]}
          </MenuItem>
        ))}
      </TextField>
    );
    const poseFields = subject ? (
      <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
        {poseField('start')}
        {subject.pose?.end !== undefined || phase === 'end' ? poseField('end') : null}
      </Stack>
    ) : null;
    return (
      <Stack
        spacing={0.75}
        sx={{ pt: 0.75 }}
        role="group"
        aria-label={`${texts.coords}: ${key === 'camera' ? texts.camera : nameOf(key)}`}
        data-viewpoint-coords={key}
      >
        <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
          {field(texts.coordX, coordinate(path.start[0]), (value) => point('start', 0, value))}
          {field(texts.coordY, coordinate(path.start[1]), (value) => point('start', 1, value))}
          {end ? field(texts.coordXEnd, coordinate(end[0]), (value) => point('end', 0, value)) : null}
          {end ? field(texts.coordYEnd, coordinate(end[1]), (value) => point('end', 1, value)) : null}
        </Stack>
        {facingField}
        {poseFields}
        {key === 'camera' && viewpoint.side !== 'top' ? (
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
            {field(texts.headingField, headingValue(viewpoint, 'start'), (value) => update(setHeading(viewpoint, 'start', value)), 1)}
            {showLastHeadingField
              ? field(texts.headingFieldEnd, headingValue(viewpoint, 'end'), (value) => update(setHeading(viewpoint, 'end', value)), 1)
              : null}
          </Stack>
        ) : null}
        <Typography variant="caption" color="text.secondary">
          {key === 'camera' && viewpoint.side !== 'top'
            ? `${texts.coordsHint}; ${texts.headingFieldHint}`
            : facingField
              ? `${texts.coordsHint}; ${texts.facingFieldHint}`
              : poseFields
                ? `${texts.coordsHint}; ${texts.poseFieldHint}`
                : texts.coordsHint}
        </Typography>
      </Stack>
    );
  };

  // Референс на схеме объектом: расстояние до ближайшего края и попадает ли в кадр хоть часть контура.
  const linkedRow = (item: LinkedReference): ReactElement => {
    const start = footprintView(viewpoint, 'start', item.shapes);
    const lastDiffers = moves(camera) || viewpoint.heading?.end !== undefined;
    const end = lastDiffers ? footprintView(viewpoint, 'end', item.shapes) : null;
    const outOf = start?.inFrame === false ? 'start' : end?.inFrame === false ? 'end' : null;
    return (
      <Stack key={item.id} spacing={0.25} data-viewpoint-linked={item.id}>
        <Stack direction="row" sx={{ alignItems: 'center', minHeight: 30 }}>
          <Typography variant="body2" fontWeight={600} noWrap sx={{ flex: 1, minWidth: 0 }}>
            {item.name}
          </Typography>
        </Stack>
        <Stack direction="row" spacing={0.5} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap', minWidth: 0 }}>
          <Tooltip title={texts.linkedHint}>
            <Chip size="small" variant="outlined" icon={<MapIcon />} label={texts.linked} />
          </Tooltip>
          {outOf ? (
            <Tooltip title={texts.outOfFrameHint}>
              <Chip size="small" color="warning" icon={<CropFreeIcon />} label={texts.outOfFrame({ end: outOf === 'end' })} data-out-of-frame={outOf} />
            </Tooltip>
          ) : null}
          {start ? (
            <Typography variant="body2" color="text.secondary">
              {texts.nearestFromCamera({ metres: metres(start.distance) })}
            </Typography>
          ) : null}
        </Stack>
      </Stack>
    );
  };

  const rows = (
    <Paper variant="outlined" sx={{ p: 1.5, minWidth: 0 }} data-viewpoint-rows="">
      <Stack spacing={1} divider={<Divider flexItem />}>
        {pathRow('camera', texts.camera, camera, null)}
        {heroes.map((entity) => {
          const path = targetPath(viewpoint, { entity: entity.id });
          return pathRow(entity.id, entity.name || entity.id, path, path ? viewpoint.subjects?.[0]?.entity === entity.id : null);
        })}
        {linked.map((item) => linkedRow(item))}
      </Stack>
    </Paper>
  );
  // Высота хранится до сантиметра и вводится так же: в итоге панели она без округления до дециметра, как у расстояний.
  const eye = heightMoves(viewpoint)
    ? `${formatMetres(cameraHeight(viewpoint, 'start'))} → ${formatMetres(cameraHeight(viewpoint, 'end'))}`
    : formatMetres(cameraHeight(viewpoint, 'start'));
  const tilt = !viewpoint.tilt
    ? null
    : tiltMoves(viewpoint)
      ? `${degrees(tiltDegrees(viewpoint, 'start', heights, vehicles))}° → ${degrees(tiltDegrees(viewpoint, 'end', heights, vehicles))}°`
      : `${degrees(tiltDegrees(viewpoint, 'start', heights, vehicles))}°`;
  // Поля камеры свёрнуты по умолчанию: в заголовке — их итог, чтобы видеть его, не раскрывая.
  const cameraPanel = (
    <Accordion variant="outlined" disableGutters defaultExpanded={false} sx={{ minWidth: 0 }} data-camera-fields="">
      <AccordionSummary expandIcon={<ExpandMoreIcon />}>
        <Stack sx={{ minWidth: 0 }}>
          <Typography variant="subtitle2">{texts.cameraSettings}</Typography>
          <Typography variant="body2" color="text.secondary">
            {texts.cameraSummary({ size: texts.sizes[viewpoint.size], fov, height: eye, tilt })}
          </Typography>
        </Stack>
      </AccordionSummary>
      <AccordionDetails>{cameraFields}</AccordionDetails>
    </Accordion>
  );

  return (
    <Stack spacing={1.5}>
      {place}
      {editable ? (
        <Stack direction="row" spacing={1.5} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center' }}>
          <Typography variant="body2">{texts.target}</Typography>
          <ToggleButtonGroup
            size="small"
            exclusive
            value={targetKey(target)}
            aria-label={texts.target}
            onChange={(_, next: string | null) => next && setTarget(targetOf(next))}
          >
            <ToggleButton value="camera">
              <VideocamIcon fontSize="small" sx={{ mr: 0.5 }} />
              {texts.camera}
            </ToggleButton>
            {heroes.map((entity) => (
              <ToggleButton key={entity.id} value={entity.id}>
                {entity.name || entity.id}
              </ToggleButton>
            ))}
          </ToggleButtonGroup>
          <ToggleButtonGroup
            size="small"
            exclusive
            value={phase}
            aria-label={texts.phase}
            onChange={(_, next: ViewpointPhase | null) => next && setPhase(next)}
          >
            <ToggleButton value="start">{texts.phases.start}</ToggleButton>
            <ToggleButton value="end">{texts.phases.end}</ToggleButton>
          </ToggleButtonGroup>
        </Stack>
      ) : null}
      <Typography variant="body2" color="text.secondary">
        {viewpoint.side === 'top' ? texts.pickTopHint : texts.pickHint}
      </Typography>
      {/* Как в редакторе схем: строки камеры и героев слева, карта посередине, поля камеры справа; в узком окне — друг под другом. */}
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: { xs: 'minmax(0, 1fr)', lg: `${ROWS_WIDTH}px minmax(0, 1fr) ${FIELDS_WIDTH}px` },
          gap: 1.5,
          alignItems: 'start'
        }}
      >
        {rows}
        <SchemePreview
          scheme={scheme}
          label={texts.preview({ title: scheme.title })}
          disabled={!editable}
          height={height}
          camera={
            camera
              ? {
                  start: camera.start,
                  end: camera.end,
                  startHeading,
                  endHeading: camera.end || showEndHeading ? endHeading : null,
                  fov
                }
              : null
          }
          subjects={(viewpoint.subjects ?? []).map((subject, index) => ({
            entity: subject.entity,
            label: texts.subjectLabel({ name: nameOf(subject.entity), metres: camera ? metres(distance(camera.start, subject.start)) : null }),
            start: subject.start,
            end: subject.end,
            lead: index === 0
          }))}
          onPick={(point) => update(setPoint(viewpoint, target, phase, point))}
          onFov={(value) => update(withFov(viewpoint, value))}
          headingPhase={phase}
          onHeading={(degrees) => update(setHeading(viewpoint, phase, degrees))}
          onMove={(moved, movedPhase, point) =>
            // На последнем кадре неподвижная точка не сдвигается целиком: перетаскивание задаёт, куда она переместится.
            update(setPoint(viewpoint, moved, phase === 'end' && !targetPath(viewpoint, moved)?.end ? 'end' : movedPhase, point))
          }
          ghost={
            target === 'camera'
              ? (point) => {
                  // Куда смотрела бы камера, поставленная сюда щелчком: тот же расчёт, что после установки.
                  const next = setPoint(viewpoint, 'camera', phase, point);
                  return { heading: lookHeading(next, phase), fov: viewpointFov(next) };
                }
              : undefined
          }
        />
        <Stack spacing={1.5} sx={{ minWidth: 0 }}>
          {cameraPanel}
          {agentFacts}
        </Stack>
      </Box>
    </Stack>
  );
}

/**
 * Кнопка шапки карты: открывает вид из камеры в отдельном окне и, пока оно открыто, закрывает его. Живёт, пока
 * открыта карта: размонтирование (закрытие карты) закрывает и окно. Окно получает точку, схему, рост героев и тему
 * при каждом изменении, обратно присылает зум объектива — его применяет onFov, если точку можно править.
 */
/** Другой план с точкой съёмки: из него переносится расстановка последнего кадра. */
export interface ViewpointSource {
  shot: string;
  viewpoint: SceneViewpoint;
}

/**
 * «Взять с плана»: меню других планов с точкой съёмки. Выбор передаёт план в onPick, точку из него строит
 * viewpointFromShot. Без таких планов кнопка выключена с причиной.
 */
function CopyViewpointButton({
  sources,
  nameOf,
  onPick
}: {
  sources: readonly ViewpointSource[];
  nameOf(id: string): string;
  onPick(source: ViewpointSource): void;
}): ReactElement {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  return (
    <>
      <ActionButton
        variant="outlined"
        startIcon={<ContentCopyIcon />}
        title={texts.copyFromHint}
        disabled={!sources.length}
        disabledReason={texts.copyFromNone}
        onClick={(event) => setAnchor(event.currentTarget)}
      >
        {texts.copyFrom}
      </ActionButton>
      <Menu anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)}>
        {sources.map((source) => (
          <MenuItem
            key={source.shot}
            onClick={() => {
              setAnchor(null);
              onPick(source);
            }}
          >
            {texts.copyFromItem({ shot: source.shot, location: nameOf(source.viewpoint.location) })}
          </MenuItem>
        ))}
      </Menu>
    </>
  );
}

function CameraWindowButton({
  title,
  scheme,
  viewpoint,
  heights,
  vehicles,
  editable,
  onFov
}: {
  title: string;
  scheme: Scheme;
  viewpoint: SceneViewpoint;
  heights: FigureHeights;
  vehicles: FigureVehicles;
  editable: boolean;
  onFov(fov: number): void;
}): ReactElement {
  const { notify, describeError } = useApp();
  const { mode: theme } = useThemeMode();
  const state = useMemo(
    () => ({ title, scheme, viewpoint, heights, vehicles, theme, editable }),
    [title, scheme, viewpoint, heights, vehicles, theme, editable]
  );
  const cameraWindow = useDetachedCamera(state, {
    onFov: (value) => {
      if (editable) onFov(value);
    },
    onError: (error) => notify(describeError(error), 'error')
  });
  return cameraWindow.detached ? (
    <ActionButton variant="outlined" startIcon={<CloseIcon />} onClick={cameraWindow.close}>
      {texts.cameraClose}
    </ActionButton>
  ) : (
    <ActionButton variant="outlined" startIcon={<OpenInNewIcon />} onClick={cameraWindow.open}>
      {texts.cameraOpen}
    </ActionButton>
  );
}

/**
 * Блок «Точка съёмки» редактора плана: свёрнут, в заголовке заметный бейдж. Внутри только кнопка «Открыть карту»:
 * локация, сторона, крупность, угол обзора, расстановка камеры и героев на мини-схеме и вид из камеры
 * живут в окне во весь экран, чтобы не раздувать сценарий плана. Камера целится в героев или по своему направлению;
 * сторона по точкам считается сама. «Взять с плана» переносит расстановку последнего кадра другого плана, чтобы
 * сохранить места героев и поменять только камеру.
 * У принятого плана блок закрыт: правка открывается после подтверждения с описанием риска, дальше — обычное окно
 * сохранения. Схемы читаются при первом раскрытии (requestSchemes).
 */
export function ViewpointBlock({
  resetKey,
  shot,
  viewpoint,
  references,
  locked,
  dirty,
  saveButton,
  busy = false,
  cast,
  schemes,
  geometryProblems,
  schemesError,
  requestSchemes,
  sources = [],
  onChange
}: {
  /** Сохранение и отмена черновика требуют нового подтверждения правки принятой точки. */
  resetKey?: object | null;
  /** Код плана: для текста подтверждения. */
  shot: string;
  viewpoint: SceneViewpoint | undefined;
  /** Референсы плана: из них берутся герои на схеме. */
  references: readonly string[];
  /** План принят в производстве. */
  locked: boolean;
  /** В сценарии есть несохранённые правки: отметка в шапке окна во весь экран. */
  dirty: boolean;
  /** Кнопка «Сохранить» сценария в шапке окна во весь экран. */
  saveButton?: ReactNode;
  /** Запись сценария блокирует правки и в Portal, и в отдельном окне камеры. */
  busy?: boolean;
  cast: CastFile | null;
  schemes: SchemesFile | null;
  geometryProblems?: Readonly<Record<string, string>>;
  schemesError: string | null;
  requestSchemes(): void;
  /** Другие планы с точкой съёмки для «Взять с плана», в порядке клипа. */
  sources?: readonly ViewpointSource[];
  onChange(viewpoint: SceneViewpoint | undefined): void;
}): ReactElement {
  const [expanded, setExpanded] = useState(false);
  // Та же граница, что у основного редактора: карта и отдельная камера получают закрытое состояние сразу.
  const [unlockKey, setUnlockKey] = useState<{ key: object | null | undefined } | null>(null);
  const unlocked = unlockKey !== null && unlockKey.key === resetKey;
  const [confirm, setConfirm] = useState(false);
  const [fullscreen, setFullscreen] = useState(false);
  useEffect(() => {
    if (expanded || fullscreen) requestSchemes();
  }, [expanded, fullscreen, requestSchemes]);

  // Пустой список без кастинга — тот же массив между рендерами, иначе мемо ниже пересчитывались бы каждый раз.
  const entities = useMemo(() => cast?.entities ?? [], [cast]);
  const locations = entities.filter((entity) => entity.kind === 'location');
  // Герои для схемы: референсы плана, кроме локаций и мира.
  const heroes = references
    .map((id) => entities.find((entity) => entity.id === id))
    .filter((entity): entity is CastEntity => !!entity && entity.kind !== 'location' && entity.kind !== 'world');
  const nameOf = (id: string): string => entities.find((entity) => entity.id === id)?.name || id;
  const heights = useMemo<FigureHeights>(
    () => Object.fromEntries(entities.flatMap((entity) => (entity.height === undefined ? [] : [[entity.id, entity.height]]))),
    [entities]
  );
  const vehicles = useMemo<FigureVehicles>(() => castVehicles(entities), [entities]);
  const editable = !busy && (!locked || unlocked);
  // В полной выдаче схем остаётся документ для диагностики и сохранения. Карта берёт только пригодную схему локации.
  const geometryProblem = viewpoint && geometryProblems && Object.hasOwn(geometryProblems, viewpoint.location) ? geometryProblems[viewpoint.location] : null;
  const locationScheme = viewpoint && !geometryProblem ? (schemes?.schemes.find((scheme) => scheme.location === viewpoint.location) ?? null) : null;
  const mapError = schemesError ? texts.schemesError({ error: schemesError }) : geometryProblem;
  // Референс, нарисованный на схеме объектом, точкой не ставят: место и размер берутся из схемы. Уже поставленный
  // раньше остаётся среди героев, чтобы его можно было убрать.
  const placed = (id: string): boolean => !!viewpoint?.subjects?.some((subject) => subject.entity === id);
  const linked: LinkedReference[] = heroes
    .filter((entity) => !placed(entity.id))
    .map((entity) => ({ id: entity.id, name: entity.name || entity.id, shapes: linkedShapes(locationScheme, entity.id) }))
    .filter((item) => item.shapes.length > 0);
  const placeable = heroes.filter((entity) => !linked.some((item) => item.id === entity.id));
  const fov = viewpoint ? viewpointFov(viewpoint) : 0;
  const derivedSide = !!viewpoint && sideFromPoints(viewpoint);
  const update = (next: SceneViewpoint): void => {
    if (editable) onChange(syncSide(withFov(next, next.fov)));
  };
  // Перенесённую расстановку сразу правят на карте, как новую точку.
  const copyButton = (
    <CopyViewpointButton
      sources={sources}
      nameOf={nameOf}
      onPick={(source) => {
        onChange(viewpointFromShot(source.viewpoint, references, Object.keys(vehicles)));
        setFullscreen(true);
      }}
    />
  );
  // Место съёмки: локация и сторона — над картой.
  const placeFields = (current: SceneViewpoint): ReactElement => (
    <Stack spacing={1}>
      <Stack direction="row" spacing={1.5} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'flex-start' }}>
        <TextField
          select
          size="small"
          label={texts.location}
          value={current.location}
          disabled={!editable}
          onChange={(event) => update(withoutPoints({ ...current, location: event.target.value }))}
          sx={{ minWidth: 220 }}
        >
          {locations.map((entity) => (
            <MenuItem key={entity.id} value={entity.id}>
              {entity.name || entity.id}
            </MenuItem>
          ))}
          {locations.some((entity) => entity.id === current.location) ? null : <MenuItem value={current.location}>{current.location}</MenuItem>}
        </TextField>
        <ToggleButtonGroup
          size="small"
          exclusive
          value={current.side}
          disabled={!editable}
          aria-label={texts.side}
          onChange={(_, next: ViewpointSide | null) => next && update({ ...current, side: next })}
        >
          {VIEWPOINT_SIDES.map((side) => (
            // Сторона по точкам считается сама: вручную доступен только вид сверху.
            <ToggleButton key={side} value={side} disabled={!editable || (derivedSide && side !== 'top')} sx={{ px: 1.25 }}>
              {texts.sides[side]}
            </ToggleButton>
          ))}
        </ToggleButtonGroup>
      </Stack>
      {derivedSide ? (
        <Typography variant="body2" color="text.secondary">
          {texts.sideFromPoints({ side: texts.sides[current.side] })}
        </Typography>
      ) : null}
    </Stack>
  );

  // Поля камеры: крупность, угол обзора и высота — в свёрнутой панели справа от карты.
  const cameraFields = (current: SceneViewpoint): ReactElement => (
    <Stack spacing={1}>
      <Stack direction="row" spacing={1.5} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'flex-start' }}>
        <TextField
          select
          size="small"
          label={texts.size}
          value={current.size}
          disabled={!editable}
          onChange={(event) => update({ ...current, size: event.target.value as ViewpointSize })}
          sx={{ minWidth: 140 }}
        >
          {VIEWPOINT_SIZES.map((size) => (
            <MenuItem key={size} value={size}>
              {texts.sizes[size]}
            </MenuItem>
          ))}
        </TextField>
        <CommitNumberField
          label={texts.fov}
          value={fov}
          disabled={!editable || current.side === 'top'}
          helperText={current.fov === undefined ? texts.fovDefault({ fov: SIZE_FOV[current.size] }) : texts.fovOwn({ fov: SIZE_FOV[current.size] })}
          onCommit={(value) => value !== undefined && onChange(withFov(current, value))}
        />
        {current.fov !== undefined && editable ? (
          <Button size="small" startIcon={<RestartAltIcon />} onClick={() => onChange(withFov(current, undefined))} sx={{ mt: 0.5 }}>
            {texts.fovReset}
          </Button>
        ) : null}
      </Stack>
      {current.side === 'top' ? null : (
        <Stack direction="row" spacing={1.5} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'flex-start' }} data-camera-height="">
          <CommitNumberField
            label={texts.cameraHeight}
            value={cameraHeight(current, 'start')}
            disabled={!editable}
            step={0.1}
            helperText={current.camera_height ? texts.cameraHeightOwn : texts.cameraHeightDefault}
            onCommit={(value) => value !== undefined && onChange(setCameraHeight(current, 'start', value))}
          />
          <CommitNumberField
            label={texts.cameraHeightEnd}
            value={current.camera_height?.end}
            disabled={!editable}
            optional
            step={0.1}
            helperText={texts.cameraHeightEndHint}
            onCommit={(value) =>
              onChange(value === undefined ? setCameraHeight(current, 'end', cameraHeight(current, 'start')) : setCameraHeight(current, 'end', value))
            }
          />
          <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: 'wrap', mt: 0.5 }} aria-label={texts.cameraHeightPresets}>
            {HEIGHT_PRESETS.map((preset) => (
              <Chip
                key={preset.key}
                size="small"
                variant={cameraHeight(current, 'start') === preset.metres ? 'filled' : 'outlined'}
                color={cameraHeight(current, 'start') === preset.metres ? 'primary' : 'default'}
                label={texts.cameraHeightPreset({ name: texts.heightPresets[preset.key], metres: metres(preset.metres) })}
                disabled={!editable}
                onClick={() => onChange(setCameraHeight(current, 'start', preset.metres))}
              />
            ))}
          </Stack>
        </Stack>
      )}
      {current.side === 'top' ? null : (
        <Box data-camera-tilt="">
          {(['start', 'end'] as const).map((phase) => {
            const value = tiltDegrees(current, phase, heights, vehicles);
            const label = `camera-tilt-${phase}`;
            return (
              <Box key={phase} sx={{ px: 1 }}>
                <Typography variant="body2" id={label}>
                  {phase === 'start' ? texts.tiltStart({ degrees: degrees(value) }) : texts.tiltEnd({ degrees: degrees(value) })}
                </Typography>
                <Slider
                  size="small"
                  value={value}
                  min={-MAX_TILT}
                  max={MAX_TILT}
                  step={1}
                  marks={TILT_MARKS}
                  disabled={!editable}
                  valueLabelDisplay="auto"
                  valueLabelFormat={(next) => `${degrees(next)}°`}
                  slotProps={{ input: { 'aria-labelledby': label } }}
                  data-camera-tilt-phase={phase}
                  onChange={(_, next) => onChange(setTilt(current, phase, next as number, tiltDegrees(current, 'start', heights, vehicles)))}
                />
              </Box>
            );
          })}
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }} useFlexGap>
            <Typography variant="caption" color="text.secondary">
              {!current.tilt ? texts.tiltAuto : tiltMoves(current) ? texts.tiltOwnMoves : texts.tiltOwn}
            </Typography>
            {current.tilt && editable ? (
              <Button size="small" startIcon={<RestartAltIcon />} onClick={() => onChange(withoutTilt(current))}>
                {texts.tiltReset}
              </Button>
            ) : null}
          </Stack>
        </Box>
      )}
    </Stack>
  );

  return (
    <Accordion
      disableGutters
      variant="outlined"
      expanded={expanded}
      onChange={(_, next) => setExpanded(next)}
      sx={{ mt: 1.5, '&::before': { display: 'none' } }}
      data-viewpoint-block=""
    >
      <AccordionSummary expandIcon={<ExpandMoreIcon />}>
        <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center' }}>
          <VideocamIcon fontSize="small" color={viewpoint ? 'primary' : 'action'} />
          <Typography variant="subtitle2">{texts.title}</Typography>
          <Chip size="small" color={viewpoint ? 'primary' : 'default'} variant={viewpoint ? 'filled' : 'outlined'} label={viewpointBadge(viewpoint)} />
        </Stack>
      </AccordionSummary>
      <AccordionDetails>
        <Stack spacing={1.5}>
          <Typography variant="body2" color="text.secondary">
            {texts.intro}
          </Typography>
          {locked && !unlocked ? (
            <Alert
              severity="info"
              action={
                <Button color="inherit" size="small" startIcon={<EditIcon />} onClick={() => setConfirm(true)}>
                  {texts.unlock}
                </Button>
              }
            >
              {texts.lockedHint}
            </Alert>
          ) : null}
          {/* Закрытая точка принятого плана не показывает действий правки и карты: подсказка выше объясняет запрет
              и даёт единственный вход — «Изменить точку съёмки». */}
          {!viewpoint ? (
            !editable ? null : locations.length ? (
              <Stack direction="row" spacing={1.5} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center' }}>
                <ActionButton
                  variant="outlined"
                  startIcon={<AddIcon />}
                  onClick={() => {
                    const created = createViewpoint(
                      locations.map((entity) => entity.id),
                      schemes
                    );
                    onChange(created ?? undefined);
                    // Новую точку сразу расставляют на карте.
                    if (created) setFullscreen(true);
                  }}
                >
                  {texts.create}
                </ActionButton>
                {copyButton}
              </Stack>
            ) : (
              <Alert severity="info">
                <LinkedText text={texts.noLocations} />
              </Alert>
            )
          ) : (
            <>
              {editable ? (
                <Stack direction="row" spacing={1.5} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center' }}>
                  <Button variant="outlined" startIcon={<MapIcon />} onClick={() => setFullscreen(true)}>
                    {texts.openMap}
                  </Button>
                  {copyButton}
                  <Button size="small" color="error" startIcon={<ClearIcon />} onClick={() => onChange(undefined)}>
                    {texts.remove}
                  </Button>
                </Stack>
              ) : null}
              <FullscreenEditorDialog
                open={fullscreen}
                title={texts.fullscreenTitle({ shot })}
                dirty={dirty}
                actions={
                  <>
                    {fullscreen && viewpoint && locationScheme ? (
                      <CameraWindowButton
                        title={texts.cameraWindowTitle({ shot, location: nameOf(viewpoint.location) })}
                        scheme={locationScheme}
                        viewpoint={viewpoint}
                        heights={heights}
                        vehicles={vehicles}
                        editable={editable}
                        onFov={(value) => update(withFov(viewpoint, value))}
                      />
                    ) : null}
                    {saveButton}
                  </>
                }
                onClose={() => setFullscreen(false)}
              >
                {fullscreen ? (
                  <Stack spacing={1.5} inert={busy || undefined} aria-busy={busy}>
                    {locationScheme && !mapError ? null : (
                      <>
                        {placeFields(viewpoint)}
                        {cameraFields(viewpoint)}
                      </>
                    )}
                    {mapError ? (
                      <Alert severity="error">{mapError}</Alert>
                    ) : locationScheme ? (
                      <ViewpointPlacement
                        viewpoint={viewpoint}
                        scheme={locationScheme}
                        heroes={placeable}
                        linked={linked}
                        nameOf={nameOf}
                        heights={heights}
                        vehicles={vehicles}
                        editable={editable}
                        height={Math.max(MIN_MAP_HEIGHT, window.innerHeight - 330)}
                        place={placeFields(viewpoint)}
                        cameraFields={cameraFields(viewpoint)}
                        agentFacts={<ViewpointAgentFacts viewpoint={viewpoint} nameOf={nameOf} />}
                        update={update}
                      />
                    ) : schemes ? (
                      <Alert severity="info">
                        <LinkedText text={texts.noScheme} />
                      </Alert>
                    ) : null}
                  </Stack>
                ) : null}
              </FullscreenEditorDialog>
            </>
          )}
        </Stack>
      </AccordionDetails>
      <ConfirmationDialog
        open={confirm}
        title={texts.unlockTitle({ shot })}
        description={texts.unlockText}
        confirmLabel={texts.unlockConfirm}
        confirmIcon={<EditIcon />}
        onClose={() => setConfirm(false)}
        onConfirm={() => {
          setConfirm(false);
          setUnlockKey({ key: resetKey });
        }}
      />
    </Accordion>
  );
}
