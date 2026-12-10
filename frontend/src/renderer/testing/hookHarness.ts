/** Управляемый стенд hooks без DOM: исполняет эффекты и cleanup, ответы API и повторный render задаёт тест. */
let active: () => HookHarness;

/** Состояние одного экземпляра компонента, включая зависимости эффектов и очистку при remount. */
export class HookHarness {
  private slots: unknown[] = [];
  private index = 0;
  private pending: (() => void)[] = [];
  private cleanups = new Map<number, () => void>();

  render<T>(component: () => T): T {
    active = () => this;
    this.index = 0;
    const value = component();
    for (const effect of this.pending.splice(0)) effect();
    return value;
  }
  unmount(): void {
    for (const cleanup of this.cleanups.values()) cleanup();
    this.cleanups.clear();
  }
  state(initial: unknown): [unknown, (value: unknown) => void] {
    const index = this.index++;
    if (!(index in this.slots)) this.slots[index] = typeof initial === 'function' ? initial() : initial;
    return [this.slots[index], (value) => (this.slots[index] = typeof value === 'function' ? value(this.slots[index]) : value)];
  }
  memo(factory: () => unknown, deps: readonly unknown[]): unknown {
    const index = this.index++;
    const previous = this.slots[index] as { deps: readonly unknown[]; value: unknown } | undefined;
    if (!previous || deps.length !== previous.deps.length || deps.some((value, i) => !Object.is(value, previous.deps[i]))) {
      this.slots[index] = { deps, value: factory() };
    }
    return (this.slots[index] as { value: unknown }).value;
  }
  effect(effect: () => (() => void) | void, deps: readonly unknown[]): void {
    const index = this.index++;
    const previous = this.slots[index] as readonly unknown[] | undefined;
    if (!previous || deps.length !== previous.length || deps.some((value, i) => !Object.is(value, previous[i]))) {
      this.slots[index] = deps;
      this.pending.push(() => {
        this.cleanups.get(index)?.();
        this.cleanups.delete(index);
        const cleanup = effect();
        if (cleanup) this.cleanups.set(index, cleanup);
      });
    }
  }
}

/** Подставляется поверх React только в тестах hooks; настоящий renderer этот модуль не импортирует. */
export const hookMocks = {
  useState: (initial: unknown) => active().state(initial),
  useRef: (initial: unknown) => active().memo(() => ({ current: initial }), []),
  useMemo: (factory: () => unknown, deps: readonly unknown[]) => active().memo(factory, deps),
  useCallback: (callback: unknown, deps: readonly unknown[]) => active().memo(() => callback, deps),
  useEffect: (effect: () => (() => void) | void, deps: readonly unknown[]) => active().effect(effect, deps)
};

/** Ручное завершение запроса ставит позднюю правку точно между отправкой и ответом. */
export function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
}

/** Дожидается цепочек promise, не двигая таймер debounce и не обращаясь к внешним источникам. */
export async function settle(): Promise<void> {
  for (let i = 0; i < 30; i++) await Promise.resolve();
}
