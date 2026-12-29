import type { ReactElement } from 'react';
import { Button, Stack, TextField, Typography } from '@mui/material';
import ArrowUpwardIcon from '@mui/icons-material/ArrowUpward';
import ArrowDownwardIcon from '@mui/icons-material/ArrowDownward';
import AddIcon from '@mui/icons-material/Add';
import RemoveCircleOutlineIcon from '@mui/icons-material/RemoveCircleOutline';
import type { StoryText } from '@shared/scenario-workflow';
import type { StoryDraft } from '../episodeBindings';
import type { StoryOutline } from '@shared/types';
import { scenarioTexts } from '@shared/texts/scenario';
import { ActionIconButton } from '../../../components/ActionIconButton';
import { DestructiveButton } from '../../../components/DestructiveButton';
import { moveItem } from '../../../moveItem';
import { ScenarioComparison } from './ScenarioComparison';

const t = scenarioTexts.story;
type Episode = StoryOutline['episodes'][number];

/** Поля редактора принадлежат только сюжету. Расширения документа
 * переносит Go по ключу эпизода даже после перестановки строк. */
export function storyText(logline = '', outline?: StoryOutline): StoryText {
  return {
    logline,
    outline: {
      summary: outline?.summary ?? '',
      questions: outline?.questions ?? [],
      episodes: (outline?.episodes ?? []).map(({ id, action, music, needs }) => ({ id, action, music, needs }))
    }
  };
}

/** Эпизоды следуют за песней без временных границ и кодов постановки. */
export function StoryEditor({ value, onChange }: { value: StoryDraft; onChange(text: StoryDraft): void }): ReactElement {
  const { outline } = value;
  const { episodes } = outline;
  const patch = (change: Partial<StoryOutline>) => onChange({ ...value, outline: { ...outline, ...change } });
  const update = (index: number, change: Partial<Episode>) => patch({ episodes: episodes.map((item, i) => (index === i ? { ...item, ...change } : item)) });
  const lines = (text: string) => (text ? text.split('\n') : []);
  return (
    <Stack spacing={2}>
      <TextField label={scenarioTexts.fields.logline} multiline value={value.logline} onChange={(e) => onChange({ ...value, logline: e.target.value })} />
      <TextField label={t.summary} multiline minRows={3} value={outline.summary} onChange={(e) => patch({ summary: e.target.value })} />
      {episodes.map((ep, i) => (
        <Stack spacing={1.5} key={ep.id}>
          <Stack direction="row" sx={{ alignItems: 'center' }}>
            <Typography variant="subtitle1" sx={{ flex: 1 }}>
              {t.episode(i + 1)}
            </Typography>
            <ActionIconButton aria-label={t.up(i + 1)} disabled={i === 0} onClick={() => patch({ episodes: moveItem(episodes, i, -1) })}>
              <ArrowUpwardIcon />
            </ActionIconButton>
            <ActionIconButton aria-label={t.down(i + 1)} disabled={i === episodes.length - 1} onClick={() => patch({ episodes: moveItem(episodes, i, 1) })}>
              <ArrowDownwardIcon />
            </ActionIconButton>
            <DestructiveButton
              icon
              label={t.remove(i + 1)}
              description={t.removal}
              onConfirm={() => patch({ episodes: episodes.filter((item) => item.id !== ep.id) })}
            >
              <RemoveCircleOutlineIcon />
            </DestructiveButton>
          </Stack>
          <TextField label={t.music} value={ep.music} onChange={(e) => update(i, { music: e.target.value })} />
          <TextField label={t.action} multiline minRows={2} value={ep.action} onChange={(e) => update(i, { action: e.target.value })} />
          <TextField label={t.needs} helperText={t.lines} multiline value={ep.needs.join('\n')} onChange={(e) => update(i, { needs: lines(e.target.value) })} />
        </Stack>
      ))}
      <Button
        startIcon={<AddIcon />}
        sx={{ alignSelf: 'flex-start' }}
        onClick={() => patch({ episodes: [...episodes, { id: crypto.randomUUID(), music: '', action: '', needs: [] }] })}
      >
        {t.add}
      </Button>
      <TextField
        label={t.questions}
        multiline
        helperText={t.lines}
        value={outline.questions.join('\n')}
        onChange={(e) => patch({ questions: lines(e.target.value) })}
      />
    </Stack>
  );
}

/** Сравниваем по устойчивому ключу. Перестановка меняет позицию, а не действие. */
export function StoryComparison({ before, after, left, right }: { before: StoryText; after: StoryText; left: string; right: string }): ReactElement {
  const a = before.outline,
    b = after.outline;
  const ids = new Set([...b.episodes, ...a.episodes].map((ep) => ep.id));
  const columns = { left, right };
  return (
    <Stack spacing={1}>
      <ScenarioComparison
        {...columns}
        title={t.title}
        defaultExpanded
        fields={[
          { label: scenarioTexts.fields.logline, before: before.logline, after: after.logline },
          { label: t.summary, before: a.summary, after: b.summary },
          { label: t.questions, before: a.questions, after: b.questions }
        ]}
      />
      {[...ids].map((id) => {
        const i = a.episodes.findIndex((ep) => ep.id === id),
          j = b.episodes.findIndex((ep) => ep.id === id);
        const first = a.episodes[i],
          second = b.episodes[j];
        return (
          <ScenarioComparison
            {...columns}
            key={id}
            title={t.episode((j < 0 ? i : j) + 1)}
            fields={[
              { label: t.position, before: i < 0 ? null : i + 1, after: j < 0 ? null : j + 1 },
              { label: t.music, before: first?.music, after: second?.music },
              { label: t.action, before: first?.action, after: second?.action },
              { label: t.needs, before: first?.needs, after: second?.needs }
            ]}
          />
        );
      })}
    </Stack>
  );
}
