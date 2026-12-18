import { Accordion, AccordionSummary, AccordionDetails, Alert, MenuItem, Stack, TextField, Typography } from '@mui/material';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import { LinkedText } from '../../../components/LinkedText';
import type { ReactElement } from 'react';
import { castTexts } from '@shared/texts/cast';
import { scenarioTexts } from '@shared/texts/scenario';
import type { CastText, CastStage } from '@shared/scenario-workflow';
import type { CastEntity, StoryOutline } from '@shared/types';
import { ScenarioComparison } from './ScenarioComparison';
import { ScenarioCastComparison } from './ScenarioCastComparison';

const t = scenarioTexts.casting;

/** Одна связь действует во всех эпизодах с тем же требованием. Материалы
 * неучаствующих карточек не входят в список подготовки. */
export function CastEditor({
  stage,
  outline,
  value,
  before,
  left,
  right,
  editing,
  onChange
}: {
  stage: CastStage;
  outline: StoryOutline;
  value: CastText;
  before: CastText;
  left: string;
  right: string;
  editing: boolean;
  onChange(value: CastText): void;
}): ReactElement {
  const { cast, bindings } = value;
  const find = (text: CastText, need: string) => text.cast.entities.find((e) => e.id === text.bindings[need]);
  const label = (e: CastEntity) => t.card(e.name, e.id);
  const bound = (text: CastText, need: string) => {
    const e = find(text, need);
    return e ? label(e) : t.choose;
  };
  const missing = [...new Set(outline.episodes.flatMap((ep) => ep.needs))].filter((need) => !find(value, need));
  const used = new Set(Object.values(bindings));
  const update = (entity: CastEntity, patch: Partial<CastEntity>) =>
    onChange({ ...value, cast: { ...cast, entities: cast.entities.map((e) => (e === entity ? { ...e, ...patch } : e)) } });
  return (
    <Stack spacing={2} sx={{ overflowWrap: 'anywhere' }}>
      {missing.length ? (
        <Alert severity="warning">
          {missing.map((need) => (
            <div key={need}>{t.missing(need)}</div>
          ))}
          {cast.entities.every((e) => e.kind === 'world') && t.noCards}
        </Alert>
      ) : (
        <Alert severity="success">{t.available}</Alert>
      )}
      <CastMaterials value={value} stage={stage} />
      <Typography variant="h6">{t.bindings}</Typography>
      {outline.episodes.map((ep) => (
        <Stack key={ep.id} spacing={1}>
          <Typography variant="subtitle2">
            {ep.music} · {ep.action}
          </Typography>
          {editing ? (
            [...new Set(ep.needs)].map((need) => (
              <TextField
                key={need}
                select
                label={need}
                value={find(value, need)?.id ?? ''}
                onChange={(event) => onChange({ ...value, bindings: { ...bindings, [need]: event.target.value } })}
              >
                {cast.entities.map((e) => (
                  <MenuItem key={e.id} value={e.id}>
                    {label(e)}
                  </MenuItem>
                ))}
              </TextField>
            ))
          ) : (
            <ScenarioComparison
              title={ep.id}
              defaultExpanded
              left={left}
              right={right}
              fields={ep.needs.map((need) => ({ label: need, before: bound(before, need), after: bound(value, need) }))}
            />
          )}
        </Stack>
      ))}
      {editing ? (
        cast.entities.map((e) => {
          const linked = stage.references.includes(e.id);
          return (
            <Accordion key={e.id} disableGutters variant="outlined" defaultExpanded={used.has(e.id)}>
              <AccordionSummary expandIcon={<ExpandMoreIcon />}>{label(e)}</AccordionSummary>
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
  const used = new Set(Object.values(bindings));
  const materials = cast.entities
    .filter((e) => used.has(e.id) && e.kind !== 'world')
    .flatMap((e) => {
      const items = [...(!e.images.length ? [t.image] : []), ...(e.kind === 'location' && !stage.locations.includes(e.id) ? [t.scheme] : [])];
      return items.length ? [`${e.name} · ${items.join(', ')}`] : [];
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
