import { useState, type ComponentProps, type ReactElement } from 'react';
import { Accordion, AccordionDetails, AccordionSummary, Alert, Box, Checkbox, FormControlLabel, LinearProgress, Stack, Typography } from '@mui/material';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import { scenarioTexts } from '@shared/texts/scenario';
import { castImageOptions, type CastImageOption } from '../../../castImages';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { useApp } from '../../../state';

type Props = Omit<ComponentProps<typeof ConfirmationDialog>, 'onConfirm' | 'confirmAgent'> & {
  /** Только для проходов, в которые можно вложить виды текущего клипа. */
  project?: string;
  onConfirm(paths: string[]): void;
};

/** Выбор живёт до закрытия подтверждения. Смена клипа и новая редакция начинают с пустого списка. */
export function ScenarioConfirmation(props: Props): ReactElement | null {
  return props.open ? <RequestDialog key={props.project} {...props} /> : null;
}

function RequestDialog({ project, onConfirm, children, ...dialog }: Props): ReactElement {
  const { describeError } = useApp();
  const t = scenarioTexts.attachments;
  const [images, setImages] = useState<(CastImageOption & { url: string })[]>();
  const [selected, setSelected] = useState<string[]>([]);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);

  // Текстовый запуск не читает опись ради миниатюр. При сворачивании сохраняем порядок отметок.
  const load = async () => {
    if (!project || images || loading) return;
    setLoading(true);
    setError('');
    try {
      const view = await window.api.cast.view(project);
      const labels = new Map(castImageOptions(view.manifest).map(({ path, label }) => [path, label]));
      for (const entity of view.cast?.entities ?? []) {
        for (const path of entity.images) if (!labels.has(path)) labels.set(path, entity.name);
      }
      setImages(Array.from(labels, ([path, label]) => ({ path, label, url: window.api.shell.fileUrl(view.imagePaths[path]) })));
    } catch (reason) {
      setError(describeError(reason));
    } finally {
      setLoading(false);
    }
  };
  return (
    <ConfirmationDialog {...dialog} confirmAgent={{}} explicitCancelOnly={selected.length > 0} onConfirm={() => onConfirm(selected)}>
      {children}
      {project && (
        <Accordion
          disableGutters
          variant="outlined"
          sx={{ mt: 2 }}
          onChange={(_, expanded) => {
            if (expanded) void load();
          }}
        >
          <AccordionSummary expandIcon={<ExpandMoreIcon />}>{selected.length ? t.selected(selected.length) : t.title}</AccordionSummary>
          <AccordionDetails>
            {loading && <LinearProgress />}
            {error && (
              <Alert severity="warning">
                {t.failed} {error}
              </Alert>
            )}
            {images && (
              <Typography variant="body2" color="text.secondary">
                {images.length ? t.hint : t.empty}
              </Typography>
            )}
            {images?.map(({ path, label, url }) => (
              <FormControlLabel
                key={path}
                sx={{ m: 0, display: 'flex', py: 0.5, minWidth: 0 }}
                control={
                  <Checkbox
                    checked={selected.includes(path)}
                    onChange={(_, checked) => setSelected((current) => (checked ? [...current, path] : current.filter((value) => value !== path)))}
                  />
                }
                label={
                  <Stack direction="row" spacing={1} alignItems="center">
                    <Box
                      component="img"
                      loading="lazy"
                      src={url}
                      alt=""
                      sx={{ width: 96, height: 64, objectFit: 'contain', bgcolor: 'action.hover', borderRadius: 1 }}
                    />
                    <Typography sx={{ overflowWrap: 'anywhere' }}>{label}</Typography>
                  </Stack>
                }
              />
            ))}
          </AccordionDetails>
        </Accordion>
      )}
    </ConfirmationDialog>
  );
}
