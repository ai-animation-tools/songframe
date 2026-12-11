import { scenarioTexts } from '@shared/texts/scenario';
import { useId, type ReactElement } from 'react';
import { Autocomplete, Box, Checkbox, FormControlLabel, Paper, TextField } from '@mui/material';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import type { TreatmentSequence } from '@shared/types';
import { NumberField } from '../../../components/NumberField';
import { DestructiveButton } from '../../../components/DestructiveButton';
import type { EntityOption } from '../types';

/**
 * Редактирует одну часть сценария, её участников и ограничения планов. Планы ссылаются на часть кодом, поэтому у части
 * с планами код и удаление закрыты: состав частей с планами меняет новый проход «Создать сценарий».
 */
export function ScenarioPartEditor({
  resetKey,
  onNumberValidityChange,
  part,
  shots,
  entityOptions,
  onChange,
  onRemove
}: {
  resetKey?: object | null;
  /** Регистрация по экземпляру поля снимается при удалении части и не зависит от её редактируемого кода. */
  onNumberValidityChange?(key: string, valid: boolean): void;
  part: TreatmentSequence;
  /** Число планов сценария в этой части. */
  shots: number;
  entityOptions: EntityOption[];
  onChange(patch: Partial<TreatmentSequence>): void;
  onRemove(): void;
}): ReactElement {
  const inputId = useId();
  return (
    <Paper variant="outlined" sx={{ p: 2, minWidth: 0, containerType: 'inline-size', containerName: 'scenario-part' }}>
      {/* Число полей в строке зависит от ширины самой части, включая двухколоночный режим частей. */}
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
          '@container scenario-part (min-width: 850px)': { gridTemplateColumns: 'minmax(0, 1.2fr) minmax(0, 2fr) repeat(3, minmax(0, 1fr)) auto' },
          gap: 1.5,
          alignItems: 'start',
          '& > *': { minWidth: 0 }
        }}
      >
        <TextField
          label={scenarioTexts.fields.code}
          value={part.id}
          // Код части с планами только для чтения, а не выключен: значение и подпись о планах остаются читаемыми.
          slotProps={{ htmlInput: { readOnly: shots > 0 } }}
          helperText={shots > 0 ? scenarioTexts.treatment.partShots({ count: shots }) : undefined}
          onChange={(e) => onChange({ id: e.target.value })}
        />
        <TextField label={scenarioTexts.fields.title} value={part.title} onChange={(e) => onChange({ title: e.target.value })} />
        <NumberField
          resetKey={resetKey}
          onValidityChange={(valid) => onNumberValidityChange?.(`${inputId}:start`, valid)}
          label={scenarioTexts.fields.startSeconds}
          value={part.start}
          size="medium"
          step={0.01}
          onChange={(start) => start !== undefined && onChange({ start })}
        />
        <NumberField
          resetKey={resetKey}
          onValidityChange={(valid) => onNumberValidityChange?.(`${inputId}:end`, valid)}
          label={scenarioTexts.fields.endSeconds}
          value={part.end}
          size="medium"
          step={0.01}
          onChange={(end) => end !== undefined && onChange({ end })}
        />
        <NumberField
          resetKey={resetKey}
          onValidityChange={(valid) => onNumberValidityChange?.(`${inputId}:max`, valid)}
          label={scenarioTexts.fields.maxShotShortSeconds}
          value={part.max_shot_seconds ?? 6}
          size="medium"
          step={1}
          min={2}
          onChange={(max_shot_seconds) => max_shot_seconds !== undefined && onChange({ max_shot_seconds })}
        />
        <DestructiveButton
          icon
          label={scenarioTexts.treatment.deletePart({ title: part.title, id: part.id })}
          description={scenarioTexts.treatment.deleteDescription}
          disabled={shots > 0}
          disabledReason={scenarioTexts.treatment.partHasShots}
          onConfirm={onRemove}
        >
          <DeleteOutlineIcon />
        </DestructiveButton>
      </Box>
      <TextField
        fullWidth
        multiline
        minRows={2}
        label={scenarioTexts.treatment.direction}
        value={part.direction}
        onChange={(e) => onChange({ direction: e.target.value })}
        sx={{ mt: 1.5 }}
      />
      <Box sx={{ display: 'flex', gap: 2, alignItems: 'center', mt: 1.5, flexWrap: 'wrap' }}>
        <Autocomplete
          multiple
          size="small"
          options={entityOptions}
          getOptionLabel={(o) => o.label}
          value={entityOptions.filter((o) => part.entities.includes(o.id))}
          onChange={(_e, value) => onChange({ entities: value.map((v) => v.id) })}
          renderInput={(params) => <TextField {...params} label={scenarioTexts.fields.entities} />}
          sx={{ flex: 1, minWidth: 'min(100%, 320px)' }}
        />
        <FormControlLabel
          control={<Checkbox checked={!!part.lipsync} onChange={(e) => onChange({ lipsync: e.target.checked })} />}
          label={scenarioTexts.treatment.singing}
        />
      </Box>
    </Paper>
  );
}
