import { useState, type ReactElement } from 'react';
import { Alert, FormControl, FormControlLabel, FormLabel, MenuItem, Radio, RadioGroup, Stack, TextField } from '@mui/material';
import SaveIcon from '@mui/icons-material/Save';
import { mediaProviderTitle } from '@shared/media-providers';
import { commonTexts } from '@shared/texts/common';
import { purchasesTexts } from '@shared/texts/purchases';
import type { SpendPurchase } from '@shared/types';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { draftErrors, draftToPurchase, purchaseProviders, type PurchaseDraft } from '../purchases';

interface Props {
  initial: PurchaseDraft;
  editing: boolean;
  saving: boolean;
  onClose(): void;
  /** Возвращает текст ошибки сохранения; null — сохранено, диалог закрывается. */
  onSave(purchase: SpendPurchase): Promise<string | null>;
}

/** Ввод покупки: день, что куплено, вид покупки кредитов, сумма в долларах и число единиц. Закрывается только кнопками. */
export function PurchaseDialog({ initial, editing, saving, onClose, onSave }: Props): ReactElement {
  const texts = purchasesTexts.dialog;
  const [draft, setDraft] = useState(initial);
  const [error, setError] = useState<string | null>(null);
  const errors = draftErrors(draft);
  const invalid = Object.keys(errors).length > 0;
  const providers = purchaseProviders(initial.provider ? [initial.provider] : []);
  const change = (patch: Partial<PurchaseDraft>) => setDraft((value) => ({ ...value, ...patch }));
  const credits = draft.unit === 'credits';
  const yearly = credits && draft.kind === 'yearly';

  const confirm = async () => {
    setError(null);
    const message = await onSave(draftToPurchase(draft));
    if (message) setError(message);
    else onClose();
  };

  return (
    <ConfirmationDialog
      open
      title={editing ? texts.editTitle : texts.addTitle}
      onClose={onClose}
      onConfirm={() => void confirm()}
      confirmLabel={commonTexts.save}
      confirmIcon={<SaveIcon />}
      confirmDisabled={invalid || saving}
      confirmDisabledReason={saving ? commonTexts.waitForSaving : invalid ? texts.fixFields : null}
      cancelDisabled={saving}
      explicitCancelOnly
      closeDisabled={saving}
    >
      <Stack spacing={2} sx={{ pt: 1 }}>
        <TextField
          type="date"
          label={texts.date}
          value={draft.date}
          onChange={(event) => change({ date: event.target.value })}
          error={!!errors.date}
          helperText={errors.date}
          slotProps={{ inputLabel: { shrink: true } }}
          sx={{ width: 220 }}
        />
        <FormControl>
          <FormLabel id="purchase-kind-label">{texts.what}</FormLabel>
          <RadioGroup
            row
            aria-labelledby="purchase-kind-label"
            value={draft.unit}
            onChange={(event) => change({ unit: event.target.value as PurchaseDraft['unit'] })}
          >
            <FormControlLabel value="credits" control={<Radio />} label={texts.credits} />
            <FormControlLabel value="RUB" control={<Radio />} label={texts.rubles} />
          </RadioGroup>
        </FormControl>
        {credits && (
          <TextField
            select
            label={texts.kind}
            value={draft.kind}
            onChange={(event) => change({ kind: event.target.value as PurchaseDraft['kind'] })}
            helperText={yearly ? texts.yearlyHint : undefined}
          >
            {(['once', 'monthly', 'yearly'] as const).map((kind) => (
              <MenuItem key={kind} value={kind}>
                {purchasesTexts.kinds[kind]}
              </MenuItem>
            ))}
          </TextField>
        )}
        {credits &&
          (providers.length ? (
            <TextField
              select
              label={texts.service}
              value={draft.provider}
              onChange={(event) => change({ provider: event.target.value })}
              error={!!errors.provider}
              helperText={errors.provider}
            >
              {providers.map((id) => (
                <MenuItem key={id} value={id}>
                  {mediaProviderTitle(id)}
                </MenuItem>
              ))}
            </TextField>
          ) : (
            <Alert severity="warning">{texts.noServices}</Alert>
          ))}
        <Stack direction="row" spacing={2}>
          <TextField
            label={yearly ? texts.usdYear : texts.usd}
            value={draft.usd}
            onChange={(event) => change({ usd: event.target.value })}
            error={!!errors.usd && draft.usd !== ''}
            helperText={draft.usd !== '' ? errors.usd : undefined}
            slotProps={{ htmlInput: { inputMode: 'decimal' } }}
            sx={{ flex: 1 }}
          />
          <TextField
            label={yearly ? texts.unitsYear : credits ? texts.unitsCredits : texts.unitsRubles}
            value={draft.units}
            onChange={(event) => change({ units: event.target.value })}
            error={!!errors.units && draft.units !== ''}
            helperText={draft.units !== '' ? errors.units : undefined}
            slotProps={{ htmlInput: { inputMode: 'decimal' } }}
            sx={{ flex: 1 }}
          />
        </Stack>
        {error && <Alert severity="error">{purchasesTexts.saveFailed(error)}</Alert>}
      </Stack>
    </ConfirmationDialog>
  );
}
