import { Accordion, AccordionSummary, AccordionDetails, Alert, Autocomplete, Button, Stack, TextField, Typography } from '@mui/material';
import RestoreIcon from '@mui/icons-material/Restore';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import { LinkedText } from '../../../components/LinkedText';
import type { ReactElement } from 'react';
import { castTexts } from '@shared/texts/cast';
import { scenarioTexts } from '@shared/texts/scenario';
import type { CastText, CastStage } from '@shared/scenario-workflow';
import type { CastEntity, StoryOutline } from '@shared/types';
import { DestructiveButton } from '../../../components/DestructiveButton';
import { assigned, cardName, compareAssignments, usedCards, type CastDraft, type castReview } from '../episodeBindings';
import { ScenarioCastComparison } from './ScenarioCastComparison';

const t = scenarioTexts.casting;

/** Каждое требование относится к своему эпизоду. Повторы внутри него
 * используют один выбор. Редакции агента и проект при этом не меняются. */
export function CastEditor({
  stage,
  outline,
  value,
  review,
  before,
  left,
  right,
  editing,
  onChange
}: {
  stage: CastStage;
  outline: StoryOutline;
  value: CastDraft;
  review: ReturnType<typeof castReview>;
  before: CastText;
  left: string;
  right: string;
  editing: boolean;
  onChange(value: CastDraft): void;
}): ReactElement {
  const { bindings, rejected = [] } = value;
  const { cast, used, missing, unassigned, incomplete } = review;
  const label = (id: string) => cardName(cast, id);
  const update = (entity: CastEntity, patch: Partial<CastEntity>) =>
    onChange({ ...value, cast: { ...value.cast, entities: value.cast.entities.map((e) => (e === entity ? { ...e, ...patch } : e)) } });
  return (
    <Stack spacing={2} sx={{ overflowWrap: 'anywhere' }}>
      {incomplete ? (
        <Alert severity="warning">
          {missing.map(({ index, need }) => (
            <div key={JSON.stringify([index, need])}>{t.missing(index + 1, need)}</div>
          ))}
          {unassigned.map((e) => (
            <Stack key={e.id} direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
              <Typography variant="body2">{t.unassigned(label(e.id))}</Typography>
              {editing && (
                <DestructiveButton
                  label={t.reject(label(e.id))}
                  description={t.rejectEffect}
                  confirmLabel={t.rejectConfirm}
                  onConfirm={() => onChange({ ...value, rejected: [...rejected, e.id] })}
                />
              )}
            </Stack>
          ))}
          {!!missing.length && cast.entities.every((e) => e.kind === 'world') && t.noCards}
        </Alert>
      ) : (
        <Alert severity="success">{t.available}</Alert>
      )}
      {!!rejected.length && (
        <Alert severity="info">
          {rejected.map((id) => (
            <Stack key={id} direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
              <Typography variant="body2">{t.rejected(cardName(value.cast, id))}</Typography>
              {editing && (
                <Button startIcon={<RestoreIcon />} onClick={() => onChange({ ...value, rejected: rejected.filter((other) => other !== id) })}>
                  {t.restore(cardName(value.cast, id))}
                </Button>
              )}
            </Stack>
          ))}
        </Alert>
      )}
      <CastMaterials value={value} stage={stage} />
      <Typography variant="h6">{t.bindings}</Typography>
      {!editing && (
        <Typography variant="body2" color="text.secondary">
          {left} → {right}
        </Typography>
      )}
      {outline.episodes.map((ep, index) => (
        <Stack key={ep.id} spacing={1.5} role="group" aria-label={scenarioTexts.story.episode(index + 1)}>
          <Typography variant="subtitle2">
            {scenarioTexts.story.episode(index + 1)} · {ep.music} · {ep.action}
          </Typography>
          {[...new Set(ep.needs)].map((need) => {
            if (editing)
              return (
                <Autocomplete
                  key={need}
                  multiple
                  disableClearable
                  filterSelectedOptions
                  size="small"
                  options={cast.entities.map((e) => e.id)}
                  getOptionLabel={label}
                  noOptionsText={t.noOptions}
                  value={assigned(bindings, ep.id, need)}
                  onChange={(_, ids) => onChange({ ...value, bindings: { ...bindings, [ep.id]: { ...bindings[ep.id], [need]: ids } } })}
                  renderInput={(params) => <TextField {...params} label={need} />}
                  sx={{ '& .MuiChip-root': { height: 'auto' }, '& .MuiChip-label': { whiteSpace: 'normal' } }}
                />
              );
            const { kept, added, removed } = compareAssignments(before.bindings, bindings, ep.id, need);
            return (
              <Stack key={need}>
                <Typography variant="subtitle2">{need}</Typography>
                {!!kept.length && <Typography variant="body2">{t.kept(kept.map(label).join(', '))}</Typography>}
                {!!added.length && (
                  <Typography variant="body2" color="success.main">
                    {t.added(added.map(label).join(', '))}
                  </Typography>
                )}
                {!!removed.length && (
                  <Typography variant="body2" color="warning.main">
                    {t.removed(removed.map((id) => cardName(before.cast, id)).join(', '))}
                  </Typography>
                )}
                {!kept.length && !added.length && (
                  <Typography variant="body2" color="text.secondary">
                    {t.choose}
                  </Typography>
                )}
              </Stack>
            );
          })}
        </Stack>
      ))}
      {editing ? (
        cast.entities.map((e) => {
          const linked = stage.references.includes(e.id);
          return (
            <Accordion key={e.id} disableGutters variant="outlined" defaultExpanded={used.has(e.id)}>
              <AccordionSummary expandIcon={<ExpandMoreIcon />}>{label(e.id)}</AccordionSummary>
              <AccordionDetails>
                <Stack spacing={1.5}>
                  <TextField multiline label={castTexts.role} value={e.role} onChange={(event) => update(e, { role: event.target.value })} />
                  <TextField
                    multiline
                    label={castTexts.appearance}
                    value={e.appearance}
                    helperText={linked ? t.source : undefined}
                    slotProps={{ input: { readOnly: linked } }}
                    onChange={(event) => update(e, { appearance: event.target.value })}
                  />
                  <Typography variant="subtitle2">{castTexts.initialState}</Typography>
                  {cast.properties[e.kind]?.map((prop) => (
                    <TextField
                      multiline
                      key={prop.key}
                      label={prop.label}
                      placeholder={prop.hint}
                      value={Object.hasOwn(e.initial_state, prop.key) ? e.initial_state[prop.key] : ''}
                      onChange={(event) => update(e, { initial_state: { ...e.initial_state, [prop.key]: event.target.value } })}
                    />
                  ))}
                </Stack>
              </AccordionDetails>
            </Accordion>
          );
        })
      ) : (
        <ScenarioCastComparison before={before.cast} after={cast} left={left} right={right} />
      )}
    </Stack>
  );
}

/** Список остаётся на странице после утверждения состава. */
export function CastMaterials({ value, stage, leaveReason }: { value: CastText; stage: CastStage; leaveReason?: string | null }): ReactElement | null {
  const { cast, bindings } = value;
  const used = usedCards(bindings);
  const materials = cast.entities
    .filter((e) => used.has(e.id) && e.kind !== 'world')
    .flatMap((e) => {
      const items = [...(!e.images.length ? [t.image] : []), ...(e.kind === 'location' && !stage.locations.includes(e.id) ? [t.scheme] : [])];
      return items.length ? [`${t.card(e.name, e.id)} · ${items.join(', ')}`] : [];
    });
  return materials.length ? (
    <Alert severity="info" sx={{ overflowWrap: 'anywhere' }}>
      {t.preparation}
      {materials.map((item, index) => (
        <div key={index}>{item}</div>
      ))}
      {leaveReason !== undefined && <LinkedText text={scenarioTexts.steps.optional} disabledReason={leaveReason} />}
    </Alert>
  ) : null;
}
