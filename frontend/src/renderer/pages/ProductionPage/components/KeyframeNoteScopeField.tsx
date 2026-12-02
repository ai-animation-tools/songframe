import { productionTexts } from '@shared/texts/production';
/**
 * Охват замечания к опоре: по умолчанию оно учитывается и при создании следующих по порядку опор пакета.
 * У последней опоры следующих нет: отметка снята и недоступна, подсказка объясняет почему.
 */
import type { ReactElement } from 'react';
import { Checkbox, FormControlLabel, FormHelperText, Box } from '@mui/material';
import type { KeyframeNoteScope } from '@shared/types';

export function KeyframeNoteScopeField({
  scope,
  onChange,
  disabled = false,
  last = false
}: {
  scope: KeyframeNoteScope;
  onChange(scope: KeyframeNoteScope): void;
  disabled?: boolean;
  /** Опора последняя в попытке (role last). */
  last?: boolean;
}): ReactElement {
  return (
    <Box>
      <FormControlLabel
        control={
          <Checkbox
            size="small"
            checked={!last && scope === 'following'}
            disabled={disabled || last}
            onChange={(event) => onChange(event.target.checked ? 'following' : 'frame')}
          />
        }
        label={productionTexts.keyframeNoteScopeField.following}
      />
      <FormHelperText sx={{ mt: 0 }}>
        {last
          ? productionTexts.keyframeNoteScopeField.lastHint
          : scope === 'following'
            ? productionTexts.keyframeNoteScopeField.followingHint
            : productionTexts.keyframeNoteScopeField.singleHint}
      </FormHelperText>
    </Box>
  );
}
