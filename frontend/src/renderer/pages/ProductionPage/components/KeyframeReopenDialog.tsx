import { productionTexts } from '@shared/texts/production';
/** Возврат утверждённой опоры: замечание необязательно, кандидат снимается, видеопромпт согласуется заново. */
import { useState, type ReactElement } from 'react';
import ReplayIcon from '@mui/icons-material/Replay';
import { TextField } from '@mui/material';
import type { KeyframeNoteScope } from '@shared/types';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { BUSY_REASON } from '../constants';
import { KeyframeNoteScopeField } from './KeyframeNoteScopeField';

export function KeyframeReopenDialog({
  frame,
  last = false,
  busy = false,
  onClose,
  onConfirm
}: {
  frame: string;
  /** Опора последняя в попытке: замечание только к ней. */
  last?: boolean;
  /** Неделимая запись: поля, отмена и повтор ждут ответа Go. */
  busy?: boolean;
  onClose(): void;
  onConfirm(note: string, scope: KeyframeNoteScope): void;
}): ReactElement {
  const [note, setNote] = useState('');
  const [scope, setScope] = useState<KeyframeNoteScope>(last ? 'frame' : 'following');
  return (
    <ConfirmationDialog
      open
      closeDisabled={busy}
      cancelDisabled={busy}
      cancelDisabledReason={busy ? BUSY_REASON : null}
      confirmDisabled={busy}
      confirmDisabledReason={busy ? BUSY_REASON : null}
      explicitCancelOnly={!!note || (!last && scope !== 'following')}
      title={productionTexts.keyframeReopenDialog.title({ frame })}
      description={productionTexts.keyframeReopenDialog.description({ frame })}
      confirmLabel={productionTexts.keyframeReopenDialog.confirm}
      confirmIcon={<ReplayIcon />}
      confirmColor="warning"
      onClose={onClose}
      onConfirm={() => onConfirm(note.trim(), scope)}
    >
      <TextField
        autoFocus
        disabled={busy}
        fullWidth
        multiline
        minRows={3}
        maxRows={8}
        label={productionTexts.keyframeReopenDialog.note}
        placeholder={productionTexts.keyframeReopenDialog.placeholder}
        helperText={productionTexts.keyframeReopenDialog.hint}
        value={note}
        onChange={(event) => setNote(event.target.value)}
        sx={{ mt: 2, mb: 1 }}
      />
      <KeyframeNoteScopeField disabled={busy} scope={scope} onChange={setScope} last={last} />
    </ConfirmationDialog>
  );
}
