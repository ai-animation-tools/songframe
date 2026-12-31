/** Редактор открывается поверх рабочей формы. Страница остаётся смонтированной и сохраняет свои поля. */
import { useCallback, useEffect, useEffectEvent, useRef, useState, type ReactNode } from 'react';
import {
  Alert,
  Box,
  Button,
  Checkbox,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  Stack,
  Typography,
  useTheme
} from '@mui/material';
import SaveIcon from '@mui/icons-material/Save';
import CloseIcon from '@mui/icons-material/Close';
import AddIcon from '@mui/icons-material/Add';
import PhotoLibraryIcon from '@mui/icons-material/PhotoLibrary';
import FolderOpenIcon from '@mui/icons-material/FolderOpen';
import {
  DocumentEditor,
  emptyDocument,
  type ProjectDocument,
  Workspace,
  decodeDocument,
  encodeDocument,
  type SheetExportContext,
  type SlicePNG
} from '@frameduet/editor';
import type { SheetImage, SheetSession } from '@shared/sheets';
import { sheetTexts as t } from '@shared/texts/sheets';
import { joinPath } from '../format';
import { useApp } from '../state';
import { ActionButton } from './ActionButton';

interface Props {
  project: string;
  sources: { path: string; name: string }[];
  destination?: ReactNode;
  extraImport?(add: (paths: string[]) => Promise<void>, busy: boolean): ReactNode;
  markup?: { path: string; apply(document: ProjectDocument): void };
  onClose(): void;
  onAdd?: (paths: string[], kind: 'sheet' | 'crops') => void;
  onApply?: (path: string, context: SheetExportContext) => void;
}

interface Session {
  editor: DocumentEditor;
  generation: number;
  images: Map<string, SheetImage>;
  recovered: boolean;
}
interface Output {
  files: readonly SlicePNG[];
  context?: SheetExportContext;
}

/** Преобразование выполняется только для выбранных файлов на границе Wails. */
function pngData(png: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).split(',')[1]);
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(png);
  });
}

/** Временные URL принадлежат конкретному показу диалога, в документ и в попытку они не пишутся. */
function Preview({ file }: { file: SlicePNG }) {
  const [url, setUrl] = useState('');
  useEffect(() => {
    const src = URL.createObjectURL(file.png);
    setUrl(src);
    return () => URL.revokeObjectURL(src);
  }, [file]);
  return url ? <Box component="img" src={url} alt={file.name} sx={{ maxHeight: '52vh', maxWidth: '100%', objectFit: 'contain' }} /> : null;
}

export function SheetWorkspace({ project, sources, destination, extraImport, onClose, onApply, onAdd, markup }: Props) {
  const { describeError, notify } = useApp();
  const { palette } = useTheme();
  const markupPath = markup?.path;
  const [session, setSession] = useState<Session>();
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState('');
  const [restore, setRestore] = useState(false);
  const [closing, setClosing] = useState(false);
  const [choose, setChoose] = useState(false);
  const [selected, setSelected] = useState<string[]>([]);
  const [output, setOutput] = useState<Output>();
  const [revision, setRevision] = useState(0);
  const sequence = useRef(0);
  const editor = session?.editor;
  // FrameDuet строит список загрузки по ссылке на imageSource. Опрос заданий
  // не меняет библиотеку, а импорт добавляет оригиналы в карту открытого сеанса.
  const images = session?.images;
  const imageSource = useCallback(
    (id: string) => {
      const item = images?.get(id);
      // Декодирование через fetch и локальный Blob сохраняет возможность экспорта с медиасервера.
      return item ? { ...item, orientation: 'none' as const } : undefined;
    },
    [images]
  );
  const dirty = !!(editor?.dirty || session?.recovered);
  const failure = (reason: unknown) => setError(describeError(reason));
  function loaded(data: SheetSession, mode: string) {
    if (mode === 'open' && data.hasDraft) {
      setRestore(true);
      return;
    }
    const editor = new DocumentEditor(decodeDocument(data.document));
    setSession({ editor, generation: data.generation, images: new Map(data.originals.map((i) => [i.id, i])), recovered: mode === 'recover' });
    setRestore(false);
  }
  useEffect(() => {
    let current = true;
    // Для разметки внешнего PNG достаточно временной библиотеки с одним оригиналом.
    // Сохранённый проект редактора и его черновик не открываются.
    const load = async (): Promise<SheetSession> => {
      if (!markupPath) return window.api.sheets.open(project, 'open');
      const image = new Image();
      image.src = window.api.shell.fileUrl(markupPath);
      await image.decode();
      const name = markupPath.split(/[\\/]/).pop()!;
      const original = { id: 'png', name, path: 'originals/input.png', width: image.naturalWidth, height: image.naturalHeight };
      return {
        document: encodeDocument({ ...emptyDocument(), originals: [original] }),
        generation: 0,
        hasDraft: false,
        originals: [{ id: 'png', url: image.src, fingerprint: '' }]
      };
    };
    load()
      .then((data) => {
        if (current) loaded(data, 'open');
      })
      .catch((e) => {
        if (current) setError(describeError(e));
      })
      .finally(() => {
        if (current) setBusy(false);
      });
    return () => {
      current = false;
    };
  }, [project, describeError, markupPath]);
  async function run(work: () => Promise<void>) {
    setError('');
    setBusy(true);
    try {
      await work();
    } catch (e) {
      failure(e);
    } finally {
      setBusy(false);
    }
  }
  async function save(draft: boolean) {
    if (!session) return;
    const snapshot = session.editor.committedDocument;
    const number = ++sequence.current;
    await window.api.sheets.save(project, session.generation, number, draft && !dirty ? '' : encodeDocument(snapshot), draft);
    if (!draft) {
      session.editor.markSaved(snapshot);
      setSession({ ...session, recovered: false });
      setRevision(0);
      notify(t.saved, 'success');
    }
  }
  const autosave = useEffectEvent(() => {
    void save(true).catch(failure);
  });
  // Ревизия растёт на каждую запись, включая сохранение кнопкой во время автозаписи.
  useEffect(() => {
    if (!revision || !session || markupPath) return;
    const timer = setTimeout(() => autosave(), 450);
    return () => clearTimeout(timer);
  }, [revision, session, markupPath]);
  function changed(ok: boolean) {
    if (ok) setRevision((v) => v + 1);
  }
  async function add(paths: string[]) {
    if (!paths.length || !session) return;
    setChoose(false);
    await run(async () => {
      const items = await window.api.sheets.import(project, session.generation, paths);
      const originals = items.map(({ url, fingerprint, ...original }) => {
        session.images.set(original.id, { id: original.id, url, fingerprint });
        return original;
      });
      changed(session.editor.apply((doc) => ({ ...doc, originals: [...doc.originals, ...originals] })));
    });
  }
  async function pick() {
    try {
      await add(
        await window.api.dialog.pickFiles({ title: t.import, multiple: true, filters: [{ name: t.images, extensions: ['png', 'jpg', 'jpeg', 'webp'] }] })
      );
    } catch (e) {
      failure(e);
    }
  }
  function present(files: readonly SlicePNG[], context?: SheetExportContext) {
    setSelected(files.map((f) => f.name));
    setOutput({ files, context });
  }
  async function accept() {
    if (!output) return;
    await run(async () => {
      const paths: string[] = [];
      for (const file of output.files) {
        if (selected.includes(file.name)) paths.push(await window.api.sheets.export(project, file.name, await pngData(file.png), !!onApply));
      }
      if (revision || dirty) await save(true);
      if (onApply && output.context) onApply(paths[0], output.context);
      else onAdd?.(paths, output.context ? 'sheet' : 'crops');
      onClose();
    });
  }
  const close = () => {
    if (!busy) {
      if (markup) onClose();
      else if (dirty) setClosing(true);
      else if (revision)
        void run(async () => {
          await save(true);
          onClose();
        });
      else onClose();
    }
  };
  function toggle(key: string) {
    setSelected((s) => (s.includes(key) ? s.filter((x) => x !== key) : [...s, key]));
  }
  const problem = error ? (
    <Alert severity="error" onClose={() => setError('')}>
      {error}
    </Alert>
  ) : null;
  const overlay = choose || closing || !!output || restore;
  return (
    <>
      {/* Вложенные диалоги FrameDuet отправляют событие close. Полноэкранный редактор закрывается своей кнопкой. */}
      <Dialog fullScreen open aria-label={t.title}>
        <Stack direction="row" sx={{ px: 2, py: 1, gap: 1, alignItems: 'center' }}>
          <Typography variant="h6">{markup ? t.mark : t.project}</Typography>
          <Typography variant="caption" color="text.secondary" sx={{ flex: 1 }}>
            {markup ? t.markHint : dirty ? t.draft : ''}
          </Typography>
          {busy ? <CircularProgress size={18} /> : null}
          {sources.length > 0 && editor ? (
            <Button
              startIcon={<PhotoLibraryIcon />}
              disabled={busy}
              onClick={() => {
                setSelected([]);
                setChoose(true);
              }}
            >
              {t.sources}
            </Button>
          ) : null}
          {editor && !markup ? extraImport?.(add, busy) : null}
          {editor && !markup ? (
            <Button startIcon={<FolderOpenIcon />} disabled={busy} onClick={() => void pick()}>
              {t.disk}
            </Button>
          ) : null}
          {markup ? (
            <ActionButton
              startIcon={<AddIcon />}
              variant="contained"
              disabled={!editor?.document.fragments.length}
              disabledReason={t.regionsRequired}
              onClick={() => {
                if (editor) markup.apply(editor.document);
                onClose();
              }}
            >
              {t.useRegions}
            </ActionButton>
          ) : (
            <Button startIcon={<SaveIcon />} variant="contained" disabled={busy || !dirty} onClick={() => void run(() => save(false))}>
              {t.save}
            </Button>
          )}
          <Button startIcon={<CloseIcon />} disabled={busy} onClick={close}>
            {t.close}
          </Button>
        </Stack>
        {!overlay ? problem : null}
        <Box sx={{ position: 'relative', minHeight: 0, flex: 1, colorScheme: palette.mode }}>
          {editor && session ? (
            <Workspace
              document={editor.document}
              active={!overlay && !busy}
              language="ru"
              outputTexts={
                onApply
                  ? { export: t.chooseComposition, helpAssemblyExport: t.chooseHelp, helpExportSheetHost: t.chooseHelp }
                  : { export: t.addToSources, helpAssemblyExport: t.addHelp, helpExportSheetHost: t.addHelp, helpSliceExportHost: t.sliceHelp }
              }
              theme={{
                bg: palette.background.default,
                paper: palette.background.paper,
                line: palette.divider,
                text: palette.text.primary,
                muted: palette.text.secondary,
                primary: palette.primary.main,
                onPrimary: palette.primary.contrastText
              }}
              library={{
                busy,
                onPick: () => (markup ? notify(t.markHint, 'info') : void pick()),
                onImageError: (name) => setError(t.loadFailed(name)),
                imageSource
              }}
              editing={{
                apply: (change) => changed(editor.apply(change)),
                undo: () => changed(editor.undo()),
                redo: () => changed(editor.redo()),
                canUndo: editor.canUndo,
                canRedo: editor.canRedo,
                output: markup
                  ? undefined
                  : {
                      savePNG: async (png, context) => {
                        const name = context.document.compositions.find((c) => c.id === context.compositionId)!.name;
                        present([{ name: name + '.png', png }], context);
                      }
                    },
                sliceOutput: onAdd
                  ? {
                      savePNGs: async (files) => {
                        present(files);
                        return false;
                      }
                    }
                  : undefined
              }}
            />
          ) : null}
        </Box>
      </Dialog>
      <Dialog
        open={restore || closing}
        onClose={() => {
          if (!busy) {
            if (restore) onClose();
            else setClosing(false);
          }
        }}
      >
        <DialogTitle>{restore ? t.restore : t.leave}</DialogTitle>
        <DialogContent>
          {restore ? t.restoreHint : t.leaveHint}
          {problem}
        </DialogContent>
        <DialogActions>
          <Button disabled={busy} onClick={() => (restore ? onClose() : setClosing(false))}>
            {t.cancel}
          </Button>
          {restore ? (
            <>
              <Button disabled={busy} onClick={() => void run(async () => loaded(await window.api.sheets.open(project, 'discard'), 'discard'))}>
                {t.discard}
              </Button>
              <Button
                disabled={busy}
                variant="contained"
                onClick={() => void run(async () => loaded(await window.api.sheets.open(project, 'recover'), 'recover'))}
              >
                {t.recover}
              </Button>
            </>
          ) : closing ? (
            <>
              <Button
                disabled={busy}
                onClick={() =>
                  void run(async () => {
                    await save(true);
                    onClose();
                  })
                }
              >
                {t.leaveDraft}
              </Button>
              <Button
                disabled={busy}
                variant="contained"
                onClick={() =>
                  void run(async () => {
                    await save(false);
                    onClose();
                  })
                }
              >
                {t.save}
              </Button>
            </>
          ) : null}
        </DialogActions>
      </Dialog>
      <Dialog
        open={!!output || choose}
        fullWidth
        maxWidth="md"
        onClose={() => {
          if (!busy) {
            setChoose(false);
            setOutput(undefined);
          }
        }}
      >
        <DialogTitle>{choose ? t.selectSources : onApply ? t.preview : t.output}</DialogTitle>
        <DialogContent>
          <Stack spacing={1}>
            {problem}
            {output ? (
              <>
                <Typography>{onApply ? t.applyHint : t.addHint}</Typography>
                {destination}
              </>
            ) : null}
            {choose
              ? sources.map(({ path, name }) => (
                  <FormControlLabel
                    key={path}
                    control={<Checkbox checked={selected.includes(path)} onChange={() => toggle(path)} />}
                    label={
                      <Stack direction="row" spacing={2} sx={{ alignItems: 'center' }}>
                        <Box
                          component="img"
                          alt=""
                          src={window.api.shell.fileUrl(path.startsWith('source/') ? joinPath(project, path) : path)}
                          sx={{ width: 96, height: 70, objectFit: 'contain' }}
                        />
                        <Typography>{name}</Typography>
                      </Stack>
                    }
                  />
                ))
              : null}
            {output?.files.map((file) =>
              output.files.length === 1 ? (
                <Preview key={file.name} file={file} />
              ) : (
                <FormControlLabel
                  key={file.name}
                  control={<Checkbox checked={selected.includes(file.name)} onChange={() => toggle(file.name)} />}
                  label={
                    <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                      <Box sx={{ width: 160 }}>
                        <Preview file={file} />
                      </Box>
                      <Typography>{file.name}</Typography>
                    </Stack>
                  }
                />
              )
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button
            disabled={busy}
            onClick={() => {
              setChoose(false);
              setOutput(undefined);
            }}
          >
            {t.cancel}
          </Button>
          <ActionButton
            variant="contained"
            startIcon={<AddIcon />}
            disabled={busy || !selected.length}
            disabledReason={busy ? t.saving : t.pickOne}
            onClick={() => (choose ? void add(selected) : void accept())}
          >
            {choose ? t.add : onApply ? t.apply : t.addToSources}
          </ActionButton>
        </DialogActions>
      </Dialog>
    </>
  );
}
