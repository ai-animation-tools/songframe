/**
 * Шаг «Правка» попытки правки готового видео: только просмотр того, что задано в окне «Исправить деталь». Участок исходного
 * видео показан плеером, ниже — просьба пользователя, картинки правки (R01…) и герои, чей облик держит сохранённый образ
 * (они известны после сборки запроса). Состояние и файлы принадлежат Go; изменить правку нельзя — для другой правки
 * создаётся новая попытка.
 */
import { useState, type ReactElement } from 'react';
import { Box, Stack, Typography } from '@mui/material';
import { productionTexts } from '@shared/texts/production';
import type { PackageView } from '@shared/types';
import { HelpArticleLink } from '../../../components/HelpArticleLink';
import { ImageGallery } from '../../../components/ImageGallery';
import { ImageThumbnail } from '../../../components/ImageThumbnail';
import { VideoPlayer } from '../../../components/VideoPlayer';
import { editSegmentLabel } from '../editVideo';

const texts = productionTexts.packageEdit;

export function PackageEditView({ pkg, entityNames }: { pkg: PackageView; entityNames: Record<string, string> }): ReactElement | null {
  const [active, setActive] = useState<number | null>(null);
  const edit = pkg.edit;
  if (!edit) return null;
  const external = edit.from === 'external';
  const guide = productionTexts.videoGuide;
  const attemptNumber = /attempt-(\d+)$/.exec((edit.package ?? '').replaceAll('\\', '/'))?.[1];
  const source = external
    ? guide.source
    : edit.from === 'attempt'
      ? texts.fromAttempt({ number: attemptNumber ? String(Number(attemptNumber)) : null })
      : edit.video === 'accepted'
        ? texts.fromKitAccepted
        : texts.fromKitOriginal;
  const images = (pkg.references ?? []).flatMap((reference) =>
    reference.imagePath
      ? [
          {
            imagePath: reference.imagePath,
            version: reference.version,
            label: texts.imageTitle({
              id: reference.id,
              name: reference.entity ? (entityNames[reference.entity] ?? reference.entity) : productionTexts.editVideo.inputs.picture
            })
          }
        ]
      : []
  );
  // Выбор окна виден сразу; после сборки запроса — образы, ушедшие в запрос.
  const looks = pkg.request?.savedLooks?.length ? pkg.request.savedLooks : (pkg.edit?.looks ?? []);
  return (
    <Stack spacing={1.5}>
      <Typography variant="subtitle2">{external ? (edit.motionDirection ? guide.motion : guide.replace) : texts.heading}</Typography>
      <Typography variant="body2">{texts.from({ source })}</Typography>
      <Typography variant="body2" color="text.secondary">
        {editSegmentLabel(edit)}
      </Typography>
      {external && edit.motionDirection ? (
        <Typography variant="body2" color="text.secondary">
          {guide.orientationLabel(edit.motionDirection === 'image_direction' ? guide.imageDirection : guide.motionDirection)}
        </Typography>
      ) : null}
      {edit.path ? (
        <Box sx={{ maxWidth: 640 }}>
          <VideoPlayer path={edit.path} label={external ? guide.segment : texts.player} />
        </Box>
      ) : (
        <Typography variant="body2" color="text.secondary">
          {texts.cutMissing}
        </Typography>
      )}
      <Box>
        <Typography variant="subtitle2">{external ? guide.instruction : texts.request}</Typography>
        <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>
          {edit.request}
        </Typography>
      </Box>
      {images.length ? (
        <Box>
          <Typography variant="subtitle2" gutterBottom>
            {external ? guide.photo : texts.images}
          </Typography>
          <Box sx={{ display: 'flex', gap: 1.5, flexWrap: 'wrap' }}>
            {images.map((image, index) => (
              <Box key={image.imagePath} sx={{ width: 160, minWidth: 0 }}>
                <ImageThumbnail
                  path={image.imagePath}
                  version={image.version}
                  label={image.label}
                  title={image.imagePath}
                  fit="cover"
                  onOpen={() => setActive(index)}
                />
                <Typography variant="caption" display="block" sx={{ overflowWrap: 'anywhere' }}>
                  {image.label}
                </Typography>
              </Box>
            ))}
          </Box>
        </Box>
      ) : null}
      {looks.length ? (
        <Box>
          <Typography variant="subtitle2">{texts.looks}</Typography>
          <Typography variant="body2">{looks.map((look) => look.name).join(', ')}</Typography>
        </Box>
      ) : null}
      {external ? null : (
        <Typography variant="caption" color="text.secondary">
          {texts.marks} <HelpArticleLink article="edit-video">{texts.help}</HelpArticleLink>
        </Typography>
      )}
      {active !== null ? <ImageGallery kind={texts.galleryKind} images={images} initialIndex={active} onClose={() => setActive(null)} /> : null}
    </Stack>
  );
}
