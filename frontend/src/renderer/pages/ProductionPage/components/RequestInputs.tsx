/** Сверка файлов подготовленного запроса перед оплатой. Опоры плана к этому моменту могут быть уже другими. */
import { useState, type ReactElement } from 'react';
import { Box, Stack, Typography } from '@mui/material';
import { productionInputLabel } from '@shared/production-labels';
import { productionTexts } from '@shared/texts/production';
import type { PackageView } from '@shared/types';
import { ImageGallery, type GalleryImage } from '../../../components/ImageGallery';
import { ImageThumbnail } from '../../../components/ImageThumbnail';
import { VideoPlayer } from '../../../components/VideoPlayer';
import { editSegmentLabel } from '../editVideo';

/** Сохраняет порядок запроса, включая разные роли одной и той же копии файла. */
export function RequestInputs({ request, edit }: { request: NonNullable<PackageView['request']>; edit: PackageView['edit'] }): ReactElement | null {
  const [unavailable, setUnavailable] = useState<string[]>([]);
  const [gallery, setGallery] = useState<{ images: GalleryImage[]; index: number } | null>(null);
  if (!request.inputs.length) return null;

  // Как imageInput в production/asset_media.go. Go заполняет imagePath также для звука и видео.
  const items = request.inputs.map((input) => ({
    ...input,
    label: productionInputLabel(input),
    image: /\.(png|jpe?g|webp)$/i.test(input.path),
    failed: unavailable.includes(input.imagePath),
    version: request.sha256 ?? undefined
  }));
  const images = items.filter((item) => item.image && !item.failed);
  return (
    <Stack spacing={1}>
      {edit ? <Typography variant="body2">{editSegmentLabel(edit)}</Typography> : null}
      {edit?.from === 'external' && items[0]?.imagePath ? (
        <Box sx={{ maxWidth: 640 }}>
          <VideoPlayer path={items[0].imagePath} version={request.sha256 ?? undefined} label={productionTexts.videoGuide.segment} />
        </Box>
      ) : null}
      <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1.5 }}>
        {items.map((item, index) => (
          <Stack key={index} spacing={0.5} sx={{ width: item.image ? 160 : '100%', maxWidth: '100%' }}>
            {item.image &&
              (item.failed ? (
                <Typography
                  variant="caption"
                  color="text.primary"
                  sx={{ aspectRatio: '16 / 9', display: 'grid', alignItems: 'center', textAlign: 'center', bgcolor: 'action.hover', borderRadius: 1.5 }}
                >
                  {productionTexts.sendRequestDialog.imageUnavailable}
                </Typography>
              ) : (
                <ImageThumbnail
                  path={item.imagePath}
                  label={item.label}
                  version={item.version}
                  onError={() => setUnavailable((paths) => [...paths, item.imagePath])}
                  onOpen={() => setGallery({ images, index: images.indexOf(item) })}
                />
              ))}
            <Typography variant="caption">
              {item.label}: {item.path}
            </Typography>
          </Stack>
        ))}
      </Box>
      {gallery ? <ImageGallery images={gallery.images} initialIndex={gallery.index} onClose={() => setGallery(null)} /> : null}
    </Stack>
  );
}
