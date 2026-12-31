/** Готовый лист до описания и его копия при сверке постановки. Выбор файла сам по себе ничего не записывает. */
import { useEffect, useState, type ReactElement } from 'react';
import { Alert, MenuItem, Stack, TextField, Typography } from '@mui/material';
import UploadFileIcon from '@mui/icons-material/UploadFile';
import type { ProductionSheet } from '@shared/production-workflow';
import { productionTexts } from '@shared/texts/production';
import { ActionButton } from '../../../components/ActionButton';
import { ShotFrameButton, type ShotFrameSource } from './ShotFrameDialog';
import { SheetPreview } from './SheetPreview';
import { sheetTexts as t } from '@shared/texts/sheets';
import { SheetWorkspace } from '../../../components/SheetWorkspace';
import { sheetPanels, fragmentPanels, type Panel } from '../sheetPanels';
import type { CastView } from '@shared/types';
import DashboardIcon from '@mui/icons-material/Dashboard';
import GridOnIcon from '@mui/icons-material/GridOn';

import { useApp } from '../../../state';
import { BUSY_REASON } from '../constants';

const texts = productionTexts.sheet;

/** Назначение панелей относится к той копии, которую пользователь сейчас видит. */
export function SheetNotes({ sheet }: { sheet: ProductionSheet }): ReactElement {
  return (
    <Stack spacing={0.5} sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
      <Typography variant="subtitle2">{texts.label}</Typography>
      {sheet.notes ? (
        <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap' }}>
          {sheet.notes}
        </Typography>
      ) : null}
      {sheet.panels?.map((panel, index) => (
        <Typography key={index} variant="body2">
          {[panel.source, panel.role, panel.entity].filter(Boolean).join(' · ')}
        </Typography>
      ))}
    </Stack>
  );
}

/** Сверка описания и промпта с сохранённой копией. */
export function ReferenceSheet({ sheet }: { sheet: ProductionSheet }): ReactElement {
  return (
    <Stack direction="row" spacing={2} sx={{ alignItems: 'flex-start' }}>
      <SheetPreview key={sheet.path + sheet.version} sheet={sheet} />
      <SheetNotes sheet={sheet} />
    </Stack>
  );
}

/** Внешний файл выбирается заново только по кнопке. У нового PNG нет разметки предыдущего листа. */
export function SheetEditor({
  sheet,
  project,
  shot,
  shotFrames,
  original,
  busy,
  onChange
}: {
  project: string;
  shot: string;
  shotFrames?: ShotFrameSource;
  original?: ProductionSheet;
  sheet: ProductionSheet;
  busy: boolean;
  onChange(sheet: ProductionSheet): void;
}): ReactElement {
  const { notify, describeError } = useApp();
  const [mode, setMode] = useState<'compose' | 'mark'>();
  const [catalog, setCatalog] = useState<CastView>();
  const [shotImages, setShotImages] = useState<string[]>([]);
  useEffect(() => {
    if (mode !== 'compose') return;
    let active = true;
    window.api.productionWorkflow
      .referenceImages(project, shot)
      .then((paths) => {
        if (active) setShotImages(paths);
      })
      .catch((e) => {
        if (active) notify(describeError(e), 'error');
      });
    return () => {
      active = false;
    };
  }, [project, shot, mode, describeError, notify]);
  const needsCatalog = !!sheet.panels?.length || mode === 'compose';
  useEffect(() => {
    if (!needsCatalog) return;
    let active = true;
    window.api.cast
      .view(project)
      .then((view) => {
        if (active) setCatalog(view);
      })
      .catch((e) => {
        if (active) notify(describeError(e), 'error');
      });
    return () => {
      active = false;
    };
  }, [project, needsCatalog, describeError, notify]);
  // Сначала показываем изображения участников плана. В кастинге могут быть файлы без карточки исходника.
  const names = new Map(
    catalog?.manifest?.references.flatMap((r) => r.files.map((f) => ['source/' + f.path, [r.name, f.note || f.path].join(' · ')] as const))
  );
  const sources = [...new Set([...shotImages, ...names.keys()])].map((path) => ({
    path,
    name: [shotImages.includes(path) && t.inShot, names.get(path) ?? path].filter(Boolean).join(' · ')
  }));
  function edit(index: number, change: Partial<Panel>) {
    onChange({ ...sheet, panels: sheet.panels?.map((p, i) => (i === index ? { ...p, ...change } : p)) });
  }
  const pick = async (): Promise<void> => {
    try {
      const [path] = await window.api.dialog.pickFiles({ title: texts.pick, multiple: false, filters: [{ name: 'PNG', extensions: ['png'] }] });
      if (path) onChange({ path, notes: sheet.notes, version: String(Date.now()) });
    } catch (reason) {
      notify(describeError(reason), 'error');
    }
  };
  return (
    <Stack spacing={1} sx={{ width: '100%' }}>
      {original && original !== sheet ? <Alert severity="info">{t.changed}</Alert> : null}
      <Stack direction="row" spacing={2} sx={{ alignItems: 'flex-start', width: '100%', flexWrap: 'wrap', rowGap: 1 }}>
        <Stack spacing={1} sx={{ alignItems: 'flex-start' }}>
          {sheet.path ? <SheetPreview key={sheet.path + sheet.version} sheet={sheet} /> : null}
          <ActionButton startIcon={<DashboardIcon />} disabled={busy} disabledReason={busy ? BUSY_REASON : null} onClick={() => setMode('compose')}>
            {t.edit}
          </ActionButton>
          <ActionButton startIcon={<UploadFileIcon />} disabled={busy} disabledReason={busy ? BUSY_REASON : null} onClick={() => void pick()}>
            {sheet.path ? texts.replace : texts.pick}
          </ActionButton>
          {sheet.path ? (
            <ActionButton startIcon={<GridOnIcon />} disabled={busy} disabledReason={busy ? BUSY_REASON : null} onClick={() => setMode('mark')}>
              {t.mark}
            </ActionButton>
          ) : null}
        </Stack>
        {sheet.path ? (
          <TextField
            sx={{ flex: 1, minWidth: 190 }}
            multiline
            minRows={2}
            maxRows={6}
            disabled={busy}
            label={texts.notes}
            helperText={texts.notesHint}
            value={sheet.notes}
            onChange={(event) => onChange({ ...sheet, notes: event.target.value })}
          />
        ) : null}
      </Stack>
      {sheet.panels?.map((panel, index) => (
        <Stack key={index} spacing={1}>
          <Typography variant="body2">
            {index + 1}. {panel.source}
            {panel.crop ? ' · ' + t.crop + ' ' + panel.crop : ''}
          </Typography>
          <Stack direction="row" spacing={1}>
            <TextField fullWidth disabled={busy} label={t.panelRole(index)} value={panel.role} onChange={(e) => edit(index, { role: e.target.value })} />
            {catalog?.cast?.entities.length ? (
              <TextField
                select
                label={t.cast}
                sx={{ minWidth: '38%' }}
                value={panel.entity ?? ''}
                disabled={busy}
                onChange={(e) => edit(index, { entity: e.target.value || undefined })}
              >
                <MenuItem value="">{t.none}</MenuItem>
                {catalog.cast.entities.map((c) => (
                  <MenuItem key={c.id} value={c.id}>
                    {c.name} · {c.id}
                  </MenuItem>
                ))}
              </TextField>
            ) : null}
          </Stack>
        </Stack>
      ))}
      {mode ? (
        <SheetWorkspace
          project={project}
          sources={mode === 'compose' ? sources : []}
          extraImport={
            shotFrames
              ? (add, saving) => (
                  <ShotFrameButton
                    source={shotFrames}
                    frame="sheet"
                    purpose="sheet"
                    disabled={saving}
                    disabledReason={t.saving}
                    onPicked={(path) => add([path])}
                  />
                )
              : undefined
          }
          onClose={() => setMode(undefined)}
          markup={mode === 'mark' ? { path: sheet.path, apply: (doc) => onChange({ ...sheet, panels: fragmentPanels(doc) }) } : undefined}
          onApply={(path, context) => onChange({ path, notes: sheet.notes, panels: sheetPanels(context) })}
        />
      ) : null}
    </Stack>
  );
}
