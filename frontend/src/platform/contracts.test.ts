/**
 * Общие JSON fixtures (testdata/contracts/api.json) проходят рабочий адаптер TS без нормализации:
 * Go проверяет тот же файл своим маршалингом. Снимки проекта TS не читает: их форму проверяет Go, а renderer получает DTO через window.api.
 */
import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import type { AppState, ScenesFile } from '@shared/types';
import { createApi, type Bindings } from './api';

const fixtures: { appStates: { id: string; expected: AppState }[] } = JSON.parse(
  readFileSync(new URL('../../../testdata/contracts/api.json', import.meta.url), 'utf8')
);

describe('Общие контракты Go ↔ TS', () => {
  it.each(fixtures.appStates)('AppState $id проходит window.api без изменения null, массивов и UTF-8', async ({ expected }) => {
    const raw = structuredClone(expected);
    const b = {
      app: async () => ({ State: async () => raw }),
      shell: async () => ({ FileBase: async () => ({ url: 'http://127.0.0.1:1', windows: expected.platform === 'win32' }) })
    } as unknown as Bindings;
    await expect(createApi(b).app.state()).resolves.toStrictEqual(expected);
    expect(raw).toStrictEqual(expected);
  });

  it('передаёт сюжет с источниками, эпизодами и привязками без изменения исходного документа', async () => {
    const scenes: ScenesFile = JSON.parse(readFileSync(new URL('../../../testdata/contracts/story.json', import.meta.url), 'utf8'));
    const raw = structuredClone(scenes);
    const b = { scenario: async () => ({ View: async () => ({ scenes: raw }) }) } as unknown as Bindings;
    const view = await createApi(b).scenario.view('/клип');
    expect(view.scenes).toStrictEqual(scenes);
    expect(view.scenes?.story?.previousParts?.map((part) => part.id)).toEqual(['z', 'a']);
    const episode = view.scenes?.story?.outline?.episodes[0];
    if (!episode) throw new Error('В предложении отсутствует эпизод');
    expect(episode.action).toBe('  Настраивает приёмник.  ');
    expect(view.scenes?.story?.bindings?.[episode.id]).toEqual({ дежурная: ['radio_07'], оборудование: ['antenna', 'receiver'] });
  });
});
