import { Children, isValidElement, type ReactElement, type ReactNode } from 'react';
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ShotProduction } from '@shared/types';
import { AcceptedAsset } from './AcceptedAsset';
import { AcceptedKitPanel } from './AcceptedKitPanel';

const fixture = vi.hoisted(() => ({ states: [] as unknown[], stateIndex: 0, notify: vi.fn(), describeError: (reason: unknown) => String(reason) }));
// Читаем реальные обработчики панели без DOM: старый ref моделируется узлом с другим временем.
vi.mock('react', async (original) => ({
  ...(await original<typeof React>()),
  useState: (initial: unknown) => {
    const index = fixture.stateIndex++;
    if (!(index in fixture.states)) fixture.states[index] = typeof initial === 'function' ? initial() : initial;
    return [
      fixture.states[index],
      (value: unknown) => {
        fixture.states[index] = typeof value === 'function' ? value(fixture.states[index]) : value;
      }
    ];
  },
  useEffect: () => undefined,
  useCallback: (value: unknown) => value
}));
vi.mock('../../../state', () => ({ useApp: () => ({ notify: fixture.notify, describeError: fixture.describeError }) }));
vi.mock('react-router-dom', () => ({ useInRouterContext: () => false }));

const takeFrame = vi.fn(async () => ({ path: '/frame.png', directory: '/frames', frame: 0 }));
const busyReason = 'Идёт переобрезка.';
const shot = (version: string): ShotProduction => ({
  id: 'M01',
  title: 'План',
  original: 'План',
  lipsync: false,
  derivedFrom: null,
  start: 0,
  end: 3,
  state: 'completed',
  stageLabel: '',
  staleReason: null,
  regenerateProblem: null,
  attention: null,
  packages: [],
  asset: {
    dir: '/kit',
    video: '/video.mp4',
    original: '/original.mp4',
    version,
    edit: { fps: 30, frames: 90, duration: 3, sourceInterval: [0, 3], stillAt: null, speed: '1', speedParts: [], holdFirst: 0, holdLast: 0, note: '' }
  }
});
function descendants(node: ReactNode): ReactElement<Record<string, unknown>>[] {
  return Children.toArray(node).flatMap((child) => {
    if (!isValidElement<Record<string, unknown>>(child)) return [];
    return [child, ...descendants(child.props.children as ReactNode)];
  });
}
function draw(version = 'before', busy = false) {
  fixture.stateIndex = 0;
  const tree = AcceptedKitPanel({ project: '/project', shot: shot(version), busy, busyReason });
  const asset = descendants(tree).find((element) => element.type === AcceptedAsset)!;
  const actions = descendants(asset.props.acceptedActions as ReactNode);
  return {
    onVideo: asset.props.onAcceptedVideo as (node: HTMLVideoElement) => void,
    take: actions.find((element) => element.props.onClick)! as ReactElement<{ disabled: boolean; disabledReason: string; onClick(): void }>
  };
}
beforeEach(() => {
  fixture.states = [];
  vi.clearAllMocks();
  vi.stubGlobal('window', { api: { production: { takeFrame } } });
});
afterEach(() => vi.unstubAllGlobals());

describe('текущий кадр принятого видео', () => {
  it('при новой версии отбрасывает прежний узел и его currentTime до подключения нового плеера', async () => {
    const before = draw();
    before.onVideo({ currentTime: 1.5 } as HTMLVideoElement);
    expect(draw().take.props.disabled).toBe(false);
    expect(draw('after').take.props.disabled).toBe(true);
    // Даже поздний ref прежней версии не даёт вырезать кадр из обновлённого файла.
    before.onVideo({ currentTime: 2 } as HTMLVideoElement);
    const after = draw('after');
    expect(after.take.props.disabled).toBe(true);
    after.onVideo({ currentTime: 0 } as HTMLVideoElement);
    draw('after').take.props.onClick();
    await Promise.resolve();
    expect(takeFrame).toHaveBeenCalledExactlyOnceWith('/project', 'M01', 0);
  });
  it('пока идёт переобрезка запрещает и кнопку, и сам обработчик извлечения кадра', async () => {
    draw().onVideo({ currentTime: 1.5 } as HTMLVideoElement);
    const busy = draw('before', true);
    expect(busy.take.props.disabled).toBe(true);
    expect(busy.take.props.disabledReason).toBe(busyReason);
    busy.take.props.onClick();
    expect(takeFrame).not.toHaveBeenCalled();
    // У того же плеера после снятия запрета доступны 1,5 с × 30 кадров/с.
    const ready = draw();
    expect(ready.take.props.disabled).toBe(false);
    ready.take.props.onClick();
    await Promise.resolve();
    expect(takeFrame).toHaveBeenCalledExactlyOnceWith('/project', 'M01', 45);
  });
});
