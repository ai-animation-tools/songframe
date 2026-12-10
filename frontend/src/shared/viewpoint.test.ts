import { describe, expect, it } from 'vitest';
import type { Scheme, SchemeShape, SchemesFile } from './schemes';
import {
  aimHeading,
  angleFrom,
  createViewpoint,
  distance,
  footprintView,
  fovThrough,
  headingBetween,
  inFrame,
  linkedShapes,
  lookHeading,
  moves,
  pointAt,
  removePoint,
  setHeading,
  setCameraHeight,
  setTilt,
  ownTilt,
  tiltMoves,
  withoutTilt,
  cameraHeight,
  setLead,
  setPoint,
  subjectFacing,
  sideFromPoints,
  sideOfHeading,
  viewSector,
  viewpointFov,
  viewpointHeading,
  withFov,
  withoutHeading,
  withoutPoints,
  withReferences,
  viewpointFromShot,
  poseChanges,
  setPose,
  subjectPose,
  type SceneViewpoint
} from './viewpoint';

const base: SceneViewpoint = { location: 'yard', side: 'south', size: 'wide' };

describe('угол обзора', () => {
  it('по крупности, пока свой не задан', () => {
    expect(viewpointFov(base)).toBe(60);
    expect(viewpointFov({ ...base, size: 'close' })).toBe(25);
    expect(viewpointFov({ ...base, size: 'detail', fov: 30 })).toBe(30);
  });

  it('свой угол хранится только при отличии от крупности, в пределах и целым', () => {
    expect(withFov(base, 18.4)).toEqual({ ...base, fov: 18 });
    expect(withFov(base, 60)).toEqual(base);
    expect(withFov({ ...base, fov: 18 }, undefined)).toEqual(base);
    expect(withFov(base, 1)).toEqual({ ...base, fov: 5 });
    expect(withFov(base, 400)).toEqual({ ...base, fov: 120 });
  });
});

describe('направление и сторона', () => {
  it('сторона задаёт взгляд к противоположной стороне', () => {
    expect(viewpointHeading('south')).toBe(90);
    expect(viewpointHeading('north')).toBe(270);
    expect(viewpointHeading('east')).toBe(180);
    expect(viewpointHeading('west')).toBe(0);
    expect(viewpointHeading('top')).toBeNull();
  });

  it('направление между точками в градусах от востока против часовой', () => {
    expect(headingBetween([0, 0], [5, 0])).toBe(0);
    expect(headingBetween([0, 0], [0, 5])).toBe(90);
    expect(headingBetween([0, 0], [-5, 0])).toBe(180);
    expect(headingBetween([0, 0], [0, -5])).toBe(270);
    expect(headingBetween([0, 0], [3, 3])).toBeCloseTo(45, 9);
    expect(headingBetween([1, 1], [1, 1])).toBeNull();
  });

  it('камера стоит со стороны, противоположной взгляду; диагональ уходит по часовой стрелке', () => {
    // Таблица: направление взгляда → сторона камеры.
    const table: [number, string][] = [
      [0, 'west'],
      [30, 'west'],
      [44.9, 'west'],
      [45, 'west'],
      [45.1, 'south'],
      [90, 'south'],
      [135, 'south'],
      [135.1, 'east'],
      [180, 'east'],
      [225, 'east'],
      [225.1, 'north'],
      [270, 'north'],
      [315, 'north'],
      [315.1, 'west'],
      [359.9, 'west'],
      [360, 'west'],
      [-90, 'north']
    ];
    for (const [heading, side] of table) expect([heading, sideOfHeading(heading)]).toEqual([heading, side]);
  });

  it('взгляд от камеры на героя; без точек — по стороне; сверху — нет', () => {
    const tracking = setPoint(
      setPoint(setPoint(setPoint(base, 'camera', 'start', [-3, 0]), 'camera', 'end', [-3, 15]), { entity: 'fedor' }, 'start', [1, 0]),
      { entity: 'fedor' },
      'end',
      [1, 15]
    );
    // Камера на дороге западнее тротуара смотрит на восток: сторона пересчитана в «с запада».
    expect(tracking.side).toBe('west');
    expect(sideFromPoints(tracking)).toBe(true);
    expect(lookHeading(tracking, 'start')).toBe(0);
    expect(lookHeading(tracking, 'end')).toBe(0);
    expect(moves(tracking.camera)).toBe(true);
    // Панорама: камера на месте, герой уходит на север — взгляд поворачивается.
    const pan = setPoint(setPoint(setPoint(base, 'camera', 'start', [0, 0]), { entity: 'girl' }, 'start', [5, 0]), { entity: 'girl' }, 'end', [0, 5]);
    expect(lookHeading(pan, 'start')).toBe(0);
    expect(lookHeading(pan, 'end')).toBe(90);
    expect(moves(pan.camera)).toBe(false);
    expect(lookHeading(base, 'start')).toBe(90);
    expect(lookHeading({ ...tracking, side: 'top' }, 'start')).toBeNull();
    expect(sideFromPoints({ ...tracking, side: 'top' })).toBe(false);
  });
});

describe('правка точек', () => {
  it('конец без начала ставит начало; новый герой встаёт в конец списка', () => {
    const first = setPoint(base, { entity: 'fedor' }, 'end', [2, 2]);
    expect(first.subjects).toEqual([{ entity: 'fedor', start: [2, 2] }]);
    const two = setPoint(first, { entity: 'stepan' }, 'start', [9, 7]);
    expect(two.subjects?.map((subject) => subject.entity)).toEqual(['fedor', 'stepan']);
  });

  it('главный герой переставляется первым, прицел на всех героев и сторона не меняются', () => {
    let viewpoint = setPoint(base, 'camera', 'start', [0, 0]);
    viewpoint = setPoint(viewpoint, { entity: 'fedor' }, 'start', [0, 5]);
    expect(viewpoint.side).toBe('south');
    // Второй герой на востоке: прицел посередине (45°), северо-восток относится к востоку — камера с запада.
    viewpoint = setPoint(viewpoint, { entity: 'stepan' }, 'start', [5, 0]);
    expect(lookHeading(viewpoint, 'start')).toBeCloseTo(45, 9);
    expect(viewpoint.side).toBe('west');
    viewpoint = setLead(viewpoint, 'stepan');
    expect(viewpoint.subjects?.[0].entity).toBe('stepan');
    expect(viewpoint.side).toBe('west');
    expect(lookHeading(viewpoint, 'start')).toBeCloseTo(45, 9);
  });

  it('прицел — середина углового разброса героев, в том числе через 0°; герой в точке камеры не считается', () => {
    expect(aimHeading([0, 0], [[10, 0]])).toBe(0);
    expect(
      aimHeading(
        [0, 0],
        [
          [10, -1.763],
          [10, 1.763],
          [10, 0.5]
        ]
      )
    ).toBeCloseTo(0, 2);
    expect(
      aimHeading(
        [0, 0],
        [
          [-5, 5],
          [5, 5],
          [0, 5]
        ]
      )
    ).toBeCloseTo(90, 9);
    expect(aimHeading([0, 0], [[0, 0]])).toBeNull();
    expect(aimHeading([0, 0], [])).toBeNull();
  });

  it('в кадре — герои в пределах половины угла обзора от прицела', () => {
    // Камера южнее двух героев, разнесённых на 10 м в 11 м перед ней: им нужно около 49°.
    const pair: SceneViewpoint = {
      ...base,
      fov: 30,
      camera: { start: [0, -28] },
      subjects: [
        { entity: 'ivan', start: [-5, -17] },
        { entity: 'pasha', start: [5, -17] },
        { entity: 'tree', start: [-9, -15] }
      ]
    };
    expect(lookHeading(pair, 'start')).toBeCloseTo(
      90 + (angleFrom(90, headingBetween([0, -28], [5, -17])!) + angleFrom(90, headingBetween([0, -28], [-9, -15])!)) / 2,
      9
    );
    const two = { ...pair, subjects: pair.subjects!.slice(0, 2) };
    expect(lookHeading(two, 'start')).toBeCloseTo(90, 9);
    expect(inFrame(two, 'start', [-5, -17])).toBe(false);
    expect(inFrame({ ...two, fov: 50 }, 'start', [-5, -17])).toBe(true);
    expect(inFrame({ ...two, fov: 50 }, 'start', [5, -17])).toBe(true);
    expect(inFrame({ ...two, side: 'top' }, 'start', [5, -17])).toBeNull();
    expect(inFrame({ ...base }, 'start', [5, -17])).toBeNull();
  });

  it('убирает конец пути или камеру и героя целиком; пустые поля не хранятся', () => {
    let viewpoint = setPoint(setPoint(base, 'camera', 'start', [0, 0]), 'camera', 'end', [0, 4]);
    viewpoint = setPoint(viewpoint, { entity: 'fedor' }, 'start', [0, 5]);
    expect(removePoint(viewpoint, 'camera', 'end').camera).toEqual({ start: [0, 0] });
    expect(removePoint(viewpoint, 'camera', 'start').camera).toBeUndefined();
    const withoutHero = removePoint(viewpoint, { entity: 'fedor' }, 'start');
    expect('subjects' in withoutHero).toBe(false);
    expect(withoutPoints(viewpoint)).toEqual({ location: 'yard', side: 'south', size: 'wide' });
  });

  it('без референса герой уходит из точки, главным становится следующий', () => {
    let viewpoint = setPoint(base, 'camera', 'start', [0, 0]);
    viewpoint = setPoint(setPoint(viewpoint, { entity: 'fedor' }, 'start', [0, 5]), { entity: 'girl' }, 'start', [1, 5]);
    expect(withReferences(viewpoint, ['fedor', 'girl', 'yard'])).toBe(viewpoint);
    expect(withReferences(viewpoint, ['girl']).subjects).toEqual([{ entity: 'girl', start: [1, 5] }]);
    expect('subjects' in withReferences(viewpoint, ['yard'])).toBe(false);
    expect(withReferences(viewpoint, ['yard']).camera).toEqual({ start: [0, 0] });
  });
});

describe('сектор и расстояния', () => {
  it('сектор: от камеры дуга от левого края к правому', () => {
    const sector = viewSector([0, 0], 90, 90, 10, 2);
    expect(sector[0]).toEqual([0, 0]);
    expect(sector[1][0]).toBeCloseTo(-7.0711, 3);
    expect(sector[1][1]).toBeCloseTo(7.0711, 3);
    expect(sector[2][0]).toBeCloseTo(0, 9);
    expect(sector[3][0]).toBeCloseTo(7.0711, 3);
    const north = pointAt([0, 0], 90, 10);
    expect(north[1]).toBeCloseTo(10, 9);
  });

  it('угол через точку края симметричен и учитывает переход через 0°', () => {
    expect(fovThrough([0, 0], 90, [10, 10])).toBeCloseTo(90, 9);
    expect(fovThrough([0, 0], 90, [-10, 10])).toBeCloseTo(90, 9);
    expect(fovThrough([0, 0], 0, [10, -10])).toBeCloseTo(90, 9);
    expect(fovThrough([0, 0], 0, [-10, 0])).toBeCloseTo(360, 9);
    expect(distance([0, 0], [3, 4])).toBe(5);
  });
});

describe('точка съёмки с другого плана', () => {
  const source: SceneViewpoint = {
    location: 'street',
    side: 'east',
    size: 'medium',
    fov: 35,
    camera: { start: [10, 3], end: [9, 3] },
    heading: { start: 185, end: 190 },
    camera_height: { start: 1.45, end: 1.2 },
    tilt: { start: 0, end: -3 },
    subjects: [
      { entity: 'fedor', start: [7, 3] },
      { entity: 'girl', start: [7, 4], end: [7.5, 3.5] },
      { entity: 'car', start: [5, 20], end: [5, 6] },
      { entity: 'van', start: [3, 10], facing: 45 }
    ]
  };
  it('берёт последний кадр неподвижно: камеру, направление, высоту, наклон и места героев', () => {
    expect(viewpointFromShot(source, ['fedor', 'girl', 'car', 'van'], ['car', 'van'])).toEqual({
      location: 'street',
      side: 'east',
      size: 'medium',
      fov: 35,
      camera: { start: [9, 3] },
      heading: { start: 190 },
      camera_height: { start: 1.2 },
      tilt: { start: -3 },
      subjects: [
        { entity: 'fedor', start: [7, 3] },
        { entity: 'girl', start: [7.5, 3.5] },
        { entity: 'car', start: [5, 6], facing: 270 },
        { entity: 'van', start: [3, 10], facing: 45 }
      ]
    });
  });
  it('оставляет только героев из референсов плана, человеку направление по ходу не пишет', () => {
    const copied = viewpointFromShot(source, ['girl']);
    expect(copied.subjects).toEqual([{ entity: 'girl', start: [7.5, 3.5] }]);
  });
  it('камера без своего направления по-прежнему целится в героев', () => {
    const aimed: SceneViewpoint = {
      location: 'street',
      side: 'south',
      size: 'wide',
      camera: { start: [0, 0] },
      subjects: [{ entity: 'fedor', start: [0, 5], end: [5, 5] }]
    };
    const copied = viewpointFromShot(aimed, ['fedor']);
    expect('heading' in copied).toBe(false);
    expect(copied.subjects).toEqual([{ entity: 'fedor', start: [5, 5] }]);
  });
});

describe('поза героя', () => {
  const base: SceneViewpoint = {
    location: 'street',
    side: 'south',
    size: 'wide',
    camera: { start: [0, 0] },
    subjects: [
      { entity: 'fedor', start: [0, 5] },
      { entity: 'girl', start: [2, 5] }
    ]
  };
  const fedor = (viewpoint: SceneViewpoint): NonNullable<SceneViewpoint['subjects']>[number] => viewpoint.subjects![0];

  it('без позы стоит; «стоя» весь план не хранится, конец как начало — тоже', () => {
    expect(subjectPose(fedor(base), 'start')).toBe('standing');
    expect(subjectPose(fedor(base), 'end')).toBe('standing');
    const sitting = setPose(base, 'fedor', 'start', 'sitting');
    expect(fedor(sitting).pose).toEqual({ start: 'sitting' });
    // Без конца поза весь план как на первом кадре.
    expect(subjectPose(fedor(sitting), 'end')).toBe('sitting');
    expect(poseChanges(fedor(sitting))).toBe(false);
    expect(fedor(setPose(sitting, 'fedor', 'end', 'sitting')).pose).toEqual({ start: 'sitting' });
    expect('pose' in fedor(setPose(sitting, 'fedor', 'start', 'standing'))).toBe(false);
    expect(sitting.subjects![1]).toBe(base.subjects![1]);
  });

  it('садится или встаёт за план: конец со своим значением, начало — текущая поза первого кадра', () => {
    const sitsDown = setPose(base, 'fedor', 'end', 'sitting');
    expect(fedor(sitsDown).pose).toEqual({ start: 'standing', end: 'sitting' });
    expect(poseChanges(fedor(sitsDown))).toBe(true);
    expect(subjectPose(fedor(sitsDown), 'end')).toBe('sitting');
    const standsUp = setPose(setPose(base, 'fedor', 'start', 'sitting'), 'fedor', 'end', 'standing');
    expect(fedor(standsUp).pose).toEqual({ start: 'sitting', end: 'standing' });
    // Начало, ставшее как конец, убирает смену позы.
    expect('pose' in fedor(setPose(standsUp, 'fedor', 'start', 'standing'))).toBe(false);
  });

  it('перестановка героя по схеме и копия с другого плана сохраняют позу', () => {
    const sitting = setPose(base, 'fedor', 'start', 'sitting');
    expect(fedor(setPoint(sitting, { entity: 'fedor' }, 'end', [1, 6])).pose).toEqual({ start: 'sitting' });
    expect(fedor(removePoint(setPoint(sitting, { entity: 'fedor' }, 'end', [1, 6]), { entity: 'fedor' }, 'end')).pose).toEqual({ start: 'sitting' });
    // С другого плана герой начинает в позе, в которой тот план закончил.
    expect(fedor(viewpointFromShot(setPose(base, 'fedor', 'end', 'sitting'), ['fedor'])).pose).toEqual({ start: 'sitting' });
    expect('pose' in fedor(viewpointFromShot(setPose(sitting, 'fedor', 'end', 'standing'), ['fedor']))).toBe(false);
  });
});

describe('новая точка съёмки', () => {
  const schemes: SchemesFile = { schema_version: 1, schemes: [{ id: 's1', location: 'street', title: 'Улица', objects: [] }] };
  it('берёт единственную локацию с видом сверху, иначе первую', () => {
    expect(createViewpoint(['yard', 'street'], schemes)).toEqual({ location: 'street', side: 'south', size: 'wide' });
    expect(createViewpoint(['yard', 'street'], null)).toEqual({ location: 'yard', side: 'south', size: 'wide' });
    expect(createViewpoint([], schemes)).toBeNull();
  });
});

describe('своё направление камеры', () => {
  const placed: SceneViewpoint = { ...base, camera: { start: [0, 0] }, subjects: [{ entity: 'fedor', start: [0, 5] }] };

  it('заменяет прицел на героев, задаёт сторону и отметки кадра; конец без своего — как начало', () => {
    expect(lookHeading(placed, 'start')).toBe(90);
    const turned = setHeading(placed, 'start', 0.4);
    expect(turned.heading).toEqual({ start: 0 });
    expect(turned.side).toBe('west');
    expect(lookHeading(turned, 'start')).toBe(0);
    expect(lookHeading(turned, 'end')).toBe(0);
    expect(inFrame(turned, 'start', [0, 5])).toBe(false);
    expect(sideFromPoints(turned)).toBe(true);
  });

  it('конец без своего начала начинает поворот с текущего направления; конец как начало не хранится', () => {
    const pan = setHeading(placed, 'end', -90);
    expect(pan.heading).toEqual({ start: 90, end: 270 });
    expect(lookHeading(pan, 'end')).toBe(270);
    expect(pan.side).toBe('south');
    expect(setHeading(pan, 'end', 90).heading).toEqual({ start: 90 });
    expect(setHeading(placed, 'start', 359.6).heading).toEqual({ start: 0 });
  });

  it('прицел на героев возвращается кнопкой; без камеры и при смене локации направление уходит', () => {
    const turned = setHeading(placed, 'start', 0);
    const back = withoutHeading(turned);
    expect('heading' in back).toBe(false);
    expect(back.side).toBe('south');
    expect('heading' in removePoint(turned, 'camera', 'start')).toBe(false);
    expect(removePoint(setHeading({ ...turned, camera: { start: [0, 0], end: [1, 0] } }, 'end', 45), 'camera', 'end').heading).toEqual({ start: 0, end: 45 });
    expect('heading' in withoutPoints(turned)).toBe(false);
    expect(lookHeading({ ...turned, side: 'top' }, 'start')).toBeNull();
  });
});

describe('предмет схемы как референс плана', () => {
  // Камера в 10 м южнее дома 6×6, смотрит на север.
  const house: SchemeShape = { type: 'rect', center: [0, 10], size: [6, 6] };
  const looking: SceneViewpoint = { ...base, camera: { start: [0, -3] }, heading: { start: 90 } };

  it('расстояние — до ближайшего края контура, а не до центра или угла', () => {
    expect(footprintView(looking, 'start', [house])!.distance).toBeCloseTo(10, 9);
    expect(footprintView({ ...looking, camera: { start: [0, 10] } }, 'start', [house])!.distance).toBe(0);
    expect(footprintView({ ...base }, 'start', [house])).toBeNull();
  });

  it('в кадре, если хоть часть контура в угле обзора; длинная стена с концами за краями кадра — тоже', () => {
    expect(footprintView({ ...looking, fov: 10 }, 'start', [house])!.inFrame).toBe(true);
    expect(footprintView({ ...looking, heading: { start: 0 }, fov: 30 }, 'start', [house])!.inFrame).toBe(false);
    const wall: SchemeShape = {
      type: 'line',
      points: [
        [-50, 20],
        [50, 20]
      ]
    };
    expect(footprintView({ ...looking, fov: 5 }, 'start', [wall])!.inFrame).toBe(true);
    // Стена позади камеры, огибающая её с обеих сторон, в кадр не попадает.
    const behind: SchemeShape = {
      type: 'line',
      points: [
        [-50, -10],
        [50, -10]
      ]
    };
    expect(footprintView({ ...looking, fov: 60 }, 'start', [behind])!.inFrame).toBe(false);
    expect(footprintView({ ...looking, side: 'top' }, 'start', [house])!.inFrame).toBeNull();
  });

  it('фигуры предмета — объекты схемы со ссылкой на сущность', () => {
    const scheme: Scheme = {
      id: 's',
      location: 'yard',
      title: 'Двор',
      objects: [
        { id: 'o1', name: 'Дом', shape: house, entity: 'dom' },
        { id: 'o2', name: 'Пристройка', shape: { type: 'point', at: [5, 5] }, entity: 'dom' },
        { id: 'o3', name: 'Забор', shape: { type: 'point', at: [9, 9] } }
      ]
    };
    expect(linkedShapes(scheme, 'dom')).toHaveLength(2);
    expect(linkedShapes(scheme, 'stol')).toEqual([]);
    expect(linkedShapes(null, 'dom')).toEqual([]);
  });
});

describe('высота камеры', () => {
  const base: SceneViewpoint = { location: 'yard', side: 'south', size: 'wide', camera: { start: [0, 0] } };

  it('по умолчанию уровень глаз, своя — на кадре, уровень глаз без подъёма не хранится', () => {
    expect(cameraHeight(base, 'start')).toBe(1.6);
    const low = setCameraHeight(base, 'start', 0.304);
    expect(low.camera_height).toEqual({ start: 0.3 });
    expect(cameraHeight(low, 'end')).toBe(0.3);
    const crane = setCameraHeight(low, 'end', 12);
    expect(crane.camera_height).toEqual({ start: 0.3, end: 12 });
    expect(cameraHeight(crane, 'end')).toBe(12);
    // Конец, равный началу, и уровень глаз без подъёма не пишутся.
    expect(setCameraHeight(crane, 'end', 0.3).camera_height).toEqual({ start: 0.3 });
    expect(setCameraHeight(low, 'start', 1.6).camera_height).toBeUndefined();
    // Подъём с уровня глаз хранит начало явно.
    expect(setCameraHeight(base, 'end', 5).camera_height).toEqual({ start: 1.6, end: 5 });
    expect(setCameraHeight(base, 'start', 9999).camera_height).toEqual({ start: 500 });
  });
});

describe('свой наклон камеры', () => {
  const base: SceneViewpoint = { location: 'yard', side: 'south', size: 'wide', camera: { start: [0, 0] } };

  it('без своего — по герою; свой округляется, прижимается к ±90°, конец без начала берёт начало по герою', () => {
    expect(ownTilt(base, 'start')).toBeNull();
    const down = setTilt(base, 'start', -30.4);
    expect(down.tilt).toEqual({ start: -30 });
    expect(ownTilt(down, 'end')).toBe(-30);
    expect(tiltMoves(down)).toBe(false);
    const raise = setTilt(down, 'end', -10);
    expect(raise.tilt).toEqual({ start: -30, end: -10 });
    expect(tiltMoves(raise)).toBe(true);
    // Конец, равный началу, не хранится.
    expect(setTilt(raise, 'end', -30).tilt).toEqual({ start: -30 });
    expect(setTilt(base, 'start', -120).tilt).toEqual({ start: -90 });
    expect(setTilt(base, 'end', 20, -3.2).tilt).toEqual({ start: -3, end: 20 });
    expect(withoutTilt(raise, 'end').tilt).toEqual({ start: -30 });
    expect(withoutTilt(raise).tilt).toBeUndefined();
  });
});

/** Координатная правка меняет путь, сохраняя собственное направление и позу. */
describe('независимые свойства при перестановке транспорта', () => {
  it.each([0, 90].flatMap((facing) => (['start', 'end'] as const).map((phase) => ({ facing, phase }))))(
    '$phase сохраняет facing=$facing и нетронутого соседа',
    ({ facing, phase }) => {
      const neighbor = { entity: 'other', start: [8, 8] as [number, number], facing: 45 };
      const base: SceneViewpoint = {
        location: 'yard',
        side: 'south',
        size: 'wide',
        camera: { start: [0, 0] },
        subjects: [{ entity: 'bus', start: [4, 3], end: [6, 3], facing }, neighbor]
      };
      const before = structuredClone(base);
      const next = setPoint(base, { entity: 'bus' }, phase, [5, 4]);
      expect(next.subjects![0]).toEqual({ ...base.subjects![0], [phase]: [5, 4] });
      expect(subjectFacing(next, 0, phase)).toBe(facing);
      expect(next.subjects![1]).toBe(neighbor);
      expect(base).toEqual(before);
    }
  );
  it('создание и удаление конца сохраняют направление, в том числе перенесённое с другого плана', () => {
    const source: SceneViewpoint = {
      location: 'yard',
      side: 'south',
      size: 'wide',
      subjects: [
        { entity: 'bus', start: [1, 2], end: [1, 4] },
        { entity: 'van', start: [3, 4], facing: 0 }
      ]
    };
    const copied = viewpointFromShot(source, ['bus', 'van'], ['bus', 'van']);
    expect(copied.subjects![0].facing).toBe(90);
    const moved = setPoint(setPoint(copied, { entity: 'bus' }, 'end', [2, 5]), { entity: 'van' }, 'start', [4, 4]);
    expect(moved.subjects![0]).toEqual({ ...copied.subjects![0], end: [2, 5] });
    expect(moved.subjects![1].facing).toBe(0);
    expect(removePoint(moved, { entity: 'bus' }, 'end').subjects![0]).toEqual(copied.subjects![0]);
  });
});
