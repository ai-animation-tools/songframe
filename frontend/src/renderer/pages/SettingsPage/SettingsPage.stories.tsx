/**
 * Настройки: блок агента работает на локальной модели agents, обновление приложения —
 * на локальной модели updates, переход к компонентам доступен всегда.
 */
import { useState } from 'react';
import { Button } from '@mui/material';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { AGENT_PROVIDERS } from '@shared/agent-providers';
import { commonTexts } from '@shared/texts/common';
import { componentTexts } from '@shared/texts/component-manager';
import { settingsTexts } from '@shared/texts/settings';
import { technicalTexts } from '@shared/texts/technical';
import { updatesTexts } from '@shared/texts/updates';
import { purchasesTexts } from '@shared/texts/purchases';
import { purchasesStoryApi, STORY_PURCHASES } from '../../testing/purchasesStories';
import { SETTINGS_STORY_EMAIL, settingsStoryApi, type SettingsStoryModel } from '../../testing/settingsStories';
import { updatesStoryApi, type UpdatesStoryModel, type UpdatesStorySession } from '../../testing/updatesStories';
import { SettingsPage } from './SettingsPage';

const meta = {
  title: 'Страницы/Настройки',
  component: SettingsPage,
  tags: ['ci'],
  parameters: { songframe: { shell: 'page', route: '/settings', createApi: () => updatesStoryApi().api } }
} satisfies Meta<typeof SettingsPage>;
export default meta;
type Story = StoryObj<typeof meta>;

const codex = AGENT_PROVIDERS.codex.title;
const CONFIGURED = { agent: { provider: 'codex', model: 'gpt-5.5' } } satisfies SettingsStoryModel;

/** Сессия модели обновлений текущей истории: play читает число вызовов установки. */
let updates: UpdatesStorySession = updatesStoryApi();

function withUpdates(settings: SettingsStoryModel, model: UpdatesStoryModel = {}) {
  return () => {
    updates = updatesStoryApi(model);
    return { ...settingsStoryApi(settings), ...updates.api };
  };
}
const claude = AGENT_PROVIDERS.claude.title;

/** Радиокнопка агента по подписи из реестра, без жёсткого имени в истории. */
function agentRadio(canvasElement: HTMLElement, title: string): Promise<HTMLElement> {
  return within(canvasElement).findByRole('radio', { name: new RegExp(title) });
}

export const Configured: Story = {
  name: 'Агент выбран · проверка, аккаунт, смена профиля и сохранение',
  parameters: {
    songframe: {
      shell: 'page',
      route: '/settings',
      createApi: withUpdates({
        ...CONFIGURED,
        profiles: { codex: { provider: 'codex', model: 'gpt-5.5' }, claude: { provider: 'claude', model: 'opus' } }
      })
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await waitFor(() => expect(canvas.getByRole('radio', { name: new RegExp(codex) })).toBeChecked());
    await expect(canvas.getByRole('combobox', { name: commonTexts.model })).toHaveValue('gpt-5.5');
    // Аккаунт читается сразу после загрузки профиля: email и предупреждение о почти исчерпанном лимите.
    await expect(await canvas.findByText(SETTINGS_STORY_EMAIL)).toBeVisible();
    await expect(canvas.getByText(settingsTexts.limitAlmostExhausted(technicalTexts.percent('9')))).toBeVisible();
    // Блок обновления показывает установленную версию.
    await expect(await canvas.findByText(updatesTexts.currentVersion({ version: '1.0.0' }))).toBeVisible();

    await userEvent.click(canvas.getByRole('button', { name: new RegExp(`^${commonTexts.check}$`) }));
    await expect(await canvas.findByText(settingsTexts.diagnosticsTitle)).toBeVisible();
    await expect(canvas.getByText(settingsTexts.version('codex-cli 0.160.0'))).toBeVisible();
    await expect(canvas.getByText(settingsTexts.authorization(settingsTexts.authenticated))).toBeVisible();

    // Смена агента читает его собственный профиль, итог прежней проверки сбрасывается.
    await userEvent.click(await agentRadio(canvasElement, claude));
    await waitFor(() => expect(canvas.getByRole('combobox', { name: commonTexts.model })).toHaveValue('opus'));
    await expect(canvas.queryByText(settingsTexts.diagnosticsTitle)).not.toBeInTheDocument();

    await expect(await window.api.agents.getSettings()).toMatchObject(CONFIGURED.agent);
    await userEvent.click(canvas.getByRole('button', { name: settingsTexts.saveAgent }));
    await expect(await screen.findByText(settingsTexts.saved)).toBeVisible();
    await expect(await window.api.agents.getSettings()).toMatchObject({ provider: 'claude', model: 'opus' });
    await expect(canvas.getByRole('radio', { name: new RegExp(claude) })).toBeChecked();

    await userEvent.click(canvas.getByRole('link', { name: componentTexts.open }));
    await expect(canvas.getByTestId('story-route')).toHaveTextContent('/components');
  }
};

export const WithoutAgent: Story = {
  name: 'Без агента · ненайденный агент недоступен для выбора',
  parameters: {
    songframe: {
      shell: 'page',
      route: '/settings',
      createApi: withUpdates({ agent: null, missing: ['claude'], unauthenticated: ['codex'] })
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await waitFor(() => expect(canvas.getByRole('radio', { name: settingsTexts.withoutAgent })).toBeChecked());
    await waitFor(async () => expect(await agentRadio(canvasElement, claude)).toBeDisabled());
    await expect(canvas.getByText(settingsTexts.missingAgent)).toBeVisible();
    // Без выбранного агента проверку запустить нельзя, а модель не показывается.
    await expect(canvas.getByRole('button', { name: new RegExp(`^${commonTexts.check}$`) })).toBeDisabled();
    await expect(canvas.queryByRole('combobox', { name: commonTexts.model })).not.toBeInTheDocument();

    // Найденный агент без входа: проверка и панель аккаунта показывают отсутствие входа.
    await userEvent.click(await agentRadio(canvasElement, codex));
    await userEvent.click(canvas.getByRole('button', { name: new RegExp(`^${commonTexts.check}$`) }));
    await expect(await canvas.findByText(settingsTexts.authorization(settingsTexts.unauthenticated))).toBeVisible();
  }
};

export const UpdateInstall: Story = {
  name: 'Обновление · найдена версия, скачивание с прогрессом и установка после подтверждения',
  parameters: { songframe: { shell: 'page', route: '/settings', createApi: withUpdates(CONFIGURED) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: updatesTexts.check }));
    await expect(await canvas.findByText(updatesTexts.available({ version: '1.1.0' }))).toBeVisible();
    await expect(canvas.getByRole('link', { name: updatesTexts.releaseNotes })).toHaveAttribute(
      'href',
      'https://github.com/ai-animation-tools/songframe/releases/tag/v1.1.0'
    );
    await userEvent.click(canvas.getByRole('button', { name: updatesTexts.download }));
    // Во время скачивания проверка и повторное скачивание недоступны, прогресс виден.
    await expect(await canvas.findByRole('progressbar', { name: updatesTexts.downloading })).toBeVisible();
    await expect(canvas.getByRole('button', { name: updatesTexts.check })).toBeDisabled();
    await expect(await canvas.findByText(updatesTexts.ready({ version: '1.1.0' }), {}, { timeout: 3000 })).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: updatesTexts.install }));
    const dialog = within(await screen.findByRole('dialog', { name: updatesTexts.confirmTitle }));
    await expect(dialog.getByText(updatesTexts.confirmText({ version: '1.1.0' }))).toBeVisible();
    await userEvent.click(dialog.getByRole('button', { name: updatesTexts.install }));
    await waitFor(() => expect(updates.installs()).toBe(1));
  }
};

export const UpdateCurrent: Story = {
  name: 'Обновление · установлена последняя версия',
  parameters: { songframe: { shell: 'page', route: '/settings', createApi: withUpdates(CONFIGURED, { latest: '1.0.0' }) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: updatesTexts.check }));
    await expect(await canvas.findByText(updatesTexts.current)).toBeVisible();
    await expect(canvas.queryByRole('button', { name: updatesTexts.download })).not.toBeInTheDocument();
    await expect(canvas.queryByRole('link', { name: updatesTexts.releaseNotes })).not.toBeInTheDocument();
  }
};

export const UpdatePackage: Story = {
  name: 'Обновление · deb-пакет ставится вручную, кнопка показывает скачанный файл',
  parameters: { songframe: { shell: 'page', route: '/settings', createApi: withUpdates(CONFIGURED, { installable: false, steps: 1 }) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: updatesTexts.check }));
    await userEvent.click(await canvas.findByRole('button', { name: updatesTexts.download }));
    await expect(await canvas.findByText(`${updatesTexts.ready({ version: '1.1.0' })} ${updatesTexts.readyPackage}`, {}, { timeout: 3000 })).toBeVisible();
    await expect(canvas.queryByRole('button', { name: updatesTexts.install })).not.toBeInTheDocument();
    // Показ файла не закрывает приложение, поэтому подтверждение не нужно.
    await userEvent.click(canvas.getByRole('button', { name: updatesTexts.reveal }));
    await waitFor(() => expect(updates.installs()).toBe(1));
  }
};

export const UpdateCorrupted: Story = {
  name: 'Обновление · пакет не совпал с контрольной суммой, скачивание можно повторить',
  parameters: { songframe: { shell: 'page', route: '/settings', createApi: withUpdates(CONFIGURED, { corrupted: true, steps: 1 }) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: updatesTexts.check }));
    await userEvent.click(await canvas.findByRole('button', { name: updatesTexts.download }));
    await expect(await canvas.findByText(updatesTexts.hashMismatch, {}, { timeout: 3000 })).toBeVisible();
    await expect(canvas.getByRole('button', { name: updatesTexts.download })).toBeEnabled();
    await expect(canvas.queryByRole('button', { name: updatesTexts.install })).not.toBeInTheDocument();
  }
};

export const PurchasesEmpty: Story = {
  name: 'Покупки · пусто, добавление и удаление на странице',
  parameters: {
    songframe: {
      shell: 'page',
      route: '/settings',
      createApi: () => ({ ...withUpdates(CONFIGURED)(), ...purchasesStoryApi().api })
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await expect(await canvas.findByText(purchasesTexts.title)).toBeVisible();
    await expect(await canvas.findByText(purchasesTexts.empty)).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: purchasesTexts.add }));
    const form = within(await screen.findByRole('dialog', { name: purchasesTexts.dialog.addTitle }));
    await userEvent.type(form.getByRole('textbox', { name: purchasesTexts.dialog.usd }), '20');
    await userEvent.type(form.getByRole('textbox', { name: purchasesTexts.dialog.unitsCredits }), '400');
    await userEvent.click(form.getByRole('button', { name: commonTexts.save }));
    await expect(await canvas.findByText(purchasesTexts.amount({ usd: 20, units: 400, unit: 'credits' }))).toBeVisible();
    await expect(canvas.queryByText(purchasesTexts.empty)).not.toBeInTheDocument();

    await userEvent.click(canvas.getByRole('button', { name: new RegExp(`^${purchasesTexts.deletePurchase('')}`) }));
    const confirm = within(await screen.findByRole('dialog', { name: purchasesTexts.deleteTitle }));
    await userEvent.click(confirm.getByRole('button', { name: purchasesTexts.delete }));
    await expect(await canvas.findByText(purchasesTexts.empty)).toBeVisible();
  }
};

export const PurchasesList: Story = {
  name: 'Покупки · список на странице, изменение суммы',
  parameters: {
    songframe: {
      shell: 'page',
      route: '/settings',
      createApi: () => ({ ...withUpdates(CONFIGURED)(), ...purchasesStoryApi({ purchases: STORY_PURCHASES }).api })
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await expect(await canvas.findByText(purchasesTexts.amount({ usd: 120, units: 3600, unit: 'credits' }))).toBeVisible();
    await userEvent.click(canvas.getAllByRole('button', { name: new RegExp(`^${purchasesTexts.editPurchase('')}`) })[0]);
    const form = within(await screen.findByRole('dialog', { name: purchasesTexts.dialog.editTitle }));
    await userEvent.clear(form.getByRole('textbox', { name: purchasesTexts.dialog.usd }));
    await userEvent.type(form.getByRole('textbox', { name: purchasesTexts.dialog.usd }), '55');
    await userEvent.click(form.getByRole('button', { name: commonTexts.save }));
    await expect(await canvas.findByText(purchasesTexts.amount({ usd: 55, units: 4500, unit: 'RUB' }))).toBeVisible();
  }
};

/** Пересоздаёт страницу, сохраняя сессию локальной модели обновлений. */
function ReopenedSettings() {
  const [generation, setGeneration] = useState(0);
  return (
    <>
      <Button onClick={() => setGeneration((value) => value + 1)}>Повторно открыть настройки</Button>
      <SettingsPage key={generation} />
    </>
  );
}

export const UpdateRemount: Story = {
  name: 'Обновление · возврат во время скачивания восстанавливает готовый пакет',
  parameters: { songframe: { shell: 'page', route: '/settings', createApi: withUpdates(CONFIGURED, { steps: 20 }) } },
  render: () => <ReopenedSettings />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: updatesTexts.check }));
    await userEvent.click(await canvas.findByRole('button', { name: updatesTexts.download }));
    await canvas.findByRole('progressbar', { name: updatesTexts.downloading });
    await userEvent.click(canvas.getByRole('button', { name: 'Повторно открыть настройки' }));
    await canvas.findByRole('progressbar', { name: updatesTexts.downloading });
    await expect(await canvas.findByText(updatesTexts.ready({ version: '1.1.0' }), {}, { timeout: 5000 })).toBeVisible();
    await expect(canvas.getByRole('button', { name: updatesTexts.install })).toBeEnabled();
    await expect(updates.downloads()).toBe(1);
    await expect(updates.installs()).toBe(0);
  }
};
