/** Чистая проверка данных для отдельного окна. Декодирование и сообщения проверяет сам WebView. */
import { expect, it, vi } from 'vitest';
import { nativeMontageDraft } from './native-check';

vi.mock('@wailsio/runtime', () => ({}));

it('передаёт в монтаж собственные версии трека и видео из нативной проверки', () => {
  const track = { path: '/media/тон.wav', kind: 'audio', url: '/wav', sha256: 'a'.repeat(64) };
  const video = { path: '/media/цвета.mp4', kind: 'video', url: '/mp4', sha256: 'b'.repeat(64) };
  const draft = nativeMontageDraft(track, video, 'цвета.mp4');
  expect(draft.audio).toMatchObject({ path: track.path, source_sha256: track.sha256 });
  expect(draft.clips[0]).toMatchObject({ path: 'цвета.mp4', source_sha256: video.sha256 });
});
