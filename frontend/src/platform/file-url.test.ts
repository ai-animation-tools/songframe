import { describe, expect, it } from 'vitest';
import { fileUrl } from './file-url';

describe('fileUrl', () => {
  it('кодирует сегменты Linux-пути как Go FileURL', () => {
    expect(fileUrl('http://127.0.0.1:1', '/proj\\take/a ?#%:+@&=$!()*.mp3', false)).toBe(
      'http://127.0.0.1:1/file/proj%5Ctake/a%20%3F%23%25:+@&=$%21%28%29%2A.mp3'
    );
  });
  it('переводит путь Windows с диском в прямые слэши', () => {
    expect(fileUrl('http://127.0.0.1:1', 'C:\\Клипы/a b.png', true)).toBe('http://127.0.0.1:1/file/C:/%D0%9A%D0%BB%D0%B8%D0%BF%D1%8B/a%20b.png');
  });
});
