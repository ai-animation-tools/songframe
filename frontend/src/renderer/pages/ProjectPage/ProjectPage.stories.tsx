/** Настоящая страница открывает рабочий диалог; API ограничен локальной моделью витрины. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, fireEvent, fn, userEvent, waitFor, within } from 'storybook/test';
import { commonTexts } from '@shared/texts/common';
import { projectsTexts } from '@shared/texts/projects';
import { useState } from 'react';
import { Button } from '@mui/material';
import { editBundleApi, EXTERNAL_EDIT_BUNDLE } from '../../testing/editBundleStories';
import { DRAFT_PROJECT, draftDialogOptions } from '../../testing/dialogDraftStories';
import { checkDraftDialog } from '../../testing/dialogDraftPlay';
import { MEDIA_PROVIDERS, type MediaModel } from '@shared/media-providers';
import { navigationTexts } from '@shared/texts/navigation';
import { sourcesTexts } from '@shared/texts/sources';
import { IMAGE_STORY_PATH } from '../../testing/imageStories';
import { projectTexts } from '@shared/texts/project';
import { DEFAULT_VIDEO_GENERATION, type ProjectSettings } from '@shared/types';
import { createStoryApi, storyFileUrl, type ApiOverrides, type StoryOptions } from '../../testing/storybook';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { productionTexts } from '@shared/texts/production';
import { spendTexts } from '@shared/texts/spend';
import { ANCHORS } from '../../components/linkTargets';
import { historyApi, type HistoryModelOptions } from '../../testing/projectHistoryStories';
import { AppValueProvider, useApp } from '../../state';
import { scenarioWorkflowView, scenarioDocuments, scenarioProposal } from '../../testing/scenarioWorkflowStories';
import { ProjectPage } from './ProjectPage';
const meta = { title: 'Страницы/Проект', component: ProjectPage, tags: ['!autodocs'], parameters: { songframe: draftDialogOptions(true) } } satisfies Meta<
  typeof ProjectPage
>;
export default meta;
type Story = StoryObj<typeof meta>;
export const PreserveDialogDraft: Story = {
  name: 'Черновик окна · случайное закрытие и явная отмена',
  tags: ['ci'],
  play: ({ canvasElement }) => checkDraftDialog(canvasElement, 'rename', commonTexts.rename)
};
export const FrameRate: Story = {
  name: 'Шапка · частота кадров проекта',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText(projectsTexts.projectFrameRate(30))).toBeVisible();
  }
};

/** Готовность принятых планов не требует создавать и согласовывать самостоятельную пробу. */
const readyWithoutAnimaticOptions = (): StoryOptions => {
  const base = draftDialogOptions(true);
  return {
    ...base,
    createApi: () => ({
      ...base.createApi!(),
      production: {
        listBundles: async () => [],
        projectSpend: async () => ({ shots: [], totals: [], unpriced: [], unknown: [], videos: 0, images: 0, manual: 2, ownImages: 0, rejected: 0 })
      }
    }),
    app: {
      ...base.app,
      status: {
        ...base.app!.status!,
        state: 'complete',
        checks: { marker: true, sources: true, timing: true, cast: true, treatment: true, scenes: true, shotsTotal: 2, shotsDone: 2 }
      }
    }
  };
};

export const ReadyWithoutAnimatic: Story = {
  name: 'Готовность · все планы приняты без обязательного аниматика',
  tags: ['ci'],
  parameters: { songframe: readyWithoutAnimaticOptions() },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText(projectTexts.nextStep.completeTitle)).toBeVisible();
    await expect(canvas.getByText(projectTexts.nextStep.completeText)).toBeVisible();
    const card = canvas.getByText(projectTexts.checks.title).closest<HTMLElement>('.MuiPaper-root')!;
    const checks = projectTexts.checks;
    const labels = [projectTexts.settings.filename, checks.sources, checks.timing, checks.cast, checks.treatment, checks.scenes, checks.accepted];
    await expect(within(card).getAllByRole('listitem')).toHaveLength(labels.length);
    for (const label of labels) await expect(within(card).getByText(label)).toBeVisible();
    await expect(within(card).queryByText(new RegExp(navigationTexts.pages.animatic, 'i'))).toBeNull();
    const accepted = within(card).getByText(checks.accepted).closest('li')!;
    await expect(within(accepted).getByText(checks.acceptedCount({ done: 2, total: 2 }))).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: projectTexts.nextStep.toProduction }));
    await waitFor(() => expect(canvas.getByTestId('story-route')).toHaveTextContent('/project/production'));
  }
};

/** Проект без сервиса видео: способ «Вручную вне приложения» объясняется, модель и проверка возможностей не показываются. */
const manualVideoOptions = (): StoryOptions => {
  const base = draftDialogOptions(true);
  return {
    ...base,
    createApi: () => {
      const overrides = base.createApi!() as ApiOverrides;
      return {
        ...overrides,
        projects: {
          ...overrides.projects,
          settings: async () => ({
            name: 'Клип без сервиса видео',
            animaticVideo: 'animatic.mp4',
            generation: { video: { ...DEFAULT_VIDEO_GENERATION, provider: 'manual', provider_selected: true }, image: null }
          })
        }
      };
    }
  };
};

export const ManualVideo: Story = {
  name: 'Генерация видео · вручную вне приложения',
  tags: ['ci'],
  parameters: { songframe: manualVideoOptions() },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    // Блок настроек видео — раздел с якорем: его находят по якорю, а не по роли.
    await canvas.findByText(navigationTexts.blocks.projectVideoGeneration);
    const block = within(canvasElement.querySelector<HTMLElement>(`[data-anchor="${ANCHORS.projectVideoGeneration}"]`)!);
    await expect(await block.findByText(MEDIA_PROVIDERS.manual.settingsNotes.video!)).toBeVisible();
    await expect(block.getByRole('combobox', { name: projectTexts.generation.videoProvider })).toHaveTextContent(MEDIA_PROVIDERS.manual.title);
    await expect(block.queryByRole('combobox', { name: projectTexts.generation.preferredVideoModel })).not.toBeInTheDocument();
    // Требования проекта к видео остаются: по ним считается длительность среза и пакета.
    await expect(block.getByRole('combobox', { name: projectTexts.generation.durationRule })).toBeInTheDocument();
  }
};

/** Размеры и команды, которые влияют на сохранение настроек двух подключений. */
function regionalModels(provider: string, kind: string): MediaModel[] {
  const global = provider === 'kling';
  const model = (id: string, command: string, allowed: string[]): MediaModel => ({
    id,
    command,
    arguments: { [kind === 'video' ? 'resolution' : 'img_resolution']: { allowed }, aspect_ratio: { allowed: ['16:9'] } },
    slots: {},
    limits: {}
  });
  if (kind === 'video') {
    return [
      model('kling-video-v4_0', 'image_to_video', global ? ['720p', '1080p', '4k'] : ['720p']),
      model('kling-video-v4_5_preview', 'text_to_video', ['480p', '1080p']),
      model('kling-video-v4_5_preview', 'image_to_video', ['480p', '1080p'])
    ];
  }
  return [
    ...(global ? [model('gpt-image-2.5', 'text_to_image', ['2k'])] : []),
    model('kling-image-v4_0', 'text_to_image', global ? ['2k', '4k', '8k'] : ['2k'])
  ];
}

/** Один проект использует два подключения. В каталоге второго нет выбранной модели изображений. */
const regionalProject = (): StoryOptions => {
  const base = draftDialogOptions(true);
  return {
    ...base,
    createApi: () => {
      const overrides = base.createApi!() as ApiOverrides;
      let stored: ProjectSettings = {
        name: 'Проект с двумя подключениями',
        animaticVideo: 'animatic.mp4',
        generation: {
          image: { provider: 'kling', provider_selected: true, model: 'gpt-image-2.5', resolution: '2k', aspect_ratio: '16:9', outputs: 1 },
          video: { ...DEFAULT_VIDEO_GENERATION, provider: 'kling', provider_selected: true, model: 'kling-video-v4_0' }
        }
      };
      return {
        ...overrides,
        projects: {
          ...overrides.projects,
          settings: async () => stored,
          saveSettings: async (_project, settings) => (stored = settings)
        },
        media: {
          capabilities: async (_project, kind, provider) => ({
            provider,
            kind,
            available: true,
            checkedAt: '2026-01-01T00:00:00Z',
            models: regionalModels(provider, kind),
            problems: [],
            generationVerified: false
          })
        }
      } satisfies ApiOverrides;
    }
  };
};

export const RegionalProviders: Story = {
  name: 'Kling · отдельный выбор подключений для изображения и видео',
  tags: ['ci'],
  parameters: { songframe: regionalProject() },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const page = within(canvasElement.ownerDocument.body);
    const labels = projectTexts.generation;
    const select = async (name: string, option: string | RegExp) => {
      await userEvent.click(await canvas.findByRole('combobox', { name }));
      await userEvent.click(await page.findByRole('option', { name: option }));
    };
    const imageModel = await canvas.findByRole('combobox', { name: labels.preferredImageModel });
    const videoModel = canvas.getByRole('combobox', { name: labels.preferredVideoModel });
    const save = () => canvas.getByRole('button', { name: commonTexts.save });
    await select(labels.videoProvider, 'Kling China Mainland');
    await waitFor(() => expect(save()).toBeDisabled());
    await expect(canvas.getByRole('combobox', { name: labels.videoResolution })).toHaveTextContent('1080p');
    await expect(videoModel).toHaveTextContent('kling-video-v4_0');
    await expect(imageModel).toHaveTextContent('gpt-image-2.5');
    await select(labels.videoResolution, '720p');
    await waitFor(() => expect(save()).toBeEnabled());
    await userEvent.click(save());
    await waitFor(async () =>
      expect((await window.api.projects.settings(DRAFT_PROJECT)).generation).toMatchObject({
        image: { provider: 'kling', model: 'gpt-image-2.5' },
        video: { provider: 'kling-cn', model: 'kling-video-v4_0', resolution: '720p' }
      })
    );
    // Первой после автоматического выбора идёт 4.5, общая для обеих команд.
    await userEvent.click(videoModel);
    const entries = within(await page.findByRole('listbox')).getAllByRole('option');
    await expect(entries).toHaveLength(3);
    await expect(entries[1]).toHaveTextContent('kling-video-v4_5_preview');
    await userEvent.click(entries[1]);
    await expect(save()).toBeDisabled();
    await select(labels.videoResolution, '1080p');
    await waitFor(() => expect(save()).toBeEnabled());
    await userEvent.click(save());
    await waitFor(async () =>
      expect((await window.api.projects.settings(DRAFT_PROJECT)).generation?.video).toMatchObject({
        provider: 'kling-cn',
        model: 'kling-video-v4_5_preview',
        resolution: '1080p'
      })
    );
    await select(labels.imageProvider, 'Kling China Mainland');
    await waitFor(() => expect(imageModel).toHaveTextContent(labels.modelChoice({ model: 'gpt-image-2.5', available: false })));
    await expect(save()).toBeDisabled();
    await select(labels.preferredImageModel, /^kling-image-v4_0/);
    await waitFor(() => expect(save()).toBeEnabled());
    await userEvent.click(save());
    await waitFor(async () =>
      expect((await window.api.projects.settings(DRAFT_PROJECT)).generation?.image).toMatchObject({ provider: 'kling-cn', model: 'kling-image-v4_0' })
    );
    await expect(videoModel).toHaveTextContent('kling-video-v4_5_preview');
  }
};

/** Сохранённая модель, которой нет в каталоге: ответ провайдера задерживается, пока история его не отпустит. */
let releaseImageCapabilities: () => void = () => undefined;
const pendingImageCapabilitiesOptions = (): StoryOptions => {
  const base = draftDialogOptions(true);
  return {
    ...base,
    createApi: () => {
      const overrides = base.createApi!() as ApiOverrides;
      const session = createStoryApi({
        ...overrides,
        projects: {
          ...overrides.projects,
          settings: async () => ({
            name: 'Клип с прежней моделью изображений',
            animaticVideo: 'animatic.mp4',
            generation: {
              video: null,
              image: { provider: TEST_PROVIDER, provider_selected: true, model: 'test-image-old', resolution: '2k', aspect_ratio: '16:9', outputs: 1 }
            }
          })
        },
        media: {
          capabilities: (_project, kind, provider) =>
            new Promise((resolve) => {
              releaseImageCapabilities = () =>
                resolve({
                  provider,
                  kind,
                  available: true,
                  checkedAt: '2026-01-01T00:00:00Z',
                  models: [
                    {
                      id: 'test-image',
                      command: 'text_to_image',
                      arguments: { img_resolution: { allowed: ['2k'] }, aspect_ratio: { allowed: ['16:9'] } },
                      slots: {},
                      limits: {}
                    }
                  ],
                  problems: [],
                  generationVerified: false
                });
            })
        }
      });
      session.onCleanup(registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo));
      return session;
    }
  };
};

export const ImageCapabilitiesPending: Story = {
  name: 'Генерация изображений · до ответа провайдера без пометок «недоступна»',
  tags: ['ci'],
  parameters: { songframe: pendingImageCapabilitiesOptions() },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvas.findByText(navigationTexts.blocks.projectImageGeneration);
    const block = within(canvasElement.querySelector<HTMLElement>(`[data-anchor="${ANCHORS.projectImageGeneration}"]`)!);
    const model = await block.findByRole('combobox', { name: projectTexts.generation.preferredImageModel });
    const aspect = block.getByRole('combobox', { name: projectTexts.generation.imageAspect });
    // Пока провайдер не ответил, сохранённые значения не объявляются недоступными.
    await expect(model).toHaveTextContent(projectTexts.generation.modelChoice({ model: 'test-image-old', available: true }));
    await expect(model).not.toHaveTextContent(projectTexts.generation.modelChoice({ model: 'test-image-old', available: false }));
    await expect(aspect).toHaveTextContent('16:9');
    await expect(aspect).not.toHaveTextContent(projectTexts.generation.aspectUnavailable('16:9'));
    releaseImageCapabilities();
    // Подтверждённый каталог без этой модели — пометка появляется вместе с ошибкой поля.
    await expect(await block.findByText(projectTexts.generation.modelChoice({ model: 'test-image-old', available: false }))).toBeVisible();
    await expect(aspect).toHaveTextContent(projectTexts.generation.aspectUnavailable('16:9'));
  }
};

/**
 * Модель с выбираемым параметром: test-image-pro объявляет detail в обеих командах, но max — только без
 * референсов, поэтому поле предлагает значения, допустимые для обеих. Сохранённые настройки
 * попадают в savedImageSettings.
 */
let savedImageSettings: ProjectSettings | null = null;
const imageChoicesOptions = (withoutCatalog = false): StoryOptions => {
  const base = draftDialogOptions(true);
  const models = [
    { command: 'text_to_image', values: ['standard', 'high', 'max'] },
    { command: 'image_to_image', values: ['standard', 'high'] }
  ].flatMap(({ command, values }): MediaModel[] => [
    {
      id: 'test-image-pro',
      command,
      arguments: { img_resolution: { allowed: ['2k'] }, aspect_ratio: { allowed: ['16:9'] }, detail: { default: 'standard', allowed: values } },
      slots: {},
      limits: {},
      choices: [{ name: 'detail', values, default: 'standard' }]
    },
    {
      id: command === 'text_to_image' ? 'test-text' : 'test-image',
      command,
      arguments: { img_resolution: { allowed: ['2k'] }, aspect_ratio: { allowed: ['16:9'] } },
      slots: {},
      limits: {}
    }
  ]);
  return {
    ...base,
    createApi: () => {
      const overrides = base.createApi!() as ApiOverrides;
      savedImageSettings = null;
      let stored: ProjectSettings = {
        name: 'Клип с параметром модели изображений',
        agentInstructions: '',
        animaticVideo: 'animatic.mp4',
        generation: {
          video: null,
          image: {
            provider: TEST_PROVIDER,
            provider_selected: true,
            model: 'test-image-pro',
            resolution: '2k',
            aspect_ratio: '16:9',
            outputs: 1,
            options: { detail: 'high', seed_note: 'ручная настройка' }
          }
        }
      };
      const session = createStoryApi({
        ...overrides,
        projects: {
          ...overrides.projects,
          settings: async () => stored,
          saveSettings: async (_project, settings) => {
            savedImageSettings = settings;
            stored = settings;
            return settings;
          }
        },
        media: {
          capabilities: async (_project, kind, provider) => ({
            provider,
            kind,
            available: !withoutCatalog,
            checkedAt: '2026-01-01T00:00:00Z',
            models: withoutCatalog ? [] : models,
            problems: [],
            generationVerified: false
          })
        }
      });
      session.onCleanup(registerMediaProviderForTests(TEST_PROVIDER, { ...testProviderInfo, imageModelOptions: ['detail'] }));
      return session;
    }
  };
};

export const ImageWithoutCatalog: Story = {
  name: 'Опора без каталога · автоматический подбор и число вариантов',
  parameters: { songframe: imageChoicesOptions(true) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const page = within(canvasElement.ownerDocument.body);
    const model = await canvas.findByRole('combobox', { name: projectTexts.generation.preferredImageModel });
    await userEvent.click(model);
    await userEvent.click(await page.findByRole('option', { name: testProviderInfo.defaultModelLabel }));
    const count = canvas.getByRole('spinbutton', { name: projectTexts.generation.imageCount });
    const save = () => canvas.getByRole('button', { name: commonTexts.save });
    for (const text of ['0', '10', '9']) {
      await userEvent.clear(count);
      await userEvent.type(count, text);
      if (text !== '9') await waitFor(() => expect(save()).toBeDisabled());
    }
    await waitFor(() => expect(save()).toBeEnabled());
    await userEvent.click(save());
    await waitFor(() => expect(savedImageSettings?.generation?.image?.outputs).toBe(9));
    const image = savedImageSettings!.generation!.image!;
    await expect(image.model).toBeUndefined();
    await expect(Object.hasOwn(image.options!, 'detail') && image.options!.detail === undefined).toBe(true);
    await expect(image.options!.seed_note).toBe('ручная настройка');
  }
};

export const ImageModelChoices: Story = {
  name: 'Генерация изображений · параметры выбранной модели',
  tags: ['ci'],
  parameters: { songframe: imageChoicesOptions() },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const page = within(canvasElement.ownerDocument.body);
    await canvas.findByText(navigationTexts.blocks.projectImageGeneration);
    const block = within(canvasElement.querySelector<HTMLElement>(`[data-anchor="${ANCHORS.projectImageGeneration}"]`)!);
    await expect(await block.findByText(projectTexts.generation.imageModelHelp)).toBeVisible();
    // Подписи у тестового провайдера нет — поле называется именем параметра API.
    const detail = await block.findByRole('combobox', { name: 'detail' });
    await expect(detail).toHaveTextContent('high');
    await userEvent.click(detail);
    await expect(await page.findByRole('option', { name: projectTexts.generation.choiceDefault({ value: 'standard' }) })).toBeVisible();
    await expect(page.getByRole('option', { name: 'standard' })).toBeVisible();
    // max допустимо только без референсов: настройка на все картинки его не предлагает.
    await expect(page.queryByRole('option', { name: 'max' })).not.toBeInTheDocument();
    await userEvent.click(page.getByRole('option', { name: 'high' }));
    // Автоматический подбор: параметров модели нет, сохранённое значение снимается при сохранении.
    await userEvent.click(block.getByRole('combobox', { name: projectTexts.generation.preferredImageModel }));
    await userEvent.click(await page.findByRole('option', { name: testProviderInfo.defaultModelLabel }));
    await waitFor(() => expect(block.queryByRole('combobox', { name: 'detail' })).not.toBeInTheDocument());
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(savedImageSettings).not.toBeNull());
    await expect(savedImageSettings!.generation!.image!.model).toBeUndefined();
    const options = savedImageSettings!.generation!.image!.options!;
    await expect(Object.hasOwn(options, 'detail') && options.detail === undefined).toBe(true);
    await expect(options.seed_note).toBe('ручная настройка');
    // Модель только для текста можно сохранить. Входы конкретной опоры известны лишь на «Производстве».
    const model = block.getByRole('combobox', { name: projectTexts.generation.preferredImageModel });
    await expect(model).toHaveTextContent(testProviderInfo.defaultModelLabel);
    await userEvent.click(model);
    await userEvent.click(await page.findByRole('option', { name: /test-text.*text_to_image/ }));
    await expect(model).toHaveTextContent('test-text');
    await expect(block.getByText(projectTexts.generation.imagePreferences)).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(savedImageSettings?.generation?.image?.model).toBe('test-text'));
  }
};

/** Проект со сценарием: расход клипа по планам — две единицы, план без цены и план с неизвестным списанием. */
const spendOptions = (): StoryOptions => {
  const base = draftDialogOptions(true);
  const status = base.app!.status!;
  return {
    ...base,
    app: { ...base.app, status: { ...status, checks: { ...status.checks, scenes: true } } },
    createApi: () => {
      const overrides = base.createApi!() as ApiOverrides;
      const session = createStoryApi({
        ...overrides,
        production: {
          listBundles: async () => [],
          projectSpend: async () => ({
            shots: [],
            totals: [
              { provider: TEST_PROVIDER, unit: 'credits', amount: 1250, shots: ['M01', 'M02', 'M03', 'M04'] },
              { provider: null, unit: 'RUB', amount: 380, shots: ['M05', 'M06'] }
            ],
            unpriced: ['M07'],
            unknown: ['M08'],
            videos: 9,
            images: 4,
            manual: 2,
            ownImages: 3,
            rejected: 3
          })
        }
      });
      session.onCleanup(registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo));
      return session;
    }
  };
};

export const ClipSpend: Story = {
  name: 'Расход клипа · суммы по единицам, планы без цены ссылками',
  tags: ['ci'],
  parameters: { songframe: spendOptions() },
  play: async ({ canvasElement }) => {
    const card = within(await within(canvasElement).findByTestId('project-spend'));
    const spend = projectTexts.spend;
    await expect(await card.findByText(spend.total({ amount: '1250 кредитов', source: testProviderInfo.title, shots: 4 }))).toBeVisible();
    await expect(card.getByText(spend.total({ amount: '380 ₽', source: productionTexts.shotSpend.manualSource, shots: 2 }))).toBeVisible();
    await expect(card.getByRole('link', { name: 'M07' })).toHaveAttribute('href', '/project/production?shot=M07');
    await expect(card.getByRole('link', { name: 'M08' })).toHaveAttribute('href', '/project/production?shot=M08');
    await expect(card.getByText(spend.incomplete)).toBeVisible();
    await expect(card.getByText(spend.counts({ videos: 9, manual: 2, images: 4, ownImages: 3, rejected: 3 }))).toBeVisible();
    // Подробная таблица расхода — на отдельной странице.
    await expect(card.getByRole('link', { name: spendTexts.openPage })).toHaveAttribute('href', '/project/spend');
  }
};

/** Проект-репозиторий Git: блок истории на странице с несохранённым сценарием. */
const historyOptions = (options: HistoryModelOptions = {}): StoryOptions => {
  const base = draftDialogOptions(true);
  return {
    ...base,
    createApi: () => {
      const overrides = base.createApi!() as ApiOverrides;
      return { ...overrides, projectHistory: historyApi({ sections: ['scenario'], changedFiles: 1, ...options }) };
    }
  };
};

export const ProjectHistory: Story = {
  name: 'История проекта · несохранённый сценарий',
  tags: ['ci'],
  parameters: { songframe: historyOptions() },
  play: async ({ canvasElement }) => {
    const card = within(await within(canvasElement).findByTestId('project-history'));
    const history = projectTexts.history;
    await expect(await card.findByText(history.unsaved({ sections: navigationTexts.pages.scenario, files: 1 }))).toBeVisible();
    await expect(card.getByRole('button', { name: history.save })).toBeEnabled();
    await expect(card.getAllByTestId('project-point')).toHaveLength(3);
  }
};

/** При правке только сюжета постановка совпадает. Сам раздел можно вернуть через меню точки. */
export const StoryRestore: Story = {
  name: 'История проекта · возврат сюжета без изменения планов',
  tags: ['ci'],
  parameters: { songframe: historyOptions({ comparison: { missing: false, shots: [], removed: [] } }) },
  play: async ({ canvasElement }) => {
    const page = within(canvasElement.ownerDocument.body);
    const card = within(await within(canvasElement).findByTestId('project-history'));
    const history = projectTexts.history;
    const [first] = await card.findAllByTestId('project-point');
    await userEvent.click(within(first).getByRole('button', { name: history.compare }));
    const dialog = within(await page.findByRole('dialog'));
    await expect(await dialog.findByText(history.compareSame)).toBeVisible();
    await expect(dialog.queryByText(history.compareProduced)).toBeNull();
    await userEvent.click(dialog.getByRole('button', { name: history.compareCloseLabel }));
    await userEvent.click(within(first).getByRole('button', { name: history.restore }));
    const title = history.restoreSection({ section: navigationTexts.pages.scenario });
    await userEvent.click(await page.findByRole('menuitem', { name: title }));
    const confirm = within(await page.findByRole('dialog', { name: title }));
    await userEvent.click(confirm.getByRole('button', { name: history.restore }));
    await expect(await card.findByText(history.unsaved({ sections: `${navigationTexts.pages.scenario}, ${history.sections.views}`, files: 2 }))).toBeVisible();
  }
};

/** Родительская страница сохраняет те же границы возврата и обновляет состояние истории. */
export const ProjectCastRestore: Story = {
  name: 'История проекта · возврат кастинга',
  tags: ['ci'],
  parameters: { songframe: historyOptions() },
  play: async ({ canvasElement }) => {
    const page = within(canvasElement.ownerDocument.body);
    const card = within(await within(canvasElement).findByTestId('project-history'));
    const history = projectTexts.history;
    const [first] = await card.findAllByTestId('project-point');
    await userEvent.click(within(first).getByRole('button', { name: history.restore }));
    await userEvent.click(await page.findByRole('menuitem', { name: history.restoreSection({ section: navigationTexts.pages.cast }) }));
    const dialog = within(await page.findByRole('dialog', { name: history.restoreSection({ section: navigationTexts.pages.cast }) }));
    await expect(dialog.getByText(/существующие файлы не заменяются/)).toBeVisible();
    await userEvent.click(dialog.getByRole('button', { name: history.restore }));
    await expect(
      await card.findByText(
        history.unsaved({
          sections: `${navigationTexts.pages.sources}, ${navigationTexts.pages.cast}, ${navigationTexts.pages.scenario}, ${history.sections.views}`,
          files: 5
        })
      )
    ).toBeVisible();
  }
};

/** Ответ Save удерживается сценарием, чтобы проверить всю форму и уже открытое Portal-меню. */
let releaseSettingsSave: () => void = () => undefined;
const busySettingsOptions = (): StoryOptions => {
  const base = manualVideoOptions();
  return {
    ...base,
    createApi: () => {
      const overrides = base.createApi!() as ApiOverrides;
      return {
        ...overrides,
        projects: {
          ...overrides.projects,
          saveSettings: async (_project: string, value: ProjectSettings) => {
            await new Promise<void>((resolve) => {
              releaseSettingsSave = resolve;
            });
            return structuredClone(value);
          }
        }
      };
    }
  };
};
export const SettingsSaveBusy: Story = {
  name: 'Настройки при Save · поля и открытое меню ждут запись',
  tags: ['ci'],
  parameters: { songframe: busySettingsOptions() },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const page = within(canvasElement.ownerDocument.body);
    const name = await canvas.findByRole('textbox', { name: navigationTexts.blocks.projectAnimaticName });
    await userEvent.clear(name);
    await userEvent.type(name, 'sent.mp4');
    const card = name.closest('section') ?? name.closest('.MuiPaper-root')!;
    const save = () => within(card as HTMLElement).getByRole('button', { name: commonTexts.save });
    const firstSave = save();
    const provider = canvas.getByRole('combobox', { name: projectTexts.generation.videoProvider });
    await userEvent.click(provider);
    await page.findByRole('listbox');
    // Доставленная команда Save встречает уже открытый Portal: его пункты тоже должны закрыться для ввода.
    fireEvent.click(firstSave);
    try {
      await waitFor(() => expect(name).toBeDisabled());
      for (const option of page.getAllByRole('option')) await expect(option).toHaveAttribute('aria-disabled', 'true');
      await userEvent.keyboard('{Escape}');
      await expect(provider).toHaveAttribute('aria-disabled', 'true');
    } finally {
      releaseSettingsSave();
    }
    await waitFor(() => expect(name).toBeEnabled());
    await expect(name).toHaveValue('sent.mp4');
    await userEvent.clear(name);
    await userEvent.type(name, 'late.mp4');
    await expect(save()).toBeEnabled();
    await userEvent.click(save());
    releaseSettingsSave();
    await waitFor(() => expect(name).toBeEnabled());
    await expect(name).toHaveValue('late.mp4');
    await expect(save()).toBeDisabled();
  }
};

/** Обзор проекта читает исходники и показывает одну картинку; выбор медиапровайдера ему не нужен. */
export const ProjectCover: Story = {
  name: 'Шапка — обложка из трека без записи проекта',
  tags: ['ci'],
  parameters: {
    songframe: {
      ...draftDialogOptions(true),
      createApi: () => {
        const base = draftDialogOptions(true).createApi!() as ApiOverrides;
        return {
          ...base,
          sources: {
            ...base.sources,
            view: async () => ({
              manifest: null,
              lyricsText: '',
              ideaText: '',
              coverPath: null,
              trackCoverDataUrl: storyFileUrl(IMAGE_STORY_PATH),
              referenceFilePaths: {},
              problems: [],
              pinnedReferences: {},
              entityKinds: {}
            })
          }
        };
      }
    }
  },
  play: async ({ canvasElement }) => {
    await expect(await within(canvasElement).findByRole('img', { name: sourcesTexts.cover })).toBeVisible();
  }
};

/** Повторный вход в страницу не пересоздаёт менеджер заданий модели. */
function ReopenedProjectWithBundle() {
  const [revision, setRevision] = useState(0);
  return (
    <>
      <Button onClick={() => setRevision((value) => value + 1)}>Повторно открыть проект</Button>
      <ProjectPage key={revision} />
    </>
  );
}

const openBundlePath = fn(async (_path: string) => undefined);
export const RestoreProjectBundle: Story = {
  name: 'Внешний пакет монтажа · возврат в проект во время сборки',
  tags: ['ci'],
  parameters: {
    songframe: (() => {
      const base = readyWithoutAnimaticOptions();
      return {
        ...base,
        createApi: () => {
          const api = base.createApi!() as ApiOverrides;
          const bundle = editBundleApi(DRAFT_PROJECT, 'running', EXTERNAL_EDIT_BUNDLE);
          return { ...api, shell: { ...api.shell, openPath: openBundlePath }, jobs: bundle.jobs, production: { ...api.production, ...bundle.production } };
        }
      };
    })()
  },
  render: () => <ReopenedProjectWithBundle />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    openBundlePath.mockClear();
    await canvas.findByRole('button', { name: projectTexts.bundle.building });
    await userEvent.click(canvas.getByRole('button', { name: 'Повторно открыть проект' }));
    const summary = await canvas.findByText(projectTexts.bundle.summary({ shots: 6, videos: 5, copied: 5 }), undefined, { timeout: 8000 });
    await expect(canvas.queryByText(projectTexts.bundle.builtList)).toBeNull();
    // В шапке такая же кнопка открывает сам проект.
    const result = within(summary.closest<HTMLElement>('[role="alert"]')!);
    const open = result.getByRole('button', { name: commonTexts.openFolder });
    await expect(open).toBeVisible();
    await expect(openBundlePath).not.toHaveBeenCalled();
    await userEvent.click(open);
    await expect(openBundlePath).toHaveBeenCalledTimes(1);
    await expect(openBundlePath).toHaveBeenCalledWith(EXTERNAL_EDIT_BUNDLE);
  }
};

/** При возврате точки со страницы проекта новый статус приходит через refresh. */
function ProjectWithHistory() {
  const app = useApp();
  const [status, setStatus] = useState(app.status);
  return (
    <AppValueProvider value={{ ...app, status, refresh: async () => setStatus((current) => current && { ...current }) }}>
      <ProjectPage />
    </AppValueProvider>
  );
}

function preparationOptions(step: 'cast' | 'pending' | 'materials' = 'cast'): StoryOptions {
  const base = draftDialogOptions(true);
  const status = base.app!.status!;
  return {
    ...base,
    app: {
      ...base.app,
      status: { ...status, state: step === 'materials' ? 'timed' : 'sourced', checks: { ...status.checks, sources: true, timing: step === 'materials' } }
    },
    createApi: () => {
      const view = scenarioWorkflowView(status.path);
      view.canApproveCurrent = false;
      view.castStage = {
        storyApproved: true,
        approved: false,
        problem: '',
        review: '',
        references: [],
        locations: [],
        versions: [],
        draft: '',
        message: '',
        current: scenarioDocuments().cast
      };
      if (step === 'pending') view.proposal = scenarioProposal('story');
      if (step === 'materials') {
        view.canStartScenes = true;
        view.castStage.approved = true;
        view.castStage.current!.entities.forEach((card) => {
          card.images = [];
        });
      }
      return {
        ...base.createApi!(),
        scenarioWorkflow: { view: async () => structuredClone(view) },
        projectHistory: historyApi({
          onRestore: (section) => {
            if (section === 'scenario') view.castStage = null;
          }
        })
      };
    }
  };
}

export const RestoreScenarioStep: Story = {
  name: 'Следующий шаг · возврат к точке до сюжета',
  tags: ['ci'],
  parameters: { songframe: preparationOptions() },
  render: () => <ProjectWithHistory />,
  play: async ({ canvasElement }) => {
    const page = within(canvasElement.ownerDocument.body);
    const t = projectTexts.nextStep;
    await expect(await page.findByText(t.castingTitle)).toBeVisible();
    const [first] = await page.findAllByTestId('project-point');
    const history = projectTexts.history;
    await userEvent.click(within(first).getByRole('button', { name: history.restore }));
    const name = history.restoreSection({ section: navigationTexts.pages.scenario });
    await userEvent.click(await page.findByRole('menuitem', { name }));
    const dialog = within(await page.findByRole('dialog', { name }));
    await userEvent.click(dialog.getByRole('button', { name: history.restore }));
    await expect(await page.findByText(t.storyTitle)).toBeVisible();
    await userEvent.click(await page.findByRole('button', { name: t.toScenario }));
    await waitFor(() => expect(page.getByTestId('story-route')).toHaveTextContent('/project/scenario'));
  }
};

export const ApprovedCastStep: Story = {
  name: 'Следующий шаг · создание планов без изображений',
  tags: ['ci'],
  parameters: { songframe: preparationOptions('materials') },
  play: async ({ canvasElement }) => {
    const page = within(canvasElement);
    const t = projectTexts.nextStep;
    await expect(await page.findByText(t.plansText)).toBeVisible();
    await userEvent.click(page.getByRole('button', { name: t.toScenario }));
    await waitFor(() => expect(page.getByTestId('story-route')).toHaveTextContent('/project/scenario?anchor=scenario-plans'));
  }
};

export const PendingScenarioStep: Story = {
  name: 'Следующий шаг · предложение сюжета до разметки',
  tags: ['ci'],
  parameters: { songframe: preparationOptions('pending') },
  play: async ({ canvasElement }) => {
    const page = within(canvasElement);
    await expect(await page.findByText(projectTexts.nextStep.responseTitle)).toBeVisible();
    await userEvent.click(page.getByRole('button', { name: projectTexts.nextStep.toScenario }));
    await waitFor(() => expect(page.getByTestId('story-route')).toHaveTextContent('/project/scenario?anchor=scenario-story'));
  }
};
