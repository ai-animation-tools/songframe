/** Проверки формы без Wails: неизвестные предпочтения остаются видимыми, провайдер-агент не обещает параметры платного провайдера. */

import { Children, createElement, isValidElement, type ChangeEvent } from 'react';
import type * as Material from '@mui/material';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { DEFAULT_GENERATION, DEFAULT_IMAGE_GENERATION, DEFAULT_VIDEO_GENERATION as DEFAULT_VIDEO } from '@shared/types';
import { agentsTexts } from '@shared/texts/agents';
import { aiAccessTexts } from '@shared/texts/ai-access';
import { commonTexts } from '@shared/texts/common';
import { projectTexts } from '@shared/texts/project';
import { VideoGenerationSettings } from './VideoGenerationSettings';
import { ImageGenerationSettings } from './ImageGenerationSettings';
import { normalizeProjectSettingsForSave } from './ProjectSettingsCard';
import { MEDIA_PROVIDERS, mediaProvidersFor, registerMediaProviderForTests, type MediaKind } from '@shared/media-providers';
import { TEST_AGENT_PROVIDER, TEST_PROVIDER, testAgentProviderInfo, testProviderInfo } from '@shared/testing/media-provider';

const texts = projectTexts.generation;
// Провайдер-агент изображений с заметкой настроек: проверяется показ заметок только выбранного провайдера.
const AGENT = TEST_AGENT_PROVIDER;
const AGENT_INFO = { ...testAgentProviderInfo, settingsNotes: { image: 'Заметка тестового агента изображений.' } };
let restoreProviders: (() => void)[] = [];
beforeAll(() => {
  restoreProviders = [registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo), registerMediaProviderForTests(AGENT, AGENT_INFO)];
});
afterAll(() => restoreProviders.forEach((restore) => restore()));
// Видео с платным тестовым провайдером; значения по умолчанию сами провайдера не выбирают.
const DEFAULT_VIDEO_GENERATION = { ...DEFAULT_VIDEO, provider: TEST_PROVIDER };
const TEST_IMAGE_DEFAULTS = testProviderInfo.defaults.image!;
/** Варианты меню провайдеров берутся из реестра в его порядке. */
const providerMenu = (kind: MediaKind) => [
  { value: '', label: commonTexts.notSelected, disabled: false },
  ...mediaProvidersFor(kind).map((id) => ({ value: id, label: MEDIA_PROVIDERS[id].title, disabled: false }))
];

const { fields, discoveries, appState } = vi.hoisted(() => ({
  fields: new Map<string, Material.TextFieldProps>(),
  discoveries: vi.fn(),
  appState: { agentProvider: 'codex' as 'codex' | 'claude' | null }
}));

vi.mock('../../../state', () => ({ useApp: () => appState }));

beforeEach(() => {
  fields.clear();
  discoveries.mockClear();
  appState.agentProvider = 'codex';
});

// SSR позволяет вызвать настоящий обработчик поля и проверить, что чтение формы не запускает discovery.
vi.mock('@mui/material', async (importOriginal) => {
  const original = await importOriginal<typeof Material>();
  return {
    ...original,
    TextField: (props: Material.TextFieldProps) => {
      // У количества, разрешения и правила длительности нет постоянного id.
      if (typeof props.label === 'string') fields.set(props.label, props);
      if (props.id) fields.set(props.id, props);
      return createElement(original.TextField, props);
    }
  };
});
vi.mock('./MediaCapabilitiesPanel', () => ({
  MediaCapabilitiesPanel: (props: unknown) => {
    discoveries(props);
    return null;
  }
}));

const unchanged = (): void => {};
// Закрытое меню не попадает в SSR, поэтому варианты читаются из дочерних элементов поля.
const menuItems = (id: string): { value: unknown; label: unknown; disabled: boolean }[] =>
  Children.toArray(fields.get(id)?.children)
    .filter(isValidElement)
    .map((item) => {
      const props = item.props as { value?: unknown; children?: unknown; disabled?: boolean };
      return { value: props.value, label: props.children, disabled: Boolean(props.disabled) };
    });

describe('Настройки независимых медиапровайдеров', () => {
  it('показывает сохранённые неизвестные значения видео без замены на известные', () => {
    const html = renderToStaticMarkup(
      createElement(VideoGenerationSettings, {
        project: '/fixture/project',
        value: { ...DEFAULT_VIDEO_GENERATION, provider: 'future-video', resolution: '4K', aspect_ratio: '2:1' },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    expect(html).toContain('future-video');
    expect(html).toContain('4K');
    expect(html).toContain('2:1');
    expect(html).toContain(texts.videoPreferences);
    expect(html).toContain(texts.savedProvider({ provider: 'future-video' }));
    expect(fields.get('video-generation-provider')).toMatchObject({ value: '', error: false });
    expect(fields.get(texts.videoResolution)).toMatchObject({ value: '4K', error: false });
    expect(fields.get('video-generation-aspect-ratio')).toMatchObject({ value: '2:1', error: false });
    expect(discoveries).not.toHaveBeenCalled();
  });

  it('показывает неизвестного исполнителя изображений как сохранённый выбор', () => {
    const html = renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { provider: 'future-image', provider_selected: true, resolution: 'custom-size' },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    expect(html).toContain('future-image');
    expect(html).toContain('custom-size');
  });

  it('показывает значения изображений по умолчанию без сохранения отсутствующих полей', () => {
    const onChange = vi.fn();
    const html = renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { provider: TEST_PROVIDER, provider_selected: true },
        onChange,
        onAdd: unchanged
      })
    );
    expect(html).toContain(`value="${TEST_IMAGE_DEFAULTS.resolution}"`);
    expect(html).toContain('type="number"');
    expect(html).toContain(`value="${TEST_IMAGE_DEFAULTS.outputs}"`);
    expect(fields.get('image-generation-aspect-ratio')).toMatchObject({ value: '', error: false });
    expect(menuItems('image-generation-aspect-ratio')).toEqual([{ value: '', label: texts.chooseAspect, disabled: true }]);
    expect(html).toContain(texts.chooseAspect);
    expect(onChange).not.toHaveBeenCalled();
  });

  it('сохраняет явно заданные количество и разрешение изображений', () => {
    const html = renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { provider: TEST_PROVIDER, provider_selected: true, outputs: 3, resolution: '4k' },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    expect(html).toContain('value="4k"');
    expect(html).toContain('value="3"');
  });

  it('показывает автоматический подбор модели обоих видов генерации по умолчанию', () => {
    const video = renderToStaticMarkup(
      createElement(VideoGenerationSettings, { project: '/fixture/project', value: DEFAULT_VIDEO_GENERATION, onChange: unchanged, onAdd: unchanged })
    );
    const image = renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { provider: TEST_PROVIDER, provider_selected: true },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    expect(video).toContain('Предпочтительная модель видео');
    expect(image).toContain('Модель изображений');
    expect(video).toContain('Автоматически — подбор по требованиям задачи');
    expect(video).toContain('несовместимая будет заменена с объяснением при согласовании');
    expect(image).toContain('Конкретную модель приложение не заменит');
    expect(image).not.toContain('несовместимая будет заменена');
    for (const html of [video, image]) {
      expect(html).toContain('>Автоматически по задаче</div>');
      expect(html).not.toContain('ввести ID вручную');
      expect(html).not.toContain('Логотип сервиса допустим');
      expect(html).not.toContain('Снять предпочтение логотипа');
    }
  });

  it('до ответа провайдера показывает сохранённую неизвестную модель без пометки «недоступна» и без сброса предпочтения', () => {
    const onChange = vi.fn();
    const video = renderToStaticMarkup(
      createElement(VideoGenerationSettings, {
        project: '/fixture/project',
        value: { ...DEFAULT_VIDEO_GENERATION, model: 'future-video-model' },
        onChange,
        onAdd: unchanged
      })
    );
    const image = renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { provider: TEST_PROVIDER, provider_selected: true, model: 'future-image-model' },
        onChange,
        onAdd: unchanged
      })
    );
    // Недоступность — вывод из подтверждённого каталога; до его ответа значение показывается как есть.
    expect(video).toContain('>future-video-model</div>');
    expect(image).toContain('>future-image-model</div>');
    for (const kind of ['video', 'image']) {
      const id = `${kind}-generation-model`;
      const value = `future-${kind}-model`;
      expect(fields.get(id)).toMatchObject({ value, error: false, helperText: kind === 'image' ? texts.imageModelHelp : texts.modelHelp });
      expect(menuItems(id).map(({ value, disabled }) => [value, disabled])).toEqual([
        ['', false],
        [value, true]
      ]);
    }
    expect(onChange).not.toHaveBeenCalled();
  });

  it('сохраняет явные пропорции и не помечает их недоступными, пока CLI не подтвердил поддержку', () => {
    const onChange = vi.fn();
    const video = renderToStaticMarkup(
      createElement(VideoGenerationSettings, {
        project: '/fixture/project',
        value: { ...DEFAULT_VIDEO_GENERATION, model: 'unknown', aspect_ratio: '2:1' },
        onChange,
        onAdd: unchanged
      })
    );
    const image = renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { provider: TEST_PROVIDER, provider_selected: true, model: 'unknown', aspect_ratio: '3:2' },
        onChange,
        onAdd: unchanged
      })
    );
    expect(video).toContain('>2:1</div>');
    expect(image).toContain('>3:2</div>');
    for (const [kind, value] of [
      ['video', '2:1'],
      ['image', '3:2']
    ]) {
      const id = `${kind}-generation-aspect-ratio`;
      expect(fields.get(id)).toMatchObject({ value, error: false });
      expect(menuItems(id)).toContainEqual({ value, label: value, disabled: true });
    }
    for (const html of [video, image]) {
      expect(html).not.toContain('aria-invalid="true"');
    }
    expect(onChange).not.toHaveBeenCalled();
  });

  it('блоки провайдера-агента показываются только при выбранном провайдере-агенте', () => {
    const render = (provider: string): string =>
      renderToStaticMarkup(
        createElement(ImageGenerationSettings, {
          project: '/fixture/project',
          value: { provider, provider_selected: true },
          onChange: unchanged,
          onAdd: unchanged
        })
      );
    const agent = render(AGENT);
    expect(agent).toContain(AGENT_INFO.settingsNotes.image);
    expect(agent).toContain(`Модель агента ${AGENT_INFO.title} для изображений`);
    const other = render(TEST_PROVIDER);
    expect(other).not.toContain(AGENT_INFO.settingsNotes.image);
    expect(other).not.toContain('Модель агента');
    expect(other).not.toContain('Генерацию выполняет');
  });

  it('при «Не выбрано» не показывает поля и заметки сохранённого, но не подтверждённого провайдера', () => {
    const html = renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { provider: AGENT, model: 'saved-agent-model' },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    expect(html).toContain(texts.savedProvider({ provider: AGENT_INFO.title }));
    expect(html).not.toContain(AGENT_INFO.settingsNotes.image);
    expect(html).not.toContain(texts.agentExecution({ provider: AGENT_INFO.title }));
    expect(html).not.toContain(texts.imagePreferences);
    expect(fields.has('image-generation-model')).toBe(false);
    expect(fields.has(texts.imageResolution)).toBe(false);
    expect(fields.has(texts.imageCount)).toBe(false);
    expect(fields.has('image-generation-aspect-ratio')).toBe(false);
    expect(discoveries).not.toHaveBeenCalled();
  });

  it('для провайдера-агента объясняет выбор параметров исполнителем и не показывает поля платного провайдера', () => {
    const html = renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { ...DEFAULT_IMAGE_GENERATION, provider: AGENT, provider_selected: true },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    expect(html).toContain(`Генерацию выполняет ${AGENT_INFO.title} встроенным инструментом изображений`);
    expect(html).toContain(`Модель агента ${AGENT_INFO.title} для изображений`);
    expect(html).toContain(`>${AGENT_INFO.defaultModelLabel}</div>`);
    expect(html).toContain(`По умолчанию используется модель из настроек ${AGENT_INFO.title}.`);
    expect(html).toContain('а не модель самого генератора изображений.');
    expect(html).toContain('Доступные размеры и форматы определяет исполнитель');
    expect(html).toContain('Сейчас создаётся один вариант для каждой опоры.');
    expect(html).toContain('Параметры запроса — количество вариантов, разрешение и пропорции — к этому исполнителю не применяются.');
    expect(html).toContain(AGENT_INFO.settingsNotes.image);
    expect(html).not.toContain(texts.preferredImageModel);
    expect(html).not.toContain('Разрешение изображений');
    expect(html).not.toContain('Количество изображений');
  });

  it('подсвечивает обязательные пустые поля видео и неизвестное правило длительности', () => {
    const html = renderToStaticMarkup(
      createElement(VideoGenerationSettings, {
        project: '/fixture/project',
        value: {
          ...DEFAULT_VIDEO_GENERATION,
          provider: '',
          provider_selected: true,
          resolution: '',
          aspect_ratio: '',
          duration_rule: 'unknown' as typeof DEFAULT_VIDEO_GENERATION.duration_rule
        },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    for (const [field, helperText] of [
      ['video-generation-provider', texts.chooseVideoProvider],
      [texts.videoResolution, texts.chooseVideoResolution],
      ['video-generation-aspect-ratio', texts.chooseVideoAspect],
      [texts.durationRule, texts.chooseDurationRule]
    ]) {
      expect(fields.get(field)).toMatchObject({ error: true, helperText });
      expect(html).toContain(helperText);
    }
    expect(html).toContain('aria-invalid="true"');
  });

  it.each([0, 1.5, Number.NaN, 10])('отклоняет некорректное количество изображений %s', (outputs) => {
    const html = renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { provider: TEST_PROVIDER, provider_selected: true, outputs },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    expect(fields.get(texts.imageCount)).toMatchObject({ type: 'number', error: true, helperText: texts.paidImageCount({ max: 9 }) });
    expect(html).toContain(texts.paidImageCount({ max: 9 }));
    expect(html).toContain('aria-invalid="true"');
  });

  it.each([1, 9])('принимает граничное количество вариантов %s', (outputs) => {
    renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { provider: TEST_PROVIDER, provider_selected: true, outputs },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    expect(fields.get(texts.imageCount)).toMatchObject({ error: false, inputProps: { min: 1, max: 9 } });
  });

  it('не считает скрытые параметры платного провайдера ошибками при исполнителе-агенте', () => {
    const html = renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { provider: AGENT, provider_selected: true, outputs: 0, aspect_ratio: '', resolution: '' },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    expect(html).not.toContain('aria-invalid="true"');
    expect(html).not.toContain(texts.imageCountInvalid);
    expect(fields.has(texts.imageCount)).toBe(false);
  });

  it('показывает сохранённую модель провайдера-агента и не стирает её до получения каталога', () => {
    const onChange = vi.fn();
    const html = renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { provider: AGENT, provider_selected: true, model: 'saved-agent-id', outputs: 0 },
        onChange,
        onAdd: unchanged
      })
    );
    expect(html).toContain(texts.agentImageModel({ provider: AGENT_INFO.title }));
    expect(html).toContain('>saved-agent-id</div>');
    expect(fields.get('image-generation-model')).toMatchObject({
      value: 'saved-agent-id',
      error: false,
      helperText: texts.agentModelHelp({ provider: AGENT_INFO.title })
    });
    expect(menuItems('image-generation-model')).toContainEqual(expect.objectContaining({ value: 'saved-agent-id', disabled: true }));
    expect(html).not.toContain('aria-invalid="true"');
    expect(fields.has(texts.imageCount)).toBe(false);
    expect(onChange).not.toHaveBeenCalled();
  });

  it('не выбирает провайдеров через общий default', () => {
    expect(DEFAULT_GENERATION).toEqual({ video: null, image: null });
  });

  it.each([undefined, false])('показывает старого провайдера без маркера %s как «Не выбрано» и не читает CLI', (provider_selected) => {
    const onChange = vi.fn();
    for (const kind of ['image', 'video'] as const) {
      const value = kind === 'image' ? { provider: AGENT, provider_selected, model: 'saved-model' } : { ...DEFAULT_VIDEO_GENERATION, provider_selected };
      const html = renderToStaticMarkup(
        kind === 'image'
          ? createElement(ImageGenerationSettings, { project: '/fixture/project', value, onChange, onAdd: unchanged })
          : createElement(VideoGenerationSettings, {
              project: '/fixture/project',
              value: { ...DEFAULT_VIDEO_GENERATION, provider_selected },
              onChange,
              onAdd: unchanged
            })
      );
      expect(fields.get(`${kind}-generation-provider`)?.value).toBe('');
      expect(html).toContain(commonTexts.notSelected);
      expect(html).toContain(texts.savedProvider({ provider: MEDIA_PROVIDERS[value.provider].title }));
    }
    expect(discoveries).not.toHaveBeenCalled();
    expect(onChange).not.toHaveBeenCalled();
  });

  it('подтверждает повторный выбор того же старого провайдера только через dropdown и сохраняет расширения', () => {
    const onChange = vi.fn();
    const image = { provider: AGENT, model: 'saved-model', resolution: 'custom', options: { keep: true } };
    renderToStaticMarkup(createElement(ImageGenerationSettings, { project: '/fixture/project', value: image, onChange, onAdd: unchanged }));
    expect(onChange).not.toHaveBeenCalled();
    const chooseImage = fields.get('image-generation-provider')?.onChange;
    chooseImage?.({ target: { value: AGENT } } as ChangeEvent<HTMLInputElement>);
    expect(onChange).toHaveBeenLastCalledWith({ ...image, provider_selected: true });
    // До подтверждения провайдера поля модели нет: правка соседнего поля не может подменить выбор.
    fields.clear();
    renderToStaticMarkup(createElement(ImageGenerationSettings, { project: '/fixture/project', value: image, onChange, onAdd: unchanged }));
    expect(fields.has('image-generation-model')).toBe(false);
    renderToStaticMarkup(createElement(VideoGenerationSettings, { project: '/fixture/project', value: DEFAULT_VIDEO_GENERATION, onChange, onAdd: unchanged }));
    fields.get('video-generation-provider')?.onChange?.({ target: { value: TEST_PROVIDER } } as ChangeEvent<HTMLInputElement>);
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_VIDEO_GENERATION, provider_selected: true });
  });

  it('читает возможности только после явного выбора провайдера', () => {
    renderToStaticMarkup(
      createElement(ImageGenerationSettings, {
        project: '/fixture/project',
        value: { provider: AGENT, provider_selected: true },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    renderToStaticMarkup(
      createElement(VideoGenerationSettings, {
        project: '/fixture/project',
        value: { ...DEFAULT_VIDEO_GENERATION, provider_selected: true },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    expect(discoveries).toHaveBeenCalledTimes(2);
  });

  it('для способа «Вручную вне приложения» не показывает модель и проверку возможностей, а объясняет способ', () => {
    const info = MEDIA_PROVIDERS.manual;
    const html = renderToStaticMarkup(
      createElement(VideoGenerationSettings, {
        project: '/fixture/project',
        value: { ...DEFAULT_VIDEO, provider: 'manual', provider_selected: true },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    expect(info.manual).toBe(true);
    expect(discoveries).not.toHaveBeenCalled();
    expect(fields.has('video-generation-model')).toBe(false);
    expect(html).toContain(info.settingsNotes.video);
    // Требования проекта к видео остаются: разрешение, пропорции и правило длительности.
    expect(fields.has('video-generation-aspect-ratio')).toBe(true);
    expect(menuItems('video-generation-provider')).toContainEqual({ value: 'manual', label: info.title, disabled: false });
  });

  it.each([null, 'claude', 'codex'] as const)(
    'предлагает провайдера-агента и платного провайдера для изображений и читает их возможности при агенте %s',
    (agent) => {
      appState.agentProvider = agent;
      for (const provider of [AGENT, TEST_PROVIDER]) {
        fields.clear();
        const onChange = vi.fn();
        const html = renderToStaticMarkup(
          createElement(ImageGenerationSettings, { project: '/fixture/project', value: { provider, provider_selected: true }, onChange, onAdd: unchanged })
        );
        expect(fields.get('image-generation-provider')).toMatchObject({ value: provider, disabled: false, error: false });
        expect(fields.get('image-generation-provider')?.helperText).toBeUndefined();
        expect(fields.get('image-generation-model')?.disabled).toBe(false);
        for (const warning of [commonTexts.agent.choose, agentsTexts.chooseAgentInSettings, aiAccessTexts.agentRequired]) expect(html).not.toContain(warning);
        expect(menuItems('image-generation-provider')).toEqual(providerMenu('image'));
        expect(menuItems('image-generation-provider')).toContainEqual({ value: AGENT, label: AGENT_INFO.title, disabled: false });
        expect(menuItems('image-generation-provider')).toContainEqual({ value: TEST_PROVIDER, label: MEDIA_PROVIDERS[TEST_PROVIDER].title, disabled: false });
        expect(onChange).not.toHaveBeenCalled();
      }
      renderToStaticMarkup(
        createElement(VideoGenerationSettings, {
          project: '/fixture/project',
          value: { ...DEFAULT_VIDEO_GENERATION, provider_selected: true },
          onChange: unchanged,
          onAdd: unchanged
        })
      );
      expect(discoveries).toHaveBeenCalledTimes(3);
      expect(discoveries.mock.calls.map(([props]) => (props as { provider: string }).provider)).toEqual([AGENT, TEST_PROVIDER, TEST_PROVIDER]);
    }
  );

  it('разрешает выбрать провайдера-агента для изображений при агенте Claude и подставляет параметры только провайдеру с параметрами запроса', () => {
    appState.agentProvider = 'claude';
    const onChange = vi.fn();
    const value = { provider: TEST_PROVIDER, provider_selected: false, model: 'saved-model', watermark: false };
    renderToStaticMarkup(createElement(ImageGenerationSettings, { project: '/fixture/project', value, onChange, onAdd: unchanged }));
    const choose = fields.get('image-generation-provider')?.onChange;
    // Другой провайдер: модель прежнего не переносится, у провайдера-агента нет параметров запроса.
    choose?.({ target: { value: AGENT } } as ChangeEvent<HTMLInputElement>);
    expect(onChange).toHaveBeenLastCalledWith({ provider: AGENT, provider_selected: true, watermark: false });
    // Повторное подтверждение того же сохранённого провайдера сохраняет его значения и дополняет недостающие.
    choose?.({ target: { value: TEST_PROVIDER } } as ChangeEvent<HTMLInputElement>);
    expect(onChange).toHaveBeenLastCalledWith({
      ...value,
      provider_selected: true,
      resolution: TEST_IMAGE_DEFAULTS.resolution,
      aspect_ratio: TEST_IMAGE_DEFAULTS.aspect_ratio,
      outputs: TEST_IMAGE_DEFAULTS.outputs
    });
  });

  it('при смене провайдера сбрасывает поля прежнего и подставляет значения нового', () => {
    const onChange = vi.fn();
    const image = { provider: AGENT, provider_selected: true, model: 'gpt-agent', resolution: '4k', aspect_ratio: '21:9', outputs: 3, options: { x: 1 } };
    renderToStaticMarkup(createElement(ImageGenerationSettings, { project: '/fixture/project', value: image, onChange, onAdd: unchanged }));
    fields.get('image-generation-provider')?.onChange?.({ target: { value: TEST_PROVIDER } } as ChangeEvent<HTMLInputElement>);
    expect(onChange).toHaveBeenLastCalledWith({ provider: TEST_PROVIDER, provider_selected: true, ...TEST_IMAGE_DEFAULTS });
    const video = { ...DEFAULT_VIDEO_GENERATION, provider: 'future-video', provider_selected: true, model: 'old-model', options: { y: 2 } };
    renderToStaticMarkup(createElement(VideoGenerationSettings, { project: '/fixture/project', value: video, onChange, onAdd: unchanged }));
    fields.get('video-generation-provider')?.onChange?.({ target: { value: TEST_PROVIDER } } as ChangeEvent<HTMLInputElement>);
    const { model: _model, options: _options, ...kept } = video;
    // Разрешение, пропорции и правило длительности — требования проекта: они остаются.
    expect(onChange).toHaveBeenLastCalledWith({ ...kept, provider: TEST_PROVIDER, provider_selected: true });
  });

  it('предлагает для видео только провайдеров видео из реестра', () => {
    renderToStaticMarkup(
      createElement(VideoGenerationSettings, {
        project: '/fixture/project',
        value: { ...DEFAULT_VIDEO_GENERATION, provider_selected: true },
        onChange: unchanged,
        onAdd: unchanged
      })
    );
    expect(menuItems('video-generation-provider')).toEqual(providerMenu('video'));
    expect(menuItems('video-generation-provider')).not.toContainEqual(expect.objectContaining({ value: AGENT }));
  });

  it('берёт подписи модели по умолчанию из реестра', () => {
    for (const provider of [AGENT, TEST_PROVIDER]) {
      const html = renderToStaticMarkup(
        createElement(ImageGenerationSettings, {
          project: '/fixture/project',
          value: { provider, provider_selected: true },
          onChange: unchanged,
          onAdd: unchanged
        })
      );
      expect(html).toContain(`>${MEDIA_PROVIDERS[provider].defaultModelLabel}</div>`);
    }
  });

  it('сохраняет пустую неподтверждённую форму как null без выбора агента и не удаляет старые настройки', () => {
    appState.agentProvider = null;
    const image = { provider: AGENT, provider_selected: false, model: 'saved-model', options: { keep: true } };
    const video = { ...DEFAULT_VIDEO_GENERATION, provider: '', provider_selected: false };
    const settings = { name: 'Клип', animaticVideo: 'clip.mp4', generation: { video, image, custom: { keep: true } } };
    expect(normalizeProjectSettingsForSave(settings)).toEqual({ ...settings, generation: { ...settings.generation, video: null } });
    expect(
      normalizeProjectSettingsForSave({ ...settings, generation: { ...settings.generation, video: { ...video, provider_selected: true } } }).generation?.video
    ).toEqual({ ...video, provider_selected: true });
    const emptyImage = { provider: '' };
    expect(normalizeProjectSettingsForSave({ ...settings, generation: { ...settings.generation, image: emptyImage } }).generation?.image).toBeNull();
    expect(settings.generation.video).toBe(video);
    for (const html of [
      renderToStaticMarkup(createElement(ImageGenerationSettings, { project: '/fixture/project', value: emptyImage, onChange: unchanged, onAdd: unchanged })),
      renderToStaticMarkup(createElement(VideoGenerationSettings, { project: '/fixture/project', value: video, onChange: unchanged, onAdd: unchanged }))
    ]) {
      expect(html).toContain(texts.providerUnselected);
      expect(html).not.toContain('aria-invalid="true"');
    }
  });

  it('предлагает явно добавить каждый отсутствующий блок отдельно', () => {
    const video = renderToStaticMarkup(
      createElement(VideoGenerationSettings, { project: '/fixture/project', value: null, onChange: unchanged, onAdd: unchanged })
    );
    const image = renderToStaticMarkup(
      createElement(ImageGenerationSettings, { project: '/fixture/project', value: null, onChange: unchanged, onAdd: unchanged })
    );
    expect(video).toContain(texts.videoMissing);
    expect(image).toContain(texts.imageMissing);
    expect(video).toContain(commonTexts.add);
    expect(image).toContain(commonTexts.add);
    expect(fields.size).toBe(0);
    expect(discoveries).not.toHaveBeenCalled();
  });
});
