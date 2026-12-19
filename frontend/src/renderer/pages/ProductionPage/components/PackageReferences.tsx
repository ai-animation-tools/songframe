import { productionTexts } from '@shared/texts/production';
/**
 * Референсы попытки «По референсам»: картинки, по которым сервис построит видео, вместо опор Codex. Агент
 * предложил их в описании (кадр принятого предшественника и изображения героев и места); пользователь утверждает
 * их все разом, убирает лишние или заменяет своим файлом либо кадром принятого плана («Взять кадр»). Замена
 * сразу утверждена. «Сгенерировать» открывает общее окно генерации изображения с этой картинкой на входе (у места — текст
 * «то же место без людей»): так кадр принятого плана с лишними героями становится чистой картинкой места. Состояние и
 * файлы принадлежат Go, компонент только показывает карточки и вызывает обработчики.
 */
import { useState, type ReactElement } from 'react';
import CheckCircleIcon from '@mui/icons-material/CheckCircle';
import AutoAwesomeIcon from '@mui/icons-material/AutoAwesome';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import FolderOpenIcon from '@mui/icons-material/FolderOpen';
import HourglassEmptyIcon from '@mui/icons-material/HourglassEmpty';
import { Box, Chip, Stack, Typography } from '@mui/material';
import type { PackageReference, PackageView } from '@shared/types';
import { useApp } from '../../../state';
import { ActionButton } from '../../../components/ActionButton';
import { ImageGallery } from '../../../components/ImageGallery';
import { ImageGenerateDialog } from '../../../components/ImageGenerateDialog';
import { referenceImagePrompt } from '@shared/reference-image-generation';
import { ImageThumbnail } from '../../../components/ImageThumbnail';
import { BUSY_REASON } from '../constants';
import { ShotFrameButton, type ShotFrameSource } from './ShotFrameDialog';

const texts = productionTexts.packageReferences;

/** Название референса: start — «Начало», place — «Место» (у изображения сущности — «Место: имя»), entity — имя сущности
 * кастинга (нет в кастинге — её код). */
export function referenceName(reference: Pick<PackageReference, 'id' | 'role' | 'entity'>, entityNames: Record<string, string>): string {
  if (reference.role === 'start') return texts.start;
  const name = (reference.entity ? entityNames[reference.entity] : undefined) ?? reference.entity;
  if (reference.role === 'place') return name ? texts.placeOf({ name }) : texts.place;
  return name ?? reference.id;
}

/** Картинка задаёт место плана: кадр «Начало» или картинка места. Запросу нужна хотя бы одна такая. */
function isPlace(reference: PackageReference): boolean {
  return reference.role === 'start' || reference.role === 'place';
}

export function PackageReferences({
  shot,
  project,
  pkg,
  entityNames,
  busy,
  busyReason = BUSY_REASON,
  editReason,
  shotFrames,
  onApprove,
  onRemove,
  onReplace
}: {
  /** Папка проекта: окно генерации изображения работает в ней. */
  project: string;
  shot: string;
  pkg: PackageView;
  /** Имена сущностей кастинга по их кодам; без имени показывается код. */
  entityNames: Record<string, string>;
  busy: boolean;
  busyReason?: string;
  /** Почему референсы сейчас не меняются (reasons.references или ожидание вида); null — можно менять. */
  editReason: string | null;
  /** Принятые планы для «Взять кадр»; без них кнопки нет. */
  shotFrames?: ShotFrameSource;
  onApprove(): void;
  onRemove(id: string): void;
  /** Файл path вместо референса id; false — замена не удалась. */
  onReplace(id: string, path: string): Promise<boolean>;
}): ReactElement | null {
  const { notify, describeError } = useApp();
  const [activeIndex, setActiveIndex] = useState<number | null>(null);
  const [generating, setGenerating] = useState<PackageReference | null>(null);
  const references = pkg.references ?? [];
  if (!references.length) return null;
  const approved = references.filter((reference) => reference.approved).length;
  const places = references.filter(isPlace).length;
  const reason = busy ? busyReason : editReason;
  const images = references
    .filter((reference) => reference.imagePath)
    .map((reference) => ({
      imagePath: reference.imagePath!,
      version: reference.version,
      label: texts.title({ id: reference.id, name: referenceName(reference, entityNames) })
    }));
  const choose = async (id: string): Promise<void> => {
    try {
      const files = await window.api.dialog.pickFiles({
        title: texts.pickTitle({ id }),
        multiple: false,
        filters: [{ name: productionTexts.frameActions.images, extensions: ['png', 'jpg', 'jpeg', 'webp'] }]
      });
      if (files[0]) await onReplace(id, files[0]);
    } catch (error) {
      notify(describeError(error), 'error');
    }
  };
  return (
    <Box>
      <Typography variant="subtitle2">{texts.heading({ approved, references: references.length })}</Typography>
      <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 1 }}>
        {texts.hint}
      </Typography>
      <Box sx={{ display: 'flex', gap: 1.5, flexWrap: 'wrap' }}>
        {references.map((reference) => {
          const index = images.findIndex((image) => image.imagePath === reference.imagePath);
          const title = texts.title({ id: reference.id, name: referenceName(reference, entityNames) });
          return (
            <Box key={reference.id} sx={{ width: 220, minWidth: 0 }}>
              {reference.imagePath ? (
                <ImageThumbnail
                  path={reference.imagePath}
                  version={reference.version}
                  label={title}
                  title={reference.imagePath}
                  fit="cover"
                  highlight={reference.approved ? 'success' : 'warning'}
                  dashed={!reference.approved}
                  onOpen={() => setActiveIndex(index)}
                />
              ) : (
                <Box sx={{ width: '100%', aspectRatio: '16 / 9', bgcolor: 'action.hover', borderRadius: 1.5, display: 'grid', placeItems: 'center' }}>
                  <Typography variant="caption" color="text.secondary">
                    {texts.fileMissing}
                  </Typography>
                </Box>
              )}
              <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, flexWrap: 'wrap', mt: 0.5 }}>
                <Typography variant="body2" fontWeight={600} sx={{ overflowWrap: 'anywhere' }}>
                  {title}
                </Typography>
              </Box>
              <Chip
                size="small"
                variant="outlined"
                color={reference.approved ? 'success' : 'warning'}
                icon={reference.approved ? <CheckCircleIcon /> : <HourglassEmptyIcon />}
                label={reference.approved ? texts.approved : texts.candidate}
                sx={{ mt: 0.5 }}
              />
              <Stack spacing={0.5} sx={{ mt: 0.5, alignItems: 'flex-start' }}>
                <ActionButton
                  size="small"
                  startIcon={<FolderOpenIcon />}
                  title={texts.ownHint({ id: reference.id })}
                  disabled={!!reason}
                  disabledReason={reason}
                  onClick={() => void choose(reference.id)}
                >
                  {texts.own}
                </ActionButton>
                <ActionButton
                  size="small"
                  startIcon={<AutoAwesomeIcon />}
                  title={texts.generateHint({ id: reference.id })}
                  disabled={!!reason || !reference.imagePath}
                  disabledReason={reason ?? texts.fileMissing}
                  onClick={() => setGenerating(reference)}
                >
                  {texts.generate}
                </ActionButton>
                {shotFrames ? (
                  <ShotFrameButton
                    frame={reference.id}
                    source={shotFrames}
                    disabled={!!reason}
                    disabledReason={reason}
                    onPicked={(path) => onReplace(reference.id, path)}
                  />
                ) : null}
                <ActionButton
                  size="small"
                  startIcon={<DeleteOutlineIcon />}
                  title={texts.removeHint({ id: reference.id })}
                  disabled={!!reason || references.length <= 1 || (isPlace(reference) && places <= 1)}
                  disabledReason={reason ?? (references.length <= 1 ? texts.lastReason : texts.placeReason)}
                  onClick={() => onRemove(reference.id)}
                >
                  {texts.remove}
                </ActionButton>
              </Stack>
            </Box>
          );
        })}
      </Box>
      {approved < references.length ? (
        <ActionButton
          variant="contained"
          startIcon={<CheckCircleIcon />}
          sx={{ mt: 1.5 }}
          title={texts.approveHint}
          disabled={!!reason}
          disabledReason={reason}
          onClick={onApprove}
        >
          {texts.approve}
        </ActionButton>
      ) : null}
      {generating?.imagePath ? (
        <ImageGenerateDialog
          place={{ page: 'production', shot }}
          project={project}
          target={texts.title({ id: generating.id, name: referenceName(generating, entityNames) })}
          referenceKind={isPlace(generating) ? 'location' : undefined}
          initialPrompt={isPlace(generating) ? texts.generatePlacePrompt : referenceImagePrompt({ name: referenceName(generating, entityNames) })}
          referenceInput={{ images: [{ path: generating.imagePath, label: texts.title({ id: generating.id, name: referenceName(generating, entityNames) }) }] }}
          acceptedHint={texts.generateAccepted}
          onClose={() => setGenerating(null)}
          onAccepted={async (result) => {
            const id = generating.id;
            setGenerating(null);
            await onReplace(id, result.path);
          }}
        />
      ) : null}
      {activeIndex !== null && images.length ? (
        <ImageGallery kind={texts.galleryKind} images={images} initialIndex={activeIndex} onClose={() => setActiveIndex(null)} />
      ) : null}
    </Box>
  );
}
