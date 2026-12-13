/** Настоящая страница монтажа: локальное чтение материалов не запускает экспорт, FFmpeg или отдельный плеер. */
import { useState, type ReactElement } from 'react';
import { Button } from '@mui/material';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, fireEvent, userEvent, waitFor, within } from 'storybook/test';
import type { JobInfo } from '@shared/types';
import { montageTexts } from '@shared/texts/montage';
import { draftDialogOptions } from '../../testing/dialogDraftStories';
import {
  dragMusicFromZero,
  MONTAGE_BLOCKED_REASON,
  montageDraft,
  montageReviewView,
  montageView,
  montageSources,
  MONTAGE_PROJECT
} from '../../testing/montageStories';
import { MontagePage } from './MontagePage';
const options = draftDialogOptions(true);
const meta = {
  title: 'Страницы/Монтаж',
  component: MontagePage,
  tags: ['!autodocs'],
  parameters: {
    songframe: {
      ...options,
      route: '/project/montage?shots=M01,M02',
      app: { ...options.app, state: { ...options.app!.state!, current: MONTAGE_PROJECT } },
      createApi: () => ({ montage: { view: async () => structuredClone(montageView()) } })
    }
  }
} satisfies Meta<typeof MontagePage>;
export default meta;
type Story = StoryObj<typeof meta>;
/** Приложение перерисовывает страницу при каждом обновлении статуса: возврат в окно, конец задания. */
function RerenderedPage(): ReactElement {
  const [count, setCount] = useState(0);
  return (
    <>
      <Button onClick={() => setCount(count + 1)}>Обновить статус приложения: {count}</Button>
      <MontagePage />
    </>
  );
}
const SAVED_DRAFT = { id: '2fe903c0-b6d3-4176-9692-dda994878f85', name: 'Проба клипа', updatedAt: '2026-11-06T08:46:11.000Z' };
export const FirstMusicRange: Story = {
  name: 'Новая проба · первое выделение музыки с нуля',
  tags: ['ci'],
  parameters: { songframe: { route: '/project/montage' } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByRole('spinbutton', { name: montageTexts.audioEnd })).toHaveValue(0);
    await dragMusicFromZero(canvasElement.querySelector('canvas')!);
    await expect(canvas.getByRole('spinbutton', { name: montageTexts.audioStart })).toHaveValue(0);
    await expect(canvas.getByRole('spinbutton', { name: montageTexts.audioEnd })).toHaveValue(10);
    await expect(canvas.getByText(montageTexts.unsavedChanges)).toBeInTheDocument();
  }
};
/** Страница открыта без выбранных сцен: дорожка приходит только из сохранённого черновика. */
const savedDraftApi = (removed: string[] = []) => ({
  montage: {
    view: async () => ({ ...structuredClone(montageView()), saved: [SAVED_DRAFT] }),
    load: async () => ({ ...montageDraft(), name: SAVED_DRAFT.name }),
    remove: async (_project: string, id: string) => void removed.push(id)
  }
});
const openSavedDraft = async (canvasElement: HTMLElement): Promise<void> => {
  const canvas = within(canvasElement);
  const screen = within(canvasElement.ownerDocument.body);
  await userEvent.click(await canvas.findByRole('combobox', { name: montageTexts.openDraft }));
  await userEvent.click(await screen.findByRole('option', { name: /Проба клипа/ }));
  await expect(await canvas.findByRole('textbox', { name: montageTexts.draftName })).toHaveValue(SAVED_DRAFT.name);
};
export const OpenedDraftReopenKeepsScenes: Story = {
  name: 'Открытый черновик · виден в списке, переоткрытие оставляет его сцены на дорожке',
  tags: ['ci'],
  parameters: { songframe: { route: '/project/montage', createApi: () => savedDraftApi() } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await openSavedDraft(canvasElement);
    await waitFor(() => expect(canvas.getByRole('combobox', { name: montageTexts.openDraft })).toHaveTextContent(SAVED_DRAFT.name));
    await userEvent.click(canvas.getByRole('button', { name: montageTexts.more }));
    await userEvent.click(await screen.findByRole('menuitem', { name: montageTexts.reopenMaterials }));
    await waitFor(() => expect(canvas.getByRole('textbox', { name: montageTexts.draftName })).toHaveValue(montageTexts.defaultName));
    // Материалы обновлены, а не потеряны; проба уже новая, поэтому список снова ничего не показывает.
    await expect(canvas.getAllByText('M01').length).toBeGreaterThan(0);
    await expect(canvas.getAllByText('M02').length).toBeGreaterThan(0);
    await expect(canvas.getByRole('combobox', { name: montageTexts.openDraft })).not.toHaveTextContent(SAVED_DRAFT.name);
  }
};
const removedDrafts: string[] = [];
export const RemoveSavedDraft: Story = {
  name: 'Открытый черновик · удаление с подтверждением оставляет дорожку',
  tags: ['ci'],
  parameters: { songframe: { route: '/project/montage', createApi: () => savedDraftApi(removedDrafts) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    removedDrafts.length = 0;
    await canvas.findByRole('textbox', { name: montageTexts.draftName });
    await userEvent.click(canvas.getByRole('button', { name: montageTexts.more }));
    // Несохранённой пробе удалять нечего.
    await expect(await screen.findByRole('menuitem', { name: montageTexts.removeDraft })).toHaveAttribute('aria-disabled', 'true');
    await userEvent.keyboard('{Escape}');
    await openSavedDraft(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: montageTexts.more }));
    await userEvent.click(await screen.findByRole('menuitem', { name: montageTexts.removeDraft }));
    const dialog = await screen.findByRole('dialog', { name: montageTexts.removeDraftTitle });
    await expect(dialog).toHaveTextContent(SAVED_DRAFT.name);
    await userEvent.click(within(dialog).getByRole('button', { name: montageTexts.removeDraftConfirm }));
    await waitFor(() => expect(removedDrafts).toEqual([SAVED_DRAFT.id]));
    await expect(await canvas.findByText(montageTexts.newDraft)).toBeInTheDocument();
    // Пока диалог закрывается, страница скрыта от специальных возможностей: ждём её возвращения.
    await expect(await canvas.findByRole('combobox', { name: montageTexts.openDraft })).toHaveAttribute('aria-disabled', 'true');
    await expect(canvas.getAllByText('M01').length).toBeGreaterThan(0);
  }
};
export const StatusRefreshKeepsDraft: Story = {
  name: 'Несохранённая проба · обновление статуса приложения её не сбрасывает',
  tags: ['ci'],
  render: () => <RerenderedPage />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const name = await canvas.findByRole('textbox', { name: montageTexts.draftName });
    await userEvent.clear(name);
    await userEvent.type(name, 'Проба до обновления');
    await userEvent.tab();
    await expect(canvas.getByText(montageTexts.unsavedChanges)).toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: /Обновить статус приложения/ }));
    await expect(await canvas.findByRole('button', { name: 'Обновить статус приложения: 1' })).toBeInTheDocument();
    // Сброс пришёл бы асинхронно, после ответа montage.view: дожидаемся возможного чтения.
    await new Promise((resolve) => setTimeout(resolve, 300));
    await expect(canvas.getByRole('textbox', { name: montageTexts.draftName })).toHaveValue('Проба до обновления');
    await expect(canvas.getByText(montageTexts.unsavedChanges)).toBeInTheDocument();
  }
};
/** Ctrl+Z в русской раскладке: символ «я», физическая клавиша KeyZ. */
function pressHistoryKey(code: 'KeyZ' | 'KeyY', key: string, shiftKey = false): void {
  document.body.dispatchEvent(new KeyboardEvent('keydown', { code, key, ctrlKey: true, shiftKey, bubbles: true, cancelable: true }));
}
export const HistoryKeysAnyLayout: Story = {
  name: 'Отмена и повтор · Ctrl+Z, Ctrl+Shift+Z и Ctrl+Y работают и в русской раскладке',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const name = await canvas.findByRole('textbox', { name: montageTexts.draftName });
    await userEvent.clear(name);
    await userEvent.type(name, 'Проба с отменой');
    await userEvent.tab();
    (document.activeElement as HTMLElement | null)?.blur();
    pressHistoryKey('KeyZ', 'я');
    await waitFor(() => expect(canvas.getByRole('textbox', { name: montageTexts.draftName })).toHaveValue(montageTexts.defaultName));
    pressHistoryKey('KeyY', 'н');
    await waitFor(() => expect(canvas.getByRole('textbox', { name: montageTexts.draftName })).toHaveValue('Проба с отменой'));
    pressHistoryKey('KeyZ', 'я');
    await waitFor(() => expect(canvas.getByRole('textbox', { name: montageTexts.draftName })).toHaveValue(montageTexts.defaultName));
    pressHistoryKey('KeyZ', 'Я', true);
    await waitFor(() => expect(canvas.getByRole('textbox', { name: montageTexts.draftName })).toHaveValue('Проба с отменой'));
  }
};
export const DiscardWarning: Story = {
  name: 'Несохранённая проба · предупреждение перед переоткрытием материалов',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const name = await canvas.findByRole('textbox', { name: montageTexts.draftName });
    await expect(canvas.getByRole('group', { name: montageTexts.lyricLines })).toBeInTheDocument();
    await userEvent.clear(name);
    await userEvent.type(name, 'Несохранённая режиссёрская версия');
    // Поле фиксирует изменение при уходе фокуса; меню вызывает штатную проверку dirty страницы.
    await userEvent.click(canvas.getByRole('button', { name: montageTexts.more }));
    await userEvent.click(await screen.findByRole('menuitem', { name: montageTexts.reopenMaterials }));
    const dialog = await screen.findByRole('dialog', { name: montageTexts.replaceTitle });
    await expect(within(dialog).getByRole('alert')).toHaveTextContent(montageTexts.replaceWarning);
    dialog.focus();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByRole('textbox', { name: montageTexts.draftName })).toHaveValue('Несохранённая режиссёрская версия');
    await expect(canvas.getByText(montageTexts.unsavedChanges)).toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: montageTexts.more }));
    await userEvent.click(await screen.findByRole('menuitem', { name: montageTexts.reopenMaterials }));
    const reopened = await screen.findByRole('dialog', { name: montageTexts.replaceTitle });
    await userEvent.click(within(reopened).getByRole('button', { name: montageTexts.replace }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByRole('textbox', { name: montageTexts.draftName })).toHaveValue(montageTexts.defaultName);
  }
};
export const ScenarioReviewBlocksApply: Story = {
  name: 'Сценарий требует пересмотра · применение выключено с причиной, правка и проба доступны',
  tags: ['ci'],
  parameters: { songframe: { createApi: () => ({ montage: { view: async () => structuredClone(montageReviewView()) } }) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await canvas.findByRole('textbox', { name: montageTexts.draftName });
    // Причина видна на странице со ссылкой на «Сценарий», где сценарий утверждают заново.
    const alert = canvas.getAllByRole('alert').find((item) => item.textContent?.includes(MONTAGE_BLOCKED_REASON));
    await expect(alert).toBeDefined();
    await expect(within(alert!).getByRole('link', { name: /Сценарий/ })).toHaveAttribute('href', '/project/scenario');
    // Сохранение и проба не зависят от утверждения сценария.
    await expect(canvas.getByRole('button', { name: montageTexts.saveDraft })).toBeEnabled();
    await expect(canvas.getByRole('button', { name: montageTexts.exportVideo })).toBeEnabled();
    await userEvent.click(canvas.getByRole('button', { name: montageTexts.more }));
    const apply = await screen.findByRole('menuitem', { name: new RegExp(montageTexts.applyToScenes) });
    await expect(apply).toHaveAttribute('aria-disabled', 'true');
    await expect(apply).toHaveTextContent(MONTAGE_BLOCKED_REASON);
    await expect(screen.getByRole('menuitem', { name: montageTexts.reopenMaterials })).not.toHaveAttribute('aria-disabled');
    await userEvent.keyboard('{Escape}');
  }
};

/** Проверяем обе области отдельно, чтобы предупреждение над плеером не скрыло потерю пояснения под дорожкой. */
async function checkSourceProblem(canvasElement: HTMLElement, reason: string, label: string): Promise<void> {
  const canvas = within(canvasElement);
  const chip = await canvas.findByRole('button', { name: label });
  await expect(chip).toBeVisible();
  await expect(chip).toHaveTextContent(label);
  const end = canvas.getByRole('spinbutton', { name: montageTexts.audioEnd });
  const alerts = canvas.getAllByRole('alert').filter((alert) => within(alert).queryByText(reason));
  await expect(alerts.find((alert) => end.compareDocumentPosition(alert) & Node.DOCUMENT_POSITION_PRECEDING)).toBeVisible();
  await expect(alerts.find((alert) => end.compareDocumentPosition(alert) & Node.DOCUMENT_POSITION_FOLLOWING)).toBeVisible();
  await expect(canvas.getByRole('button', { name: montageTexts.exportVideo })).toBeDisabled();
  await expect(canvas.getByRole('button', { name: montageTexts.saveDraft })).toBeEnabled();
}

export const LegacyDraftReselect: Story = {
  name: 'Черновик без версий · явный выбор песни и материалов сохраняет монтаж',
  tags: ['ci'],
  parameters: {
    songframe: {
      route: '/project/montage',
      createApi: () => ({
        montage: {
          ...savedDraftApi().montage,
          load: async () => {
            const value = { ...montageDraft(), name: SAVED_DRAFT.name };
            delete value.audio.source_sha256;
            value.clips.forEach((clip) => {
              delete clip.source_sha256;
            });
            return value;
          }
        }
      })
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await openSavedDraft(canvasElement);
    await checkSourceProblem(canvasElement, montageTexts.trackVersionRequired, montageTexts.sourcesNeedSelection);
    await expect(canvasElement.querySelector('audio')).toBeNull();
    await userEvent.click(canvas.getByRole('button', { name: montageTexts.useCurrentTrack }));
    await checkSourceProblem(canvasElement, montageTexts.sourceVersionRequired, montageTexts.sourcesNeedSelection);
    await userEvent.click(canvas.getByRole('button', { name: montageTexts.sceneMaterials }));
    for (const source of [montageSources()[0], montageSources()[3]]) {
      const material = screen.getByText(source.label).parentElement!;
      await userEvent.click(within(material).getByRole('button', { name: montageTexts.replaceCurrent }));
      const confirm = within(await screen.findByRole('dialog', { name: `${montageTexts.replaceCurrent}?` }));
      await userEvent.click(confirm.getByRole('button', { name: montageTexts.replaceOnTrack }));
      await waitFor(() => expect(screen.queryByRole('dialog', { name: `${montageTexts.replaceCurrent}?` })).toBeNull());
    }
    await userEvent.click(screen.getByRole('button', { name: montageTexts.closeSources }));
    await waitFor(() => expect(canvas.queryAllByText(montageTexts.sourceVersionRequired)).toHaveLength(0));
    // Пока панель материалов закрывается, MUI скрывает основную страницу от средств доступности.
    await expect(await canvas.findByRole('button', { name: montageTexts.exportVideo })).toBeEnabled();
    await expect(canvas.getByRole('textbox', { name: montageTexts.draftName })).toHaveValue(SAVED_DRAFT.name);
  }
};

/** Сдвиг окна на один кадр за конец сохраняет длительность склейки. Причина отказа видна и в панели, и под дорожкой. */
function pastEndStory(kind: 'video' | 'track'): Story {
  const video = kind === 'video';
  return {
    parameters: {
      songframe: {
        route: '/project/montage',
        createApi: () => ({
          montage: {
            ...savedDraftApi().montage,
            load: async () => {
              const draft = montageDraft();
              // При 30 кадрах/с и видео, и песня заканчиваются на границе 150.
              if (video) {
                draft.clips[0].source_start_frame = 106;
                draft.clips[0].source_end_frame_exclusive = 151;
              } else {
                draft.audio.start_frame = 61;
                draft.audio.end_frame_exclusive = 151;
              }
              return { ...draft, name: SAVED_DRAFT.name };
            }
          }
        })
      }
    },
    play: async ({ canvasElement }) => {
      const canvas = within(canvasElement);
      const screen = within(canvasElement.ownerDocument.body);
      await openSavedDraft(canvasElement);
      const reason = video ? montageTexts.sourceBoundsRequired : montageTexts.audioPastEnd;
      const label = video ? montageTexts.sourceBoundsLabel : montageTexts.pastEndLabel;
      await checkSourceProblem(canvasElement, reason, label);
      await userEvent.click(canvas.getByRole('button', { name: montageTexts.more }));
      const apply = await screen.findByRole('menuitem', { name: new RegExp(montageTexts.applyToScenes) });
      await expect(apply).toHaveAttribute('aria-disabled', 'true');
      await expect(apply).toHaveTextContent(reason);
      await userEvent.keyboard('{Escape}');
    }
  };
}

export const VideoPastEnd: Story = { ...pastEndStory('video'), name: 'Выход за конец видео · исправление границ', tags: ['ci'] };
export const TrackPastEnd: Story = { ...pastEndStory('track'), name: 'Выход за конец трека · исправление границ', tags: ['ci'] };

export const ChangedMaterialRefresh: Story = {
  name: 'Материал изменился после чтения · каталог обновляется без потери пробы',
  tags: ['ci'],
  parameters: {
    songframe: {
      createApi: () => {
        let reads = 0;
        return {
          montage: {
            view: async () => {
              const value = montageView();
              if (++reads > 1) value.sources = value.sources.map((source) => (source.id === 'M01-accepted' ? { ...source, sha256: 'changed-source' } : source));
              return structuredClone(value);
            }
          }
        };
      }
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const preview = await waitFor(() => {
      const video = canvasElement.querySelector('video[preload="auto"]');
      expect(video).not.toBeNull();
      return video!;
    });
    // Отказ hash-aware источника сообщает, что прежние выбранные байты больше недоступны.
    fireEvent.error(preview);
    await checkSourceProblem(canvasElement, montageTexts.sourceVersionRequired, montageTexts.sourcesNeedSelection);
    await expect(canvas.getAllByText('M01').length).toBeGreaterThan(0);
    await expect(canvas.getByRole('textbox', { name: montageTexts.draftName })).toHaveValue(montageTexts.defaultName);
    await userEvent.click(canvas.getByRole('button', { name: montageTexts.sceneMaterials }));
    const material = screen.getByText(montageSources()[1].label).parentElement!;
    // Тот же путь с новой версией снова доступен для явного выбора, а не помечен «на дорожке».
    await expect(within(material).getByRole('button', { name: montageTexts.replaceCurrent })).toBeEnabled();
  }
};

export const WorkingAttemptBlocksApply: Story = {
  name: 'Рабочая попытка · известная причина недоступности применения до подтверждения',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await canvas.findByRole('textbox', { name: montageTexts.draftName });
    await expect(canvas.getByRole('button', { name: montageTexts.exportVideo })).toBeEnabled();
    await userEvent.click(canvas.getByRole('button', { name: montageTexts.more }));
    const apply = await screen.findByRole('menuitem', { name: new RegExp(montageTexts.applyToScenes) });
    await expect(apply).toHaveAttribute('aria-disabled', 'true');
    await expect(apply).toHaveTextContent(montageTexts.applyAcceptedVideo);
    await expect(screen.queryByRole('dialog', { name: montageTexts.applyTitle })).toBeNull();
  }
};

// Задание существует только в модели: работающий экспорт не исполняет медиа и не заканчивается сам по таймеру.
const montageRunningJob = {
  id: 'montage-busy-story',
  kind: 'tool' as const,
  title: 'Экспорт монтажной пробы',
  status: 'running' as const,
  project: MONTAGE_PROJECT,
  startedAt: '2026-01-01T10:00:00Z',
  finishedAt: null,
  code: null,
  log: '',
  steps: []
};
export const RunningJobLocksAllEdits: Story = {
  name: 'Идущее задание · клавиши истории и поля музыки заблокированы',
  tags: ['ci'],
  parameters: {
    songframe: {
      createApi: () => ({
        montage: { view: async () => structuredClone(montageView()), export: async () => ({ job: montageRunningJob, video: 'plan/batches/synthetic.mp4' }) },
        jobs: { get: async () => montageRunningJob }
      })
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const name = await canvas.findByRole('textbox', { name: montageTexts.draftName });
    await userEvent.clear(name);
    await userEvent.type(name, 'Проба перед экспортом');
    await userEvent.tab();
    await userEvent.click(canvas.getByRole('button', { name: montageTexts.exportVideo }));
    await waitFor(() => expect(canvas.getByRole('button', { name: montageTexts.undo })).toBeDisabled());
    await expect(canvas.getByRole('spinbutton', { name: montageTexts.audioStart })).toBeDisabled();
    await expect(canvas.getByRole('spinbutton', { name: montageTexts.audioEnd })).toBeDisabled();
    pressHistoryKey('KeyZ', 'я');
    pressHistoryKey('KeyY', 'н');
    await userEvent.tab();
    fireEvent.blur(canvas.getByRole('spinbutton', { name: montageTexts.audioStart }));
    await expect(canvas.getByRole('textbox', { name: montageTexts.draftName })).toHaveValue('Проба перед экспортом');
    await expect(canvas.getByRole('spinbutton', { name: montageTexts.audioStart })).toHaveValue(0);
  }
};

/** Новый экземпляр читает связь экспорта из владельца Go, а не из состояния прежней страницы. */
function ReturnedMontage(): ReactElement {
  const [visit, setVisit] = useState(0);
  return (
    <>
      <Button onClick={() => setVisit((value) => value + 1)}>Вернуться в монтаж</Button>
      <MontagePage key={visit} />
    </>
  );
}
export const ReturnedExport: Story = {
  name: 'Возврат во время экспорта · готовый MP4 снова доступен',
  tags: ['ci'],
  render: () => <ReturnedMontage />,
  parameters: {
    songframe: {
      createApi: () => {
        let completed = false;
        const job = (): JobInfo => ({
          id: 'manual-export',
          project: MONTAGE_PROJECT,
          kind: 'review',
          title: 'Ручная проба',
          status: completed ? 'done' : 'running',
          startedAt: new Date().toISOString(),
          finishedAt: null,
          log: '',
          code: null,
          steps: [{ tool: 'build_review', label: 'Сборка', status: completed ? 'done' : 'running', code: null }]
        });
        return {
          montage: { view: async () => ({ ...montageView(), lastExport: { job: job(), video: 'plan/batches/review-manual-story/review.mp4' } }) },
          jobs: {
            get: async () => {
              completed = true;
              return job();
            }
          }
        };
      }
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvas.findByRole('textbox', { name: montageTexts.draftName });
    await userEvent.click(canvas.getByRole('button', { name: 'Вернуться в монтаж' }));
    await expect(await canvas.findByText(montageTexts.exportReady)).toBeVisible();
  }
};
