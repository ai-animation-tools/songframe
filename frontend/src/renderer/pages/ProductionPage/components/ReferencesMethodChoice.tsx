/**
 * Способ новой попытки перед описанием: «По опорам» — опоры Codex и точные первый и последний кадры, «По листу» — один PNG с панелями, «По референсам» —
 * видео по картинкам места и героев без опор. Выбор уходит в запуск описания (productionWorkflow.start, method) и после
 * него остаётся способом попытки, поэтому делается до описания.
 */
import type { ProductionAttemptMethod, ProductionWorkflowView } from '@shared/production-workflow';
import type { ReactElement } from 'react';
import { FormControl, FormControlLabel, FormLabel, Radio, RadioGroup, Typography } from '@mui/material';
import { productionTexts } from '@shared/texts/production';

const texts = productionTexts.referencesMethod;

export type AttemptMethod = ProductionAttemptMethod | 'videoGuide';

export function ReferencesMethodChoice({
  view,
  method,
  disabled,
  onChange
}: {
  view: ProductionWorkflowView;
  method: AttemptMethod;
  disabled: boolean;
  onChange(method: AttemptMethod): void;
}): ReactElement {
  const sheet = productionTexts.sheet;
  const sheetHint = [view.sheetAvailable && sheet.hint, view.sheetModel && sheet.model(view.sheetModel), view.sheetReason].filter(Boolean).join(' ');
  const option = (value: AttemptMethod, label: string, hint: string): ReactElement => (
    <FormControlLabel
      value={value}
      disabled={disabled || (value === 'sheet' && !view.sheetAvailable) || (value === 'videoGuide' && !view.externalEditAvailable)}
      control={<Radio size="small" />}
      label={
        <span>
          <Typography variant="body2" component="span">
            {label}
          </Typography>
          <Typography variant="caption" color="text.secondary" component="span" sx={{ display: 'block' }}>
            {hint}
          </Typography>
        </span>
      }
    />
  );
  return (
    <FormControl component="fieldset">
      <FormLabel component="legend">{texts.heading}</FormLabel>
      <RadioGroup value={method} onChange={(event) => onChange(event.target.value as AttemptMethod)}>
        {option('keyframes', texts.keyframes, texts.keyframesHint)}
        {view.sheetAvailable || view.sheetReason ? option('sheet', sheet.method, sheetHint) : null}
        {view.referencesAvailable ? option('references', texts.references, texts.referencesHint) : null}
        {view.externalEditAvailable || view.externalEditUnavailableReason
          ? option('videoGuide', texts.videoGuide, view.externalEditUnavailableReason || texts.videoGuideHint)
          : null}
      </RadioGroup>
    </FormControl>
  );
}
