import { productionTexts } from '@shared/texts/production';
import { useId, type ReactElement } from 'react';
import { Stack, Table, TableBody, TableCell, TableRow, Typography } from '@mui/material';
import { mediaLookParameter, mediaParameterLabel } from '@shared/media-providers';
import type { SavedLookUse } from '@shared/saved-looks';
import { ReadableValue } from '../../../components/ReadableValue';

interface ParameterProps {
  parameters: Record<string, unknown>;
  provider?: string | null;
  /** Образы запроса: имена для строки «Образы» там, где отдельного блока образов нет. */
  looks?: SavedLookUse[];
  /** Окно уже показывает образы отдельным блоком: служебный параметр образов в таблицу не попадает. */
  looksShown?: boolean;
}

/** Имена образов из служебного значения параметра провайдера (JSON-массив с bindName); не разобралось — null. */
function lookNamesFrom(value: unknown): string[] | null {
  let items = value;
  if (typeof value === 'string') {
    try {
      items = JSON.parse(value);
    } catch {
      return null;
    }
  }
  if (!Array.isArray(items)) return null;
  const names = items.map((item) => (item && typeof item === 'object' ? (item as { bindName?: unknown }).bindName : undefined));
  return names.every((name) => typeof name === 'string' && name) ? (names as string[]) : null;
}

/** Строки показа: подпись и значение; служебный параметр образов скрыт или заменён строкой «Образы» с именами. */
function parameterRows({ parameters, provider, looks, looksShown }: ParameterProps): { name: string; label: string; value: unknown }[] {
  const lookParameter = mediaLookParameter(provider);
  const rows: { name: string; label: string; value: unknown }[] = [];
  for (const [name, value] of Object.entries(parameters)) {
    if (name !== lookParameter) {
      rows.push({ name, label: mediaParameterLabel(provider, name), value });
    } else if (!looksShown) {
      const names = looks?.length ? looks.map((look) => look.name) : lookNamesFrom(value);
      rows.push({ name, label: productionTexts.requestParameters.looks, value: names ? names.join(', ') : value });
    }
  }
  return rows;
}

/** Строки параметров общей таблицы запроса: подпись из реестра провайдера, вложенный JSON читается целиком. */
export function RequestParameterRows(props: ParameterProps): ReactElement {
  return (
    <>
      {parameterRows(props).map(({ name, label, value }) => (
        <TableRow key={name}>
          <TableCell component="th" scope="row">
            {label}
          </TableCell>
          <TableCell>
            <ReadableValue value={value} />
          </TableCell>
        </TableRow>
      ))}
    </>
  );
}

/** Параметры отдельным блоком: подтверждение отправки и предложение агента. */
export function RequestParameters(props: ParameterProps): ReactElement {
  const labelId = useId();
  const entries = parameterRows(props);
  return (
    <Stack component="section" spacing={1} aria-labelledby={labelId} sx={{ minWidth: 0 }}>
      <Typography id={labelId} component="h3" variant="subtitle2">
        {productionTexts.requestParameters.heading}
      </Typography>
      {entries.length ? (
        <Table size="small" aria-labelledby={labelId} sx={{ tableLayout: 'fixed', width: '100%' }}>
          <TableBody>
            {entries.map(({ name, label, value }) => (
              <TableRow key={name}>
                <TableCell component="th" scope="row" sx={{ width: '35%', verticalAlign: 'top', overflowWrap: 'anywhere', pl: 0 }}>
                  {label}
                </TableCell>
                <TableCell sx={{ verticalAlign: 'top', overflowWrap: 'anywhere', pr: 0 }}>
                  <ReadableValue value={value} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      ) : (
        <Typography variant="body2" color="text.secondary">
          {productionTexts.requestParameters.empty}
        </Typography>
      )}
    </Stack>
  );
}
