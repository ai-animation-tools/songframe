/**
 * «Исправить деталь»: окно новой попытки правки готового видео. Сервис меняет в исходном ролике только то, что названо в
 * просьбе, а героев, движение и камеру оставляет. Исходник у результата попытки один — её оригинал; у принятого комплекта
 * пользователь выбирает сам, без значения по умолчанию: участок оригинала или принятый ролик (скорость и удержания в нём
 * уже запечены). Окно показывает исходник плеером, берёт участок (начало и конец в секундах, можно по времени плеера) в
 * пределах режима, просьбу по-русски и необязательные картинки и образы героев: картинки — из кастинга плана («В кадре»), свой
 * файл или кадр принятого плана; герой с действующим сохранённым образом добавляется образом, а не картинкой. Пределы режима
 * и длину исходников сообщает Go (editOptions) — окно их не выдумывает; окончательную проверку делает Go при создании попытки,
 * его отказ остаётся в окне (error). Платной отправки здесь нет: она идёт после видеопромпта и запроса.
 */
import { useEffect, useMemo, useRef, useState, type ReactElement } from 'react';
import { Alert, Box, Button, Chip, FormControl, FormControlLabel, FormLabel, Radio, RadioGroup, Stack, TextField, Typography } from '@mui/material';
import AddPhotoAlternateOutlinedIcon from '@mui/icons-material/AddPhotoAlternateOutlined';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import FaceRetouchingNaturalOutlinedIcon from '@mui/icons-material/FaceRetouchingNaturalOutlined';
import FolderOpenIcon from '@mui/icons-material/FolderOpen';
import AutoFixHighIcon from '@mui/icons-material/AutoFixHigh';
import type { ProductionEditInput, ProductionEditOptions, ProductionEditVideo } from '@shared/production-workflow';
import type { ShotLooksView } from '@shared/saved-looks';
import type { CastView } from '@shared/types';
import { productionTexts } from '@shared/texts/production';
import { useApp } from '../../../state';
import { ActionButton } from '../../../components/ActionButton';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { ImageGallery } from '../../../components/ImageGallery';
import { ImageThumbnail } from '../../../components/ImageThumbnail';
import { LinkedText } from '../../../components/LinkedText';
import { NumberField } from '../../../components/NumberField';
import { VideoPlayer } from '../../../components/VideoPlayer';
import { IMAGE_FILTER } from '../../../file-filters';
import { editSegmentEnd, editSegmentLength, editSegmentProblem, formatEditSeconds, initialEditSegment, type EditSegment } from '../editVideo';
import { ShotFrameButton, type ShotFrameSource } from './ShotFrameDialog';

const texts = productionTexts.editVideo;

/** Картинка правки в списке окна: путь, код сущности кастинга (у её изображения) и подпись. */
interface EditItem {
  path: string;
  entity?: string;
  label: string;
}

const fileName = (path: string): string => path.split(/[\\/]/).pop() ?? path;

export function EditVideoDialog({
  project,
  shot,
  packageDir,
  shotFrames,
  busy,
  error,
  onClose,
  onCreate
}: {
  project: string;
  shot: string;
  /** Попытка с результатом; пустая строка — принятый комплект плана. */
  packageDir: string;
  /** Принятые планы для «Взять кадр»; без них кнопки нет. */
  shotFrames?: ShotFrameSource;
  /** Попытка создаётся: окно ждёт ответа Go. */
  busy: boolean;
  /** Отказ Go последнего создания: окно остаётся открытым для исправления. */
  error: string | null;
  onClose(): void;
  onCreate(input: ProductionEditInput): void;
}): ReactElement {
  const { describeError, notify } = useApp();
  const [options, setOptions] = useState<ProductionEditOptions | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [looksView, setLooksView] = useState<ShotLooksView | null>(null);
  const [looksError, setLooksError] = useState<string | null>(null);
  const [cast, setCast] = useState<CastView | null>(null);
  const [video, setVideo] = useState<ProductionEditVideo | null>(null);
  const [segment, setSegment] = useState<Partial<EditSegment>>({});
  const [startValid, setStartValid] = useState(true);
  const [endValid, setEndValid] = useState(true);
  const [startReset, setStartReset] = useState<object | null>(null);
  const [endReset, setEndReset] = useState<object | null>(null);
  const [request, setRequest] = useState('');
  const [items, setItems] = useState<EditItem[]>([]);
  const [looks, setLooks] = useState<string[]>([]);
  const [gallery, setGallery] = useState<{ images: { imagePath: string; label: string }[]; index: number } | null>(null);
  const player = useRef<HTMLVideoElement | null>(null);
  const kit = packageDir === '';

  useEffect(() => {
    let active = true;
    window.api.productionWorkflow.editOptions(project, shot, packageDir).then(
      (loaded) => {
        if (!active) return;
        setOptions(loaded);
        // У результата попытки исходник один; у комплекта с единственным видео выбирать не из чего.
        if (loaded.sources.length === 1) choose(loaded, loaded.sources[0].video);
      },
      (reason: unknown) => active && setLoadError(describeError(reason))
    );
    // Образы и кастинг только дополняют окно: их сбой не мешает правке без картинок.
    window.api.savedLooks.shot(project, shot, 'edit').then(
      (loaded) => active && setLooksView(loaded),
      (reason: unknown) => active && setLooksError(describeError(reason))
    );
    window.api.cast.view(project).then(
      (loaded) => active && setCast(loaded),
      () => undefined
    );
    return () => {
      active = false;
    };
    // Окно читает сведения один раз при открытии.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [project, shot, packageDir]);

  /** Выбор исходника ставит начальный участок: целиком, принятый с запасом или первые секунды предела. */
  function choose(loaded: ProductionEditOptions, next: ProductionEditVideo): void {
    setVideo(next);
    const source = loaded.sources.find((item) => item.video === next);
    if (source) setSegment(initialEditSegment(source, loaded.maxSeconds));
  }

  const source = options?.sources.find((item) => item.video === video) ?? null;
  const limits = options ? { minSeconds: options.minSeconds, maxSeconds: options.maxSeconds } : null;
  const segmentProblem = !startValid || !endValid ? 'invalid' : source && limits ? editSegmentProblem(segment, source.seconds, limits) : null;
  const max = options?.maxInputs ?? 0;
  const count = items.length + looks.length;
  const full = !!options && count >= max;

  // Герои с образами — из ответа образов; картинки кастинга — по сущностям «В кадре» из Go, чтобы сбой
  // или отсутствие образов не убирали их из окна.
  const heroes = looksView?.supported ? looksView.heroes : [];
  const withLook = (code: string): boolean => heroes.some((hero) => hero.code === code && (hero.status === 'ready' || hero.status === 'stale'));
  const candidates = useMemo(
    () =>
      (options?.heroes ?? [])
        .filter((hero) => !withLook(hero.code))
        .flatMap((hero) => {
          const entity = cast?.cast?.entities.find((item) => item.id === hero.code);
          return (entity?.images ?? []).flatMap((relative, index) => {
            const path = cast?.imagePaths[relative];
            return path ? [{ path, entity: hero.code, label: texts.inputs.castImage({ name: hero.name, index: index + 1 }) }] : [];
          });
        }),
    // withLook зависит только от heroes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [options, heroes, cast]
  );
  const lookHeroes = heroes.filter((hero) => withLook(hero.code));

  const addItem = (item: EditItem): void => setItems((current) => (current.some((existing) => existing.path === item.path) ? current : [...current, item]));
  const pickOwn = async (): Promise<void> => {
    try {
      const files = await window.api.dialog.pickFiles({ title: texts.inputs.pickTitle, multiple: true, filters: IMAGE_FILTER });
      const room = Math.max(0, max - count);
      for (const path of files.slice(0, room)) addItem({ path, label: texts.inputs.ownImage({ name: fileName(path) }) });
    } catch (reason) {
      notify(describeError(reason), 'error');
    }
  };
  const fromPlayer = (): number | undefined => (player.current ? Math.round(player.current.currentTime * 1000) / 1000 : undefined);
  /** Конец по плееру не дальше конца ролика: в самом конце плеер даёт время, которое округляется за ролик. */
  const endFromPlayer = (): number | undefined => {
    const time = player.current?.currentTime;
    return time === undefined ? undefined : source ? editSegmentEnd(time, source.seconds) : fromPlayer();
  };

  const reason = busy
    ? texts.busyReason
    : loadError
      ? loadError
      : !options
        ? texts.loading
        : !video
          ? texts.choice.required
          : segmentProblem
            ? segmentProblem === 'invalid'
              ? texts.segment.invalid
              : texts.segment[segmentProblem]({ min: formatEditSeconds(options.minSeconds), max: formatEditSeconds(options.maxSeconds) })
            : !request.trim()
              ? texts.request.required
              : null;

  const submit = (): void => {
    if (reason || !video || segment.start === undefined || segment.end === undefined) return;
    onCreate({
      project,
      shot,
      ...(kit ? { video } : { packageDir }),
      start: segment.start,
      end: segment.end,
      request: request.trim(),
      images: items.map((item) => ({ path: item.path, ...(item.entity ? { entity: item.entity } : {}) })),
      looks
    });
  };

  const addedImages = items.map((item) => ({ imagePath: item.path, label: item.label }));
  const title = texts.title({ shot });
  return (
    <ConfirmationDialog
      open
      maxWidth="md"
      explicitCancelOnly
      title={title}
      contentLabel={title}
      confirmLabel={texts.start}
      confirmIcon={<AutoFixHighIcon />}
      confirmDisabled={!!reason}
      confirmDisabledReason={reason}
      cancelDisabled={busy}
      onClose={onClose}
      onConfirm={submit}
    >
      <Stack spacing={2} sx={{ pt: 1 }}>
        <Typography variant="body2" color="text.secondary">
          {texts.intro}
        </Typography>
        {loadError ? <Alert severity="error">{texts.loadFailed({ reason: loadError })}</Alert> : null}
        {error ? (
          <Alert severity="error">
            <LinkedText text={error} />
          </Alert>
        ) : null}
        {options && !options.sources.length ? <Alert severity="warning">{texts.noSources}</Alert> : null}
        {options && kit && options.sources.length > 1 ? (
          <FormControl>
            <FormLabel id="edit-video-choice">{texts.choice.heading}</FormLabel>
            <RadioGroup
              aria-labelledby="edit-video-choice"
              value={video ?? ''}
              onChange={(event) => choose(options, event.target.value as ProductionEditVideo)}
            >
              <FormControlLabel
                value="original"
                disabled={busy}
                control={<Radio />}
                label={
                  <Box>
                    <Typography variant="body2">{texts.choice.original}</Typography>
                    <Typography variant="caption" color="text.secondary">
                      {texts.choice.originalHint}
                    </Typography>
                  </Box>
                }
              />
              <FormControlLabel
                value="accepted"
                disabled={busy}
                control={<Radio />}
                label={
                  <Box>
                    <Typography variant="body2">{texts.choice.accepted}</Typography>
                    <Typography variant="caption" color="text.secondary">
                      {texts.choice.acceptedHint}
                    </Typography>
                  </Box>
                }
              />
            </RadioGroup>
          </FormControl>
        ) : null}
        {options && !kit && source ? <Typography variant="body2">{texts.attemptSource}</Typography> : null}

        {source && limits ? (
          <Stack key={source.video} spacing={1} component="section" aria-label={texts.source.heading}>
            <Typography variant="subtitle2">{texts.source.heading}</Typography>
            <Box sx={{ maxWidth: 640 }}>
              <VideoPlayer
                key={source.video}
                path={source.path}
                videoRef={player}
                label={texts.source.player({ shot })}
                actions={
                  <>
                    <Button
                      size="small"
                      title={texts.segment.setStartHint}
                      disabled={busy}
                      onClick={() => {
                        setSegment((current) => ({ ...current, start: fromPlayer() }));
                        // Подстановка из плеера заменяет ошибочную строку начала, даже если время совпало.
                        setStartReset({});
                      }}
                    >
                      {texts.segment.setStart}
                    </Button>
                    <Button
                      size="small"
                      title={texts.segment.setEndHint}
                      disabled={busy}
                      onClick={() => {
                        setSegment((current) => ({ ...current, end: endFromPlayer() }));
                        setEndReset({});
                      }}
                    >
                      {texts.segment.setEnd}
                    </Button>
                  </>
                }
              />
            </Box>
            <Typography variant="caption" color="text.secondary">
              {texts.source.length({ seconds: formatEditSeconds(source.seconds) })}
            </Typography>
            <Typography variant="subtitle2">{texts.segment.heading}</Typography>
            <Stack direction="row" spacing={1.5} useFlexGap sx={{ flexWrap: 'wrap' }}>
              <NumberField
                label={texts.segment.start}
                value={segment.start}
                min={0}
                max={source.seconds}
                step={0.1}
                disabled={busy}
                onChange={(value) => setSegment((current) => ({ ...current, start: value }))}
                onValidityChange={setStartValid}
                resetKey={startReset}
                sx={{ width: 160 }}
                optional
              />
              <NumberField
                label={texts.segment.end}
                value={segment.end}
                min={0}
                max={source.seconds}
                step={0.1}
                disabled={busy}
                onChange={(value) => setSegment((current) => ({ ...current, end: value }))}
                onValidityChange={setEndValid}
                resetKey={endReset}
                sx={{ width: 160 }}
                optional
              />
            </Stack>
            {segmentProblem ? (
              <Alert severity="warning">
                {segmentProblem === 'invalid'
                  ? texts.segment.invalid
                  : texts.segment[segmentProblem]({ min: formatEditSeconds(limits.minSeconds), max: formatEditSeconds(limits.maxSeconds) })}
              </Alert>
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
        ) : null}

        <TextField
          label={texts.request.label}
          helperText={texts.request.hint}
          multiline
          minRows={3}
          maxRows={8}
          required
          disabled={busy || !options}
          value={request}
          onChange={(event) => setRequest(event.target.value)}
        />

        {options ? (
          <Stack spacing={1.5} component="section" aria-label={texts.inputs.heading}>
            <Typography variant="subtitle2">{texts.inputs.heading}</Typography>
            <Typography variant="body2" color="text.secondary">
              {texts.inputs.hint}
            </Typography>
            <Chip
              size="small"
              sx={{ alignSelf: 'flex-start' }}
              color={full ? 'warning' : 'default'}
              label={texts.inputs.counter({ count, max })}
              title={full ? texts.inputs.limit({ max }) : undefined}
            />
            {looksError ? <Alert severity="warning">{texts.inputs.looksFailed({ reason: looksError })}</Alert> : null}
            {!looksView && !looksError ? (
              <Typography variant="body2" color="text.secondary" role="status">
                {texts.inputs.looksLoading}
              </Typography>
            ) : null}
            {looksView?.error ? <Alert severity="warning">{texts.inputs.looksFailed({ reason: looksView.error })}</Alert> : null}

            {lookHeroes.length ? (
              <Box sx={{ display: 'flex', gap: 1, flexWrap: 'wrap' }}>
                {lookHeroes.map((hero) => {
                  const added = looks.includes(hero.code);
                  return (
                    <ActionButton
                      key={hero.code}
                      size="small"
                      variant="outlined"
                      color={hero.status === 'stale' ? 'warning' : 'primary'}
                      startIcon={added ? <CheckCircleOutlineIcon /> : <FaceRetouchingNaturalOutlinedIcon />}
                      title={texts.inputs.addLookHint({ name: hero.name })}
                      disabled={busy || added || full}
                      disabledReason={busy ? texts.busyReason : added ? texts.inputs.added : texts.inputs.limit({ max })}
                      onClick={() => setLooks((current) => [...current, hero.code])}
                    >
                      {`${texts.inputs.addLook}: ${hero.name}`}
                    </ActionButton>
                  );
                })}
              </Box>
            ) : null}

            {candidates.length ? (
              <Stack spacing={0.5}>
                <Typography variant="caption" color="text.secondary">
                  {texts.inputs.cast}
                </Typography>
                <Box sx={{ display: 'flex', gap: 1.5, flexWrap: 'wrap' }}>
                  {candidates.map((candidate, index) => {
                    const added = items.some((item) => item.path === candidate.path);
                    return (
                      <Box key={candidate.path} sx={{ width: 150, minWidth: 0 }}>
                        <ImageThumbnail
                          path={candidate.path}
                          label={candidate.label}
                          title={candidate.path}
                          fit="cover"
                          highlight={added ? 'success' : undefined}
                          onOpen={() => setGallery({ images: candidates.map((item) => ({ imagePath: item.path, label: item.label })), index })}
                        />
                        <Typography variant="caption" display="block" sx={{ overflowWrap: 'anywhere' }}>
                          {candidate.label}
                        </Typography>
                        <ActionButton
                          size="small"
                          startIcon={added ? <CheckCircleOutlineIcon /> : <AddPhotoAlternateOutlinedIcon />}
                          title={texts.inputs.addHint({ name: candidate.label })}
                          disabled={busy || added || full}
                          disabledReason={busy ? texts.busyReason : added ? texts.inputs.added : texts.inputs.limit({ max })}
                          onClick={() => addItem(candidate)}
                        >
                          {added ? texts.inputs.added : texts.inputs.add}
                        </ActionButton>
                      </Box>
                    );
                  })}
                </Box>
              </Stack>
            ) : looksView?.supported && !looksView.error && !lookHeroes.length ? (
              <Typography variant="body2" color="text.secondary">
                {texts.inputs.castNone}
              </Typography>
            ) : null}

            <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'flex-start' }}>
              <ActionButton
                size="small"
                startIcon={<FolderOpenIcon />}
                title={texts.inputs.ownHint}
                disabled={busy || full}
                disabledReason={busy ? texts.busyReason : texts.inputs.limit({ max })}
                onClick={() => void pickOwn()}
              >
                {texts.inputs.own}
              </ActionButton>
              {shotFrames ? (
                <ShotFrameButton
                  frame=""
                  purpose="edit"
                  source={shotFrames}
                  disabled={busy || full}
                  disabledReason={busy ? texts.busyReason : texts.inputs.limit({ max })}
                  onPicked={async (path) => {
                    addItem({ path, label: texts.inputs.frameImage });
                    return true;
                  }}
                />
              ) : null}
            </Stack>

            {items.length || looks.length ? (
              <Stack spacing={1} role="list" aria-label={texts.inputs.added}>
                {looks.map((code) => {
                  const hero = heroes.find((item) => item.code === code);
                  const name = hero?.name ?? code;
                  return (
                    <Stack key={`look:${code}`} role="listitem" direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                      <Chip
                        size="small"
                        color="primary"
                        variant="outlined"
                        icon={<FaceRetouchingNaturalOutlinedIcon />}
                        label={`${texts.inputs.look} · ${name}`}
                      />
                      <ActionButton
                        size="small"
                        startIcon={<DeleteOutlineIcon />}
                        title={texts.inputs.removeHint({ name })}
                        disabled={busy}
                        disabledReason={texts.busyReason}
                        onClick={() => setLooks((current) => current.filter((item) => item !== code))}
                      >
                        {texts.inputs.remove}
                      </ActionButton>
                    </Stack>
                  );
                })}
                {items.map((item, index) => (
                  <Stack key={item.path} role="listitem" direction="row" spacing={1.5} sx={{ alignItems: 'center' }}>
                    <Box sx={{ width: 96, flexShrink: 0 }}>
                      <ImageThumbnail
                        path={item.path}
                        label={item.label}
                        title={item.path}
                        fit="cover"
                        onOpen={() => setGallery({ images: addedImages, index })}
                      />
                    </Box>
                    <Typography variant="body2" sx={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
                      {`${texts.inputs.picture} · ${item.label}`}
                    </Typography>
                    <ActionButton
                      size="small"
                      startIcon={<DeleteOutlineIcon />}
                      title={texts.inputs.removeHint({ name: item.label })}
                      disabled={busy}
                      disabledReason={texts.busyReason}
                      onClick={() => setItems((current) => current.filter((existing) => existing.path !== item.path))}
                    >
                      {texts.inputs.remove}
                    </ActionButton>
                  </Stack>
                ))}
              </Stack>
            ) : (
              <Typography variant="body2" color="text.secondary">
                {texts.inputs.empty}
              </Typography>
            )}
          </Stack>
        ) : null}
      </Stack>
      {gallery ? <ImageGallery kind={texts.inputs.picture} images={gallery.images} initialIndex={gallery.index} onClose={() => setGallery(null)} /> : null}
    </ConfirmationDialog>
  );
}
