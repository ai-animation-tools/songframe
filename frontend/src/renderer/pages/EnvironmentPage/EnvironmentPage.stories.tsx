/** Страница «Окружение» целиком: остаток кредитов провайдера приходит отдельным асинхронным запросом локальной модели API. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import type { ProviderBalance } from '@shared/types';
import { environmentTexts } from '@shared/texts/environment';
import {
  STORY_BALANCE,
  STORY_BALANCE_TEXT,
  ENVIRONMENT_STORY_LOGIN_URL,
  ENVIRONMENT_STORY_PROVIDER,
  environmentProviderCheck
} from '../../testing/environmentStories';
import type { StoryOptions } from '../../testing/storybook';
import { EnvironmentPage } from './EnvironmentPage';

const meta = { title: 'Страницы/Окружение', component: EnvironmentPage, tags: ['!autodocs'] } satisfies Meta<typeof EnvironmentPage>;
export default meta;
type Story = StoryObj<typeof meta>;

const calls = { balance: [] as string[], login: [] as string[], cancel: [] as string[], external: [] as string[] };

/**
 * Модель API: вход выполнен сразу (loggedIn) либо после loginProvider; остаток отдаёт balances по очереди
 * вызовов, последнее значение повторяется. Сеть и сервис провайдера не используются.
 */
function environmentPageOptions({
  loggedIn,
  balances,
  resumeLogin = false
}: {
  loggedIn: boolean;
  balances: (ProviderBalance | null)[];
  resumeLogin?: boolean;
}): StoryOptions {
  return {
    shell: 'page',
    createApi: () => {
      let authenticated = loggedIn;
      let active = resumeLogin;
      calls.balance.length = 0;
      calls.external.length = 0;
      calls.login.length = 0;
      calls.cancel.length = 0;
      return {
        shell: {
          openExternal: async (url: string) => {
            calls.external.push(url);
          }
        },
        environment: {
          check: async () => [environmentProviderCheck()],
          activeLogins: async (): Promise<Record<string, string>> => (active ? { [ENVIRONMENT_STORY_PROVIDER]: ENVIRONMENT_STORY_LOGIN_URL } : {}),
          providerAuth: async () => ({ status: authenticated ? ('authenticated' as const) : ('unauthenticated' as const) }),
          providerBalance: async (provider: string) => {
            calls.balance.push(provider);
            if (provider !== ENVIRONMENT_STORY_PROVIDER) return null;
            return balances[Math.min(calls.balance.length - 1, balances.length - 1)] ?? null;
          },
          loginProvider: async (provider: string) => {
            calls.login.push(provider);
            authenticated = true;
            return { ok: true, message: environmentTexts.authenticated };
          },
          cancelLogin: async (provider: string) => {
            calls.cancel.push(provider);
            if (provider === ENVIRONMENT_STORY_PROVIDER) active = false;
          }
        }
      };
    }
  };
}

export const BalanceAfterOpen: Story = {
  name: 'Вход выполнен · остаток появляется после открытия',
  tags: ['ci'],
  parameters: { songframe: environmentPageOptions({ loggedIn: true, balances: [STORY_BALANCE] }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText(environmentTexts.authenticated)).toBeVisible();
    await expect(await canvas.findByText(STORY_BALANCE_TEXT)).toBeVisible();
    await expect(calls).toEqual({ balance: [ENVIRONMENT_STORY_PROVIDER], login: [], cancel: [], external: [] });
  }
};

export const BalanceUnavailable: Story = {
  name: 'Вход выполнен · остаток недоступен без ошибки',
  tags: ['ci'],
  parameters: { songframe: environmentPageOptions({ loggedIn: true, balances: [null] }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText(environmentTexts.authenticated)).toBeVisible();
    await waitFor(() => expect(calls.balance).toEqual([ENVIRONMENT_STORY_PROVIDER]));
    await expect(canvas.queryByText(/Остаток/)).not.toBeInTheDocument();
    // На странице остаётся сводка диагностики; ни одно предупреждение не говорит об остатке.
    const summary = canvas.getByRole('alert');
    await expect(summary).toBeVisible();
    await expect(summary.textContent).toBe(environmentTexts.resourcesAvailable);
    await expect(canvas.getByRole('button', { name: environmentTexts.changeAccount })).toBeEnabled();
  }
};

export const NoBalanceWithoutLogin: Story = {
  name: 'Вход не выполнен · остаток не запрашивается',
  tags: ['ci'],
  parameters: { songframe: environmentPageOptions({ loggedIn: false, balances: [{ credits: 10, checkedAt: '2026-11-22T10:15:30.000Z' }] }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText(environmentTexts.unauthenticated)).toBeVisible();
    await expect(calls).toEqual({ balance: [], login: [], cancel: [], external: [] });
    await expect(canvas.queryByText(/Остаток/)).not.toBeInTheDocument();
  }
};

export const BalanceAfterLogin: Story = {
  name: 'Вход → остаток запрашивается заново',
  tags: ['ci'],
  parameters: { songframe: environmentPageOptions({ loggedIn: false, balances: [STORY_BALANCE] }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const login = await canvas.findByRole('button', { name: environmentTexts.login });
    await waitFor(() => expect(login).toBeEnabled());
    await expect(calls.balance).toEqual([]);
    await userEvent.click(login);
    await expect(await within(canvas.getByRole('listitem')).findByText(environmentTexts.authenticated)).toBeVisible();
    await expect(await canvas.findByText(STORY_BALANCE_TEXT)).toBeVisible();
    await expect(canvas.getByRole('button', { name: environmentTexts.changeAccount })).toBeEnabled();
    await expect(calls).toEqual({ login: [ENVIRONMENT_STORY_PROVIDER], balance: [ENVIRONMENT_STORY_PROVIDER], cancel: [], external: [] });
  }
};

export const ResumeLogin: Story = {
  name: 'Возврат на страницу · идёт прежний вход и доступна отмена',
  tags: ['ci'],
  parameters: { songframe: environmentPageOptions({ loggedIn: false, balances: [null], resumeLogin: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const link = await canvas.findByRole('link', { name: environmentTexts.openLogin });
    await expect(link).toBeVisible();
    await expect(link).toHaveAttribute('href', ENVIRONMENT_STORY_LOGIN_URL);
    await expect(calls.external).toEqual([]);
    await userEvent.click(link);
    await expect(calls.external).toEqual([ENVIRONMENT_STORY_LOGIN_URL]);
    await userEvent.click(canvas.getByRole('button', { name: environmentTexts.cancelLogin }));
    await expect(await canvas.findByRole('button', { name: environmentTexts.login })).toBeEnabled();
    await expect(canvas.queryByRole('link', { name: environmentTexts.openLogin })).not.toBeInTheDocument();
    await expect(calls).toEqual({ cancel: [ENVIRONMENT_STORY_PROVIDER], login: [], balance: [], external: [ENVIRONMENT_STORY_LOGIN_URL] });
  }
};
