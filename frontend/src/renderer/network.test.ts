/** Потеря сети блокирует действия, сохраняя исходные результаты проверки для возврата в сеть. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { aiActionProblem, type AiAccess } from '@shared/ai-access';
import { commonTexts } from '@shared/texts/common';
import { offlineAccess } from './network';
import { NetworkErrorMessage } from './components/NetworkErrorMessage';

const app = vi.hoisted(() => ({ online: true }));
vi.mock('./state', () => ({ useApp: () => app }));

const ready: AiAccess = {
  agent: { provider: 'claude', selected: true, available: true, message: '' },
  image: { provider: 'codex', selected: true, available: true, message: '' },
  video: { provider: 'test', selected: true, available: true, message: '' }
};

describe('работа без сети', () => {
  it.each([true, false])('сохраняет выбор (%s) и блокирует всех исполнителей', (selected) => {
    const original = structuredClone(ready);
    original.image.selected = selected;
    const before = structuredClone(original);
    const access = offlineAccess(original);
    const message = commonTexts.network.actionOffline;
    expect(message.trim()).not.toBe('');
    for (const kind of ['agent', 'image', 'video'] as const) {
      expect(access[kind]).toEqual({ ...before[kind], available: false, message });
      expect(aiActionProblem(access, kind)).toBe(message);
    }
    expect(original).toEqual(before);
  });

  it('блокирует и до первой проверки доступности', () => {
    const access = offlineAccess(null);
    for (const kind of ['agent', 'image', 'video'] as const) {
      expect(access[kind]).toMatchObject({ provider: null, available: false });
      expect(aiActionProblem(access, kind)).toBe(commonTexts.network.actionOffline);
    }
  });

  it('показывает сообщение об ошибке с крестиком только без сети', () => {
    app.online = false;
    const html = renderToStaticMarkup(createElement(NetworkErrorMessage));
    expect(html).toContain(commonTexts.network.offline);
    expect(html).toContain('MuiAlert-standardError');
    expect(html).toContain(`title="${commonTexts.network.dismiss}"`);
    app.online = true;
    expect(renderToStaticMarkup(createElement(NetworkErrorMessage))).toBe('');
  });
});
