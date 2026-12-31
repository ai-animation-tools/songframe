/** Координаты выделения в просмотре и сведения для текстового задания берутся из того же снимка, что и PNG. */
import { resolveFrameGeometry, type Rect, type SheetExportContext, type ProjectDocument } from '@frameduet/editor';
import type { ProductionSheet } from '@shared/production-workflow';

export type Panel = NonNullable<ProductionSheet['panels']>[number];

/** Прямоугольник на листе — в долях, вырез оригинала — в его пикселях. */
function panel(source: string, originalId: string, canvas: { width: number; height: number }, visible: Rect, crop: Rect): Panel {
  return {
    source,
    originalId,
    role: '',
    x: visible.x / canvas.width,
    y: visible.y / canvas.height,
    width: visible.width / canvas.width,
    height: visible.height / canvas.height,
    crop: [crop.x, crop.y, crop.width, crop.height].map((n) => Number(n.toFixed(3))).join(', ')
  };
}

export function sheetPanels({ document, compositionId }: SheetExportContext): Panel[] {
  const sheet = document.compositions.find((c) => c.id === compositionId)!;
  return sheet.frames.flatMap(({ rect, content }) => {
    if (!content) return [];
    const { source, crop, fit } = content;
    const fragment = source.kind === 'fragment' ? document.fragments.find((f) => f.id === source.id) : undefined;
    const original = document.originals.find((o) => o.id === (fragment?.originalId ?? source.id))!;
    const area = crop ?? fragment?.rect ?? { x: 0, y: 0, width: original.width, height: original.height };
    const geometry = resolveFrameGeometry(rect, area, fit);
    return [panel(fragment ? original.name + ' · ' + fragment.name : original.name, original.id, sheet.canvas, geometry.canvas, geometry.original)];
  });
}

/** Штатное разделение готового листа сохраняет прямоугольники как фрагменты, файлы не нарезаются. */
export function fragmentPanels(document: ProjectDocument): Panel[] {
  const image = document.originals[0];
  return document.fragments.filter((f) => f.originalId === image.id).map((f) => panel(f.name, image.id, image, f.rect, f.rect));
}
