import { describe, expect, it } from 'vitest';
import { guideProblem, editSegmentLength, editSegmentProblem, formatEditSeconds, initialEditSegment } from './editVideo';

describe('начальный участок правки', () => {
  it('короткий исходник берётся целиком', () => {
    expect(initialEditSegment({ seconds: 4.5 }, 6)).toEqual({ start: 0, end: 4.5 });
    expect(initialEditSegment({ seconds: 6, acceptedStart: 1, acceptedEnd: 2 }, 6)).toEqual({ start: 0, end: 6 });
  });

  it('конец не уходит за ролик при округлении до тысячных', () => {
    // 121 кадр при 24 к/с — 5,041667 с: округление дало бы 5,042, за концом ролика.
    const seconds = 121 / 24;
    const segment = initialEditSegment({ seconds }, 6);
    expect(segment).toEqual({ start: 0, end: 5.041 });
    expect(editSegmentProblem(segment, seconds, { minSeconds: 3, maxSeconds: 6 })).toBeNull();
    expect(initialEditSegment({ seconds: 15 + 1 / 24, acceptedStart: 12, acceptedEnd: 14.5 }, 6).end).toBe(15.041);
  });

  it('принятый участок оригинала расширяется до предела поровну в обе стороны', () => {
    expect(initialEditSegment({ seconds: 15, acceptedStart: 5, acceptedEnd: 8 }, 6)).toEqual({ start: 3.5, end: 9.5 });
  });

  it('у границы ролика недостающее берётся с другой стороны', () => {
    expect(initialEditSegment({ seconds: 15, acceptedStart: 0.5, acceptedEnd: 3.5 }, 6)).toEqual({ start: 0, end: 6 });
    expect(initialEditSegment({ seconds: 15, acceptedStart: 12, acceptedEnd: 14.5 }, 6)).toEqual({ start: 9, end: 15 });
  });

  it('принятый участок не короче предела обрезается от начала', () => {
    expect(initialEditSegment({ seconds: 20, acceptedStart: 4, acceptedEnd: 14 }, 6)).toEqual({ start: 4, end: 10 });
  });

  it('без принятого участка берутся первые секунды предела', () => {
    expect(initialEditSegment({ seconds: 20 }, 6)).toEqual({ start: 0, end: 6 });
    expect(initialEditSegment({ seconds: 20, acceptedStart: null, acceptedEnd: null }, 6)).toEqual({ start: 0, end: 6 });
  });
});

describe('проверка участка', () => {
  const limits = { minSeconds: 3, maxSeconds: 6 };
  it('годится в пределах режима', () => {
    expect(editSegmentProblem({ start: 1, end: 7 }, 10, limits)).toBeNull();
    expect(editSegmentProblem({ start: 0, end: 3 }, 10, limits)).toBeNull();
  });
  it('называет, чем не годится', () => {
    expect(editSegmentProblem({ start: 1, end: 3 }, 10, limits)).toBe('short');
    expect(editSegmentProblem({ start: 0, end: 6.5 }, 10, limits)).toBe('long');
    expect(editSegmentProblem({ start: 5, end: 4 }, 10, limits)).toBe('invalid');
    expect(editSegmentProblem({ start: 4, end: 11 }, 10, limits)).toBe('invalid');
    expect(editSegmentProblem({ start: 4 }, 10, limits)).toBe('invalid');
  });
  it('длина считается до тысячных', () => {
    expect(editSegmentLength({ start: 0.1, end: 0.4 })).toBe(0.3);
  });
  it('секунды в тексте с запятой', () => {
    expect(formatEditSeconds(6)).toBe('6');
    expect(formatEditSeconds(4.5)).toBe('4,5');
    expect(formatEditSeconds(2.3333)).toBe('2,33');
  });
});

it('эталон занимает ровно окно плана от выбранного начала', () => {
  const limits = { minSeconds: 3, maxSeconds: 10 };
  expect(guideProblem(0, 9.041667, 5.8, limits)).toBeNull();
  expect(guideProblem(3.2, 9, 5.8, limits)).toBeNull();
  expect(guideProblem(3.201, 9, 5.8, limits)).toBe('lateStart');
  expect(guideProblem(0, 5.799, 5.8, limits)).toBe('shortSource');
  expect(guideProblem(0, 12, 11, limits)).toBe('long');
  expect(guideProblem(0, 12, 2, limits)).toBe('short');
});
