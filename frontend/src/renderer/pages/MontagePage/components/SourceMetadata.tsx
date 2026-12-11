import type { ReactElement } from 'react';
import { secondsToFrames } from '@shared/video';
import type { MontageSource } from '@shared/montage';
import { projectMediaUrl } from '../model';
import { useProjectFps } from '../../../hooks/useProjectFps';

/** Длина неизвестного оригинала поступает из браузера: для открытия монтажа ffprobe не нужен. */
export function SourceMetadata({
  project,
  sources,
  onMetadata
}: {
  project: string;
  sources: MontageSource[];
  onMetadata: (path: string, frames: number, sha256?: string) => void;
}): ReactElement {
  const fps = useProjectFps();
  return (
    <div hidden>
      {sources
        .filter((source) => source.kind === 'video' && source.frames === null && !!source.sha256)
        .map((source) => (
          <video
            key={`${source.path}:${source.sha256}`}
            preload="metadata"
            muted
            src={projectMediaUrl(project, source.path, source.sha256)}
            onLoadedMetadata={(event) => {
              const duration = event.currentTarget.duration;
              if (Number.isFinite(duration) && duration > 0) onMetadata(source.path, Math.max(1, secondsToFrames(duration, fps)), source.sha256);
            }}
          />
        ))}
    </div>
  );
}
