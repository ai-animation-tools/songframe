import { useState, type ReactElement } from 'react';
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Paper, Stack, TextField, Typography } from '@mui/material';
import CompareArrowsIcon from '@mui/icons-material/CompareArrows';
import EditIcon from '@mui/icons-material/Edit';
import CheckCircleIcon from '@mui/icons-material/CheckCircle';
import CancelOutlinedIcon from '@mui/icons-material/CancelOutlined';
import { commonTexts } from '@shared/texts/common';
import { scenarioTexts } from '@shared/texts/scenario';
import type { ScenesFile } from '@shared/types';
import { CastEditor, CastMaterials } from './CastEditor';
import { ScenesSaveDialog, type ShotsSaveRequest } from '../../../components/ScenesSaveDialog';
import { castTexts } from '@shared/texts/cast';
import { castReview, validRenames, type CastDraft, type StoryDraft } from '../episodeBindings';
import { StoryBindingChanges } from './StoryBindingChanges';
import { ActionButton } from '../../../components/ActionButton';
import { AgentButton } from '../../../components/AgentButton';
import { AgentJobCard } from '../../../components/AgentJobCard';
import { DestructiveButton } from '../../../components/DestructiveButton';
import { ScenarioConfirmation } from './ScenarioConfirmation';
import { DraftRestoreAlert } from '../../../components/DraftRestoreAlert';
import { useDraftBackup } from '../../../hooks/useDraftBackup';
import { useProposalNote } from '../useProposalNote';
import { ProposalVersions } from './ProposalVersions';
import { ANCHORS } from '../../../components/linkTargets';
import { LinkedText } from '../../../components/LinkedText';
import { useApp } from '../../../state';
import type { useScenarioWorkflow } from '../useScenarioWorkflow';
import { StoryEditor, StoryComparison, storyText } from './StoryEditor';

const labels = (casting: boolean) => (casting ? { ...scenarioTexts.story, ...scenarioTexts.casting } : scenarioTexts.story);
interface Props {
  casting?: boolean;
  leaveReason?: string | null;
  project: string;
  saved: ScenesFile | null;
  workflow: ReturnType<typeof useScenarioWorkflow>;
  disabled: boolean;
  guard(action: () => Promise<unknown>, blockSave?: boolean): void;
}

/** Сюжет и кастинг доступны до разметки. Открытие ручного редактора и запуск агента
 * проходят через тот же выбор несохранённых правок, что и остальные проходы. */
export function StoryPanel({ casting = false, project, saved, workflow, disabled, guard, leaveReason }: Props): ReactElement {
  const { view, error } = workflow;
  const t = labels(casting);
  const stage = casting ? view?.castStage : null;
  const proposal = view?.proposal?.pass === (casting ? 'cast' : 'story') ? view.proposal : null;
  const ready = proposal?.status === 'ready';
  const [confirm, setConfirm] = useState<'new' | 'extract' | null>(null);
  const [open, setOpen] = useState(false);
  const start = !casting && (saved?.sequences.length || saved?.story?.outline) ? t.replace : t.start;
  const label = confirm === 'extract' ? t.extract : start;
  const blocked =
    disabled || !view
      ? commonTexts.operationPending
      : view.proposal?.status === 'ready'
        ? scenarioTexts.workflow.resolveProposal
        : casting
          ? stage?.problem || (!stage?.current ? commonTexts.operationPending : null)
          : null;
  if (casting && !saved?.story?.outline && !proposal)
    return (
      <Paper variant="outlined" data-anchor={ANCHORS.cast} tabIndex={-1} sx={{ p: 2 }}>
        <Typography variant="h6" component="h2">
          {t.title}
        </Typography>
        <Typography color="text.secondary">
          <LinkedText disabledReason={leaveReason} text={saved?.sequences.length ? scenarioTexts.steps.legacyCast : scenarioTexts.steps.castHelp} />
        </Typography>
      </Paper>
    );
  return (
    <Paper variant="outlined" data-anchor={casting ? ANCHORS.cast : ANCHORS.story} tabIndex={-1} sx={{ p: 2 }}>
      <Stack spacing={1.5}>
        <Typography variant="h6" component="h2">
          {t.title}
        </Typography>
        <Typography sx={{ overflowWrap: 'anywhere' }} color="text.secondary">
          {casting
            ? stage?.approved
              ? t.approved
              : saved?.story?.outline?.episodes
                  .map((ep) => [...new Set(ep.needs)].join(', '))
                  .filter(Boolean)
                  .join(' · ')
            : saved?.story?.outline
              ? saved.logline
              : t.noStory}
        </Typography>
        {stage?.approved && stage.current && !ready && (
          <CastMaterials stage={stage} value={{ cast: stage.current, bindings: saved?.story?.bindings ?? {} }} leaveReason={leaveReason} />
        )}
        {stage?.review && (
          <Alert severity="warning">
            {stage.review} {scenarioTexts.steps.castReview}
          </Alert>
        )}
        {!casting && view?.castStage?.problem && (
          <Alert severity="warning">
            {view.castStage.problem} {scenarioTexts.steps.storyReview}
          </Alert>
        )}
        {stage?.message && <Alert severity="warning">{stage.message}</Alert>}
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
              {!casting && !!saved?.sequences.length && (
                <AgentButton disabled={!!blocked} disabledReason={blocked} onClick={() => setConfirm('extract')}>
                  {t.extract}
                </AgentButton>
              )}
              <ActionButton startIcon={<EditIcon />} disabled={!!blocked} disabledReason={blocked} onClick={() => guard(async () => setOpen(true))}>
                {!casting && saved?.story?.outline ? t.edit : t.manual}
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
        <ScenarioConfirmation
          project={casting ? project : undefined}
          open={!!confirm}
          title={label}
          description={t.why}
          confirmLabel={label}
          onClose={() => setConfirm(null)}
          onConfirm={(paths) => {
            setConfirm(null);
            guard(() => (casting ? workflow.startCast(paths) : workflow.startStory(confirm === 'extract')));
          }}
        />
        {open && (
          <StoryDialog casting={casting} key={ready ? proposal.id : project} project={project} saved={saved} workflow={workflow} close={() => setOpen(false)} />
        )}
      </Stack>
    </Paper>
  );
}

/** Редакции агента неизменяемы. Ручная правка хранится отдельно от
 * замечания и публикуется только при явном утверждении показанной редакции. */
function StoryDialog({
  casting = false,
  project,
  saved,
  workflow,
  close
}: Pick<Props, 'casting' | 'project' | 'saved' | 'workflow'> & { close(): void }): ReactElement {
  const { notify, describeError } = useApp();
  const t = labels(casting);
  const { view, error } = workflow;
  const [impact, setImpact] = useState<ShotsSaveRequest | null>(null);
  const [evaluating, setEvaluating] = useState(false);
  const [impactError, setImpactError] = useState('');
  const busy = evaluating || workflow.pending;
  const stage = casting ? view?.castStage : null;
  const p = view?.proposal?.pass === (casting ? 'cast' : 'story') && view.proposal.status === 'ready' ? view.proposal : null;
  const history = stage ?? p?.history;
  const versions = history?.versions ?? [];
  const selected = versions.find((v) => v.id === p?.id);
  const base = p ? p.before.scenes : saved;
  const current: CastDraft | StoryDraft = casting
    ? {
        cast: (p ? p.before.cast : stage?.current) ?? { schema_version: 1 as const, entities: [], properties: {} },
        bindings: base?.story?.bindings ?? {}
      }
    : storyText(base?.logline, base?.story?.outline);
  const initial: CastDraft | StoryDraft = selected
    ? 'cast' in selected
      ? { cast: selected.cast, bindings: selected.bindings }
      : storyText(selected.logline, selected.outline)
    : current;
  const [manual, setManual] = useState<StoryDraft | CastDraft | null>(null);
  const [editing, setEditing] = useState(!p);
  const [comparison, setComparison] = useState(selected?.parentId || 'current');
  const { note, setNote, saveNote, saving } = useProposalNote(project, p?.id, history?.draft, busy, workflow.saveRevision);
  const pending = busy || saving;
  const [revise, setRevise] = useState(!!note);
  const [confirm, setConfirm] = useState(false);
  const text = manual ?? initial;
  const changeStory = (value: StoryDraft) => {
    const renames = validRenames(base?.story, value);
    setManual({ ...value, renames: renames.length ? renames : undefined });
  };
  const backup = useDraftBackup<CastDraft | StoryDraft>({
    project,
    kind: casting ? 'cast' : 'story',
    ready: true,
    saved: initial,
    draft: text,
    dirty: !!manual,
    onRestore: (value) => {
      if ('cast' in value) setManual(value);
      else changeStory(value);
      setEditing(true);
    },
    onError: (msg) => notify(msg, 'warning')
  });
  const versionName = (id: string) => (id && id !== 'current' ? t.version(versions.findIndex((v) => v.id === id) + 1) : t.current);
  const before = versions.find((v) => v.id === comparison) ?? current;
  const review = 'cast' in text && 'cast' in current && base?.story?.outline ? castReview(text, base.story.outline, current.cast) : null;
  const incomplete =
    'cast' in text
      ? !review || review.incomplete
      : !text.logline.trim() ||
        !text.outline.summary.trim() ||
        !text.outline.episodes.length ||
        text.outline.episodes.some((ep) => !ep.music.trim() || !ep.action.trim());
  const blocked = pending ? commonTexts.operationPending : p?.stale ? p.message || scenarioTexts.workflow.proposalStale : stage?.problem || null;
  const leave = async () => {
    if (!pending && (await saveNote())) close();
  };
  const apply = async (keep: string[] = []) => {
    let ok = false;
    if ('cast' in text) {
      if (!review) return;
      setImpactError('');
      setEvaluating(true);
      try {
        const result = impact ?? (await window.api.cast.saveImpact(project, review.cast));
        if (!impact && result.shots.some((s) => s.produced && !s.nothingToKeep)) {
          setImpact({ ...result, mode: 'production' });
          return;
        }
        setImpact(null);
        ok = await workflow.approveCast({ id: p?.id ?? '', ...text, cast: review.cast, keep, productionVersion: result.productionVersion });
      } catch (reason) {
        setImpactError(describeError(reason));
      } finally {
        setEvaluating(false);
      }
    } else ok = await (manual || !p ? workflow.approveStory(p?.id ?? '', text) : workflow.apply());
    if (ok) {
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
            <ProposalVersions
              versions={versions}
              selected={p.id}
              comparison={comparison}
              current={t.current}
              disabled={!!manual || pending}
              onSelect={(id) => void saveNote(id)}
              onCompare={(id) => {
                setComparison(id);
                setEditing(false);
              }}
            />
          )}
          {selected?.note && <Typography sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{selected.note}</Typography>}
          {casting && p?.explanation && <Alert severity="info">{p.explanation}</Alert>}
          {casting && !!p?.warnings.length && (
            <Alert severity="warning">
              {scenarioTexts.casting.conflicts}
              {p.warnings.map((w, i) => (
                <div key={i}>{w}</div>
              ))}
            </Alert>
          )}
          {'cast' in text ? (
            stage &&
            review &&
            base?.story?.outline &&
            'cast' in before && (
              <CastEditor
                key={comparison}
                stage={stage}
                review={review}
                outline={base.story.outline}
                editing={editing}
                value={text}
                before={before}
                left={versionName(comparison)}
                right={manual ? t.manualText : versionName(p?.id ?? '')}
                onChange={setManual}
              />
            )
          ) : editing ? (
            <StoryEditor value={text} onChange={changeStory} />
          ) : (
            <StoryComparison
              key={comparison}
              before={'outline' in before ? before : storyText()}
              after={text}
              left={versionName(comparison)}
              right={manual ? t.manualText : versionName(p?.id ?? '')}
            />
          )}
          {'outline' in text && base?.story?.outline && (
            <StoryBindingChanges saved={base.story} value={text} cast={view?.castStage?.current ?? p?.before.cast} onChange={changeStory} />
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
              <ScenarioConfirmation
                project={casting ? project : undefined}
                open={confirm}
                title={t.send}
                description={t.revisionWhy}
                confirmLabel={t.send}
                onClose={() => setConfirm(false)}
                onConfirm={async (paths) => {
                  setConfirm(false);
                  if ((await saveNote()) && (await (casting ? workflow.startCast(paths, p.id) : workflow.startStory(false, p.id)))) close();
                }}
              />
            </Stack>
          )}
        </Stack>
      </DialogContent>
      <ScenesSaveDialog
        request={impact}
        busy={pending}
        description={castTexts.saveDescription}
        onConfirm={(keep) => void apply(keep)}
        onClose={() => setImpact(null)}
      />
      {(impactError || error) && <Alert severity="error">{impactError || error}</Alert>}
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
