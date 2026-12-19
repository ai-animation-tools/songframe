import { Paper, Stack, Typography } from '@mui/material';
import ArrowForwardIcon from '@mui/icons-material/ArrowForward';
import type { ComponentInstallation, ComponentsSnapshot } from '@shared/components';
import { componentTexts } from '@shared/texts/component-manager';
import { toolsTexts } from '@shared/texts/tools';
import { ActionButton } from '../../../components/ActionButton';
import { componentNeedsDownload } from './ComponentCard';

/** Модели и runtime берём из требований разметки. Готовность FFmpeg показываем отдельно:
 * его отсутствие не означает, что нужно заново скачивать модели.
 */
export function ComponentsOverview({
  snapshot,
  installation,
  openComponent
}: {
  snapshot: ComponentsSnapshot;
  installation: ComponentInstallation | null;
  openComponent: (id: string) => void;
}) {
  const timing = snapshot.operations.find((operation) => operation.id === 'known-text-ctc');
  const groups = [
    { title: componentTexts.names.ffmpeg, ids: ['ffmpeg'] },
    { title: toolsTexts.models, ids: timing?.requires.filter((id) => id !== 'ffmpeg') ?? [] }
  ];
  return (
    <>
      {groups.map(({ title, ids }) => {
        const items = snapshot.components.filter((component) => ids.includes(component.id));
        if (!items.length) return null;
        const pending = items.find((item) => item.status !== 'ready');
        const installing = installation && ids.includes(installation.component) ? installation : null;
        const id = installing?.component ?? pending?.id ?? ids[0];
        const status = installing?.status ?? pending?.status;
        const detail = status === 'missing' ? toolsTexts.missing : status ? (componentTexts.statuses[status] ?? status) : toolsTexts.ready;
        return (
          <Paper key={title} component="section" aria-label={title} variant="outlined" sx={{ p: 2 }}>
            <Stack direction="row" spacing={2} alignItems="center">
              <Stack sx={{ flex: 1 }}>
                <Typography variant="h6">{title}</Typography>
                <Typography variant="body2" color="text.secondary">
                  {snapshot.checking
                    ? componentTexts.checking
                    : status && ids.length > 1
                      ? toolsTexts.state({ name: componentTexts.names[id] ?? id, status: detail })
                      : detail}
                </Typography>
              </Stack>
              <ActionButton endIcon={<ArrowForwardIcon />} onClick={() => openComponent(id)}>
                {!installing && !snapshot.checking && componentNeedsDownload(pending) ? toolsTexts.install : toolsTexts.manage}
              </ActionButton>
            </Stack>
          </Paper>
        );
      })}
    </>
  );
}
