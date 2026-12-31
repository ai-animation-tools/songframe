/** Просмотр PNG без изменения файла. Разметка относится только к показанной копии листа. */
import { useState, type ReactElement } from 'react';
import { Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, Radio, RadioGroup, Stack, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import type { ProductionSheet } from '@shared/production-workflow';
import { commonTexts } from '@shared/texts/common';
import { productionTexts } from '@shared/texts/production';
import { sheetPreviewTexts as texts } from '@shared/texts/sheet-preview';
import { ImageGallery } from '../../../components/ImageGallery';
import { ImageThumbnail } from '../../../components/ImageThumbnail';
import { ZoomableImage } from '../../../components/ZoomableImage';
import type { Panel } from '../sheetPanels';

const label = productionTexts.sheet.label;

/** Прямоугольник в долях PNG, без привязки к сетке. Вне него изображение затемняем, саму панель оставляем без тонировки. */
function Highlight({ panel: { x, y, width, height } }: { panel: Panel }): ReactElement {
  return (
    <Box
      component="svg"
      aria-hidden="true"
      viewBox="0 0 1 1"
      preserveAspectRatio="none"
      sx={{ position: 'absolute', inset: 0, width: '100%', height: '100%', pointerEvents: 'none', color: 'common.black' }}
    >
      <path d={`M0 0H1V1H0Z M${x} ${y}h${width}v${height}H${x}Z`} fillRule="evenodd" fill="currentColor" opacity={0.62} />
      <rect data-sheet-panel="" x={x} y={y} width={width} height={height} fill="none" stroke="white" vectorEffect="non-scaling-stroke" strokeWidth={3} />
    </Box>
  );
}

/** При смене панели возвращаемся к полному листу, иначе выбранная область может оказаться за краем увеличенного снимка. */
function PanelDialog({ sheet, onClose }: { sheet: ProductionSheet; onClose(): void }): ReactElement {
  const [index, setIndex] = useState(-1);
  const [zoom, setZoom] = useState<number | null>(null);
  const current = sheet.panels?.[index];
  const url = window.api.shell.fileUrl(sheet.path);
  return (
    <Dialog
      open
      onClose={onClose}
      maxWidth={false}
      fullWidth
      slotProps={{ paper: { sx: { m: 2, width: 'calc(100% - 32px)', height: 'calc(100% - 32px)', maxHeight: 'calc(100% - 32px)' } } }}
    >
      <DialogTitle>{label}</DialogTitle>
      <DialogContent sx={{ display: 'flex', gap: 2, minHeight: 0, overflow: 'hidden' }}>
        <ZoomableImage src={sheet.version ? `${url}?v=${encodeURIComponent(sheet.version)}` : url} alt={label} zoom={zoom} onZoomChange={setZoom}>
          {current ? <Highlight panel={current} /> : null}
        </ZoomableImage>
        <Stack spacing={1} sx={{ width: 320, flexShrink: 0, overflowY: 'auto', overflowWrap: 'anywhere' }}>
          <Typography variant="subtitle2">{texts.heading}</Typography>
          {sheet.notes ? (
            <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap' }}>
              {sheet.notes}
            </Typography>
          ) : null}
          <RadioGroup
            aria-label={texts.heading}
            value={index}
            onChange={(event) => {
              setZoom(null);
              setIndex(Number(event.target.value));
            }}
          >
            <FormControlLabel value={-1} control={<Radio size="small" />} label={texts.all} sx={{ m: 0 }} />
            {sheet.panels?.map((panel, at) => (
              <FormControlLabel
                key={at}
                value={at}
                control={<Radio size="small" />}
                sx={{ m: 0, py: 0.5, borderRadius: 1, bgcolor: index === at ? 'action.selected' : undefined, alignItems: 'flex-start' }}
                label={
                  <Stack component="span" sx={{ pt: 0.5 }}>
                    <Typography component="span" variant="body2" fontWeight={600}>
                      {[texts.panel(at + 1), panel.role].filter(Boolean).join(' · ')}
                    </Typography>
                    <Typography component="span" variant="caption" color="text.secondary">
                      {[panel.source, panel.entity].filter(Boolean).join(' · ')}
                    </Typography>
                  </Stack>
                }
              />
            ))}
          </RadioGroup>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button startIcon={<CloseIcon />} onClick={onClose}>
          {commonTexts.close}
        </Button>
      </DialogActions>
    </Dialog>
  );
}

/** Миниатюра и крупный просмотр используют одну версию. Без разметки доступна обычная галерея. */
export function SheetPreview({ sheet }: { sheet: ProductionSheet }): ReactElement {
  const [open, setOpen] = useState(false);
  const [failed, setFailed] = useState(false);
  const close = () => setOpen(false);
  return failed ? (
    <Alert severity="warning">{productionTexts.sendRequestDialog.imageUnavailable}</Alert>
  ) : (
    <>
      <ImageThumbnail path={sheet.path} version={sheet.version} label={label} width={220} onOpen={() => setOpen(true)} onError={() => setFailed(true)} />
      {open ? (
        sheet.panels?.length ? (
          <PanelDialog sheet={sheet} onClose={close} />
        ) : (
          <ImageGallery images={[{ imagePath: sheet.path, version: sheet.version, label }]} initialIndex={0} onClose={close} />
        )
      ) : null}
    </>
  );
}
