import { describe, expect, it } from 'vitest';
import { noteLabel, referenceFileLabels } from './castImages';

// Те же случаи, что TestFileLabels и TestNoteLabel в internal/sources: карточка кастинга и отчёт
// проверки сценария называют изображение одинаково.
describe('подписи изображений референса', () => {
  const long = 'Общий план перед прыжком в воду. Девочка делает первый шаг с мостков в озеро.';
  it('одно изображение — имя', () => expect(referenceFileLabels('Вход', [{ view: 'other', note: 'Вход' }])).toEqual(['Вход']));
  it('разные виды', () => expect(referenceFileLabels('Фёдор', [{ view: 'face' }, { view: 'full' }])).toEqual(['Фёдор — Лицо', 'Фёдор — В полный рост']));
  it('совпавший вид — заметка', () =>
    expect(referenceFileLabels('Фёдор', [{ view: 'other', note: 'закрыта' }, { view: 'other' }])).toEqual(['Фёдор — закрыта', 'Фёдор — Другое']));
  it('совпавшее начало заметки — номер', () =>
    expect(referenceFileLabels('Фёдор', [{ view: 'other', note: long }, { view: 'other', note: long }, { view: 'side' }])).toEqual([
      'Фёдор — Общий план перед прыжком в воду (1)',
      'Фёдор — Общий план перед прыжком в воду (2)',
      'Фёдор — Сбоку'
    ]));
  it('начало заметки', () => {
    expect(noteLabel('  пустой ракурс ')).toBe('пустой ракурс');
    expect(noteLabel('Прыжок остался вне кадра. Девочка')).toBe('Прыжок остался вне кадра');
    expect(noteLabel('Пекарь на рынке который продаёт хлеб с утра пораньше')).toBe('Пекарь на рынке который продаёт хлеб с');
    expect(noteLabel('')).toBe('');
  });
});
