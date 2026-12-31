/** Сеанс витрины с синтетическим оригиналом. Экспорт и кодирование выполняет сам Workspace. */
import { emptyDocument, encodeDocument } from '@frameduet/editor';
import type { SheetsApi } from '@shared/sheets';
import { storyFileUrl } from './storybook';

export function sheetStoryApi(): SheetsApi {
  const size = { width: 1600, height: 900 };
  const rect = { ...size, x: 0, y: 0 };
  const source = { id: 'original', name: 'marks.png', path: 'originals/original.png', ...size };
  let saved = encodeDocument({
    ...emptyDocument(),
    originals: [source],
    compositions: [
      {
        id: 'one',
        name: 'Площадь',
        canvas: { ...size, background: '#ffffff' },
        frames: [{ id: 'frame', rect, content: { source: { kind: 'original', id: source.id }, crop: null, fit: 'contain' } }]
      }
    ]
  });
  let draft = '';
  let count = 0;
  const original = (id: string) => ({
    id,
    url: storyFileUrl(id === source.id ? '/mock/story-frame-a.png' : '/mock/story-frame-b.png'),
    fingerprint: id === source.id ? 'marks' : 'import'
  });
  const images = [original(source.id)];
  return {
    open: async (_, mode) => {
      if (mode === 'discard') draft = '';
      return { generation: 1, hasDraft: !!draft, document: mode === 'recover' ? draft : saved, originals: images };
    },
    import: async (_project, _generation, paths) =>
      paths.map((path) => {
        const item = original('image' + images.length);
        images.push(item);
        return { ...item, name: path.split('/').pop()!, path: 'originals/' + item.id + '.png', ...size };
      }),
    save: async (_p, _g, _r, document, auto) => {
      if (auto) draft = document;
      else {
        saved = document;
        draft = '';
      }
    },
    export: async () => '/mock/' + ++count + '/story-frame-a.png'
  };
}
