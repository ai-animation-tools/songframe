import { commonTexts } from '@shared/texts/common';
import { sourcesTexts } from '@shared/texts/sources';
/** Предпросмотр, выбор и удаление необязательной обложки. */
import type { ReactElement } from 'react';
import { Box, Paper, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import { DestructiveButton } from '../../../components/DestructiveButton';
import { FileDropZone } from '../../../components/FileDropZone';

interface Props {
  coverSrc: string | null;
  onPick: () => Promise<void>;
  onRemove: (() => void) | null;
  useTrackCover?: boolean;
  onDrop: (paths: string[]) => void;
}

export function CoverSection({ coverSrc, onPick, onRemove, onDrop, useTrackCover = false }: Props): ReactElement {
  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Typography variant="subtitle1" fontWeight={600} gutterBottom>
        {sourcesTexts.cover}{' '}
        <Typography component="span" variant="caption" color="text.secondary">
          {sourcesTexts.optional}
        </Typography>
      </Typography>
      {coverSrc ? (
        <Box sx={{ mb: 1, position: 'relative', width: 120 }}>
          <img src={coverSrc} alt={sourcesTexts.cover} style={{ width: 120, height: 120, objectFit: 'cover', borderRadius: 8, display: 'block' }} />
          {/* Удаление расположено на изображении так же, как у файлов референса. */}
          {onRemove && (
            <DestructiveButton
              icon
              label={useTrackCover ? sourcesTexts.useTrackCover : sourcesTexts.removeCover}
              description={useTrackCover ? sourcesTexts.useTrackCoverDescription : sourcesTexts.removeCoverDescription}
              onConfirm={onRemove}
              confirmLabel={useTrackCover ? sourcesTexts.useTrackCover : commonTexts.remove}
              sx={{ position: 'absolute', top: 4, right: 4, bgcolor: 'background.paper' }}
            >
              <CloseIcon fontSize="inherit" />
            </DestructiveButton>
          )}
        </Box>
      ) : null}
      {/* Отдельная область не перехватывает действие удаления и подтверждение. */}
      <FileDropZone
        label={`${sourcesTexts.uploadCover}. ${sourcesTexts.coverFileMessage} ${sourcesTexts.coverFileHint}`}
        kind="image"
        onFiles={onDrop}
        onPick={onPick}
        hint={sourcesTexts.coverFileHint}
        message={sourcesTexts.coverFileMessage}
      />
    </Paper>
  );
}
