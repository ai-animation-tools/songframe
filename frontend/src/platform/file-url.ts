/**
 * Адрес локального файла на медиасервере Go (internal/media.FileURL): /file/<путь по сегментам>.
 * Разделители нормализуются по ОС Go: обратный слэш в Linux может быть частью имени.
 * Query вроде ?v=sha добавляет вызывающий.
 * Порт временный: такие адреса не сохраняются в файлы проекта.
 */
export function fileUrl(base: string, path: string, windows: boolean): string {
  const slashed = windows ? path.replaceAll('\\', '/') : path;
  const segments = slashed.replace(/^\//, '').split('/');
  return `${base}/file/${segments.map(escapePathSegment).join('/')}`;
}

/** Набор символов сегмента совпадает с url.PathEscape в Go. */
function escapePathSegment(segment: string): string {
  return encodeURIComponent(segment)
    .replace(/[!'()*]/g, (char) => `%${char.charCodeAt(0).toString(16).toUpperCase()}`)
    .replace(/%(?:24|26|2B|3A|3D|40)/g, decodeURIComponent);
}
