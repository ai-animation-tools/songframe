import { useEffect, useState, type ReactElement } from 'react';
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, Paper, Stack, TextField, Typography } from '@mui/material';
import CompareArrowsIcon from '@mui/icons-material/CompareArrows';
import EditIcon from '@mui/icons-material/Edit';
import CheckCircleIcon from '@mui/icons-material/CheckCircle';
import CancelOutlinedIcon from '@mui/icons-material/CancelOutlined';
import { commonTexts } from '@shared/texts/common';
import { scenarioTexts } from '@shared/texts/scenario';
import type { ScenesFile } from '@shared/types';
import type { StoryText } from '@shared/scenario-workflow';
import { ActionButton } from '../../../components/ActionButton';
import { AgentButton } from '../../../components/AgentButton';
import { AgentJobCard } from '../../../components/AgentJobCard';
import { DestructiveButton } from '../../../components/DestructiveButton';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { DraftRestoreAlert } from '../../../components/DraftRestoreAlert';
import { useDraftBackup } from '../../../hooks/useDraftBackup';
import { useApp } from '../../../state';
import type { useScenarioWorkflow } from '../useScenarioWorkflow';
import { StoryEditor, StoryComparison, storyText } from './StoryEditor';

const t = scenarioTexts.story;
interface Props {
  project: string;
  saved: ScenesFile | null;
  workflow: ReturnType<typeof useScenarioWorkflow>;
  disabled: boolean;
  guard(action: () => Promise<unknown>, blockSave?: boolean): void;
}

/** Сюжет доступен до разметки. Открытие ручного редактора и запуск агента
 * проходят через тот же выбор несохранённых правок, что и остальные проходы. */
export function StoryPanel({ project, saved, workflow, disabled, guard }: Props): ReactElement {
  const { view, error } = workflow;
  const proposal = view?.proposal?.pass === 'story' ? view.proposal : null;
  const ready = proposal?.status === 'ready';
  const [confirm, setConfirm] = useState<'new' | 'extract' | null>(null);
  const [open, setOpen] = useState(false);
  const start = saved?.sequences.length || saved?.story?.outline ? t.replace : t.start;
  const label = confirm === 'extract' ? t.extract : start;
  const blocked = disabled || !view ? commonTexts.operationPending : view.proposal?.status === 'ready' ? scenarioTexts.workflow.resolveProposal : null;
  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Stack spacing={1.5}>
        <Typography variant="h6" component="h2">
          {t.title}
        </Typography>
        <Typography sx={{ overflowWrap: 'anywhere' }} color="text.secondary">
          {saved?.story?.outline ? saved.logline : t.noStory}
        </Typography>
        {proposal && view?.job?.status === 'running' && <AgentJobCard compact job={view.job} onCancel={workflow.cancel} onRetry={() => setConfirm('new')} />}
        {proposal?.message && <Alert severity="warning">{proposal.message}</Alert>}
        {proposal?.history?.message && <Alert severity="warning">{proposal.history.message}</Alert>}
        {proposal && error && !open && <Alert severity="error">{error}</Alert>}
        <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
          {ready ? (
            <ActionButton
              variant="outlined"
              startIcon={<CompareArrowsIcon />}
              disabled={disabled}
              disabledReason={commonTexts.operationPending}
              onClick={() => guard(async () => setOpen(true))}
            >
              {t.review}
            </ActionButton>
          ) : (
            <>
              <AgentButton variant="outlined" disabled={!!blocked} disabledReason={blocked} onClick={() => setConfirm('new')}>
                {start}
              </AgentButton>
              {!!saved?.sequences.length && (
                <AgentButton disabled={!!blocked} disabledReason={blocked} onClick={() => setConfirm('extract')}>
                  {t.extract}
                </AgentButton>
              )}
              <ActionButton startIcon={<EditIcon />} disabled={!!blocked} disabledReason={blocked} onClick={() => guard(async () => setOpen(true))}>
                {saved?.story?.outline ? t.edit : t.manual}
              </ActionButton>
            </>
          )}
          {proposal && proposal.status !== 'applied' && proposal.status !== 'running' && (
            <DestructiveButton
              label={t.discard}
              description={t.discardText}
              disabled={disabled}
              disabledReason={commonTexts.operationPending}
              onConfirm={() => void workflow.discard()}
            />
          )}
        </Stack>
        <ConfirmationDialog
          open={!!confirm}
          title={label}
          description={t.why}
          confirmAgent={{}}
          confirmLabel={label}
          onClose={() => setConfirm(null)}
          onConfirm={() => {
            setConfirm(null);
            guard(() => workflow.startStory(confirm === 'extract'));
          }}
        />
        {open && <StoryDialog key={ready ? proposal.id : project} project={project} saved={saved} workflow={workflow} close={() => setOpen(false)} />}
      </Stack>
    </Paper>
  );
}

/** Редакции агента неизменяемы. Ручная правка хранится отдельно от
 * замечания и публикуется только при явном утверждении показанного текста. */
function StoryDialog({ project, saved, workflow, close }: Pick<Props, 'project' | 'saved' | 'workflow'> & { close(): void }): ReactElement {
  const { notify } = useApp();
  const { view, error, pending } = workflow;
  const p = view?.proposal?.pass === 'story' && view.proposal.status === 'ready' ? view.proposal : null;
  const versions = p?.history?.versions ?? [];
  const selected = versions.find((v) => v.id === p?.id);
  const base = p ? p.before.scenes : saved;
  const current = storyText(base?.logline, base?.story?.outline);
  const initial = selected ? storyText(selected.logline, selected.outline) : current;
  const [manual, setManual] = useState<StoryText | null>(null);
  const [editing, setEditing] = useState(!p);
  const [comparison, setComparison] = useState(selected?.parentId || 'current');
  const [note, setNote] = useState(p?.history?.draft ?? '');
  const [revise, setRevise] = useState(!!note);
  const [confirm, setConfirm] = useState(false);
  const text = manual ?? initial;
  const backup = useDraftBackup({
    project,
    kind: 'story',
    ready: true,
    saved: initial,
    draft: text,
    dirty: !!manual,
    onRestore: (value) => {
      setManual(value);
      setEditing(true);
    },
    onError: (msg) => notify(msg, 'warning')
  });
  const versionName = (id: string) => (id && id !== 'current' ? t.version(versions.findIndex((v) => v.id === id) + 1) : t.current);
  const before = versions.find((v) => v.id === comparison) ?? current;
  const { summary, episodes } = text.outline;
  const incomplete = !text.logline.trim() || !summary.trim() || !episodes.length || episodes.some((ep) => !ep.music.trim() || !ep.action.trim());
  const blocked = pending ? commonTexts.operationPending : p?.stale ? p.message || scenarioTexts.workflow.proposalStale : null;
  const saveNote = async (id = p?.id) => !p || !id || (id === p.id && note === p.history?.draft) || workflow.saveRevision(p.id, id, note);
  // При закрытии приложения диалог может не получить onClose. Запись после
  // паузы не переводит форму в режим ожидания и не прерывает ввод.
  useEffect(() => {
    if (!p || pending || note === p.history?.draft) return;
    const timer = setTimeout(() => {
      void window.api.scenarioWorkflow.saveRevisionDraft(project, p.id, p.id, note).catch((reason) => notify(String(reason), 'warning'));
    }, 500);
    return () => clearTimeout(timer);
  }, [project, p, note, pending, notify]);
  const leave = async () => {
    if (!pending && (await saveNote())) close();
  };
  const apply = async () => {
    if (await (manual || !p ? workflow.approveStory(p?.id ?? '', text) : workflow.apply())) {
      backup.discard();
      close();
    }
  };
  const parts = base?.story?.previousParts ?? [];
  return (
    <Dialog open fullWidth maxWidth="md" onClose={() => void leave()}>
      <DialogTitle>{t.title}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2} inert={pending || undefined}>
          {backup.offer && <DraftRestoreAlert offer={backup.offer} onRestore={backup.restore} onDiscard={backup.discard} />}
          {!!parts.length && (
            <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
              {t.sources} · {parts.map((part, i) => `${i + 1}. ${part.title}`).join(' → ')}
            </Typography>
          )}
          {p && (
            <Stack direction="row" spacing={2}>
              <TextField fullWidth select label={t.choice} value={p.id} disabled={!!manual} onChange={(e) => void saveNote(e.target.value)}>
                {versions.map((v) => (
                  <MenuItem key={v.id} value={v.id}>
                    {versionName(v.id)}
                  </MenuItem>
                ))}
              </TextField>
              <TextField
                fullWidth
                select
                label={t.compareWith}
                value={comparison}
                onChange={(e) => {
                  setComparison(e.target.value);
                  setEditing(false);
                }}
              >
                <MenuItem value="current">{t.current}</MenuItem>
                {versions.map((v) => (
                  <MenuItem key={v.id} value={v.id}>
                    {versionName(v.id)}
                  </MenuItem>
                ))}
              </TextField>
            </Stack>
          )}
          {selected?.note && <Typography sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{selected.note}</Typography>}
          {editing ? (
            <StoryEditor value={text} onChange={setManual} />
          ) : (
            <StoryComparison
              key={comparison}
              before={before}
              after={text}
              left={versionName(comparison)}
              right={manual ? t.manualText : versionName(p?.id ?? '')}
            />
          )}
          <Stack direction="row" spacing={1}>
            <Button startIcon={editing ? <CompareArrowsIcon /> : <EditIcon />} onClick={() => setEditing(!editing)}>
              {editing ? t.compare : t.edit}
            </Button>
            {manual && (
              <DestructiveButton
                label={t.reset}
                description={t.resetText}
                onConfirm={() => {
                  setManual(null);
                  backup.discard();
                }}
              />
            )}
            {p && !manual && !revise && (
              <Button startIcon={<EditIcon />} onClick={() => setRevise(true)}>
                {t.revise}
              </Button>
            )}
          </Stack>
          {revise && p && (
            <Stack spacing={1}>
              <TextField multiline minRows={3} label={t.note} value={note} onChange={(e) => setNote(e.target.value)} />
              <AgentButton
                variant="outlined"
                sx={{ alignSelf: 'flex-start' }}
                disabled={!!blocked || !!manual || !note.trim()}
                disabledReason={blocked ?? (manual ? t.draft : scenarioTexts.revise.explainChanges)}
                onClick={() => setConfirm(true)}
              >
                {t.send}
              </AgentButton>
              <ConfirmationDialog
                open={confirm}
                title={t.send}
                description={t.revisionWhy}
                confirmAgent={{}}
                confirmLabel={t.send}
                onClose={() => setConfirm(false)}
                onConfirm={async () => {
                  setConfirm(false);
                  if ((await saveNote()) && (await workflow.startStory(false, p.id))) close();
                }}
              />
            </Stack>
          )}
        </Stack>
      </DialogContent>
      {error && <Alert severity="error">{error}</Alert>}
      <Alert severity={p?.stale ? 'warning' : 'info'}>{p?.stale ? p.message : t.effect}</Alert>
      <DialogActions>
        <ActionButton startIcon={<CancelOutlinedIcon />} disabled={pending} disabledReason={commonTexts.operationPending} onClick={() => void leave()}>
          {commonTexts.close}
        </ActionButton>
        <ActionButton
          variant="contained"
          startIcon={<CheckCircleIcon />}
          disabled={!!blocked || incomplete}
          disabledReason={blocked ?? t.incomplete}
          onClick={() => void apply()}
        >
          {t.apply}
        </ActionButton>
      </DialogActions>
    </Dialog>
  );
}
