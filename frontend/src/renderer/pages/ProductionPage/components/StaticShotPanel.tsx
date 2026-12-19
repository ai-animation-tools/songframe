/**
 * Шаг «Сборка» плана из опор: опоры-состояния с кадрами смены и растворением всего кадра, параметры
 * сборки (наезд, отъезд, панорама по опоре шире кадра), предпросмотр и его приёмка. Опора в превью
 * показана целиком, чтобы у широкой панорамы было видно, по чему поедет кадр; щелчок открывает опоры в
 * общей галерее. Видео собирает Go (internal/staticshot) заданием; панель только показывает снимок
 * и черновик значений. Принять можно лишь свежий предпросмотр, замена принятого видео — через
 * отдельное подтверждение.
 */
import { CleanupWarning } from './CleanupWarning';
import { useState, type ReactElement } from 'react';
import { Accordion, AccordionDetails, AccordionSummary, Alert, Box, Chip, CircularProgress, Divider, Stack, TextField, Typography } from '@mui/material';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import SaveIcon from '@mui/icons-material/Save';
import RestartAltIcon from '@mui/icons-material/RestartAlt';
import MovieCreationIcon from '@mui/icons-material/MovieCreation';
import RefreshIcon from '@mui/icons-material/Refresh';
import CheckIcon from '@mui/icons-material/Check';
import { commonTexts } from '@shared/texts/common';
import { productionTexts } from '@shared/texts/production';
import { ActionButton } from '../../../components/ActionButton';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { ImageGallery } from '../../../components/ImageGallery';
import { ImageThumbnail } from '../../../components/ImageThumbnail';
import { JobStatus } from '../../../components/JobStatus';
import { LinkedText } from '../../../components/LinkedText';
import { dissolveFrames, useStaticShot } from '../useStaticShot';
import { VideoPlayer } from '../../../components/VideoPlayer';

const texts = productionTexts.staticShot;
const seconds = productionTexts.productionSpeechPanel.seconds;

/** Подсказка поля растворения: сколько кадров займёт смена всего кадра или что растворения нет. */
function dissolveHint(text: string, fps: number): string {
  const frames = dissolveFrames(text, fps);
  if (frames === null) return ' ';
  return frames > 0 ? texts.dissolveOn({ frames }) : texts.dissolveOff;
}

export function StaticShotPanel({
  project,
  packageDir,
  hasAsset,
  onApplied
}: {
  project: string;
  packageDir: string;
  /** У плана уже есть принятое видео: приёмка заменяет его после подтверждения. */
  hasAsset: boolean;
  onApplied(): Promise<void>;
}): ReactElement {
  const form = useStaticShot(project, packageDir, hasAsset, onApplied);
  const { view, draft, reasons } = form;
  // Опора, открытая крупно в общей галерее; null — галерея закрыта.
  const [opened, setOpened] = useState<number | null>(null);
  if (!view)
    return form.error ? (
      <Stack spacing={1} sx={{ alignItems: 'flex-start' }}>
        <Alert severity="error">
          <LinkedText text={form.error} />
        </Alert>
        <ActionButton startIcon={<RefreshIcon />} onClick={() => void form.retry()}>
          {texts.retry}
        </ActionButton>
      </Stack>
    ) : (
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
        <CircularProgress size={18} aria-hidden />
        <Typography>{texts.loading}</Typography>
      </Stack>
    );
  const stateLabel = (index: number): string => `${view.states[index].frame}: ${index === 0 ? texts.base : texts.state({ index: index + 1 })}`;
  const images = view.states.flatMap((state, index) => (state.path ? [{ imagePath: state.path, label: stateLabel(index) }] : []));
  return (
    <Stack spacing={2} sx={{ minWidth: 0, '& .MuiFormHelperText-root.Mui-disabled': { color: 'text.secondary' } }} data-testid="static-shot-panel">
      <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center' }}>
        <Typography variant="subtitle1">{texts.heading}</Typography>
        {form.dirty ? <Chip size="small" color="warning" label={texts.dirty} /> : null}
      </Stack>
      <Typography variant="body2" color="text.secondary">
        {texts.explanation}
      </Typography>
      <Typography variant="body2">{texts.planLength({ frames: view.frames, seconds: seconds(view.frames / view.fps) })}</Typography>
      {view.problem ? (
        <Alert severity="warning">
          <LinkedText text={view.problem} />
        </Alert>
      ) : null}
      <Typography variant="subtitle2">{texts.states}</Typography>
      <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))', gap: 1.5 }}>
        {view.states.map((state, index) => {
          const value = draft.from[index] ?? '';
          const frame = Number(value);
          return (
            <Stack key={state.frame} spacing={1} sx={{ minWidth: 0 }}>
              {state.path ? (
                // Опора целиком: у широкой панорамы видно, по чему поедет кадр; щелчок открывает её крупно.
                <ImageThumbnail path={state.path} label={stateLabel(index)} onOpen={() => setOpened(index)} />
              ) : null}
              <Typography variant="body2">
                {state.frame} · {index === 0 ? texts.base : texts.state({ index: index + 1 })}
              </Typography>
              <TextField
                size="small"
                type="number"
                label={texts.fromFrame}
                value={value}
                // Кадр базовой опоры не выключен, а закреплён: подсказка «Видна с начала плана» читается как обычная.
                disabled={form.busy}
                helperText={index === 0 ? texts.baseHint : Number.isInteger(frame) ? texts.fromHint({ seconds: seconds(frame / view.fps) }) : ' '}
                slotProps={{ htmlInput: { min: index === 0 ? 0 : 1, max: view.frames - 1, step: 1, readOnly: index === 0 } }}
                onChange={(event) => form.change({ ...draft, from: draft.from.map((item, position) => (position === index ? event.target.value : item)) })}
              />
              {index === 0 ? null : (
                <TextField
                  size="small"
                  type="number"
                  label={texts.dissolve}
                  value={draft.dissolve[index] ?? ''}
                  disabled={form.busy}
                  helperText={dissolveHint(draft.dissolve[index] ?? '', view.fps)}
                  slotProps={{ htmlInput: { min: 0, step: 0.1 } }}
                  onChange={(event) =>
                    form.change({ ...draft, dissolve: draft.dissolve.map((item, position) => (position === index ? event.target.value : item)) })
                  }
                />
              )}
            </Stack>
          );
        })}
      </Box>
      <Accordion variant="outlined" disableGutters>
        <AccordionSummary expandIcon={<ExpandMoreIcon />}>
          <Typography variant="subtitle2">{texts.params}</Typography>
        </AccordionSummary>
        <AccordionDetails>
          <Stack spacing={1.5}>
            <Typography variant="body2" color="text.secondary">
              {texts.paramsHint}
            </Typography>
            <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(260px, 1fr))', gap: 1.5 }}>
              {view.specs.map((spec) => (
                <TextField
                  key={spec.name}
                  size="small"
                  type="number"
                  label={spec.title}
                  value={draft.params[spec.name] ?? ''}
                  disabled={form.busy}
                  helperText={`${spec.hint} ${texts.range({ min: spec.min, max: spec.max })}`}
                  slotProps={{ htmlInput: { min: spec.min, max: spec.max, step: spec.step } }}
                  onChange={(event) => form.change({ ...draft, params: { ...draft.params, [spec.name]: event.target.value } })}
                />
              ))}
            </Box>
          </Stack>
        </AccordionDetails>
      </Accordion>
      <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
        <ActionButton startIcon={<SaveIcon />} disabled={!!reasons.save} disabledReason={reasons.save ?? undefined} onClick={() => void form.save()}>
          {commonTexts.save}
        </ActionButton>
        <ActionButton
          startIcon={<RestartAltIcon />}
          disabled={form.busy || !form.dirty}
          disabledReason={form.busy ? texts.busy : texts.noChanges}
          onClick={form.reset}
        >
          {commonTexts.resetChanges}
        </ActionButton>
        <ActionButton
          variant={view.preview?.fresh && !form.dirty ? 'outlined' : 'contained'}
          startIcon={<MovieCreationIcon />}
          disabled={!!reasons.build}
          disabledReason={reasons.build ?? undefined}
          onClick={() => void form.build()}
        >
          {view.preview ? texts.rebuild : texts.build}
        </ActionButton>
      </Stack>
      {form.error ? (
        <Alert severity="error">
          <LinkedText text={form.error} />
        </Alert>
      ) : null}
      <JobStatus job={form.job ?? undefined} />
      {view.preview ? (
        <>
          <Divider />
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center' }}>
            <Typography variant="subtitle2">{texts.preview}</Typography>
            {view.preview.fresh && !form.dirty ? (
              <Chip size="small" color="success" label={texts.fresh} />
            ) : (
              <Chip size="small" color="warning" label={texts.stale} />
            )}
          </Stack>
          <VideoPlayer path={view.preview.path} version={view.preview.version} label={texts.previewVideo} />
          <Box>
            <ActionButton
              variant="contained"
              startIcon={<CheckIcon />}
              title={texts.acceptHint}
              disabled={!!reasons.accept}
              disabledReason={reasons.accept ?? undefined}
              onClick={form.requestAccept}
            >
              {texts.accept}
            </ActionButton>
          </Box>
        </>
      ) : null}
      {opened !== null && images.length ? (
        <ImageGallery
          kind={texts.galleryKind}
          images={images}
          initialIndex={Math.max(
            0,
            images.findIndex((image) => image.label === stateLabel(opened))
          )}
          onClose={() => setOpened(null)}
        />
      ) : null}
      <ConfirmationDialog
        open={form.cleanup !== null}
        title={hasAsset ? texts.replaceTitle : texts.confirmAcceptance({ shot: view.shot })}
        description={hasAsset ? texts.replaceDescription({ shot: view.shot }) : undefined}
        confirmLabel={hasAsset ? texts.replace : texts.accept}
        confirmIcon={<CheckIcon />}
        confirmColor="error"
        confirmDisabled={!!reasons.accept}
        confirmDisabledReason={reasons.accept ?? undefined}
        cancelDisabled={form.busy}
        cancelDisabledReason={texts.busy}
        closeDisabled={form.busy}
        onClose={form.closeConfirmation}
        onConfirm={() => void form.confirmAccept()}
      >
        {form.cleanup?.length ? <CleanupWarning attempts={form.cleanup} /> : null}
      </ConfirmationDialog>
    </Stack>
  );
}
