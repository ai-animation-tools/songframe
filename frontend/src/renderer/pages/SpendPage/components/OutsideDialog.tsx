/**
 * Окно строки расхода вне приложения: дата, вид, сумма, единица, сервис (для кредитов) и примечание.
 * Черновик не теряется от случайного закрытия: окно закрывается только кнопкой «Отмена»; во время записи она заблокирована.
 * Проверки повторяют правила Go: сумма — целое больше нуля, сервис обязателен для кредитов, примечание обязательно.
 */
import { useState, type ReactElement } from 'react';
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, Stack, TextField } from '@mui/material';
import CancelOutlinedIcon from '@mui/icons-material/CancelOutlined';
import SaveIcon from '@mui/icons-material/Save';
import { MEDIA_PROVIDERS, MEDIA_PROVIDER_IDS } from '@shared/media-providers';
import { spendTexts } from '@shared/texts/spend';
import type { SpendOutside } from '@shared/types';

const texts = spendTexts.dialog;
const UNITS = Object.keys(texts.units) as (keyof typeof texts.units)[];
const KINDS = Object.keys(texts.kinds) as SpendOutside['kind'][];

/** Сервисы, чьи кредиты можно внести: платные сервисы реестра для вида; прежний сервис строки остаётся в списке. */
function creditProviders(kind: SpendOutside['kind'], current: string): string[] {
  const ids: string[] = MEDIA_PROVIDER_IDS.filter((id) => MEDIA_PROVIDERS[id].paid && MEDIA_PROVIDERS[id].kinds.includes(kind));
  return current && !ids.includes(current) ? [...ids, current] : ids;
}

/** Сегодняшний день ГГГГ-ММ-ДД по местному времени. */
function today(): string {
  const now = new Date();
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`;
}

export function OutsideDialog({
  initial,
  busy,
  error,
  onSave,
  onCancel
}: {
  /** Строка для правки; null — новая. */
  initial: SpendOutside | null;
  busy: boolean;
  /** Ошибка записи, видимая в окне, пока черновик цел. */
  error: ReactElement | null;
  onSave(value: SpendOutside): void;
  onCancel(): void;
}): ReactElement {
  const [date, setDate] = useState(initial?.date ?? today());
  const [kind, setKind] = useState<SpendOutside['kind']>(initial?.kind ?? 'video');
  const [amount, setAmount] = useState(initial ? String(initial.amount) : '');
  const [unit, setUnit] = useState(initial?.unit ?? 'credits');
  const [provider, setProvider] = useState(initial?.provider ?? '');
  const [note, setNote] = useState(initial?.note ?? '');

  const value = Number(amount);
  const amountValid = amount.trim() !== '' && Number.isInteger(value) && value > 0;
  const credits = unit === 'credits';
  const providers = creditProviders(kind, provider);
  const valid = !!date && amountValid && (!credits || !!provider) && note.trim() !== '';

  return (
    <Dialog open maxWidth="sm" fullWidth aria-labelledby="spend-outside-title">
      <DialogTitle id="spend-outside-title">{initial ? texts.editTitle : texts.addTitle}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2} sx={{ pt: 1 }}>
          {error}
          <Stack direction="row" spacing={2}>
            <TextField
              required
              type="date"
              size="small"
              label={texts.date}
              value={date}
              onChange={(event) => setDate(event.target.value)}
              error={!date}
              helperText={!date ? texts.dateRequired : undefined}
              slotProps={{ inputLabel: { shrink: true } }}
              sx={{ flex: 1 }}
            />
            <TextField
              select
              size="small"
              label={texts.kind}
              value={kind}
              onChange={(event) => setKind(event.target.value as SpendOutside['kind'])}
              sx={{ flex: 1 }}
            >
              {KINDS.map((item) => (
                <MenuItem key={item} value={item}>
                  {texts.kinds[item]}
                </MenuItem>
              ))}
            </TextField>
          </Stack>
          <Stack direction="row" spacing={2} sx={{ alignItems: 'flex-start' }}>
            <TextField
              required
              type="number"
              size="small"
              label={texts.amount}
              value={amount}
              onChange={(event) => setAmount(event.target.value)}
              error={amount.trim() !== '' && !amountValid}
              helperText={amount.trim() !== '' && !amountValid ? texts.amountInvalid : undefined}
              slotProps={{ htmlInput: { min: 1, step: 1 } }}
              sx={{ flex: 1 }}
            />
            <TextField select size="small" label={texts.unit} value={unit} onChange={(event) => setUnit(event.target.value)} sx={{ flex: 1 }}>
              {UNITS.map((item) => (
                <MenuItem key={item} value={item}>
                  {texts.units[item]}
                </MenuItem>
              ))}
            </TextField>
          </Stack>
          {credits ? (
            <TextField
              select
              required
              size="small"
              label={texts.provider}
              value={provider}
              onChange={(event) => setProvider(event.target.value)}
              error={!provider}
              helperText={!provider ? texts.providerRequired : undefined}
            >
              {providers.map((id) => (
                <MenuItem key={id} value={id}>
                  {MEDIA_PROVIDERS[id]?.title ?? id}
                </MenuItem>
              ))}
            </TextField>
          ) : null}
          <TextField
            required
            multiline
            minRows={2}
            size="small"
            label={texts.note}
            value={note}
            onChange={(event) => setNote(event.target.value)}
            error={note.trim() === ''}
            helperText={note.trim() === '' ? texts.noteRequired : undefined}
          />
        </Stack>
      </DialogContent>
      <DialogActions sx={{ justifyContent: 'space-between' }}>
        <Button startIcon={<CancelOutlinedIcon />} disabled={busy} onClick={onCancel}>
          {texts.cancel}
        </Button>
        <Button
          variant="contained"
          startIcon={<SaveIcon />}
          disabled={busy || !valid}
          onClick={() => onSave({ date, kind, amount: value, unit, provider: credits ? provider : '', note: note.trim() })}
        >
          {texts.save}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
