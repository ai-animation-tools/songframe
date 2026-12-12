import { productionTexts } from '@shared/texts/production';
import CheckCircleIcon from '@mui/icons-material/CheckCircle';
import FitScreenIcon from '@mui/icons-material/FitScreen';
import SpeedIcon from '@mui/icons-material/Speed';
import FirstPageIcon from '@mui/icons-material/FirstPage';
import LastPageIcon from '@mui/icons-material/LastPage';
/**
 * Параметры переноса результата в assets с сохранением выбранного монтажного участка. У участка —
 * итог: сколько кадров получится в плане при скорости и удержании и совпадает ли это с окном плана
 * (счёт тот же, что у Go, — cutResultFrames), чтобы несовпадение было видно до «Принять».
 * «Подогнать конец под окно» подставляет конец, при котором план совпадёт с окном (fitCutEnd),
 * «Подогнать скорость под окно» — скорость до сотых под выбранные границы (fitCutSpeed),
 * «От начала оригинала» и «До конца оригинала» — участок длиной в окно у края оригинала
 * (windowCutAtEdge). Причины недоступности этих кнопок видны текстом под ними. Над полями — длина
 * оригинала в кадрах проекта и последний допустимый конец: конец дальше оригинала — ошибка итога с
 * кнопкой подстановки границы и недоступная приёмка (сборка такой участок не примет). Скорость вне
 * спокойного диапазона — предупреждение.
 * Границы участка вводятся целыми номерами кадров сетки проекта (на ней accept_shot режет оригинал,
 * приведённый к частоте проекта): стрелки поля шагают на кадр, границы между кадрами не бывает.
 * AcceptOptions по-прежнему несёт секунды — секунды кадра до тысячных (cutSeconds), которые Go
 * однозначно возвращает к тому же кадру (cutFrame). Время на экране везде пишется одной записью:
 * «кадр 182 — 6,067 с» у границы и «182 кадра — 6,067 с» у длины.
 * «Показать участок под песню» собирает участок так, как его примет приёмка (CutPreviewPanel).
 * «Скорость по частям» заменяет одну скорость частями со своими скоростями: концы частей — кадры
 * оригинала, последняя часть кончается концом участка и следует за ним; итог и подгонка конца
 * считают части по отдельности (partsResultFrames), подгонка двигает конец последней части.
 */
import { useState, type ReactElement } from 'react';
import {
  Alert,
  AlertTitle,
  Box,
  Button,
  Checkbox,
  FormControlLabel,
  IconButton,
  LinearProgress,
  MenuItem,
  Stack,
  Switch,
  TextField,
  Tooltip,
  Typography
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import type { AcceptOptions, AcceptSpeedPart, CutPreview } from '@shared/types';
import { cleanupLines, type AcceptTarget } from '../decisions';
import { cutResultFrames, cutSeconds, DEFAULT_FPS, fitCutEnd, fitCutSpeed, partsResultFrames, speedOutsideCalm, windowCutAtEdge } from '@shared/video';
import { ActionButton } from '../../../components/ActionButton';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { NumberField } from '../../../components/NumberField';
import { LinkedText } from '../../../components/LinkedText';
import { CutPreviewPanel } from './CutPreviewPanel';

export function AcceptResultDialog({
  target,
  options,
  onOptions,
  onDraftEdit,
  onClose,
  onConfirm,
  onPreview,
  busy = false,
  error,
  kind = 'accept'
}: {
  target: AcceptTarget | null;
  options: AcceptOptions;
  onOptions(value: AcceptOptions): void;
  /** Неразобранный ввод тоже принадлежит пользователю, хотя в AcceptOptions его ещё нет. */
  onDraftEdit?(): void;
  onClose(): void;
  onConfirm(): void;
  /** Пока выполняется приёмка, отправленный участок фиксирован. При отказе причина остаётся в форме. */
  busy?: boolean;
  error?: string | null;
  /** Предпросмотр участка (production.cutPreview); без него кнопки предпросмотра нет. */
  onPreview?(options: AcceptOptions): Promise<CutPreview>;
  /** accept — приёмка результата попытки; recut — новый участок уже принятого плана из оригинала комплекта. */
  kind?: 'accept' | 'recut';
}): ReactElement {
  const recut = kind === 'recut';
  const [invalidFields, setInvalidFields] = useState<ReadonlySet<string>>(() => new Set());
  const [resetKeys, setResetKeys] = useState<Record<string, object>>({});
  const fieldValidity =
    (field: string) =>
    (valid: boolean): void => {
      if (!valid) onDraftEdit?.();
      setInvalidFields((current) => {
        if (current.has(field) === !valid) return current;
        const next = new Set(current);
        if (valid) next.delete(field);
        else next.add(field);
        return next;
      });
    };
  /** Явная подстановка заменяет ошибочную строку выбранного поля и при прежнем числовом значении. */
  const resetNumberInputs = (...fields: string[]): void => {
    const reset = fields.filter((field) => invalidFields.has(field));
    if (reset.length) setResetKeys((current) => ({ ...current, ...Object.fromEntries(reset.map((field) => [field, {}])) }));
  };
  // Пояснение последней подгонки конца: видно, пока параметры окна те же, что подгонка поставила.
  const [fitNote, setFitNote] = useState<{ key: string; text: string } | null>(null);
  // У нового участка принятого плана выбора «целиком» нет: несовпадение длины оригинала с окном ни о чём не предупреждает.
  const durationMismatch = !recut && !!target?.windowFrames && !!target.originalFrames && target.windowFrames !== target.originalFrames;
  // Другой кадр или частота оригинала тоже закрывают «целиком»: видео приводится к кадру проекта участком.
  const frameMismatch = target?.frameMismatch;
  const mismatch = durationMismatch || !!frameMismatch;
  // Без открытого диалога (target null) шкала не используется; DEFAULT_FPS лишь держит расчёт определённым.
  const fps = target?.fps ?? DEFAULT_FPS;
  // Секунды кадра frame до тысячных с запятой — та же запись, что уходит в приёмку (cutSeconds).
  const secondsOf = (frame: number): string => String(cutSeconds(frame, fps)).replace('.', ',');
  const boundaryAt = (frame: number) => ({ frame, seconds: secondsOf(frame) });
  const length = (frames: number) => ({ frames, seconds: secondsOf(frames) });
  // Кадр границы из секунд AcceptOptions: значения окна всегда стоят на кадрах (cutSeconds), округление
  // лишь держит расчёт целым.
  const frameOf = (value: number | undefined): number => Math.max(0, Math.round((value ?? 0) * fps));
  // Ввод поля границы: целый неотрицательный номер кадра, обратно в AcceptOptions — его секунды.
  const fromInput = (value: number): number => cutSeconds(Math.max(0, Math.round(value)), fps);
  // Длина оригинала в кадрах проекта: последний допустимый конец участка (как availableFrames сборки).
  const original = target?.originalFrames;
  // Поле границы: номер кадра, стрелки шагают на кадр и не уходят за оригинал; подсказка — кадр с секундами.
  const boundary = (value: number | undefined) => {
    const frame = frameOf(value);
    const beyondField = original !== undefined && frame > original;
    const texts = productionTexts.acceptResultDialog;
    // Номер дальше оригинала поле отдаёт: окно само объясняет его ошибкой и подстановкой последнего кадра.
    return {
      value: frame,
      helperText: beyondField ? texts.cutFrameBeyond(boundaryAt(frame)) : texts.cutFrame(boundaryAt(frame)),
      error: beyondField,
      outsideAllowed: true,
      min: 0,
      step: 1,
      max: original || undefined
    } as const;
  };
  // Конец участка дальше оригинала: сборка откажет («выходит за пределы видео»), поэтому приёмка недоступна.
  const endFrame = frameOf(options.cutEnd);
  const beyond = options.mode === 'cut' && original !== undefined && original > 0 && endFrame > original;
  // Части скорости: последняя часть всегда кончается концом участка.
  const parts: AcceptSpeedPart[] | null = options.speedParts?.length
    ? options.speedParts.map((part, index, list) => (index === list.length - 1 ? { ...part, end: options.cutEnd ?? 0 } : part))
    : null;
  const withParts = (next: AcceptSpeedPart[]): AcceptOptions => ({ ...options, speed: undefined, speedParts: next });
  const setCutEnd = (end: number): AcceptOptions =>
    parts
      ? { ...options, cutEnd: end, speedParts: parts.map((part, index) => (index === parts.length - 1 ? { ...part, end } : part)) }
      : { ...options, cutEnd: end };
  const partFrames = (list: AcceptSpeedPart[]) => list.map((part) => ({ endFrame: frameOf(part.end), speed: part.speed }));
  // Включение частей делит участок пополам с прежней скоростью; выключение оставляет скорость первой части.
  const toggleParts = (on: boolean): void => {
    if (!on) {
      onOptions({ ...options, speed: parts?.[0]?.speed ?? '1', speedParts: undefined });
      return;
    }
    const start = frameOf(options.cutStart);
    const end = Math.max(start, endFrame);
    const speed = options.speed ?? '1';
    onOptions(
      withParts([
        { end: cutSeconds(Math.floor((start + end) / 2), fps), speed },
        { end: options.cutEnd ?? 0, speed }
      ])
    );
  };
  // Новая часть делит последнюю пополам; у неё та же скорость.
  const addPart = (): void => {
    if (!parts) return;
    const last = parts[parts.length - 1];
    const from = frameOf(parts.length > 1 ? parts[parts.length - 2].end : options.cutStart);
    const to = Math.max(from, frameOf(last.end));
    onOptions(withParts([...parts.slice(0, -1), { end: cutSeconds(Math.floor((from + to) / 2), fps), speed: last.speed }, last]));
  };
  // Итог участка, как его посчитает Go: сколько кадров получится в плане и совпадает ли с окном.
  const result = (): { severity: 'success' | 'warning' | 'info' | 'error'; text: string } => {
    const texts = productionTexts.acceptResultDialog;
    const frames = parts
      ? partsResultFrames(frameOf(options.cutStart), partFrames(parts), options.holdFirst ?? 0, options.holdLast ?? 0)
      : cutResultFrames(frameOf(options.cutStart), endFrame, options.speed ?? '1', options.holdFirst ?? 0, options.holdLast ?? 0);
    if (beyond) return { severity: 'error', text: texts.beyondOriginal(boundaryAt(original!)) };
    if (frames === null) return { severity: 'error', text: texts.cutResultInvalid };
    const window = target?.windowFrames;
    if (!window) return { severity: 'info', text: texts.cutResultLength(length(frames)) };
    if (frames === window) return { severity: 'success', text: texts.cutResultFit(length(frames)) };
    return frames < window
      ? { severity: 'warning', text: texts.cutResultShort({ frames, window, missing: window - frames }) }
      : { severity: 'warning', text: texts.cutResultLong({ frames, window, extra: frames - window }) };
  };
  const cutResult = options.mode === 'cut' ? result() : null;
  // Конец участка под окно плана: новое значение поля или причина, почему его не подобрать.
  // Точного конца при скорости меньше 1 может не быть (скорость 0,5 даёт только чётное число кадров
  // движения): тогда конец даёт ближайшую меньшую длину, а недостачу добирает удержание последнего кадра.
  const fit = (): { end: number; holdLast: number; short: number; speed: string; reason: null } | { end: null; reason: string } => {
    const texts = productionTexts.acceptResultDialog;
    if (!target?.windowFrames) return { end: null, reason: texts.fitEndNoWindow };
    // С частями подгоняется последняя часть: окну остаётся то, что не заняли предыдущие части.
    let from = frameOf(options.cutStart);
    let speed = options.speed ?? '1';
    let window = target.windowFrames;
    if (parts) {
      const before = parts.slice(0, -1);
      const taken = before.length > 1 ? partsResultFrames(from, partFrames(before)) : cutResultFrames(from, frameOf(before[0].end), before[0].speed);
      if (taken === null) return { end: null, reason: texts.fitEndInvalid };
      from = frameOf(before[before.length - 1].end);
      speed = parts[parts.length - 1].speed;
      window -= taken;
    }
    const fitted = fitCutEnd(from, speed, window, options.holdFirst ?? 0, options.holdLast ?? 0, target.originalFrames);
    if ('endFrame' in fitted) {
      const short = window - fitted.frames;
      return { end: cutSeconds(fitted.endFrame, fps), holdLast: (options.holdLast ?? 0) + short, short, speed, reason: null };
    }
    if (fitted.reason === 'holdsTooLong') return { end: null, reason: parts ? texts.fitEndParts : texts.fitEndHolds };
    if (fitted.reason === 'originalTooShort')
      return { end: null, reason: texts.fitEndOriginal({ needed: boundaryAt(fitted.neededFrames ?? 0), original: length(target.originalFrames ?? 0) }) };
    return { end: null, reason: texts.fitEndInvalid };
  };
  const fitted = options.mode === 'cut' ? fit() : null;
  // Скорость под окно: при частях подгоняется скорость последней части, окну остаётся то, что не заняли предыдущие.
  const fitSpeed = (): { speed: string; holdLast: number; short: number; reason: null } | { speed: null; reason: string } => {
    const texts = productionTexts.acceptResultDialog;
    if (!target?.windowFrames) return { speed: null, reason: texts.fitEndNoWindow };
    let from = frameOf(options.cutStart);
    let window = target.windowFrames;
    if (parts) {
      const before = parts.slice(0, -1);
      const taken = before.length > 1 ? partsResultFrames(from, partFrames(before)) : cutResultFrames(from, frameOf(before[0].end), before[0].speed);
      if (taken === null) return { speed: null, reason: texts.fitSpeedInvalid };
      from = frameOf(before[before.length - 1].end);
      window -= taken;
    }
    const result = fitCutSpeed(from, endFrame, window, options.holdFirst ?? 0, options.holdLast ?? 0);
    if ('speed' in result) {
      const short = window - result.frames;
      return { speed: result.speed, holdLast: (options.holdLast ?? 0) + short, short, reason: null };
    }
    if (result.reason === 'holdsTooLong') return { speed: null, reason: parts ? texts.fitSpeedParts : texts.fitEndHolds };
    return { speed: null, reason: texts.fitSpeedInvalid };
  };
  const speedFitted = options.mode === 'cut' ? fitSpeed() : null;
  // Участок длиной в окно у края оригинала; при частях скорости не ставится — границы частей неоднозначны.
  const edge = (side: 'start' | 'end'): { start: number; end: number; holdLast: number; short: number; reason: null } | { start: null; reason: string } => {
    const texts = productionTexts.acceptResultDialog;
    if (parts) return { start: null, reason: texts.edgeParts };
    if (!target?.windowFrames) return { start: null, reason: texts.fitEndNoWindow };
    if (!original) return { start: null, reason: texts.edgeNoOriginal };
    const result = windowCutAtEdge(side, original, options.speed ?? '1', target.windowFrames, options.holdFirst ?? 0, options.holdLast ?? 0);
    if ('startFrame' in result) {
      const short = target.windowFrames - result.frames;
      return { start: result.startFrame, end: result.endFrame, holdLast: (options.holdLast ?? 0) + short, short, reason: null };
    }
    if (result.reason === 'holdsTooLong') return { start: null, reason: texts.fitEndHolds };
    if (result.reason === 'originalTooShort')
      return { start: null, reason: texts.edgeOriginal({ needed: length(result.neededFrames ?? 0), original: length(original) }) };
    return { start: null, reason: texts.edgeInvalid };
  };
  const edges = options.mode === 'cut' ? { start: edge('start'), end: edge('end') } : null;
  // Причины недоступных кнопок подгонки — текстом под ними; одинаковая причина называется один раз.
  const unavailable = (): string[] => {
    const texts = productionTexts.acceptResultDialog;
    const entries: [string, string | null][] = [
      [texts.fitEnd, fitted?.reason ?? null],
      [texts.fitSpeed, speedFitted?.reason ?? null],
      [texts.fromStart, edges?.start.reason ?? null],
      [texts.toEnd, edges?.end.reason ?? null]
    ];
    const byReason = new Map<string, string[]>();
    for (const [label, reason] of entries) if (reason) byReason.set(reason, [...(byReason.get(reason) ?? []), label]);
    return [...byReason].map(([reason, labels]) => texts.unavailable({ labels, reason }));
  };
  const reasons = options.mode === 'cut' ? unavailable() : [];
  // Скорость вне спокойного диапазона — у одной скорости или у любой из частей.
  const restless = options.mode === 'cut' ? (parts ? parts.map((part) => part.speed) : [options.speed ?? '1']).filter(speedOutsideCalm) : [];
  // Подстановка, добравшая недостачу удержанием: пояснение видно, пока параметры те же.
  const applyWithNote = (next: AcceptOptions, short: number, text: () => string): void => {
    onOptions(next);
    setFitNote(short > 0 ? { key: JSON.stringify(next), text: text() } : null);
  };
  // Предпросмотр всегда собирается участком: «целиком» — это участок во всё окно со скоростью 1.
  const previewOptions: AcceptOptions =
    options.mode === 'cut'
      ? {
          mode: 'cut',
          cutStart: options.cutStart,
          cutEnd: options.cutEnd,
          ...(parts ? { speedParts: parts } : { speed: options.speed ?? '1' }),
          holdFirst: options.holdFirst ?? 0,
          holdLast: options.holdLast ?? 0
        }
      : { mode: 'cut', cutStart: 0, cutEnd: cutSeconds(target?.windowFrames ?? 0, fps), speed: '1', holdFirst: 0, holdLast: 0 };
  const texts = productionTexts.acceptResultDialog;
  const invalidInput = options.mode === 'cut' && invalidFields.size > 0;
  const previewReason = invalidInput
    ? texts.cutInputsInvalid
    : !target?.windowFrames || (options.mode === 'cut' && cutResult?.severity !== 'success')
      ? texts.previewMismatch
      : null;
  // Go требует точной длины окна для участка. При неизвестной длине окончательное решение остаётся у Go.
  const cutProblem = beyond ? texts.beyondReason : !recut && (cutResult?.severity === 'error' || cutResult?.severity === 'warning') ? cutResult.text : null;
  const confirmReason =
    (busy && texts.pending) ||
    (invalidInput && texts.cutInputsInvalid) ||
    (options.mode === 'full' && mismatch && texts.fullMismatch) ||
    cutProblem ||
    (!recut &&
      (!target?.resultToken
        ? texts.resultUnconfirmed
        : target.speechMissing
          ? texts.speechRequired
          : target.hasAsset && !options.replaceExisting && texts.replacementRequired)) ||
    null;
  return (
    <ConfirmationDialog
      open={!!target}
      explicitCancelOnly
      onClose={onClose}
      title={(recut ? productionTexts.acceptResultDialog.recutTitle : productionTexts.acceptResultDialog.title)({ shot: target?.shot ?? '' })}
      onConfirm={onConfirm}
      confirmLabel={
        recut
          ? productionTexts.acceptResultDialog.recutConfirm
          : target?.hasAsset
            ? productionTexts.acceptResultDialog.replace
            : productionTexts.acceptResultDialog.accept
      }
      confirmIcon={<CheckCircleIcon />}
      confirmColor="error"
      confirmDisabled={!!confirmReason}
      confirmDisabledReason={confirmReason}
      cancelDisabled={busy}
      cancelDisabledReason={busy ? texts.pending : null}
    >
      {busy ? <LinearProgress aria-label={texts.pending} sx={{ mt: 1 }} /> : null}
      {error ? (
        <Alert severity="error" sx={{ mt: 1 }}>
          <LinkedText text={error} />
        </Alert>
      ) : null}
      <Stack component="fieldset" disabled={busy} spacing={2} sx={{ m: 0, mt: 1, p: 0, minWidth: 0, border: 0 }}>
        {target?.hasAsset ? <Alert severity="warning">{productionTexts.acceptResultDialog.replacementDescription({ shot: target.shot })}</Alert> : null}
        {target?.hasAsset ? (
          <FormControlLabel
            control={<Checkbox checked={!!options.replaceExisting} onChange={(e) => onOptions({ ...options, replaceExisting: e.target.checked })} />}
            label={productionTexts.acceptResultDialog.replaceCheckbox}
          />
        ) : null}
        {frameMismatch ? (
          <Alert severity="info">
            {productionTexts.acceptResultDialog.frameMismatch({
              width: frameMismatch.width,
              height: frameMismatch.height,
              rate: frameRateText(frameMismatch.frameRate),
              fps
            })}
          </Alert>
        ) : durationMismatch ? (
          <Alert severity="info">
            {productionTexts.acceptResultDialog.durationMismatch({
              original: length(target?.originalFrames ?? 0),
              window: length(target?.windowFrames ?? 0)
            })}
          </Alert>
        ) : null}
        {recut ? null : (
          <TextField
            select
            size="small"
            label={productionTexts.acceptResultDialog.section}
            disabled={busy}
            value={options.mode}
            onChange={(e) => {
              const mode = e.target.value as AcceptOptions['mode'];
              // Оригинал целиком берётся без изменения скорости: части к нему не относятся.
              onOptions(mode === 'full' ? { ...options, mode, speed: parts?.[0]?.speed ?? options.speed, speedParts: undefined } : { ...options, mode });
            }}
          >
            <MenuItem value="full" disabled={mismatch}>
              {productionTexts.acceptResultDialog.full}
            </MenuItem>
            <MenuItem value="cut">{productionTexts.acceptResultDialog.cut}</MenuItem>
          </TextField>
        )}
        {options.mode === 'cut' && original ? (
          <Typography variant="body2" data-testid="accept-original">
            {productionTexts.acceptResultDialog.original(length(original))}
          </Typography>
        ) : null}
        {options.mode === 'cut' ? (
          // Две колонки оставляют место полной подписи удержания кадра и её единице измерения.
          <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(220px, 100%), 1fr))', gap: 1 }}>
            <NumberField
              label={productionTexts.acceptResultDialog.cutStart}
              onValidityChange={fieldValidity('start')}
              resetKey={resetKeys.start}
              onChange={(frame) => frame !== undefined && onOptions({ ...options, cutStart: fromInput(frame) })}
              {...boundary(options.cutStart)}
            />
            <NumberField
              label={productionTexts.acceptResultDialog.cutEnd}
              onValidityChange={fieldValidity('end')}
              resetKey={resetKeys.end}
              onChange={(frame) => frame !== undefined && onOptions(setCutEnd(fromInput(frame)))}
              {...boundary(options.cutEnd)}
            />
            {parts ? null : (
              <TextField
                size="small"
                label={productionTexts.acceptResultDialog.speed}
                value={options.speed}
                // Запятая — привычная русская запись дроби; Go разбирает множитель только с точкой.
                onChange={(e) => onOptions({ ...options, speed: e.target.value.replace(',', '.') })}
                helperText={productionTexts.acceptResultDialog.speedHint}
              />
            )}
            <NumberField
              label={productionTexts.acceptResultDialog.holdFirst}
              onValidityChange={fieldValidity('hold-first')}
              value={options.holdFirst ?? 0}
              onChange={(frames) => frames !== undefined && onOptions({ ...options, holdFirst: frames })}
              min={0}
              step={1}
            />
            <NumberField
              label={productionTexts.acceptResultDialog.holdLast}
              onValidityChange={fieldValidity('hold-last')}
              value={options.holdLast ?? 0}
              onChange={(frames) => frames !== undefined && onOptions({ ...options, holdLast: frames })}
              min={0}
              step={1}
            />
          </Box>
        ) : null}
        {options.mode === 'cut' ? (
          <Box>
            <FormControlLabel
              control={<Switch checked={!!parts} onChange={(event) => toggleParts(event.target.checked)} />}
              label={productionTexts.acceptResultDialog.speedParts}
            />
            <Typography variant="body2" color="text.secondary">
              {productionTexts.acceptResultDialog.speedPartsHint}
            </Typography>
            {parts ? (
              <Stack spacing={1} sx={{ mt: 1 }} data-testid="accept-speed-parts">
                {parts.map((part, index) => {
                  const last = index === parts.length - 1;
                  const texts = productionTexts.acceptResultDialog;
                  return (
                    <Stack key={index} direction="row" spacing={1} sx={{ alignItems: 'flex-start' }}>
                      {last ? (
                        <Typography variant="body2" color="text.secondary" sx={{ flex: '1 1 0', minWidth: 0, pt: 1 }}>
                          {texts.partLast(boundaryAt(frameOf(part.end)))}
                        </Typography>
                      ) : (
                        <NumberField
                          label={texts.partEnd({ index: index + 1 })}
                          onValidityChange={fieldValidity(`part-${index}`)}
                          resetKey={resetKeys[`part-${index}`]}
                          onChange={(frame) =>
                            frame !== undefined &&
                            onOptions(withParts(parts.map((item, position) => (position === index ? { ...item, end: fromInput(frame) } : item))))
                          }
                          sx={{ flex: '1 1 0' }}
                          {...boundary(part.end)}
                        />
                      )}
                      <TextField
                        size="small"
                        label={texts.partSpeed({ index: index + 1 })}
                        value={part.speed}
                        onChange={(e) =>
                          onOptions(withParts(parts.map((item, at) => (at === index ? { ...item, speed: e.target.value.replace(',', '.') } : item))))
                        }
                        helperText={texts.speedHint}
                        sx={{ flex: '1 1 0' }}
                      />
                      <Tooltip title={parts.length > 2 ? texts.removePart({ index: index + 1 }) : texts.partsMinimum}>
                        <span>
                          <IconButton
                            aria-label={texts.removePart({ index: index + 1 })}
                            disabled={parts.length <= 2}
                            onClick={() => {
                              // Убранная часть отдаёт свой отрезок следующей; у последней конец переходит предыдущей.
                              const next = parts.filter((_, at) => at !== index);
                              if (last) next[next.length - 1] = { ...next[next.length - 1], end: part.end };
                              resetNumberInputs(...parts.slice(index).map((_, offset) => `part-${index + offset}`));
                              onOptions(withParts(next));
                            }}
                          >
                            <DeleteOutlineIcon />
                          </IconButton>
                        </span>
                      </Tooltip>
                    </Stack>
                  );
                })}
                <Box>
                  <ActionButton size="small" startIcon={<AddIcon />} title={productionTexts.acceptResultDialog.addPartHint} onClick={addPart}>
                    {productionTexts.acceptResultDialog.addPart}
                  </ActionButton>
                </Box>
              </Stack>
            ) : null}
          </Box>
        ) : null}
        {fitted && speedFitted && edges ? (
          <Box>
            <Box sx={{ display: 'flex', gap: 1, flexWrap: 'wrap' }}>
              <ActionButton
                size="small"
                variant="outlined"
                startIcon={<FitScreenIcon />}
                title={productionTexts.acceptResultDialog.fitEndHint}
                disabled={fitted.end === null}
                disabledReason={fitted.reason}
                onClick={() => {
                  if (fitted.end === null) return;
                  resetNumberInputs('end');
                  applyWithNote({ ...setCutEnd(fitted.end), holdLast: fitted.holdLast }, fitted.short, () =>
                    productionTexts.acceptResultDialog.fitEndHeld({ frames: fitted.short, speed: fitted.speed.replace('.', ',') })
                  );
                }}
              >
                {productionTexts.acceptResultDialog.fitEnd}
              </ActionButton>
              <ActionButton
                size="small"
                variant="outlined"
                startIcon={<SpeedIcon />}
                title={productionTexts.acceptResultDialog.fitSpeedHint}
                disabled={speedFitted.speed === null}
                disabledReason={speedFitted.reason}
                onClick={() => {
                  if (speedFitted.speed === null) return;
                  const speed = speedFitted.speed;
                  const next: AcceptOptions = parts
                    ? withParts(parts.map((part, index) => (index === parts.length - 1 ? { ...part, speed } : part)))
                    : { ...options, speed };
                  applyWithNote({ ...next, holdLast: speedFitted.holdLast }, speedFitted.short, () =>
                    productionTexts.acceptResultDialog.fitSpeedHeld({ frames: speedFitted.short, speed: speed.replace('.', ',') })
                  );
                }}
              >
                {productionTexts.acceptResultDialog.fitSpeed}
              </ActionButton>
              {(['start', 'end'] as const).map((side) => {
                const placed = edges[side];
                const texts = productionTexts.acceptResultDialog;
                return (
                  <ActionButton
                    key={side}
                    size="small"
                    variant="outlined"
                    startIcon={side === 'start' ? <FirstPageIcon /> : <LastPageIcon />}
                    title={side === 'start' ? texts.fromStartHint : texts.toEndHint}
                    disabled={placed.start === null}
                    disabledReason={placed.reason}
                    onClick={() => {
                      if (placed.start === null) return;
                      resetNumberInputs('start', 'end');
                      applyWithNote(
                        { ...options, cutStart: cutSeconds(placed.start, fps), cutEnd: cutSeconds(placed.end, fps), holdLast: placed.holdLast },
                        placed.short,
                        () => texts.edgeHeld({ frames: placed.short })
                      );
                    }}
                  >
                    {side === 'start' ? texts.fromStart : texts.toEnd}
                  </ActionButton>
                );
              })}
            </Box>
            {reasons.map((reason) => (
              <Typography key={reason} variant="body2" color="text.secondary" sx={{ mt: 0.5 }} data-testid="accept-fit-reason">
                {reason}
              </Typography>
            ))}
          </Box>
        ) : null}
        {fitNote && fitNote.key === JSON.stringify(options) ? (
          <Alert severity="info" data-testid="accept-fit-note">
            {fitNote.text}
          </Alert>
        ) : null}
        {restless.length ? (
          <Alert severity="warning" data-testid="accept-speed-warning">
            {productionTexts.acceptResultDialog.speedOutsideCalm({ speeds: restless.map((speed) => speed.replace('.', ',')).join(', ') })}
          </Alert>
        ) : null}
        {cutResult ? (
          <Alert
            severity={cutResult.severity}
            data-testid="accept-cut-result"
            action={
              beyond ? (
                <Button
                  color="inherit"
                  size="small"
                  startIcon={<LastPageIcon />}
                  onClick={() => {
                    resetNumberInputs('end');
                    onOptions(setCutEnd(cutSeconds(original!, fps)));
                  }}
                >
                  {productionTexts.acceptResultDialog.setLastEnd({ frame: original! })}
                </Button>
              ) : undefined
            }
          >
            {cutResult.text}
          </Alert>
        ) : null}
        {target && onPreview ? (
          <CutPreviewPanel
            key={target.dir}
            parameters={JSON.stringify(previewOptions)}
            disabledReason={previewReason}
            fps={fps}
            onPreview={() => onPreview(previewOptions)}
          />
        ) : null}
        {!recut && target?.cleanup?.length ? (
          <Alert severity="warning" data-testid="accept-cleanup">
            <AlertTitle>{productionTexts.acceptResultDialog.cleanupHeading}</AlertTitle>
            <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
              {cleanupLines(target.cleanup).map((line) => (
                <li key={line}>{line}</li>
              ))}
            </Box>
            <Typography variant="body2" sx={{ mt: 1 }}>
              {productionTexts.acceptResultDialog.cleanupFooter}
            </Typography>
          </Alert>
        ) : null}
        <Alert severity="info">{recut ? productionTexts.acceptResultDialog.recutConsequences : productionTexts.acceptResultDialog.consequences}</Alert>
      </Stack>
    </ConfirmationDialog>
  );
}

/** Частота ffprobe «30000/1001» — для человека «29,97»; неизвестная — «?». */
function frameRateText(rate: string): string {
  const [numerator, denominator = '1'] = rate.split('/');
  const value = Number(numerator) / Number(denominator);
  return Number.isFinite(value) && value > 0 ? String(Math.round(value * 100) / 100).replace('.', ',') : '?';
}
