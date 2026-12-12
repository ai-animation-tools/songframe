/**
 * Общая таблица случаев фактов кадра (testdata/golden/viewframe/cases.json): Go считает по ней полные факты для
 * агентов (internal/viewframe), здесь та же таблица проверяет карту точки съёмки — направление взгляда, попадание
 * героев в горизонтальный сектор, расстояние до объектов схемы и направление камеры. Земля и транспорт
 * в фактах Go отсекаются по перспективе, поэтому для сравнения с картой используется расстояние.
 */
import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { cameraMatrix, projectPoint } from './camera3d';
import type { Vec3 } from './scheme-volume';
import type { Scheme } from './schemes';
import { viewpointCamera } from './viewpoint-camera';
import { distance, footprintView, inFrame, lookHeading, pathPoint, type SceneViewpoint, type ViewpointPhase } from './viewpoint';

interface PhaseFacts {
  looks: string;
  subjects: { entity: string; in_frame: boolean; place: string; distance: number }[];
  objects: { name: string; in_frame: boolean; place: string; distance: number; hidden_by?: string[] }[];
}

interface CaseFile {
  schemes: Record<string, Scheme>;
  cases: {
    name: string;
    input: { viewpoint: SceneViewpoint; scheme: string | null; vehicles?: string[] };
    expected: { start: PhaseFacts | null; end: PhaseFacts | null };
  }[];
}

const file = JSON.parse(readFileSync(new URL('../../../testdata/golden/viewframe/cases.json', import.meta.url), 'utf8')) as CaseFile;

/** Направление словами, как у Go: ближайшая из восьми сторон света. */
const COMPASS = ['на восток', 'на северо-восток', 'на север', 'на северо-запад', 'на запад', 'на юго-запад', 'на юг', 'на юго-восток'];
const compass = (heading: number): string => COMPASS[Math.round((((heading % 360) + 360) % 360) / 45) % 8];

/** Места объектов, которые Go отсёк по высоте кадра (internal/viewframe/words.go). */
const VERTICAL_OUT = new Set(['под нижним краем кадра', 'над верхним краем кадра']);

/** Плоская поверхность схемы: без высоты, подъёма и верха. */
const flat = (object: Scheme['objects'][number]): boolean => !object.height && !object.elevation && !object.top?.rise;

/** Округление как у Go: половина — от нуля. */
const round1 = (value: number): number => (Math.sign(value) * Math.round(Math.abs(value) * 10)) / 10;

describe('Факты кадра: общая таблица с Go', () => {
  it('таблица не пуста', () => {
    expect(file.cases.length).toBeGreaterThan(0);
  });
  for (const item of file.cases) {
    for (const phase of ['start', 'end'] as ViewpointPhase[]) {
      const facts = item.expected[phase];
      if (!facts) continue;
      it(`${item.name} · ${phase}`, () => {
        const { viewpoint } = item.input;
        const scheme = file.schemes[item.input.scheme!];
        expect(compass(lookHeading(viewpoint, phase)!)).toBe(facts.looks);
        const camera = pathPoint(viewpoint.camera, phase)!;
        for (const subject of facts.subjects) {
          const path = viewpoint.subjects!.find((candidate) => candidate.entity === subject.entity)!;
          const at = pathPoint(path, phase)!;
          // В этих расстановках людей карта видит тот же азимут. У машины карта отмечает центр,
          // а попадание в фактах определяется по всей коробке.
          if (!item.input.vehicles?.includes(subject.entity)) {
            expect(inFrame(viewpoint, phase, at), subject.entity).toBe(subject.in_frame || VERTICAL_OUT.has(subject.place));
          }
          expect(round1(distance(camera, at)), subject.entity).toBe(subject.distance);
        }
        for (const object of facts.objects) {
          const source = scheme.objects.find((candidate) => candidate.name === object.name)!;
          const view = footprintView(viewpoint, phase, [source.shape])!;
          if (flat(source)) {
            // Сектор карты и сечение перспективы с землёй различаются. Расстояние до отсечённой части
            // не меньше расстояния до всей поверхности, которое показывает карта.
            if (object.in_frame || object.hidden_by?.length) {
              expect(round1(view.distance), object.name).toBeLessThanOrEqual(object.distance);
            } else {
              expect(round1(view.distance), object.name).toBe(object.distance);
            }
          } else if (VERTICAL_OUT.has(object.place)) {
            expect(view.inFrame, object.name).toBe(true);
          } else if (!object.in_frame && object.hidden_by?.length) {
            // Закрыт целиком другими объектами: по горизонтали он в секторе, место называет заслоняющих.
            expect(view.inFrame, object.name).toBe(true);
            expect(object.place, object.name).toBe(`закрыто: ${object.hidden_by.join(', ')}`);
            expect(round1(view.distance), object.name).toBe(object.distance);
          } else {
            expect(view.inFrame, object.name).toBe(object.in_frame);
            expect(round1(view.distance), object.name).toBe(object.distance);
          }
        }
      });
    }
  }
});

describe('Перспектива точки съёмки', () => {
  // Те же синтетические точки, что в Go-проверках, через матрицу фактического вида из камеры.
  it.each<{ name: string; tilt: number; point: Vec3; x: number; y: number }>([
    { name: 'макушка героя ниже кадра', tilt: 60, point: [1, 0, 1.7], x: 0, y: -4.28349 },
    { name: 'угол плитки сбоку', tilt: -80, point: [0.075, 0.225, 0], x: -0.2453, y: -0.39534 },
    { name: 'угол плитки в надире', tilt: -90, point: [-0.7, -0.4, 0], x: -0.75777, y: -0.7698 },
    { name: 'часть кузова в кадре', tilt: 0, point: [11, 2.75, 1], x: -0.43301, y: -0.16796 },
    { name: 'площадка у горизонта', tilt: 0, point: [20000, 0, 0], x: 0, y: -0.000246 }
  ])('$name', ({ tilt, point, x, y }) => {
    const viewpoint: SceneViewpoint = {
      location: 'sample',
      side: 'west',
      size: 'wide',
      camera: { start: [0, 0] },
      heading: { start: 0 },
      tilt: { start: tilt }
    };
    const [width, height] = [1600, 900];
    const matrix = cameraMatrix(viewpointCamera(viewpoint, 'start')!, width, height, 20050);
    const [px, py] = projectPoint(matrix, point, width, height)!;
    expect((2 * px) / width - 1).toBeCloseTo(x, 5);
    expect(1 - (2 * py) / height).toBeCloseTo(y, 5);
  });
});
