import { scenarioTexts } from '@shared/texts/scenario';
import { commonTexts } from '@shared/texts/common';
import { useEffect, useState, type ReactElement } from 'react';
import { Box, Chip, FormControlLabel, List, ListItem, Radio, RadioGroup, Stack, Typography } from '@mui/material';
import SaveIcon from '@mui/icons-material/Save';
import SaveAsIcon from '@mui/icons-material/SaveAs';
import type { ScenarioImpactShot, ScenesSaveMode } from '@shared/types';
import { ActionButton } from './ActionButton';
import { ConfirmationDialog } from './ConfirmationDialog';
import { LinkedText } from './LinkedText';
import { SHOT_STATE_LABELS } from './shotState';

const BUSY_REASON = scenarioTexts.save.wait;
const choice = scenarioTexts.check.dialog;

const TEXTS = {
  production: {
    title: scenarioTexts.save.productionTitle,
    description: scenarioTexts.save.productionDescription(),
    confirm: commonTexts.save
  },
  keep: {
    title: scenarioTexts.save.keepTitle,
    description: scenarioTexts.save.keepDescription(),
    confirm: scenarioTexts.toolbar.saveWithoutProduction
  }
} as const;

/** Сохранение, ждущее подтверждения: режим и затронутые планы на момент расчёта (ответ saveImpact сценария или кастинга). */
export interface ShotsSaveRequest {
  /** Оценка и выбор принадлежат одной версии производства; новая версия требует нового запроса. */
  productionVersion: string;
  mode: ScenesSaveMode;
  shots: ScenarioImpactShot[];
}

/**
 * Подтверждение сохранения сценария или кастинга, которое меняет постановку планов с принятым комплектом или пакетом. При обычном
 * сохранении по каждому такому плану выбирается «Переснять» (по умолчанию) или «Оставить принятым»; у плана с попыткой
 * без принятого комплекта те же два выбора подписаны как «Начать попытку заново» и «Продолжить текущую попытку»: правка части
 * задевает все её планы, но видео части из них может уже подходить. Выбор передаётся в onConfirm списком keep.
 * Кастинг показывает то же окно со своим пояснением (description): начальное состояние сущности меняет постановку
 * только тех планов, где она участвует. Окно открывается, только если выбор есть хоть у одного плана. План, чьё производство
 * нельзя перенести из-за устаревания или несовместимости комплекта с будущим окном/источником (nothingToKeep), выбора не получает: перенос ему ничего не даст, его статус виден по чипу, а при
 * «Сохранить без производства» пояснение говорит, что он не восстановится. У плана, чей комплект устарел или несовместим с будущим окном/источником,
 * а попытка по прежней постановке есть (acceptanceLost), выбор подписан как выбор о попытке.
 */
export function ScenesSaveDialog({
  request,
  busy,
  description,
  onConfirm,
  onClose
}: {
  request: ShotsSaveRequest | null;
  busy: boolean;
  /** Пояснение вместо сценарного при обычном сохранении: у кастинга нет «Сохранить без производства». */
  description?: string;
  /** keep — принятые планы, которые остаются принятыми; в режиме «без производства» список пуст. */
  onConfirm(keep: string[]): void;
  onClose(): void;
}): ReactElement {
  const texts = TEXTS[request?.mode ?? 'production'];
  const choosing = request?.mode === 'production';
  const [keep, setKeep] = useState<string[]>([]);
  // Новый расчёт — новый выбор: прежнее решение не переносится на другой черновик.
  useEffect(() => setKeep([]), [request]);
  // Выбор есть у планов с производством, которому перенос что-то даст: устаревшее до правки так и останется устаревшим.
  // Общие кнопки нужны, когда таких планов два и больше.
  const choosable = (shot: ScenarioImpactShot) => shot.produced && !shot.nothingToKeep;
  // Выбор о принятом видео — только когда перенос сохранит принятие; иначе он о попытке, даже у плана с комплектом.
  const keepsVideo = (shot: ScenarioImpactShot) => shot.accepted && !shot.acceptanceLost;
  const choiceShots = (request?.shots ?? []).filter(choosable);
  const choiceIds = choiceShots.map((shot) => shot.id);
  const bulk = choosing && choiceIds.length >= 2;
  const bulkAttempts = !choiceShots.some(keepsVideo);
  return (
    <ConfirmationDialog
      open={!!request}
      title={texts.title}
      description={request?.mode === 'production' && description ? description : texts.description}
      onClose={onClose}
      onConfirm={() => onConfirm(choosing ? keep : [])}
      confirmLabel={texts.confirm}
      confirmIcon={request?.mode === 'keep' ? <SaveAsIcon /> : <SaveIcon />}
      confirmColor={request?.mode === 'keep' ? 'primary' : 'warning'}
      confirmDisabled={busy}
      confirmDisabledReason={BUSY_REASON}
      cancelDisabled={busy}
      cancelDisabledReason={BUSY_REASON}
      closeDisabled={busy}
      contentLabel={scenarioTexts.save.affectedShotsRegion}
    >
      {/* Список берётся только из расчёта Go: формальные связи постановки, без догадок о смысле правки. */}
      <Typography variant="subtitle2" sx={{ mt: 2 }}>
        {scenarioTexts.save.affectedShots({ count: request?.shots.length ?? 0 })}
      </Typography>
      {choosing && choiceShots.some(keepsVideo) ? (
        <Typography variant="body2" color="text.secondary">
          {scenarioTexts.save.choiceHint}
        </Typography>
      ) : null}
      {choosing && choiceShots.some((shot) => !keepsVideo(shot)) ? (
        <Typography variant="body2" color="text.secondary">
          {scenarioTexts.save.attemptChoiceHint}
        </Typography>
      ) : null}
      {bulk ? (
        <Stack direction="row" spacing={1} sx={{ mt: 1 }}>
          <ActionButton size="small" variant="outlined" disabled={busy} disabledReason={BUSY_REASON} onClick={() => setKeep(choiceIds)}>
            {bulkAttempts ? scenarioTexts.save.attemptContinueAll : scenarioTexts.save.keepAll}
          </ActionButton>
          <ActionButton size="small" variant="outlined" disabled={busy} disabledReason={BUSY_REASON} onClick={() => setKeep([])}>
            {bulkAttempts ? scenarioTexts.save.attemptRestartAll : scenarioTexts.save.reshootAll}
          </ActionButton>
        </Stack>
      ) : null}
      {/* Длинный список прокручивается вместе с содержимым диалога: одна область прокрутки вместо вложенной. */}
      <List dense disablePadding>
        {(request?.shots ?? []).map((shot) => {
          const state = SHOT_STATE_LABELS[shot.state];
          const kept = keep.includes(shot.id);
          // Без принятого комплекта у плана только попытка в работе: тот же выбор, но подписи о попытке, не о видео.
          const labels = keepsVideo(shot)
            ? { reshoot: choice.reshoot, keep: choice.keep, reshootHint: choice.reshootHint, keepHint: scenarioTexts.save.keepHint }
            : {
                reshoot: scenarioTexts.save.attemptRestart,
                keep: scenarioTexts.save.attemptContinue,
                reshootHint: scenarioTexts.save.attemptRestartHint,
                keepHint: scenarioTexts.save.attemptContinueHint
              };
          return (
            <ListItem key={shot.id} disableGutters sx={{ alignItems: 'flex-start', gap: 1 }}>
              <Typography variant="body2" fontWeight={700} id={`scenes-save-${shot.id}`} sx={{ fontFamily: 'monospace', minWidth: 48, flexShrink: 0 }}>
                {shot.id}
              </Typography>
              <Box sx={{ flex: 1, minWidth: 0 }}>
                <Typography variant="body2">
                  <LinkedText text={shot.reason} />
                </Typography>
                {shot.produced && shot.nothingToKeep ? (
                  <Typography variant="caption" color="text.secondary">
                    {scenarioTexts.save.nothingToKeep}
                  </Typography>
                ) : choosing && choosable(shot) ? (
                  <>
                    <RadioGroup
                      row
                      aria-labelledby={`scenes-save-${shot.id}`}
                      value={kept ? 'keep' : 'reshoot'}
                      onChange={(event) =>
                        setKeep((current) => (event.target.value === 'keep' ? [...current, shot.id] : current.filter((id) => id !== shot.id)))
                      }
                    >
                      <FormControlLabel value="reshoot" control={<Radio size="small" />} label={labels.reshoot} disabled={busy} />
                      <FormControlLabel value="keep" control={<Radio size="small" />} label={labels.keep} disabled={busy} />
                    </RadioGroup>
                    <Typography variant="caption" color="text.secondary">
                      {kept ? labels.keepHint : labels.reshootHint}
                    </Typography>
                  </>
                ) : null}
              </Box>
              <Chip size="small" color={state.color} label={state.label} sx={{ flexShrink: 0 }} />
            </ListItem>
          );
        })}
      </List>
    </ConfirmationDialog>
  );
}
