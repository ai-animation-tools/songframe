/** Миниатюра-кнопка: щелчок или Enter открывает изображение крупно в общей ImageGallery. */
import { componentsTexts } from '@shared/texts/components';
import type { ReactElement } from 'react';
import { Box, ButtonBase, Tooltip } from '@mui/material';

export function ImageThumbnail({
  path,
  label,
  onOpen,
  onError,
  width = '100%',
  aspectRatio = '16 / 9',
  fit = 'contain',
  highlight,
  dashed = false,
  title,
  version
}: {
  /** Абсолютный путь файла изображения. */
  path: string;
  /** Короткая подпись для доступного имени и alt, без пути. */
  label: string;
  onOpen(): void;
  /** Родитель может оставить подпись вместо недоступной миниатюры и исключить её из просмотра. */
  onError?(): void;
  width?: number | string;
  /** Пропорция области миниатюры; null — по размеру самого изображения. */
  aspectRatio?: string | null;
  fit?: 'contain' | 'cover';
  /** Рамка состояния цветом темы, например у утверждённой опоры или опоры, о которой задан вопрос. */
  highlight?: 'primary' | 'success' | 'warning';
  /** Пунктирная рамка: кандидат, ещё не принятый пользователем. */
  dashed?: boolean;
  /** Подсказка при наведении: технические сведения вроде пути файла, которые не нужны в подписи. */
  title?: string;
  /** Метка содержимого в адресе: файл по тому же пути пересобран (например сводка заменённого видео), и WebView не покажет прежний. */
  version?: string;
}): ReactElement {
  const button = (
    <ButtonBase
      onClick={onOpen}
      aria-label={componentsTexts.gallery.openLarge({ label })}
      sx={{
        display: 'block',
        width,
        maxWidth: '100%',
        borderRadius: 1.5,
        overflow: 'hidden',
        bgcolor: 'action.hover',
        border: highlight ? 2 : 0,
        borderStyle: dashed ? 'dashed' : 'solid',
        borderColor: highlight ? `${highlight}.main` : undefined,
        '&.Mui-focusVisible': { outline: '2px solid', outlineColor: 'primary.main', outlineOffset: 2 }
      }}
    >
      <Box
        component="img"
        src={version ? `${window.api.shell.fileUrl(path)}?v=${encodeURIComponent(version)}` : window.api.shell.fileUrl(path)}
        alt={label}
        onError={onError}
        sx={{ display: 'block', width: '100%', aspectRatio: aspectRatio ?? undefined, objectFit: fit, cursor: 'zoom-in' }}
      />
    </ButtonBase>
  );
  return title ? (
    <Tooltip title={title} enterDelay={600}>
      {button}
    </Tooltip>
  ) : (
    button
  );
}
