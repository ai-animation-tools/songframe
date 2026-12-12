import { useEffect, useRef, useState, type ReactElement } from 'react';
import { TextField, type SxProps, type Theme } from '@mui/material';
import { componentsTexts } from '@shared/texts/components';

/**
 * Числовое поле с собственной строкой ввода: промежуточные «-» и «1.» не сбрасываются, число уходит наверх,
 * когда строка разбирается. optional — пустая строка означает «нет значения». Пустое обязательное поле,
 * неразобранное число и выход за min…max сообщаются владельцу через onValidityChange: действие не должно
 * отправлять прежнее число под ошибочным вводом. step задаёт шаг стрелок, а не кратность допустимого числа.
 * outsideAllowed — исключение для владельца, который сам объясняет число вне границ (например, конец участка
 * дальше оригинала с подстановкой последнего кадра): такое число уходит наверх, а ошибку задаёт error владельца.
 */
export function NumberField({
  label,
  value,
  onChange,
  onValidityChange,
  validateValue,
  resetKey,
  optional = false,
  helperText,
  helperTextSx,
  error = false,
  outsideAllowed = false,
  min,
  max,
  step = 0.1,
  disabled,
  size = 'small',
  sx
}: {
  label: string;
  value: number | undefined;
  onChange(value: number | undefined): void;
  /** Пригодность видимого ввода для действия формы; закрытое и удалённое поле не удерживает блокировку. */
  onValidityChange?(valid: boolean): void;
  /** Предметное ограничение разбираемого числа, например целый номер кадра. null разрешает ввод. */
  validateValue?(value: number): string | null;
  /** Новая сохранённая основа или явный отказ от правок сбрасывает также локальную ошибочную строку. */
  resetKey?: object | null;
  optional?: boolean;
  helperText?: string;
  /** Стиль подсказки под полем, например читаемый цвет причины у закрытого поля. */
  helperTextSx?: SxProps<Theme>;
  error?: boolean;
  outsideAllowed?: boolean;
  min?: number;
  max?: number;
  step?: number;
  disabled?: boolean;
  /** Размер поля: по умолчанию компактный; medium — в строке с обычными полями. */
  size?: 'small' | 'medium';
  sx?: SxProps<Theme>;
}): ReactElement {
  const [text, setText] = useState(value === undefined ? '' : String(value));
  const [unreadable, setUnreadable] = useState(false);
  const validityCallback = useRef(onValidityChange);
  validityCallback.current = onValidityChange;
  useEffect(() => {
    setText((current) => (Number(current) === value && current !== '' ? current : value === undefined ? '' : String(value)));
    setUnreadable(false);
  }, [value, resetKey]);
  /** Нативное number-поле может отдать пустую строку для неразобранного ввода: optional этого не разрешает. */
  const inputProblem = (next: string, badInput: boolean): string | null => {
    if (badInput) return componentsTexts.numberField.invalid;
    if (!next.trim()) return optional ? null : componentsTexts.numberField.required;
    const number = Number(next);
    if (!Number.isFinite(number)) return componentsTexts.numberField.invalid;
    if (!outsideAllowed && min !== undefined && number < min) return componentsTexts.numberField.minimum({ min });
    if (!outsideAllowed && max !== undefined && number > max) return componentsTexts.numberField.maximum({ max });
    return validateValue?.(number) ?? null;
  };
  const problem = inputProblem(text, unreadable);
  const valid = !!disabled || !problem;
  useEffect(() => {
    onValidityChange?.(valid);
  }, [onValidityChange, valid]);
  // Отдельный cleanup не снимает ошибку при каждом новом inline callback родителя.
  useEffect(() => () => validityCallback.current?.(true), []);
  return (
    <TextField
      size={size}
      type="number"
      label={label}
      value={text}
      helperText={problem && !disabled ? [problem, helperText].filter(Boolean).join(' ') : helperText}
      error={error || (!!problem && !disabled)}
      disabled={disabled}
      fullWidth
      sx={sx}
      slotProps={{ htmlInput: { step, min, max }, formHelperText: helperTextSx ? { sx: helperTextSx } : undefined }}
      onChange={(event) => {
        const next = event.target.value;
        const badInput = (event.target as HTMLInputElement).validity.badInput;
        setText(next);
        setUnreadable(badInput);
        const nextProblem = inputProblem(next, badInput);
        // Сообщаем сразу вместе с вводом: действие не успеет взять старую числовую модель.
        onValidityChange?.(!!disabled || !nextProblem);
        if (nextProblem) return;
        if (next.trim() === '') {
          if (optional) onChange(undefined);
          return;
        }
        const number = Number(next);
        onChange(number);
      }}
    />
  );
}
