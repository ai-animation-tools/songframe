/** Локальная приёмка повторяет контракт страницы: запуск задания ещё не меняет принятый комплект. */
import { useEffect, useRef, useState } from 'react';
import { Alert, Paper, Stack, Typography } from '@mui/material';
import type { Api } from '@shared/api';
import type { AcceptOptions, CleanupAttempt, CutPreview, CutPreviewLine, JobInfo, PackageView } from '@shared/types';
import { DEFAULT_FPS } from '@shared/video';
import { ActionButton } from '../components/ActionButton';
import { AcceptResultDialog } from '../pages/ProductionPage/components/AcceptResultDialog';
import { acceptShownResult, acceptTargetFor, defaultAcceptOptions, withResultMedia, type AcceptTarget } from '../pages/ProductionPage/decisions';
import type { ResultMedia } from '@shared/types';
import { DELIVERY_PROJECT, DELIVERY_RESULT_TOKEN, deliveryJob, deliveryPackage, assertDeliveryAcceptOptions } from './deliveryStories';
import { createStoryApi, STORY_VIDEO_PATH } from './storybook';

export interface AcceptResultStoryProps {
  hasAsset?: boolean;
  windowFrames?: number;
  missingToken?: boolean;
  speechMissing?: boolean;
  changedAfterOpen?: boolean;
  failFirst?: boolean;
  delay?: number;
  /** Настоящие параметры оригинала (production.resultMedia): своё видео другого кадра и частоты. */
  media?: ResultMedia;
  /** Строки песни окна в предпросмотре участка; пустой список — строк нет. */
  previewLines?: CutPreviewLine[];
  /** Причина без строк песни в предпросмотре. */
  lyricProblem?: string;
  /** Оплаченные попытки плана, которые приёмка удалит (production.acceptCleanup). */
  cleanup?: CleanupAttempt[];
}

/** Строки песни окна по умолчанию: вторая начинается в окне и кончается после него. */
const PREVIEW_LINES: CutPreviewLine[] = [
  { text: 'Фонари зажглись над водой', start: 0.4, end: 2.6 },
  { text: 'И лодка ушла к маяку', start: 3.1, end: 5.8 }
];

export function AcceptResultStory({
  hasAsset = false,
  windowFrames = 150,
  missingToken = false,
  speechMissing = false,
  changedAfterOpen = false,
  failFirst = false,
  delay = 850,
  media,
  previewLines = PREVIEW_LINES,
  lyricProblem,
  cleanup
}: AcceptResultStoryProps) {
  const makePackage = (): PackageView => {
    const pkg = deliveryPackage();
    return {
      ...pkg,
      ...(media?.sheetStart && { request: { ...pkg.request!, sheet: { path: '/mock/story-frame-a.png', notes: '' } } }),
      resultToken: missingToken ? undefined : DELIVERY_RESULT_TOKEN,
      timing: { ...pkg.timing!, frames: windowFrames, window_seconds: windowFrames / DEFAULT_FPS }
    };
  };
  const [pkg, setPackage] = useState(makePackage);
  const [target, setTarget] = useState<AcceptTarget | null>(null);
  const [options, setOptions] = useState<AcceptOptions>({ mode: 'full' });
  const [job, setJob] = useState<JobInfo | null>(null);
  const [starting, setStarting] = useState(false);
  const [accepted, setAccepted] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [calls, setCalls] = useState(0);
  const [submitted, setSubmitted] = useState<AcceptOptions | null>(null);
  const [previews, setPreviews] = useState<AcceptOptions[]>([]);
  const backend = useRef({ token: pkg.resultToken, running: false, failed: false, changed: false, epoch: 0 });
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [session] = useState(() => {
    // Проверки снимка и согласия принадлежат mock production.accept, как и в Go.
    const accept: Api['production']['accept'] = async (project, shot, dir, incoming) => {
      setCalls((count) => count + 1);
      if (project !== DELIVERY_PROJECT || shot !== pkg.shot || dir !== pkg.dir) throw new Error('Пакет не относится к показанному плану.');
      if (!incoming.expectedResultToken || incoming.expectedResultToken !== backend.current.token)
        throw new Error('Результат изменился. Обновите пакет и просмотрите его перед приёмкой.');
      if (JSON.stringify(incoming.expectedCleanup) !== JSON.stringify(cleanup)) throw new Error('Список удаляемых попыток изменился.');
      if (hasAsset && !incoming.replaceExisting) throw new Error('У плана уже есть принятый комплект. Подтвердите замену.');
      if (speechMissing) throw new Error('Речевой план: сначала подготовьте WAV речи.');
      if (backend.current.running) throw new Error('Приёмка этого пакета уже выполняется.');
      assertDeliveryAcceptOptions(incoming);
      backend.current.running = true;
      setSubmitted({ ...incoming });
      return deliveryJob('accept');
    };
    // Предпросмотр проверяет участок как Go и отдаёт ролик витрины ровно в окно плана.
    const cutPreview: Api['production']['cutPreview'] = async (project, dir, incoming) => {
      if (project !== DELIVERY_PROJECT || dir !== pkg.dir) throw new Error('Пакет не относится к показанному плану.');
      assertDeliveryAcceptOptions(incoming);
      setPreviews((list) => [...list, { ...incoming }]);
      // Сборка не мгновенная: история успевает увидеть полосу и секунды сборки.
      await new Promise((resolve) => setTimeout(resolve, 600));
      return { path: STORY_VIDEO_PATH, frames: windowFrames, audio: true, lines: previewLines, lyricProblem: lyricProblem ?? null } satisfies CutPreview;
    };
    return createStoryApi({ production: { accept, cutPreview } });
  });
  useEffect(
    () => () => {
      if (timer.current !== null) clearTimeout(timer.current);
      backend.current.epoch++;
      session.dispose();
    },
    [session]
  );

  const open = (): void => {
    if (backend.current.running || accepted) return;
    const next = { ...withResultMedia(acceptTargetFor(pkg, hasAsset, DEFAULT_FPS, speechMissing), media ?? null), cleanup };
    setOptions(defaultAcceptOptions(next));
    setTarget(next);
    setNotice(null);
    if (changedAfterOpen && !backend.current.changed) {
      backend.current.changed = true;
      backend.current.token = 'e'.repeat(64);
    }
  };
  const confirm = async (): Promise<void> => {
    if (!target || starting || backend.current.running) return;
    const shown = target;
    const epoch = backend.current.epoch;
    setStarting(true);
    setNotice(null);
    try {
      const started = await acceptShownResult(session.api, DELIVERY_PROJECT, shown, options);
      if (epoch !== backend.current.epoch) return;
      setJob(started);
      // Комплект публикуется только по done; failed оставляет прежний комплект и оригинал попытки.
      timer.current = setTimeout(() => {
        timer.current = null;
        backend.current.running = false;
        const fail = failFirst && !backend.current.failed;
        backend.current.failed = true;
        setJob({ ...started, status: fail ? 'failed' : 'done', finishedAt: '2026-10-30T09:00:01.000Z', code: fail ? 1 : 0 });
        if (fail) setNotice('Приёмка завершилась с ошибкой. Прежний комплект и оригинал попытки сохранены; повторите приёмку.');
        else {
          setAccepted(true);
          setTarget(null);
        }
      }, delay);
    } catch (error) {
      if (epoch === backend.current.epoch) setNotice(error instanceof Error ? error.message : String(error));
    } finally {
      if (epoch === backend.current.epoch) setStarting(false);
    }
  };
  const reset = (): void => {
    if (timer.current !== null) clearTimeout(timer.current);
    timer.current = null;
    backend.current = {
      token: missingToken ? undefined : DELIVERY_RESULT_TOKEN,
      running: false,
      failed: false,
      changed: false,
      epoch: backend.current.epoch + 1
    };
    setPackage(makePackage());
    setTarget(null);
    setOptions({ mode: 'full' });
    setJob(null);
    setStarting(false);
    setAccepted(false);
    setNotice(null);
    setCalls(0);
    setSubmitted(null);
    setPreviews([]);
  };
  return (
    <Stack spacing={2}>
      <Paper variant="outlined" sx={{ p: 2 }}>
        <Stack spacing={1}>
          <Typography variant="h6">Приёмка результата M02</Typography>
          <Typography>Оригинал попытки: 8 секунд, 240 кадров. Окно плана: {windowFrames / DEFAULT_FPS} с.</Typography>
          <Typography>
            {accepted ? 'Принятый комплект: новый результат.' : hasAsset ? 'Принятый комплект: прежний результат.' : 'Принятого комплекта пока нет.'}
          </Typography>
          <Typography>Оригинал попытки сохранён.</Typography>
          {accepted && hasAsset ? <Typography>Прежний комплект сохранён в assets/replaced/M02.</Typography> : null}
          {job ? <Alert severity={job.status === 'failed' ? 'error' : job.status === 'done' ? 'success' : 'info'}>Задание приёмки: {job.status}.</Alert> : null}
          {notice && !target ? <Alert severity="error">{notice}</Alert> : null}
          <Stack direction="row" spacing={1} sx={{ flexWrap: 'wrap', gap: 1 }}>
            <ActionButton
              variant="contained"
              disabled={job?.status === 'running' || accepted}
              disabledReason={accepted ? 'Показанный результат уже принят.' : 'Дождитесь завершения приёмки.'}
              onClick={open}
            >
              Открыть приёмку
            </ActionButton>
            {changedAfterOpen ? (
              <ActionButton
                disabled={job?.status === 'running' || accepted}
                onClick={() => {
                  setPackage((current) => ({ ...current, resultToken: backend.current.token }));
                  setNotice('Обновлённый результат просмотрен: можно открыть приёмку заново.');
                }}
              >
                Обновить пакет и просмотреть результат
              </ActionButton>
            ) : null}
            <ActionButton onClick={reset}>Сбросить модель</ActionButton>
          </Stack>
          <Typography variant="caption">Вызовы production.accept: {calls}.</Typography>
          <Typography variant="caption">Вызовы production.cutPreview: {previews.length}.</Typography>
          {previews.length ? (
            <Typography variant="caption" sx={{ overflowWrap: 'anywhere' }}>
              Параметры предпросмотра: {JSON.stringify(previews[previews.length - 1])}
            </Typography>
          ) : null}
          {submitted ? (
            <Typography variant="caption" sx={{ overflowWrap: 'anywhere' }}>
              Переданные параметры: {JSON.stringify(submitted)}
            </Typography>
          ) : null}
        </Stack>
      </Paper>
      <AcceptResultDialog
        target={target}
        options={options}
        busy={starting || job?.status === 'running'}
        error={notice}
        onOptions={setOptions}
        onClose={() => setTarget(null)}
        onPreview={(options) => session.api.production.cutPreview(DELIVERY_PROJECT, target!.dir, options)}
        onConfirm={() => {
          void confirm();
        }}
      />
    </Stack>
  );
}
