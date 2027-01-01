/** Внешний видео-эталон и одно фото для новой попытки плана; отправка остаётся отдельным решением. */
import { useEffect, useId, useState, type ReactElement } from 'react';
import { Alert, Box, FormControl, FormControlLabel, FormLabel, Radio, RadioGroup, Stack, TextField, Typography } from '@mui/material';
import AddPhotoAlternateOutlinedIcon from '@mui/icons-material/AddPhotoAlternateOutlined';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import FolderOpenIcon from '@mui/icons-material/FolderOpen';
import VideoFileOutlinedIcon from '@mui/icons-material/VideoFileOutlined';
import type { ProductionEditInput, ProductionExternalEditOptions, ProductionMotionDirection, ProductionShootingOption } from '@shared/production-workflow';
import { productionTexts } from '@shared/texts/production';
import type { CastView } from '@shared/types';
import { ActionButton } from '../../../components/ActionButton';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { ImageGallery, type GalleryImage } from '../../../components/ImageGallery';
import { ImageThumbnail } from '../../../components/ImageThumbnail';
import { LinkedText } from '../../../components/LinkedText';
import { IMAGE_FILTER, VIDEO_GUIDE_FILTER } from '../../../file-filters';
import { useApp } from '../../../state';
import {
  editCastImages,
  editSegmentLength,
  editSegmentProblem,
  editSegmentProblemText,
  formatEditSeconds,
  initialEditSegment,
  type EditItem,
  type EditSegment
} from '../editVideo';
import { EditVideoSegment } from './EditVideoSegment';
import { ShootingModelChoice, shootingModelProblem } from './ShootingModelChoice';

const texts = productionTexts.videoGuide;
type GuideMode = 'replace' | 'motion';

export interface VideoGuideSetup {
  options: ProductionShootingOption[];
  mode?: GuideMode;
  model?: string;
}

const fileName = (path: string): string => path.split(/[\\/]/).pop() ?? path;

function guideLimits(options: ProductionExternalEditOptions, mode: GuideMode, direction: ProductionMotionDirection) {
  const limits = options[mode];
  const maxSeconds =
    mode === 'motion' && direction === 'image_direction' ? (options.motion?.imageDirectionMaxSeconds ?? limits?.maxSeconds) : limits?.maxSeconds;
  return limits && maxSeconds !== undefined ? { ...limits, maxSeconds } : null;
}

function sourceFrameRate(rate: string): string {
  const [frames, seconds = '1'] = rate.split('/');
  return formatEditSeconds(Number(frames) / Number(seconds));
}

export function VideoGuideDialog({
  project,
  shot,
  setup,
  busy,
  error,
  onClose,
  onCreate
}: {
  project: string;
  shot: string;
  setup?: VideoGuideSetup;
  busy: boolean;
  error: string | null;
  onClose(): void;
  onCreate(input: ProductionEditInput): void;
}): ReactElement {
  const id = useId();
  const { describeError } = useApp();
  const [mode, setMode] = useState<GuideMode | null>(setup?.mode ?? null);
  const [direction, setDirection] = useState<ProductionMotionDirection>('motion_direction');
  const [model, setModel] = useState(setup?.model ?? '');
  const [options, setOptions] = useState<ProductionExternalEditOptions | null>(null);
  const [loading, setLoading] = useState(false);
  const [videoError, setVideoError] = useState<string | null>(null);
  const [imageError, setImageError] = useState<string | null>(null);
  const [cast, setCast] = useState<CastView | null>(null);
  const [castError, setCastError] = useState(false);
  const [segment, setSegment] = useState<Partial<EditSegment>>({});
  const [startValid, setStartValid] = useState(true);
  const [endValid, setEndValid] = useState(true);
  const [image, setImage] = useState<EditItem | null>(null);
  const [gallery, setGallery] = useState<{ images: GalleryImage[]; index: number } | null>(null);
  const [request, setRequest] = useState('');

  useEffect(() => {
    let active = true;
    window.api.cast.view(project).then(
      (loaded) => active && setCast(loaded),
      () => active && setCastError(true)
    );
    return () => {
      active = false;
    };
  }, [project]);

  const source = options?.source;
  const limits = options && mode ? guideLimits(options, mode, direction) : null;
  const problem = source && limits ? (!startValid || !endValid ? 'invalid' : editSegmentProblem(segment, source.seconds, limits)) : null;
  const segmentReason = options && mode ? (limits?.unavailableReason ?? (!limits ? texts.modeUnavailable : null)) : null;
  const shootingOptions = setup?.options ?? [];
  const modelProblem = mode ? shootingModelProblem(shootingOptions, mode, model) : null;
  const candidates = editCastImages(options?.heroes ?? [], cast);
  const shortWindow =
    !!options &&
    !problem &&
    segment.start !== undefined &&
    segment.end !== undefined &&
    editSegmentLength({ start: segment.start, end: segment.end }) < options.windowSeconds - 0.0005;
  const setInitialSegment = (loaded: ProductionExternalEditOptions, nextMode: GuideMode): void => {
    const nextLimits = guideLimits(loaded, nextMode, direction);
    setSegment(nextLimits ? initialEditSegment(loaded.source, nextLimits.maxSeconds) : {});
    setStartValid(true);
    setEndValid(true);
  };
  const pickVideo = async (): Promise<void> => {
    if (!mode) return;
    setLoading(true);
    setVideoError(null);
    try {
      const [path] = await window.api.dialog.pickFiles({ title: texts.videoTitle, multiple: false, filters: VIDEO_GUIDE_FILTER });
      if (!path) return;
      setOptions(null);
      const loaded = await window.api.productionWorkflow.externalEditOptions(project, shot, path);
      setInitialSegment(loaded, mode);
      setOptions(loaded);
    } catch (reason) {
      setVideoError(describeError(reason));
    } finally {
      setLoading(false);
    }
  };
  const pickImage = async (): Promise<void> => {
    setImageError(null);
    try {
      const [path] = await window.api.dialog.pickFiles({ title: texts.image, multiple: false, filters: IMAGE_FILTER });
      if (path) setImage({ path, label: productionTexts.editVideo.inputs.ownImage({ name: fileName(path) }) });
    } catch (reason) {
      setImageError(describeError(reason));
    }
  };
  const reason = busy
    ? productionTexts.editVideo.busyReason
    : !mode
      ? texts.modeRequired
      : loading
        ? texts.videoLoading
        : !source
          ? texts.videoRequired
          : (segmentReason ??
            modelProblem ??
            (problem && limits ? editSegmentProblemText(problem, limits) : null) ??
            (!image ? texts.imageRequired : !request.trim() ? texts.instructionRequired : null));

  return (
    <ConfirmationDialog
      open
      maxWidth="md"
      explicitCancelOnly
      title={texts.title({ shot })}
      contentLabel={texts.title({ shot })}
      confirmLabel={texts.next}
      confirmIcon={<VideoFileOutlinedIcon />}
      confirmDisabled={!!reason}
      confirmDisabledReason={reason}
      cancelDisabled={busy}
      onClose={onClose}
      onConfirm={() => {
        if (reason || !source || !image || segment.start === undefined || segment.end === undefined) return;
        onCreate({
          project,
          shot,
          externalPath: source.path,
          ...(mode === 'motion' ? { motionDirection: direction } : {}),
          ...(model ? { shootingModel: model } : {}),
          start: segment.start,
          end: segment.end,
          request: request.trim(),
          images: [{ path: image.path, ...(image.entity ? { entity: image.entity } : {}) }],
          looks: []
        });
      }}
    >
      <Stack spacing={2} sx={{ pt: 1 }}>
        {error ? (
          <Alert severity="error">
            <LinkedText text={error} />
          </Alert>
        ) : null}
        <FormControl component="fieldset" disabled={busy || loading}>
          <FormLabel component="legend" id={`${id}-mode`}>
            {texts.heading}
          </FormLabel>
          <RadioGroup
            aria-labelledby={`${id}-mode`}
            value={mode ?? ''}
            onChange={(event) => {
              const next = event.target.value as GuideMode;
              if (options && segment.end === undefined) setInitialSegment(options, next);
              setModel('');
              setMode(next);
            }}
          >
            {(['replace', 'motion'] as const).map((value) => (
              <FormControlLabel
                key={value}
                value={value}
                control={<Radio size="small" />}
                label={
                  <span>
                    <Typography component="span" variant="body2">
                      {texts[value]}
                    </Typography>
                    <Typography component="span" display="block" variant="caption" color="text.secondary">
                      {value === 'replace' ? texts.replaceHint : texts.motionHint}
                    </Typography>
                  </span>
                }
              />
            ))}
          </RadioGroup>
        </FormControl>
        {mode ? <ShootingModelChoice options={shootingOptions} method={mode} value={model} disabled={busy || loading} onChange={setModel} /> : null}
        {mode === 'motion' ? (
          <FormControl component="fieldset" disabled={busy || loading}>
            <FormLabel component="legend" id={`${id}-direction`}>
              {texts.direction}
            </FormLabel>
            <RadioGroup
              row
              aria-labelledby={`${id}-direction`}
              value={direction}
              onChange={(event) => setDirection(event.target.value as ProductionMotionDirection)}
            >
              <FormControlLabel value="motion_direction" control={<Radio size="small" />} label={texts.motionDirection} />
              <FormControlLabel value="image_direction" control={<Radio size="small" />} label={texts.imageDirection} />
            </RadioGroup>
          </FormControl>
        ) : null}
        {mode ? (
          <Stack spacing={1} sx={{ alignItems: 'flex-start' }}>
            <ActionButton
              startIcon={<FolderOpenIcon />}
              disabled={busy || loading}
              disabledReason={loading ? texts.videoLoading : productionTexts.editVideo.busyReason}
              onClick={() => void pickVideo()}
            >
              {source ? texts.replaceVideo : texts.pickVideo}
            </ActionButton>
            {loading ? (
              <Typography role="status" variant="body2">
                {texts.videoLoading}
              </Typography>
            ) : null}
            {videoError ? <Alert severity="error">{texts.videoError({ reason: videoError })}</Alert> : null}
            {source ? (
              <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
                {texts.videoFilename({ name: fileName(source.path) })}
              </Typography>
            ) : null}
            {segmentReason ? <Alert severity="warning">{segmentReason}</Alert> : null}
          </Stack>
        ) : null}
        {source && limits ? (
          <EditVideoSegment
            key={source.path}
            source={source}
            sourceTitle={texts.videoHeading}
            playerLabel={texts.videoTitle}
            sourceDetails={texts.metadata({ seconds: formatEditSeconds(source.seconds), fps: sourceFrameRate(source.frameRate) })}
            previewError={texts.videoPreviewError}
            segmentTitle={texts.segment}
            segment={segment}
            limits={limits}
            problem={problem}
            busy={busy || loading}
            onChange={(edge, value) => setSegment((current) => ({ ...current, [edge]: value }))}
            onStartValidity={setStartValid}
            onEndValidity={setEndValid}
          />
        ) : null}
        {source && limits && !segmentReason && shortWindow && options ? (
          <Alert severity="warning">{texts.shortWindow({ window: formatEditSeconds(options.windowSeconds) })}</Alert>
        ) : null}
        {options ? (
          <Stack component="section" aria-label={texts.image} spacing={1.5} sx={{ alignItems: 'flex-start' }}>
            <Typography variant="subtitle2">{texts.image}</Typography>
            <Typography variant="body2" color="text.secondary">
              {texts.imageRequired}
            </Typography>
            <ActionButton startIcon={<FolderOpenIcon />} disabled={busy} disabledReason={productionTexts.editVideo.busyReason} onClick={() => void pickImage()}>
              {texts.pickImage}
            </ActionButton>
            {imageError ? (
              <Alert severity="error">
                <LinkedText text={imageError} />
              </Alert>
            ) : null}
            {image && !image.entity ? (
              <Box sx={{ width: 160 }}>
                <ImageThumbnail
                  path={image.path}
                  label={image.label}
                  highlight="success"
                  onOpen={() => setGallery({ images: [{ imagePath: image.path, label: image.label }], index: 0 })}
                />
                <Typography variant="caption" sx={{ overflowWrap: 'anywhere' }}>
                  {image.label}
                </Typography>
              </Box>
            ) : null}
            {castError ? <Alert severity="warning">{texts.castError}</Alert> : null}
            {cast && !candidates.length ? (
              <Typography variant="caption" color="text.secondary">
                {texts.castNone}
              </Typography>
            ) : null}
            {candidates.length ? (
              <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1.5 }}>
                {candidates.map((candidate, index) => {
                  const selected = candidate.path === image?.path && candidate.entity === image.entity;
                  return (
                    <Box key={`${candidate.entity}:${candidate.path}`} sx={{ width: 150 }}>
                      <ImageThumbnail
                        path={candidate.path}
                        label={candidate.label}
                        highlight={selected ? 'success' : undefined}
                        onOpen={() => setGallery({ images: candidates.map((item) => ({ imagePath: item.path, label: item.label })), index })}
                      />
                      <Typography variant="caption" display="block" sx={{ overflowWrap: 'anywhere' }}>
                        {candidate.label}
                      </Typography>
                      <ActionButton
                        size="small"
                        startIcon={selected ? <CheckCircleOutlineIcon /> : <AddPhotoAlternateOutlinedIcon />}
                        title={texts.useImageHint({ name: candidate.label })}
                        disabled={busy || selected}
                        disabledReason={busy ? productionTexts.editVideo.busyReason : texts.imageSelected}
                        onClick={() => setImage(candidate)}
                      >
                        {selected ? texts.imageSelected : texts.useImage}
                      </ActionButton>
                    </Box>
                  );
                })}
              </Box>
            ) : null}
          </Stack>
        ) : null}
        {options && mode ? (
          <>
            <TextField
              label={texts.instruction}
              helperText={mode === 'replace' ? texts.replaceInstruction : texts.motionInstruction}
              multiline
              minRows={2}
              maxRows={8}
              required
              disabled={busy}
              value={request}
              onChange={(event) => setRequest(event.target.value)}
            />
            <Typography variant="body2" color="text.secondary">
              {texts.nextHint}
            </Typography>
          </>
        ) : null}
      </Stack>
      {gallery ? <ImageGallery kind={texts.image} images={gallery.images} initialIndex={gallery.index} onClose={() => setGallery(null)} /> : null}
    </ConfirmationDialog>
  );
}
