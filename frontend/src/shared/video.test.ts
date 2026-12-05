/**
 * Браузер и сборщик должны одинаково разрешать последний кадр на половинной границе.
 * Частоты кадров сверяются со схемами проекта, которые встраивает проверка реестра
 * (internal/lintregistry/schemas).
 */
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import {
  cutFrameOf,
  cutResultFrames,
  cutSeconds,
  fitCutEnd,
  fitCutSpeed,
  FRAME_RATES,
  secondsToFrames,
  partsResultFrames,
  ratioDecimal,
  speedOutsideCalm,
  windowCutAtEdge
} from './video';

describe('сетка кадров build_review', () => {
  it('совпадает с допустимыми частотами реестра и принятых комплектов', () => {
    const schema = (name: string): { properties: Record<string, { enum?: number[]; properties?: Record<string, { enum?: number[] }> }> } =>
      JSON.parse(readFileSync(resolve(__dirname, '../../../internal/lintregistry/schemas', `${name}.schema.json`), 'utf8'));
    expect(schema('scenes').properties.fps.enum).toEqual([...FRAME_RATES]);
    expect(schema('manifest').properties.accepted_edit.properties?.fps.enum).toEqual([...FRAME_RATES]);
  });
  it('совпадает с Decimal ROUND_HALF_UP для длительностей ffprobe', () => {
    expect(secondsToFrames(Number('2.050000'), 30)).toBe(62);
    expect(secondsToFrames(Number('2.049999'), 30)).toBe(61);
    expect(secondsToFrames(Number('2.050001'), 30)).toBe(62);
    expect(secondsToFrames(Number('0.350000'), 30)).toBe(11);
    expect(secondsToFrames(Number('1.020833'), 24)).toBe(24);
    expect(secondsToFrames(Number('0.020000'), 25)).toBe(1);
  });
});

describe('граница монтажного участка', () => {
  it('секунды кадра до тысячных приводятся к кадру, граница между кадрами — нет', () => {
    expect(cutFrameOf(0.833, 30)).toBe(25);
    expect(cutFrameOf(5.167, 30)).toBe(155);
    expect(cutFrameOf(0.042, 24)).toBe(1);
    expect(cutFrameOf(0.8333333333333334, 30)).toBe(25);
    expect(cutFrameOf(0.875, 30)).toBeNull();
    expect(cutFrameOf(0.8325, 30)).toBeNull();
    expect(cutFrameOf(-1, 30)).toBeNull();
  });
  it('номер кадра из поля уходит в приёмку секундами до тысячных и возвращается к тому же кадру', () => {
    // Оригиналы до часа при любой частоте проекта: приёмка получает ровно введённый кадр.
    for (const fps of FRAME_RATES)
      for (let frame = 0; frame <= 3600 * fps; frame++) if (cutFrameOf(cutSeconds(frame, fps), fps) !== frame) expect({ fps, frame }).toBeNull();
    expect(cutSeconds(155, 30)).toBe(5.167);
    expect(cutSeconds(182, 30)).toBe(6.067);
  });
});

describe('длина принятого участка', () => {
  it('считается как в build_review: частное скорости с округлением половины вверх и удержания', () => {
    // 181 кадр при скорости 1,153 — 156,98 → 157 (окно M29 клипа 01).
    expect(cutResultFrames(0, 181, '1.153')).toBe(157);
    expect(cutResultFrames(0, 181, '1,153')).toBe(157);
    expect(cutResultFrames(0, 120, '1')).toBe(120);
    expect(cutResultFrames(30, 120, '0.8')).toBe(113); // 112,5 → 113: половина вверх
    expect(cutResultFrames(0, 5, '2')).toBe(3); // 2,5 → 3
    expect(cutResultFrames(0, 7, '2')).toBe(4); // 3,5 → 4
    expect(cutResultFrames(0, 10, '3')).toBe(3); // 3,33 → 3
    expect(cutResultFrames(0, 100, '1', 2, 5)).toBe(107);
  });

  it('не считает неверный участок, скорость и удержание', () => {
    expect(cutResultFrames(null, 181, '1')).toBeNull();
    expect(cutResultFrames(10, 10, '1')).toBeNull();
    expect(cutResultFrames(0, 181, '')).toBeNull();
    expect(cutResultFrames(0, 181, '0')).toBeNull();
    expect(cutResultFrames(0, 181, '-1')).toBeNull();
    expect(cutResultFrames(0, 181, '1.2.3')).toBeNull();
    expect(cutResultFrames(0, 181, '1', -1)).toBeNull();
    expect(cutResultFrames(0, 181, '1', 0, 1.5)).toBeNull();
    expect(cutResultFrames(0, 1, '4')).toBeNull(); // 0,25 → 0: движение короче кадра
  });
});

describe('конец участка под окно', () => {
  it('даёт окно при скорости и удержаниях, как считает build_review', () => {
    // Окно 279 кадров при скорости 0,9: отрезок 251 кадр (251 / 0,9 = 278,9 → 279).
    expect(fitCutEnd(0, '0.9', 279)).toEqual({ endFrame: 251, frames: 279 });
    expect(fitCutEnd(0, '0,9', 279, 0, 0, 300)).toEqual({ endFrame: 251, frames: 279 });
    // Скорость 0,5 даёт только чётное число кадров движения: нечётному окну достаётся ближайшая меньшая длина.
    expect(fitCutEnd(75, '0,5', 75)).toEqual({ endFrame: 112, frames: 74 });
    expect(fitCutEnd(30, '1', 120, 10, 5)).toEqual({ endFrame: 135, frames: 120 });
    expect(fitCutEnd(0, '1.153', 157)).toMatchObject({ frames: 157 });
    for (const speed of ['0.8', '1.25', '2', '3']) {
      const fit = fitCutEnd(12, speed, 200, 7, 3);
      expect(fit).toMatchObject({ frames: 200 });
      if ('endFrame' in fit) expect(cutResultFrames(12, fit.endFrame, speed, 7, 3)).toBe(200);
    }
  });

  it('при скорости меньше 1 без точного совпадения берёт ближайшую меньшую длину', () => {
    // При скорости 0,5 каждый кадр отрезка — два кадра плана: 101 кадр не набрать.
    expect(fitCutEnd(0, '0.5', 101)).toEqual({ endFrame: 50, frames: 100 });
    // 180 / 0,95 = 189,47 → 189, 181 / 0,95 = 190,53 → 191: 190 кадров движения не набрать.
    expect(fitCutEnd(12, '0.95', 200, 7, 3)).toEqual({ endFrame: 192, frames: 199 });
  });

  it('объясняет, почему конец не подобрать', () => {
    expect(fitCutEnd(0, '0.9', 279, 0, 0, 240)).toEqual({ reason: 'originalTooShort', neededFrames: 251 });
    expect(fitCutEnd(0, '1', 30, 20, 10)).toEqual({ reason: 'holdsTooLong' });
    expect(fitCutEnd(null, '1', 30)).toEqual({ reason: 'invalid' });
    expect(fitCutEnd(0, '0', 30)).toEqual({ reason: 'invalid' });
    expect(fitCutEnd(0, '1', 30, 1.5)).toEqual({ reason: 'invalid' });
  });
});

describe('участок у края оригинала', () => {
  it('ставит участок длиной в окно к началу или к концу оригинала', () => {
    // Оригинал 151 кадр, окно 146: от начала — кадры 0–146, до конца — 5–151.
    expect(windowCutAtEdge('start', 151, '1', 146)).toEqual({ startFrame: 0, endFrame: 146, frames: 146 });
    expect(windowCutAtEdge('end', 151, '1', 146)).toEqual({ startFrame: 5, endFrame: 151, frames: 146 });
    // Скорость и удержания учитываются как у подгонки конца: 251 / 0,9 → 279 кадров движения.
    expect(windowCutAtEdge('end', 300, '0.9', 289, 6, 4)).toEqual({ startFrame: 49, endFrame: 300, frames: 289 });
  });

  it('объясняет, почему участок не поставить', () => {
    expect(windowCutAtEdge('end', 120, '1', 146)).toEqual({ reason: 'originalTooShort', neededFrames: 146 });
    expect(windowCutAtEdge('start', 151, '1', 30, 20, 10)).toEqual({ reason: 'holdsTooLong' });
    expect(windowCutAtEdge('start', 0, '1', 146)).toEqual({ reason: 'invalid' });
    expect(windowCutAtEdge('start', 151, '0', 146)).toEqual({ reason: 'invalid' });
  });
});

describe('скорость под окно', () => {
  it('подбирает скорость до сотых, при которой участок занимает окно', () => {
    // Участок 106 кадров в окно 151: 106 / 0,7 = 151,4 → 151.
    expect(fitCutSpeed(0, 106, 151)).toEqual({ speed: '0.7', frames: 151 });
    expect(fitCutSpeed(10, 160, 150)).toEqual({ speed: '1', frames: 150 });
    expect(fitCutSpeed(0, 180, 144)).toEqual({ speed: '1.25', frames: 144 });
    // Удержания занимают часть окна: движению остаётся 140 кадров.
    expect(fitCutSpeed(0, 105, 150, 6, 4)).toEqual({ speed: '0.75', frames: 150 });
  });

  it('без точной скорости до сотых не превышает окно', () => {
    // 100 / 0,67 = 149,25 → 149; 100 / 0,66 = 151,5 → 152: 150 кадров движения не набрать.
    const fit = fitCutSpeed(0, 100, 150);
    expect(fit).toEqual({ speed: '0.67', frames: 149 });
    for (const [span, window] of [
      [37, 151],
      [200, 151],
      [1, 30],
      [313, 97]
    ]) {
      const result = fitCutSpeed(0, span, window);
      expect(result).toHaveProperty('speed');
      if ('speed' in result) {
        expect(result.frames).toBeLessThanOrEqual(window);
        expect(cutResultFrames(0, span, result.speed)).toBe(result.frames);
      }
    }
  });

  it('объясняет, почему скорость не подобрать', () => {
    expect(fitCutSpeed(0, 100, 30, 20, 10)).toEqual({ reason: 'holdsTooLong' });
    expect(fitCutSpeed(null, 100, 150)).toEqual({ reason: 'invalid' });
    expect(fitCutSpeed(100, 100, 150)).toEqual({ reason: 'invalid' });
    expect(fitCutSpeed(0, 100, 150, 1.5)).toEqual({ reason: 'invalid' });
  });

  it('предупреждает о скорости вне спокойного диапазона', () => {
    expect(['0.7', '1', '1,2', undefined, 'abc'].map(speedOutsideCalm)).toEqual([false, false, false, false, false]);
    expect(['0.69', '0,5', '1.21', '2'].map(speedOutsideCalm)).toEqual([true, true, true, true]);
  });
});

describe('скорость по частям', () => {
  it('кадры каждой части округляются отдельно и складываются с удержаниями', () => {
    expect(
      partsResultFrames(
        30,
        [
          { endFrame: 60, speed: '0.5' },
          { endFrame: 120, speed: '1' }
        ],
        2,
        3
      )
    ).toBe(125);
    // 10 кадров на 0,3 — 33,3 → 33; 10 кадров на 0,7 — 14,29 → 14: отдельно, а не 20 / 0,5.
    expect(
      partsResultFrames(0, [
        { endFrame: 10, speed: '0.3' },
        { endFrame: 20, speed: '0.7' }
      ])
    ).toBe(47);
  });
  it('одна часть, граница между кадрами или назад — не участок', () => {
    expect(partsResultFrames(0, [{ endFrame: 10, speed: '1' }])).toBeNull();
    expect(
      partsResultFrames(0, [
        { endFrame: null, speed: '1' },
        { endFrame: 20, speed: '1' }
      ])
    ).toBeNull();
    expect(
      partsResultFrames(0, [
        { endFrame: 20, speed: '1' },
        { endFrame: 10, speed: '1' }
      ])
    ).toBeNull();
  });
  it('дробь манифеста — в запись поля скорости', () => {
    expect(ratioDecimal('9/10')).toBe('0.9');
    expect(ratioDecimal('1')).toBe('1');
    expect(ratioDecimal('3/4')).toBe('0.75');
    expect(ratioDecimal('23/20')).toBe('1.15');
    expect(ratioDecimal('2/1')).toBe('2');
    expect(ratioDecimal('2/3')).toBe('0.666667');
    expect(ratioDecimal('0.8')).toBe('0.8');
  });
});
