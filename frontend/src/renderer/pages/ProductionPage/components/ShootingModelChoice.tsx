/** Выбор модели для текущего способа съёмки. Совместимость и условия сообщает Go. */
import type { ReactElement } from 'react';
import { MenuItem, Stack, TextField, Typography } from '@mui/material';
import type { ProductionShootingMethod, ProductionShootingOption } from '@shared/production-workflow';
import { productionTexts } from '@shared/texts/production';

const texts = productionTexts.shootingChoice;

export function shootingMethodLabel(method: ProductionShootingMethod): string {
  switch (method) {
    case 'sheet':
      return productionTexts.sheet.method;
    case 'replace':
    case 'motion':
      return productionTexts.videoGuide[method];
    default:
      return productionTexts.referencesMethod[method];
  }
}

export function shootingModelProblem(options: ProductionShootingOption[], method: ProductionShootingMethod, value: string): string | null {
  if (!value) return null;
  const selected = options.find((option) => option.method === method && option.model === value);
  return selected ? selected.unavailable || null : texts.changed;
}

export function ShootingModelChoice({
  options,
  method,
  value,
  disabled,
  onChange
}: {
  options: ProductionShootingOption[];
  method: ProductionShootingMethod;
  value: string;
  disabled: boolean;
  onChange(model: string): void;
}): ReactElement | null {
  const relevant = options.filter((option) => option.method === method);
  if (!relevant.length && !value) return null;
  const selected = relevant.find((option) => option.model === value);
  const modelOptions = relevant.filter((option) => option.model);
  const problem = shootingModelProblem(options, method, value);
  const methodReason = relevant.find((option) => !option.model)?.unavailable;
  if (!modelOptions.length && !value)
    return methodReason ? (
      <Typography variant="body2" color="text.secondary">
        {methodReason}
      </Typography>
    ) : null;

  return (
    <TextField
      label={texts.model}
      value={value}
      select
      size="small"
      disabled={disabled}
      error={!!problem}
      helperText={problem ?? selected?.condition ?? methodReason ?? texts.autoHint}
      sx={{ width: '100%', maxWidth: 480 }}
      slotProps={{
        select: {
          renderValue: (model) => (model === '' ? texts.auto : String(model)),
          displayEmpty: true,
          MenuProps: { slotProps: { paper: { sx: { maxWidth: 520 } } } }
        },
        inputLabel: { shrink: true }
      }}
      onChange={(event) => onChange(event.target.value)}
    >
      <MenuItem value="">{texts.auto}</MenuItem>
      {value && !selected ? (
        <MenuItem value={value} disabled>
          {value}
        </MenuItem>
      ) : null}
      {modelOptions.map((option) => (
        <MenuItem key={option.id} value={option.model} disabled={!!option.unavailable} sx={{ whiteSpace: 'normal' }}>
          <Stack gap={0.25}>
            <Typography variant="body2">{option.model}</Typography>
            {option.unavailable || option.condition ? (
              <Typography variant="caption" color="text.secondary">
                {option.unavailable || option.condition}
              </Typography>
            ) : null}
          </Stack>
        </MenuItem>
      ))}
    </TextField>
  );
}
