/** Плашка над референсами: зачем нужны сохранённые образы провайдера видео, сколько их в аккаунте и когда они получены. */
import type { ReactElement } from 'react';
import { Alert, AlertTitle, Button, Stack, Typography } from '@mui/material';
import { mediaProviderTitle } from '@shared/media-providers';
import type { SavedLooksView } from '@shared/saved-looks';
import { savedLooksTexts } from '@shared/texts/saved-looks';
import { HelpArticleLink } from '../../../components/HelpArticleLink';
import { LinkedText } from '../../../components/LinkedText';
import { ANCHORS } from '../../../components/linkTargets';
import { formatDateTime } from '../../../format';

interface Props {
  view: SavedLooksView | null;
  loading: boolean;
  /** Сбой самого вызова (нет связи с Go); сбой списка аккаунта приходит в view.error. */
  loadError: string | null;
  /** Явное обновление списка образов у провайдера; без него кнопки нет. */
  onRefresh?: () => void;
}

export function SavedLooksBanner({ view, loading, loadError, onRefresh }: Props): ReactElement | null {
  const refreshButton = onRefresh ? (
    <Button color="inherit" size="small" disabled={loading} onClick={onRefresh}>
      {savedLooksTexts.refresh}
    </Button>
  ) : undefined;
  if (loadError)
    return (
      <Alert severity="warning" action={refreshButton}>
        {savedLooksTexts.unknownStatuses({ reason: loadError })}
      </Alert>
    );
  // Провайдер видео без образов: плашки нет, остальная страница не меняется.
  if (!view?.supported) return null;
  // Сервис не ответил, но прежний список известен: статусы показаны по нему, время и причина — в заметной плашке.
  const previous = view.previous && view.checkedAt !== '';
  return (
    <Stack spacing={1}>
      <Alert severity="info" action={view.error ? undefined : refreshButton}>
        <AlertTitle>{savedLooksTexts.bannerTitle}</AlertTitle>
        <Typography variant="body2">
          {savedLooksTexts.banner({ provider: mediaProviderTitle(view.provider) })}{' '}
          {view.report ? `${savedLooksTexts.accountCount({ count: view.report.count })} ` : null}
          {view.report && view.checkedAt && !previous ? `${savedLooksTexts.checkedAt({ at: formatDateTime(view.checkedAt) })} ` : null}
          <HelpArticleLink article={ANCHORS.helpSavedLooks}>{savedLooksTexts.helpLink}</HelpArticleLink>
        </Typography>
        {loading ? (
          <Typography variant="body2" role="status" sx={{ mt: 0.5 }}>
            {savedLooksTexts.loading}
          </Typography>
        ) : null}
      </Alert>
      {view.error ? (
        <Alert severity="warning" action={refreshButton}>
          <LinkedText
            text={
              previous
                ? savedLooksTexts.previousStatuses({ at: formatDateTime(view.checkedAt), reason: view.error })
                : savedLooksTexts.unknownStatuses({ reason: view.error })
            }
          />
        </Alert>
      ) : null}
    </Stack>
  );
}
