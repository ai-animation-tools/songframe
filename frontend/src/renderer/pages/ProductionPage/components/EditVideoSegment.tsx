/** Просмотр исходника и границы участка для правки видео и съёмки по видео-эталону. */
import { useRef, useState, type ReactElement } from 'react';
import { Alert, Box, Button, Stack, Typography } from '@mui/material';
import type { ProductionEditSource } from '@shared/production-workflow';
import { productionTexts } from '@shared/texts/production';
import { NumberField } from '../../../components/NumberField';
import { VideoPlayer } from '../../../components/VideoPlayer';
import { editSegmentEnd, editSegmentLength, editSegmentProblemText, formatEditSeconds } from '../editVideo';
import type { EditSegment, EditSegmentLimits, EditSegmentProblem } from '../editVideo';

const texts = productionTexts.editVideo;

export function EditVideoSegment({
  source,
  sourceTitle,
  playerLabel,
  sourceDetails,
  previewError,
  segmentTitle,
  windowSeconds,
  segment,
  limits,
  problem,
  busy,
  onChange,
  onStartValidity,
  onEndValidity
}: {
  source: ProductionEditSource;
  sourceTitle: string;
  playerLabel: string;
  sourceDetails?: string;
  previewError?: string;
  segmentTitle?: string;
  windowSeconds?: number;
  segment: Partial<EditSegment>;
  limits: EditSegmentLimits;
  problem: EditSegmentProblem | null;
  busy: boolean;
  onChange(edge: keyof EditSegment, value: number | undefined): void;
  onStartValidity(valid: boolean): void;
  onEndValidity?(valid: boolean): void;
}): ReactElement {
  const player = useRef<HTMLVideoElement | null>(null);
  const [startReset, setStartReset] = useState<object | null>(null);
  const [endReset, setEndReset] = useState<object | null>(null);
  const [unplayable, setUnplayable] = useState(false);

  return (
    <Stack spacing={1} component="section" aria-label={sourceTitle}>
      <Typography variant="subtitle2">{sourceTitle}</Typography>
      <Box sx={{ maxWidth: 640 }}>
        <VideoPlayer
          path={source.path}
          videoRef={player}
          label={playerLabel}
          onError={previewError ? () => setUnplayable(true) : undefined}
          actions={
            <>
              <Button
                size="small"
                title={texts.segment.setStartHint}
                disabled={busy || unplayable}
                onClick={() => {
                  const time = player.current?.currentTime;
                  onChange('start', time === undefined ? undefined : Math.round(time * 1000) / 1000);
                  // Подстановка из плеера заменяет ошибочную строку, даже если время совпало.
                  setStartReset({});
                }}
              >
                {texts.segment.setStart}
              </Button>
              {windowSeconds === undefined && (
                <Button
                  size="small"
                  title={texts.segment.setEndHint}
                  disabled={busy || unplayable}
                  onClick={() => {
                    const time = player.current?.currentTime;
                    onChange('end', time === undefined ? undefined : editSegmentEnd(time, source.seconds));
                    setEndReset({});
                  }}
                >
                  {texts.segment.setEnd}
                </Button>
              )}
            </>
          }
        />
      </Box>
      {previewError && unplayable ? <Alert severity="warning">{previewError}</Alert> : null}
      <Typography variant="caption" color="text.secondary">
        {sourceDetails ?? texts.source.length({ seconds: formatEditSeconds(source.seconds) })}
      </Typography>
      <Typography variant="subtitle2">{segmentTitle ?? texts.segment.heading}</Typography>
      <Stack direction="row" spacing={1.5} useFlexGap sx={{ flexWrap: 'wrap' }}>
        <NumberField
          label={texts.segment.start}
          value={segment.start}
          min={0}
          max={source.seconds}
          step={0.1}
          disabled={busy}
          onChange={(value) => onChange('start', value)}
          onValidityChange={onStartValidity}
          resetKey={startReset}
          sx={{ width: 160 }}
          optional
        />
        <NumberField
          label={texts.segment.end}
          value={windowSeconds !== undefined && segment.end !== undefined ? Number(segment.end.toFixed(3)) : segment.end}
          min={0}
          max={source.seconds}
          step={0.1}
          disabled={busy || windowSeconds !== undefined}
          onChange={(value) => onChange('end', value)}
          onValidityChange={onEndValidity}
          resetKey={endReset}
          sx={{ width: 160 }}
          optional
        />
      </Stack>
      {problem ? (
        <Alert severity={windowSeconds === undefined ? 'warning' : 'error'}>{editSegmentProblemText(problem, limits, windowSeconds)}</Alert>
      ) : windowSeconds !== undefined ? (
        <Typography variant="body2" color="text.secondary">
          {productionTexts.videoGuide.window(formatEditSeconds(windowSeconds))}
        </Typography>
      ) : (
        <Typography variant="body2" color="text.secondary">
          {texts.segment.summary({
            seconds: formatEditSeconds(editSegmentLength({ start: segment.start ?? 0, end: segment.end ?? 0 })),
            min: formatEditSeconds(limits.minSeconds),
            max: formatEditSeconds(limits.maxSeconds)
          })}
        </Typography>
      )}
    </Stack>
  );
}
