/** Связь с исходным заданием сохраняется даже при недоступности локального видео черновика. */
import type { ReactElement } from 'react';
import { Box, Stack, Typography } from '@mui/material';
import { productionTexts } from '@shared/texts/production';
import { VideoPlayer } from '../../../components/VideoPlayer';

export function DraftSource({ source, path }: { source: string; path?: string }): ReactElement {
  const title = productionTexts.videoDraft.source(source);
  return (
    <Stack spacing={1}>
      <Typography variant="subtitle2" sx={{ overflowWrap: 'anywhere' }}>
        {title}
      </Typography>
      {path ? (
        <Box sx={{ maxWidth: 640 }}>
          <VideoPlayer path={path} label={title} version={source} />
        </Box>
      ) : null}
    </Stack>
  );
}
