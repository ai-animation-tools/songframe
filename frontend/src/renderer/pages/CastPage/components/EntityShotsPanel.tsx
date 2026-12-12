/**
 * Таблица «Сущности по планам» (свёрнутый блок под рекомендациями на «Кастинге»): по строке на сущность — планы в кадре,
 * крупные планы, стороны камеры, все изображения миниатюрами с видом и примечанием, статус образа. Коды планов — ссылки
 * на план в «Сценарии»; миниатюра открывает просмотр изображений сущности со сравнением наложением. Те же факты получает
 * агент рекомендаций; сравнивает изображения человек. Таблица ничего не хранит: Go пересчитывает её при каждом
 * открытии блока и после сохранения кастинга.
 */
import { useCallback, useEffect, useRef, useState, type ReactElement } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import {
  Accordion,
  AccordionDetails,
  AccordionSummary,
  Alert,
  Box,
  Button,
  Chip,
  Link,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography
} from '@mui/material';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import BrokenImageOutlinedIcon from '@mui/icons-material/BrokenImageOutlined';
import AudiotrackIcon from '@mui/icons-material/Audiotrack';
import { castTexts } from '@shared/texts/cast';
import { componentsTexts } from '@shared/texts/components';
import { projectDataTexts } from '@shared/texts/project-data';
import { scenarioTexts } from '@shared/texts/scenario';
import type { EntityShotsImage, EntityShotsRow, EntityShotsView } from '@shared/scenario-workflow';
import type { ReferenceView } from '@shared/types';
import { useApp } from '../../../state';
import { ActionButton } from '../../../components/ActionButton';
import { ImageGallery, type GalleryImage } from '../../../components/ImageGallery';
import { ImageThumbnail } from '../../../components/ImageThumbnail';
import { LinkedText } from '../../../components/LinkedText';
import { SavedLookChip } from '../../../components/SavedLookChip';
import { shotPageRoute } from '../../../components/shotRoutes';

const texts = castTexts.entityShots;

/** Сторона миниатюры изображения, пикселей: виды одной сущности видны рядом, подробности — в просмотре по щелчку. */
const THUMB = 96;
/** Наименьшая ширина столбца изображений: три миниатюры в ряд с запасом на округление, остальные переносятся. */
const IMAGES_MIN = 3 * THUMB + 2 * 8 + 4;

interface EntityShotsPanelProps {
  project: string;
  /** Меняется после сохранения кастинга (новый вид страницы): таблица перечитывается, если блок раскрыт. */
  revision: unknown;
  /** Абсолютные пути изображений по пути внутри source, как у карточек. */
  imagePaths: Record<string, string>;
  /** Подпись типа сущности, как в карточке. */
  kindLabel: (kind: string) => string;
  /** Что мешает уйти на другую страницу (несохранённые правки); при причине переходы к планам и «Исходникам» выключены. */
  leaveDisabledReason: string | null;
  /** Раскрыть и показать карточку сущности на этой странице. */
  onOpenEntity: (entity: string) => void;
  /** Перейти к референсу сущности на «Исходниках». */
  onOpenSources: (entity: string) => void;
}

/** Код плана ссылкой на план в «Сценарии»; при причине (несохранённые правки) — текст с подсказкой. */
function ShotLink({ shot, reason }: { shot: string; reason: string | null }): ReactElement {
  if (reason) {
    return (
      <Tooltip title={reason}>
        <Typography variant="body2" color="text.secondary" tabIndex={0}>
          {shot}
        </Typography>
      </Tooltip>
    );
  }
  return (
    <Link
      component={RouterLink}
      to={shotPageRoute('scenario', shot)}
      variant="body2"
      aria-label={componentsTexts.shot.openPlan({ shot, title: componentsTexts.shot.pages.scenario.title })}
    >
      {shot}
    </Link>
  );
}

function ShotList({ shots, reason }: { shots: string[]; reason: string | null }): ReactElement {
  if (!shots.length)
    return (
      <Typography variant="body2" color="text.secondary">
        {texts.none}
      </Typography>
    );
  return (
    <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'baseline' }}>
      {shots.map((shot) => (
        <ShotLink key={shot} shot={shot} reason={reason} />
      ))}
    </Stack>
  );
}

/** Подпись под миниатюрой — вид из описи; изображение без вида подписано, как чип карточки. */
function viewLabel(image: EntityShotsImage): string {
  return projectDataTexts.referenceViews[image.view as ReferenceView] ?? image.label;
}

/** Миниатюра с видом под ней: щелчок открывает просмотр изображений сущности, примечание — в подсказке. */
function ImageThumb({ image, path, onOpen }: { image: EntityShotsImage; path: string | undefined; onOpen: () => void }): ReactElement {
  return (
    <Box component="figure" sx={{ m: 0, width: THUMB, minWidth: 0 }} aria-label={`${image.label}. ${image.note || texts.noNote}`}>
      {path ? (
        <ImageThumbnail path={path} label={image.label} title={image.note || texts.noNote} width={THUMB} aspectRatio="1 / 1" onOpen={onOpen} />
      ) : (
        <Box sx={{ width: THUMB, height: THUMB, borderRadius: 1.5, bgcolor: 'action.hover', display: 'grid', placeItems: 'center' }}>
          <BrokenImageOutlinedIcon color="disabled" />
        </Box>
      )}
      <Typography component="figcaption" variant="caption" sx={{ display: 'block', overflowWrap: 'anywhere' }}>
        {viewLabel(image)}
      </Typography>
    </Box>
  );
}

interface RowProps {
  row: EntityShotsRow;
  props: EntityShotsPanelProps;
  showLook: boolean;
  /** Открыть просмотр изображений сущности с этого изображения. */
  onOpenImage: (row: EntityShotsRow, index: number) => void;
}

function Row({ row, props, showLook, onOpenImage }: RowProps): ReactElement {
  const name = row.name || row.entity;
  const openSources = (
    <ActionButton
      size="small"
      startIcon={<AudiotrackIcon />}
      aria-label={texts.openSourcesFor({ name })}
      disabled={!!props.leaveDisabledReason}
      disabledReason={props.leaveDisabledReason}
      onClick={() => props.onOpenSources(row.entity)}
    >
      {texts.openSources}
    </ActionButton>
  );
  return (
    <TableRow sx={{ verticalAlign: 'top' }}>
      <TableCell>
        <Button
          size="small"
          sx={{ textTransform: 'none', justifyContent: 'flex-start', textAlign: 'left', p: 0, minWidth: 0 }}
          aria-label={texts.openEntity({ name })}
          onClick={() => props.onOpenEntity(row.entity)}
        >
          {name}
        </Button>
        <Typography variant="caption" color="text.secondary" sx={{ display: 'block' }}>
          {props.kindLabel(row.kind)}
        </Typography>
      </TableCell>
      <TableCell>
        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 0.5 }}>
          {texts.shotCount({ count: row.shots.length })}
        </Typography>
        {row.shots.length ? <ShotList shots={row.shots} reason={props.leaveDisabledReason} /> : null}
      </TableCell>
      <TableCell>
        <ShotList shots={row.closeShots} reason={props.leaveDisabledReason} />
      </TableCell>
      <TableCell>
        {row.cameraSides.length ? (
          <Stack spacing={0.5} sx={{ alignItems: 'flex-start' }}>
            {row.cameraSides.map((item) => (
              <Chip key={item.side} size="small" label={texts.side({ side: scenarioTexts.viewpoint.sides[item.side] ?? item.side, count: item.count })} />
            ))}
          </Stack>
        ) : (
          <Typography variant="body2" color="text.secondary">
            {texts.none}
          </Typography>
        )}
      </TableCell>
      <TableCell>
        <Stack spacing={1} sx={{ alignItems: 'flex-start' }}>
          {row.images.length ? (
            <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
              {row.images.map((image, index) => (
                <ImageThumb key={image.path} image={image} path={props.imagePaths[image.path]} onOpen={() => onOpenImage(row, index)} />
              ))}
            </Stack>
          ) : (
            <Chip size="small" color="warning" label={texts.noImages} />
          )}
          {openSources}
        </Stack>
      </TableCell>
      {showLook ? (
        <TableCell>{row.savedLook ? <SavedLookChip state={{ reference: row.entity, status: row.savedLook, matches: [] }} /> : null}</TableCell>
      ) : null}
    </TableRow>
  );
}

export function EntityShotsPanel(props: EntityShotsPanelProps): ReactElement {
  const { project, revision } = props;
  const { describeError } = useApp();
  const [expanded, setExpanded] = useState(false);
  const [view, setView] = useState<EntityShotsView | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [gallery, setGallery] = useState<{ images: GalleryImage[]; index: number } | null>(null);
  const generation = useRef(0);

  // В просмотр идут изображения сущности, файл которых найден: утраченный показан в таблице заглушкой.
  const openImage = (row: EntityShotsRow, index: number) => {
    const found = row.images.flatMap((image, position) => {
      const imagePath = props.imagePaths[image.path];
      return imagePath ? [{ position, image: { imagePath, label: image.label } }] : [];
    });
    const start = found.findIndex((item) => item.position === index);
    if (start >= 0) setGallery({ images: found.map((item) => item.image), index: start });
  };

  const load = useCallback(() => {
    const current = ++generation.current;
    setError(null);
    window.api.scenarioWorkflow
      .entityShots(project)
      .then((next) => {
        if (generation.current === current) setView(next);
      })
      .catch((reason: unknown) => {
        if (generation.current === current) setError(describeError(reason));
      });
  }, [project, describeError]);

  // Сводка в заголовке видна и у свёрнутого блока, поэтому таблица читается при открытии страницы, после сохранения
  // кастинга и заново при каждом раскрытии: изображения могли измениться на «Исходниках».
  useEffect(() => {
    load();
    return () => {
      // eslint-disable-next-line react-hooks/exhaustive-deps -- счётчик поколений ответов, а не узел DOM: увеличивается его текущее значение.
      generation.current++;
    };
  }, [load, revision]);

  const withoutImages = view?.rows.filter((row) => !row.images.length).length ?? 0;
  const showLook = view?.rows.some((row) => row.savedLook !== null) ?? false;
  return (
    <>
      <Accordion
        expanded={expanded}
        onChange={(_event, open) => {
          setExpanded(open);
          if (open) load();
        }}
        disableGutters
        variant="outlined"
        slotProps={{ transition: { unmountOnExit: true } }}
      >
        <AccordionSummary expandIcon={<ExpandMoreIcon />}>
          <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap', minWidth: 0 }}>
            <Typography variant="subtitle1" component="h2">
              {texts.title}
            </Typography>
            {view ? <Chip size="small" variant="outlined" label={texts.entityCount({ count: view.rows.length })} /> : null}
            {withoutImages ? <Chip size="small" color="warning" label={texts.withoutImages({ count: withoutImages })} /> : null}
          </Stack>
        </AccordionSummary>
        <AccordionDetails>
          <Stack spacing={2} sx={{ width: '100%', minWidth: 0 }}>
            <Typography variant="body2" color="text.secondary">
              {texts.description}
            </Typography>
            {error ? (
              <Alert severity="error">
                <LinkedText text={error} disabledReason={props.leaveDisabledReason} />
              </Alert>
            ) : null}
            {view && !view.hasScenes ? <Alert severity="info">{texts.noScenes}</Alert> : null}
            {view && !view.rows.length ? <Alert severity="info">{texts.empty}</Alert> : null}
            {view?.rows.length ? (
              <TableContainer>
                <Table size="small" aria-label={texts.title} sx={{ '& .MuiTableCell-root': { px: 1.5 } }}>
                  <TableHead>
                    <TableRow>
                      <TableCell sx={{ width: 150 }}>{texts.columns.entity}</TableCell>
                      <TableCell sx={{ width: 160 }}>{texts.columns.shots}</TableCell>
                      <TableCell sx={{ width: 90 }}>{texts.columns.close}</TableCell>
                      <TableCell sx={{ width: 140, whiteSpace: 'nowrap' }}>{texts.columns.sides}</TableCell>
                      <TableCell sx={{ minWidth: IMAGES_MIN }}>{texts.columns.images}</TableCell>
                      {showLook ? <TableCell sx={{ width: 120 }}>{texts.columns.look}</TableCell> : null}
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {view.rows.map((row) => (
                      <Row key={row.entity} row={row} props={props} showLook={showLook} onOpenImage={openImage} />
                    ))}
                  </TableBody>
                </Table>
              </TableContainer>
            ) : null}
          </Stack>
        </AccordionDetails>
      </Accordion>
      {gallery ? <ImageGallery kind={texts.galleryKind} images={gallery.images} initialIndex={gallery.index} compare onClose={() => setGallery(null)} /> : null}
    </>
  );
}
