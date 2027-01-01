/**
 * Просмотр принятого плана независимо от рабочих попыток: вместо пути шагов — один блок «Принятый комплект». Приёмка удаляет пакет
 * попытки, и шаги пути считались бы по пустоте («опор 0»), поэтому показывается то, что сохранено в комплекте
 * assets/shots/Mxx: принятое видео, как оно получено (сервис или ручная генерация с источником и примечанием),
 * исходное видео правки своего видео (плеер), опоры в порядке входов генерации с ролью по позиции (как роли по умолчанию у своего видео), видеопромпт
 * (с переводом — оба варианта переключателем, «Скопировать» копирует показанный) и срез речи. Сведения читает Go
 * (production.acceptedKit) при показе и смене версии принятого видео; новая попытка возвращает обычный путь шагов. У своего видео опоры и промпт есть, только если их указали при загрузке; тогда они
 * показываются так же, как у генерации, а пустой промпт не показывается. «Открыть папку» показывает папку комплекта
 * в файловом менеджере ОС. «Изменить участок» у плеера «Принятый участок» открывает окно приёмки с прежним участком: тот же оригинал
 * комплекта принимается заново с другими границами, скоростью и удержаниями; «Эффекты» рядом открывает страницу «Эффекты» с этим
 * планом. «Взять текущий кадр» рядом с «На весь экран»
 * плеера «Принятый участок» сохраняет кадр, на котором стоит этот плеер, в PNG полного размера вне клипа
 * (production.takeFrame): кадр берётся из видео без эффектов; после сохранения — путь и «Открыть папку» с кадрами клипа.
 */
import { useCallback, useEffect, useState, type ReactElement } from 'react';
import { Alert, Box, Button, Chip, Paper, Stack, Typography } from '@mui/material';
import AutoFixHighIcon from '@mui/icons-material/AutoFixHigh';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import ContentCutIcon from '@mui/icons-material/ContentCut';
import PhotoCameraIcon from '@mui/icons-material/PhotoCamera';
import FolderOpenIcon from '@mui/icons-material/FolderOpen';
import { useInRouterContext } from 'react-router-dom';
import { commonTexts } from '@shared/texts/common';
import { productionTexts } from '@shared/texts/production';
import { mediaProviderInfo } from '@shared/media-providers';
import type { AcceptedFrame, AcceptedKit, PromptVariant, ShotProduction } from '@shared/types';
import { useApp } from '../../../state';
import { ActionButton } from '../../../components/ActionButton';
import { AudioPlayer } from '../../../components/AudioPlayer';
import { ImageGallery } from '../../../components/ImageGallery';
import { ImageThumbnail } from '../../../components/ImageThumbnail';
import { DraftSource } from './DraftSource';
import { VideoPlayer } from '../../../components/VideoPlayer';
import { ShotPageButton } from '../../../components/ShotPageButton';
import { AcceptedAsset } from './AcceptedAsset';
import { ManualGenerationInfo } from './ManualGeneration';
import { PromptVariantsText, promptVariantText } from './PromptVariantsText';
import { SpeechSlice } from './ProductionSpeechPanel';
import { defaultRole } from '../ownVideoGeneration';

const texts = productionTexts.acceptedKit;

/** Строка источника: ручная генерация со своими сведениями, иначе сервис провайдера и номер генерации. */
function KitSource({ kit }: { kit: AcceptedKit }): ReactElement {
  if (kit.manualGeneration) return <ManualGenerationInfo record={kit.manualGeneration} />;
  const provider = mediaProviderInfo(kit.provider, 'video')?.title ?? kit.provider;
  return <Typography variant="body2">{provider ? texts.provider({ provider, id: kit.generationId }) : texts.noSource}</Typography>;
}

export function AcceptedKitPanel({
  project,
  shot,
  busy = false,
  busyReason,
  onRecut,
  onEditVideo,
  editReason = null
}: {
  project: string;
  shot: ShotProduction;
  /** У плана идёт операция: участок менять нельзя. */
  busy?: boolean;
  busyReason?: string;
  onRecut?(): void;
  /** «Исправить деталь» принятого комплекта; без обработчика (у плана нет режима правки) кнопки нет. */
  onEditVideo?(): void;
  /** Почему правка сейчас недоступна (причина Go или ожидание вида плана); null — доступна. */
  editReason?: string | null;
}): ReactElement | null {
  const { notify, describeError } = useApp();
  // Вне маршрутизатора (изолированная история панели) переходить некуда: кнопки «Эффекты» нет.
  const routed = useInRouterContext();
  const [kit, setKit] = useState<AcceptedKit | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [active, setActive] = useState<number | null>(null);
  // Показанный вариант видеопромпта: сначала отправленный в генерацию.
  const [shownPrompt, setShownPrompt] = useState<{ shot: string; variant: PromptVariant } | null>(null);
  // Узел относится к конкретным байтам: при смене версии прежнее currentTime больше не годится.
  const playerKey = `${project}\0${shot.id}\0${shot.asset?.video ?? ''}\0${shot.asset?.version ?? ''}`;
  const [storedPlayer, setPlayer] = useState<{ key: string; node: HTMLVideoElement | null } | null>(null);
  const player = storedPlayer?.key === playerKey ? storedPlayer.node : null;
  const acceptPlayer = useCallback((node: HTMLVideoElement | null) => setPlayer({ key: playerKey, node }), [playerKey]);
  // Сохранённый кадр относится к своему плану: при смене плана сообщение не переносится.
  const [taken, setTaken] = useState<{ shot: string; frame: AcceptedFrame; seconds: number } | null>(null);
  const [taking, setTaking] = useState(false);

  useEffect(() => {
    let active = true;
    setKit(null);
    setError(null);
    window.api.production
      .acceptedKit(project, shot.id)
      .then((next) => {
        if (active) setKit(next);
      })
      .catch((reason: unknown) => {
        if (active) setError(texts.loadFailed({ reason: describeError(reason) }));
      });
    return () => {
      active = false;
    };
  }, [project, shot.id, shot.asset?.version, describeError]);

  if (!shot.asset) return null;
  const kitDir = shot.asset.dir;
  const copy = async (text: string): Promise<void> => {
    try {
      await navigator.clipboard.writeText(text);
      notify(commonTexts.copied, 'success');
    } catch (reason) {
      notify(describeError(reason), 'error');
    }
  };
  const speech = kit?.speech ?? null;
  const variants = kit?.promptVariants;
  const promptShown: PromptVariant = shownPrompt?.shot === shot.id ? shownPrompt.variant : (variants?.selected ?? 'original');
  const visiblePrompt = kit?.prompt ? promptVariantText(kit.prompt, variants, promptShown) : '';
  // Роль опоры — как записана в комплекте (у своего видео её выбирал пользователь); без записи она следует
  // из позиции: одна опора — первый кадр, у нескольких последняя — последний.
  const images = kit?.images ?? [];
  const gallery = images.map((image, index) => ({
    imagePath: image.path,
    version: kit?.version,
    label:
      kit?.editSource && !kit.ownVideo
        ? texts.editImage({ index: index + 1, role: image.role })
        : texts.image({ index: index + 1, role: image.role ?? productionTexts.inputRoles[defaultRole(index, images.length)] })
  }));
  const openFolder = (dir: string): void => {
    window.api.shell.openPath(dir).catch((reason: unknown) => notify(describeError(reason), 'error'));
  };
  const edit = shot.asset.edit;
  const takeFrame = async (): Promise<void> => {
    if (busy || taking || !edit || !player) return;
    // Показанный кадр — тот, в чьём интервале стоит плеер; малый запас против погрешности currentTime.
    const frame = Math.min(edit.frames - 1, Math.max(0, Math.floor(player.currentTime * edit.fps + 1e-3)));
    setTaking(true);
    try {
      const result = await window.api.production.takeFrame(project, shot.id, frame);
      setTaken({ shot: shot.id, frame: result, seconds: frame / edit.fps });
    } catch (reason) {
      notify(describeError(reason), 'error');
    } finally {
      setTaking(false);
    }
  };
  const shownFrame = taken?.shot === shot.id ? taken : null;

  // «Изменить участок» относится к принятому участку и стоит у его плеера рядом с «Взять текущий кадр»; за ним —
  // переход на «Эффекты» с этим планом: эффекты ложатся на принятый участок.
  const recutButton = onRecut ? (
    <ActionButton
      size="small"
      startIcon={<ContentCutIcon />}
      title={texts.recutHint}
      disabled={busy || !shot.asset.edit?.sourceInterval || !shot.asset.original}
      disabledReason={busy ? (busyReason ?? null) : texts.recutUnavailable}
      onClick={onRecut}
    >
      {texts.recut}
    </ActionButton>
  ) : null;

  // Правке нужен оригинал генерации или своего видео: у комплекта без него исправлять нечего.
  const editButton =
    onEditVideo && shot.asset.original ? (
      <ActionButton
        size="small"
        startIcon={<AutoFixHighIcon />}
        title={productionTexts.editVideo.openHint}
        disabled={busy || !!editReason}
        disabledReason={busy ? (busyReason ?? null) : editReason}
        onClick={onEditVideo}
      >
        {productionTexts.editVideo.open}
      </ActionButton>
    ) : null;

  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Stack spacing={2}>
        <Typography variant="subtitle1" fontWeight={600}>
          {texts.heading}
        </Typography>
        <AcceptedAsset
          asset={shot.asset}
          title={null}
          // Происхождение оригинала известно и до загрузки комплекта: его несёт вид плана.
          ownVideo={kit ? kit.ownVideo === true : !!shot.asset.ownVideo}
          onAcceptedVideo={acceptPlayer}
          acceptedActions={
            <>
              <ActionButton
                size="small"
                startIcon={<PhotoCameraIcon />}
                title={texts.takeFrameHint}
                disabled={busy || !edit || !shot.asset.video || !player || taking}
                disabledReason={busy ? (busyReason ?? null) : taking ? texts.takeFrameBusy : texts.takeFrameNoVideo}
                onClick={() => void takeFrame()}
              >
                {texts.takeFrame}
              </ActionButton>
              {recutButton}
              {editButton}
              {routed ? <ShotPageButton page="effects" shot={shot.id} /> : null}
            </>
          }
        />
        {/* Без принятого видео нет плеера: «Изменить участок» остаётся способом собрать его заново из оригинала. */}
        {shot.asset.video || !(recutButton || editButton) ? null : (
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
            {recutButton}
            {editButton}
          </Stack>
        )}
        {shownFrame ? (
          <Alert
            severity="success"
            onClose={() => setTaken(null)}
            action={
              <Button
                color="inherit"
                size="small"
                startIcon={<FolderOpenIcon />}
                title={texts.frameFolderHint}
                onClick={() => openFolder(shownFrame.frame.folder)}
              >
                {texts.openFolder}
              </Button>
            }
          >
            {texts.frameTaken({ frame: shownFrame.frame.frame, seconds: shownFrame.seconds.toFixed(2).replace('.', ','), path: shownFrame.frame.path })}
          </Alert>
        ) : null}
        {error ? <Alert severity="error">{error}</Alert> : null}
        {kit ? (
          <>
            <Stack spacing={0.5}>
              <Typography variant="subtitle2">{texts.source}</Typography>
              {/* Своё видео показывает опоры и промпт, как обычная генерация, только если их указали при загрузке. */}
              {kit.ownVideo ? (
                <Typography variant="body2">{kit.images.length || kit.prompt || kit.editSource ? texts.ownVideoGenerated : texts.ownVideo}</Typography>
              ) : null}
              <KitSource kit={kit} />
            </Stack>
            {kit.finalSource ? <DraftSource source={kit.finalSource} path={kit.draftPath} /> : null}
            {kit.editSource ? (
              <Stack spacing={1}>
                {/* У своего видео исходное видео правки — скачанная генерация: бейдж, как у видео комплекта выше. */}
                {kit.ownVideo ? (
                  <Chip size="small" color="info" label={productionTexts.productionShotCard.originalVideo} sx={{ alignSelf: 'flex-start' }} />
                ) : (
                  <Typography variant="subtitle2">{texts.editSource}</Typography>
                )}
                {/* Видео, которое правили в сервисе: компактный плеер (≤640 px) с подписью роли. */}
                <Box sx={{ maxWidth: 640 }}>
                  <VideoPlayer path={kit.editSource.path} label={kit.editSource.role ?? texts.editSource} />
                </Box>
                <Typography variant="caption" color="text.secondary">
                  {kit.ownVideo ? texts.ownEditSourceHint : texts.editSourceHint}
                </Typography>
              </Stack>
            ) : null}
            {kit.images.length ? (
              <Stack spacing={1}>
                <Typography variant="subtitle2">
                  {kit.finalSource ? productionTexts.videoDraft.inputs : kit.editSource && !kit.ownVideo ? texts.editImages : texts.images}
                </Typography>
                {/* Как опоры в пакете попытки: миниатюра открывает общий просмотр изображений. */}
                <Box sx={{ display: 'flex', gap: 1.5, flexWrap: 'wrap' }}>
                  {gallery.map((image, index) => (
                    <Box key={`${index}:${image.imagePath}`} sx={{ width: 220, minWidth: 0 }}>
                      <ImageThumbnail
                        path={image.imagePath}
                        label={image.label}
                        title={image.imagePath}
                        fit="cover"
                        version={kit?.version}
                        onOpen={() => setActive(index)}
                      />
                      <Typography variant="caption" display="block" sx={{ mt: 0.5 }}>
                        {image.label}
                      </Typography>
                    </Box>
                  ))}
                </Box>
              </Stack>
            ) : null}
            {kit.prompt ? (
              <PromptVariantsText
                text={kit.prompt}
                variants={variants}
                title={() => (kit.finalSource ? productionTexts.videoDraft.prompt : texts.prompt)}
                status={variants ? productionTexts.promptVariants.sent({ translation: variants.selected === 'translation' }) : undefined}
                shown={promptShown}
                onShownChange={(variant) => setShownPrompt({ shot: shot.id, variant })}
                maxHeight={220}
              >
                <Button size="small" startIcon={<ContentCopyIcon />} title={texts.copyHint} onClick={() => void copy(visiblePrompt)} sx={{ mt: -1 }}>
                  {texts.copy}
                </Button>
              </PromptVariantsText>
            ) : null}
            {speech ? (
              <Stack spacing={1}>
                <Typography variant="subtitle2">{texts.speech}</Typography>
                {/* Тот же блок среза, что в шагах «Речь» и «Запрос»; без рецепта границ нет — только плеер. */}
                {speech.start !== null && speech.end !== null ? (
                  <SpeechSlice speech={{ path: speech.path, recipe: '', start: speech.start, end: speech.end, lines: [] }} />
                ) : (
                  <Box sx={{ maxWidth: 520 }}>
                    <AudioPlayer src={window.api.shell.fileUrl(speech.path)} />
                  </Box>
                )}
              </Stack>
            ) : null}
          </>
        ) : null}
        {/* Действие блока — после содержимого: папка комплекта с видео, оригиналом, опорами и промптом. */}
        <Box>
          <Button size="small" startIcon={<FolderOpenIcon />} title={texts.openFolderHint} onClick={() => openFolder(kitDir)}>
            {texts.openFolder}
          </Button>
        </Box>
      </Stack>
      {active !== null && gallery.length ? (
        <ImageGallery kind={productionTexts.packageKeyframes.galleryKind} images={gallery} initialIndex={active} compare onClose={() => setActive(null)} />
      ) : null}
    </Paper>
  );
}
