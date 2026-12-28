/** Страница «Инструменты» целиком: остаток кредитов провайдера приходит отдельным асинхронным запросом локальной модели API. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, spyOn, userEvent, waitFor, within } from 'storybook/test';
import type { ProviderBalance } from '@shared/types';
import { componentTexts } from '@shared/texts/component-manager';
import { commonTexts } from '@shared/texts/common';
import { toolsTexts } from '@shared/texts/tools';
import { deferred } from '../../testing/hookHarness';
import { MEDIA_PROVIDERS } from '@shared/media-providers';
import { createComponentsModel } from '../../testing/componentsModel';
import { environmentTexts } from '@shared/texts/environment';
import {
  STORY_BALANCE,
  STORY_BALANCE_TEXT,
  ENVIRONMENT_STORY_LOGIN_URL,
  ENVIRONMENT_STORY_PROVIDER,
  environmentExternalCheck,
  environmentProviderCheck
} from '../../testing/environmentStories';
import type { StoryOptions } from '../../testing/storybook';
import { ToolsPage } from './ToolsPage';

const meta = { title: 'Страницы/Инструменты', component: ToolsPage, tags: ['!autodocs'] } satisfies Meta<typeof ToolsPage>;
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
  resumeLogin = false,
  route = '/tools',
  foundFFmpeg = true
}: {
  loggedIn: boolean;
  balances: (ProviderBalance | null)[];
  resumeLogin?: boolean;
  route?: string;
  foundFFmpeg?: boolean;
}): StoryOptions {
  return {
    shell: 'page',
    route,
    app: { state: { packaged: true, problems: [], localDir: '/test/Профиль приложения', current: null, history: [], platform: 'linux' } },
    createApi: () => {
      let authenticated = loggedIn;
      let active = resumeLogin;
      calls.balance.length = 0;
      calls.external.length = 0;
      calls.login.length = 0;
      calls.cancel.length = 0;
      return {
        components: createComponentsModel({ foundFFmpeg }).api,
        shell: {
          openExternal: async (url: string) => {
            calls.external.push(url);
          }
        },
        environment: {
          check: async () => [environmentProviderCheck(), environmentExternalCheck('git')],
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

/** Активные подключения не делят состояние авторизации и остаток кредитов. */
export const RegionalLogins: Story = {
  name: 'Kling · вход в China Mainland при работающем Global',
  tags: ['ci'],
  parameters: {
    songframe: {
      shell: 'page',
      route: '/tools',
      createApi: () => {
        const authenticated = new Set(['kling']);
        return {
          components: createComponentsModel().api,
          environment: {
            check: async () => ['kling', 'kling-cn'].map((id) => environmentProviderCheck({ id, label: MEDIA_PROVIDERS[id].title, loginProvider: id })),
            activeLogins: async () => ({}),
            providerAuth: async (id) => ({ status: authenticated.has(id) ? 'authenticated' : 'unauthenticated' }),
            providerBalance: async (id) => (authenticated.has(id) ? { ...STORY_BALANCE, credits: id === 'kling' ? STORY_BALANCE.credits : 42 } : null),
            loginProvider: async (id) => {
              authenticated.add(id);
              return { ok: true, message: environmentTexts.authenticated };
            }
          }
        };
      }
    } satisfies StoryOptions
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const global = within((await canvas.findByText('Kling Global')).closest('li')!);
    const mainland = within((await canvas.findByText('Kling China Mainland')).closest('li')!);
    await expect(await global.findByText(STORY_BALANCE_TEXT)).toBeVisible();
    await expect(await mainland.findByText(environmentTexts.unauthenticated)).toBeVisible();
    const login = mainland.getByRole('button', { name: environmentTexts.login });
    login.focus();
    await userEvent.keyboard('{Enter}');
    await expect(await mainland.findByText(/Остаток: 42 /)).toBeVisible();
    await expect(global.getByText(STORY_BALANCE_TEXT)).toBeVisible();
    for (const row of [global, mainland]) await expect(row.getByRole('button', { name: environmentTexts.changeAccount })).toBeEnabled();
    const pending = deferred<ProviderBalance>();
    const balance = spyOn(window.api.environment, 'providerBalance').mockReturnValueOnce(pending.promise);
    await userEvent.click(mainland.getByRole('button', { name: environmentTexts.changeAccount }));
    await waitFor(() => expect(balance).toHaveBeenCalledWith('kling-cn'));
    await expect(mainland.queryByText(/Остаток:/)).not.toBeInTheDocument();
    await expect(global.getByText(STORY_BALANCE_TEXT)).toBeVisible();
    pending.resolve({ ...STORY_BALANCE, credits: 75 });
    await expect(await mainland.findByText(/Остаток: 75 /)).toBeVisible();
  }
};

export const BalanceAfterOpen: Story = {
  name: 'Вход выполнен · остаток появляется после открытия',
  tags: ['ci'],
  parameters: { songframe: environmentPageOptions({ loggedIn: true, balances: [STORY_BALANCE] }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText(environmentTexts.authenticated)).toBeVisible();
    await expect(await canvas.findByText(STORY_BALANCE_TEXT)).toBeVisible();
    await expect(calls).toEqual({ balance: [ENVIRONMENT_STORY_PROVIDER], login: [], cancel: [], external: [] });
    await userEvent.click(canvas.getByRole('button', { name: environmentTexts.checkLogin }));
    await waitFor(() => expect(calls.balance).toEqual([ENVIRONMENT_STORY_PROVIDER, ENVIRONMENT_STORY_PROVIDER]));
    await expect(await canvas.findByText(STORY_BALANCE_TEXT)).toBeVisible();
    await expect(calls.login).toEqual([]);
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
    await expect(canvas.queryByRole('alert')).not.toBeInTheDocument();
    await expect(await canvas.findByRole('region', { name: componentTexts.names.ffmpeg })).toBeVisible();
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

export const InstallFromOverview: Story = {
  name: 'Обзор → установка FFmpeg → готовность на обзоре',
  tags: ['ci'],
  parameters: { songframe: environmentPageOptions({ loggedIn: true, balances: [STORY_BALANCE], foundFFmpeg: false }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const ffmpeg = () => canvas.findByRole('region', { name: componentTexts.names.ffmpeg });
    const summary = within(await ffmpeg());
    await userEvent.click(await summary.findByRole('button', { name: toolsTexts.install }));
    await waitFor(() => expect(canvas.getByRole('tab', { name: componentTexts.title })).toHaveAttribute('aria-selected', 'true'));
    const card = await ffmpeg();
    await waitFor(() => expect(card).toHaveFocus());
    await userEvent.click(within(card).getByRole('button', { name: componentTexts.install }));
    await expect(await within(card).findByText(componentTexts.statuses.ready)).toBeVisible();
    await userEvent.click(canvas.getByRole('tab', { name: toolsTexts.overview }));
    await expect(await within(await ffmpeg()).findByText(toolsTexts.ready)).toBeVisible();
    await expect(within(await ffmpeg()).getByRole('button', { name: toolsTexts.manage })).toBeEnabled();
    await expect(await canvas.findByText(STORY_BALANCE_TEXT)).toBeVisible();
    await expect(calls.balance).toEqual([ENVIRONMENT_STORY_PROVIDER]);
  }
};

export const Diagnostics: Story = {
  name: 'Якорь провайдера → диагностика с клавиатуры → обзор',
  tags: ['ci'],
  parameters: { songframe: environmentPageOptions({ loggedIn: true, balances: [STORY_BALANCE], route: `/tools?anchor=${ENVIRONMENT_STORY_PROVIDER}` }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await waitFor(() => expect(canvas.getByRole('listitem')).toHaveAttribute('data-anchor-highlight'));
    await expect(await canvas.findByText(STORY_BALANCE_TEXT)).toBeVisible();
    canvas.getByRole('tab', { name: toolsTexts.overview }).focus();
    await userEvent.keyboard('{ArrowRight}{ArrowRight}{Enter}');
    await waitFor(() => expect(canvas.getByRole('tab', { name: toolsTexts.diagnostics })).toHaveAttribute('aria-selected', 'true'));
    await expect(canvas.getByText(environmentTexts.resourcesEmbedded)).toBeVisible();
    await expect(canvas.getByText(environmentTexts.resourcesAvailable)).toBeVisible();
    await expect(canvas.getByText(environmentTexts.gitLabel)).toBeVisible();
    await expect(canvas.queryByRole('button', { name: environmentTexts.changeAccount })).not.toBeInTheDocument();
    await expect(calls.balance).toEqual([ENVIRONMENT_STORY_PROVIDER]);
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.check }));
    await waitFor(() => expect(calls.balance).toHaveLength(2));
    await userEvent.click(canvas.getByRole('tab', { name: toolsTexts.overview }));
    await expect(await canvas.findByText(STORY_BALANCE_TEXT)).toBeVisible();
    await expect(canvas.queryByText(environmentTexts.resourcesEmbedded)).not.toBeInTheDocument();
  }
};

export const OperationReturn: Story = {
  name: 'Переход из разметки → обзор → недостающая модель → возврат',
  tags: ['ci'],
  parameters: {
    songframe: environmentPageOptions({
      loggedIn: false,
      balances: [],
      route: '/tools/components?operation=known-text-ctc&returnTo=/project/timing'
    })
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const installAll = await canvas.findByRole('button', { name: componentTexts.installMissing });
    await waitFor(() => expect(installAll).toBeEnabled());
    await expect(canvas.queryByRole('region', { name: componentTexts.names.ffmpeg })).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('tab', { name: toolsTexts.overview }));
    await waitFor(() => expect(canvas.getByRole('tab', { name: toolsTexts.overview })).toHaveAttribute('aria-selected', 'true'));
    await userEvent.click(canvas.getByRole('tab', { name: componentTexts.title }));
    await expect(await canvas.findByRole('button', { name: componentTexts.installMissing })).toBeVisible();
    await userEvent.click(canvas.getByRole('tab', { name: toolsTexts.overview }));
    const models = within(await canvas.findByRole('region', { name: toolsTexts.models }));
    await userEvent.click(await models.findByRole('button', { name: toolsTexts.install }));
    await waitFor(() => expect(canvas.getByRole('region', { name: componentTexts.names['ort-cpu'] })).toHaveFocus());
    await expect(canvas.getByRole('region', { name: componentTexts.names.ffmpeg })).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: componentTexts.return }));
    await waitFor(() => expect(canvas.getByTestId('story-route')).toHaveTextContent(/^\/project\/timing$/));
  }
};
