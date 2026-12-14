import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { MEDIA_PROVIDERS, registerMediaProviderForTests, type MediaCapabilities } from '@shared/media-providers';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { projectTexts } from '@shared/texts/project';
import { capabilitiesFailed, capabilitiesNote, capabilitiesSummary } from './capabilitiesSummary';

const texts = projectTexts.capabilities;
const provider = testProviderInfo.title;
const model = (id: string, command: string) => ({ id, command, arguments: {}, slots: {}, limits: {} });
let restoreProvider: () => void;
beforeAll(() => {
  restoreProvider = registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo);
});
afterAll(() => restoreProvider());

const paid = (overrides: Partial<MediaCapabilities> = {}): MediaCapabilities => ({
  provider: TEST_PROVIDER,
  kind: 'video',
  available: true,
  checkedAt: '2026-10-28T08:18:11.808Z',
  models: [model('test-video', 'text_to_video'), model('test-video', 'image_to_video'), model('test-video-pro', 'text_to_video')],
  problems: [],
  generationVerified: false,
  ...overrides
});

describe('итог проверки возможностей', () => {
  it('называет провайдера и число моделей без технических имён', () => {
    const text = capabilitiesSummary(paid());
    // Три команды относятся к двум моделям. Итог не должен считать команды или перечислять их ID.
    expect(text).toBe(texts.models({ provider, count: 2 }));
    expect(text).toContain(provider);
    expect(text).toContain('2');
    expect(capabilitiesSummary(paid({ models: [] }))).toBe(texts.available({ provider }));
    expect(text).not.toContain('test-video');
    expect(capabilitiesNote(paid())).toBe(MEDIA_PROVIDERS[TEST_PROVIDER].capabilitiesNote);
  });

  it('объясняет недоступность и неполный ответ', () => {
    expect(capabilitiesSummary(paid({ available: false, problems: ['timeout'] }))).toBe(texts.unavailable({ provider }));
    const incomplete = capabilitiesSummary(paid({ problems: ['text_to_video: timeout'] }));
    expect(incomplete).toBe(texts.incomplete({ provider }));
    expect(incomplete).toContain(texts.retry);
  });

  it('предлагает повтор только после ошибки, недоступности или неполного ответа', () => {
    expect(capabilitiesFailed(null, null)).toBe(false);
    expect(capabilitiesFailed(paid(), null)).toBe(false);
    expect(capabilitiesFailed(null, 'сеть недоступна')).toBe(true);
    expect(capabilitiesFailed(paid({ available: false }), null)).toBe(true);
    expect(capabilitiesFailed(paid({ problems: ['таймаут'] }), null)).toBe(true);
  });
});
