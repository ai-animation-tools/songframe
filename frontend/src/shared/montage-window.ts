import type { DetachedWindowApi, DetachedWindowEvent } from './detached-window';
import type { MontageDraft } from './montage';

/** Состояние передаётся только при изменении монтажа или явной перемотке; кадры идут отдельно. */
export interface MontageWindowState {
  project: string;
  /** Частота проекта передаётся явно: отдельное окно открыто вне контекста проекта. */
  fps: number;
  draft: MontageDraft;
  trackUrl: string | null;
  frame: number;
  seekVersion: number;
  selectedClipId: string | null;
  suspended: boolean;
  theme: 'light' | 'dark' | 'system';
  loop: boolean;
  volume: number;
}

export type MontageWindowMessage =
  | { type: 'ready' }
  | { type: 'state'; state: MontageWindowState }
  | { type: 'frame'; frame: number }
  | { type: 'metadata'; path: string; frames: number; sha256?: string }
  | { type: 'trackFrames'; frames: number }
  | { type: 'sourceUnavailable' }
  | { type: 'preferences'; loop: boolean; volume: number }
  | { type: 'command'; action: 'toggle' | 'previousFrame' | 'nextFrame' };

export type MontageWindowEvent = DetachedWindowEvent<MontageWindowMessage>;

/** Отдельное окно плеера монтажа. */
export type MontageWindowApi = DetachedWindowApi<MontageWindowMessage>;
