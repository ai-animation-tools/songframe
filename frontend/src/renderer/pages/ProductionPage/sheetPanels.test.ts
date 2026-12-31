import { describe, it, expect } from 'vitest';
import { emptyDocument, type ProjectDocument } from '@frameduet/editor';
import { sheetPanels, fragmentPanels } from './sheetPanels';

describe('Разметка листа', () => {
  const canvas = { width: 1000, height: 500, background: null };
  const rect = { x: 100, y: 50, width: 300, height: 200 };
  const source = { kind: 'original' as const, id: 'source' };
  const doc: ProjectDocument = {
    ...emptyDocument(),
    originals: [{ id: 'source', name: 'test.png', path: 'originals/test.png', width: 1000, height: 500 }],
    fragments: [{ id: 'edge', originalId: 'source', name: 'край', rect }],
    compositions: [
      { id: 'one', name: 'A', canvas, frames: [] },
      {
        id: 'two',
        name: 'A',
        canvas,
        frames: [
          { id: 'empty', rect, content: null },
          { id: 'fit', rect, content: { source, fit: 'contain', crop: null } },
          { id: 'cover', rect: { ...rect, x: 500 }, content: { source, fit: 'cover', crop: null } },
          { id: 'fragment', rect: { ...rect, y: 270 }, content: { source: { kind: 'fragment', id: 'edge' }, fit: 'contain', crop: null } }
        ]
      }
    ]
  };
  it('различает одноимённые листы, пустые поля и вырезы одного оригинала', () => {
    expect(sheetPanels({ document: doc, compositionId: 'one' })).toEqual([]);
    const p = sheetPanels({ document: doc, compositionId: 'two' });
    expect(p).toHaveLength(3);
    expect(p[0]).toMatchObject({ source: 'test.png', role: '', x: 0.1, y: 0.15, width: 0.3, height: 0.3, crop: '0, 0, 1000, 500' });
    expect(p[1]).toMatchObject({ x: 0.5, y: 0.1, crop: '125, 0, 750, 500' });
    expect(p[2]).toMatchObject({ source: 'test.png · край', y: 0.54, crop: '100, 50, 300, 200' });
    expect(fragmentPanels(doc)[0]).toMatchObject({ x: 0.1, y: 0.1, width: 0.3, height: 0.4 });
  });
});
