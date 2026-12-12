import { useState } from 'react';

/** Ошибочная строка ещё не попала в черновик. У каждого видимого поля свой ключ, который снимается при размонтировании. */
export function useCastNumberValidity() {
  const [invalidNumbers, setInvalidNumbers] = useState<ReadonlySet<string>>(() => new Set());
  const numberValidityOf = (cardKey: string) => (field: string, valid: boolean) => {
    setInvalidNumbers((current) => {
      const key = `${cardKey}:${field}`;
      if (current.has(key) === !valid) return current;
      const next = new Set(current);
      if (valid) next.delete(key);
      else next.add(key);
      return next;
    });
  };
  return { numbersValid: invalidNumbers.size === 0, numberValidityOf };
}
