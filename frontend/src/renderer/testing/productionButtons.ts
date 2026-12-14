/** В шагах производства подписи действий встречаются и в пояснениях. Выбираем только кнопку с полным текстом после значка. */
import { renderToStaticMarkup } from 'react-dom/server';
import { expect } from 'vitest';

export function findButton(html: string, label: string): string | undefined {
  const caption = renderToStaticMarkup(label);
  return html.match(/<button\b[^>]*>[\s\S]*?<\/button>/g)?.find((item) => item.includes(`>${caption}<`));
}

export function button(html: string, label: string): string {
  const match = findButton(html, label);
  expect(match, `Кнопка «${label}» должна оставаться видимой`).toBeDefined();
  return match!;
}
