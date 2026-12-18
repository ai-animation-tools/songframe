import type { ReactElement } from 'react';
import { Stack, TextField, MenuItem } from '@mui/material';
import { scenarioTexts } from '@shared/texts/scenario';

/** Выбранную версию можно применить или доработать. Выбор левой колонки
 * меняет только сравнение и остаётся локальным для окна. */
export function ProposalVersions({
  versions,
  selected,
  comparison,
  current,
  disabled,
  onSelect,
  onCompare
}: {
  versions: readonly { id: string }[];
  selected: string;
  comparison: string;
  current: string;
  disabled: boolean;
  onSelect(id: string): void;
  onCompare(id: string): void;
}): ReactElement {
  const t = scenarioTexts.story;
  const options = versions.map((v, i) => (
    <MenuItem key={v.id} value={v.id}>
      {t.version(i + 1)}
    </MenuItem>
  ));
  return (
    <Stack direction="row" spacing={2}>
      <TextField fullWidth select label={t.choice} value={selected} disabled={disabled} onChange={(e) => onSelect(e.target.value)}>
        {options}
      </TextField>
      <TextField fullWidth select label={t.compareWith} value={comparison} onChange={(e) => onCompare(e.target.value)}>
        <MenuItem value="current">{current}</MenuItem>
        {options}
      </TextField>
    </Stack>
  );
}
