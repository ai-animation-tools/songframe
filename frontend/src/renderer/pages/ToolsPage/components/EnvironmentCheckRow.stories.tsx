/** Строка показывает проверки и управляемый вход без открытия браузера или вызова провайдера. */
import { environmentTexts } from '@shared/texts/environment';
import { providerTexts } from '@shared/texts/providers';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { OFFLINE_MESSAGE } from '../../../network';
import { List } from '@mui/material';
import { EnvironmentCheckRow } from './EnvironmentCheckRow';
import {
  STORY_BALANCE,
  STORY_BALANCE_TEXT,
  ENVIRONMENT_STORY_LOGIN_URL,
  ENVIRONMENT_STORY_LONG_PATH,
  EnvironmentProviderStory,
  environmentCheck,
  environmentExternalCheck
} from '../../../testing/environmentStories';

const meta: Meta<typeof EnvironmentCheckRow> = {
  title: 'Инструменты/Строка проверки',
  component: EnvironmentCheckRow,
  tags: ['!autodocs'],
  args: { category: 'core', check: environmentCheck() },
  render: (args) => (
    <List disablePadding>
      <EnvironmentCheckRow {...args} />
    </List>
  )
};
export default meta;
type Story = StoryObj<typeof meta>;

export const Pending: Story = { name: 'Ожидает проверки', args: { check: environmentCheck({ ok: false, status: 'pending' }) } };
export const Running: Story = {
  name: 'Проверка выполняется',
  args: { check: environmentCheck({ ok: false, status: 'running' }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByRole('progressbar', { name: environmentTexts.checking(environmentCheck().label) })).toBeVisible();
    await expect(canvas.getByText(environmentTexts.running)).toBeVisible();
    await expect(canvas.queryByText(providerTexts.bundledClient)).not.toBeInTheDocument();
  }
};
export const Success: Story = { name: 'Доступен · время проверки' };
export const MissingCore: Story = {
  name: 'Не найден обязательный ресурс',
  args: { check: environmentCheck({ ok: false, detail: 'Клиент провайдера изображений недоступен: файл клиента отсутствует.' }) }
};
export const MissingProduction: Story = {
  name: 'Не найдена зависимость производства',
  args: { check: environmentCheck({ id: 'ffmpeg', label: 'Встроенный FFmpeg', ok: false, productionOnly: true, detail: 'FFmpeg не найден в поставке.' }) }
};
export const OptionalNeutral: Story = {
  name: 'Необязательная программа · нейтральное состояние',
  args: {
    category: 'external',
    check: environmentCheck({
      id: 'git',
      label: 'Git',
      ok: false,
      bundled: false,
      external: true,
      productionOnly: true,
      detail: 'Git не установлен.',
      hint: 'Установите Git, если хотите вести историю версий клипа.'
    })
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText('—')).toBeVisible();
    await expect(canvas.getByText('Git не установлен.')).toBeVisible();
    await expect(canvas.queryByRole('progressbar')).not.toBeInTheDocument();
  }
};
export const GitLfsMissing: Story = {
  name: 'Git LFS не установлен · нейтральное состояние',
  args: { category: 'external', check: environmentExternalCheck('git-lfs', { ok: false, detail: environmentTexts.gitLfsMissing }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText('Git LFS')).toBeVisible();
    await expect(canvas.getByText('—')).toBeVisible();
    await expect(canvas.getByText(environmentTexts.gitLfsMissing)).toBeVisible();
    await expect(canvas.getByText(environmentTexts.gitLfsHint)).toBeVisible();
  }
};
export const GitLfsAvailable: Story = {
  name: 'Git LFS доступен · версия программы',
  args: { category: 'external', check: environmentExternalCheck('git-lfs') },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText('git-lfs/3.4.1 (GitHub; linux amd64; go 1.22.2)')).toBeVisible();
    await expect(canvas.queryByText('—')).not.toBeInTheDocument();
  }
};
export const LongPath: Story = {
  name: 'Длинный путь Windows · кириллица и пробелы',
  args: {
    category: 'core',
    check: environmentCheck({
      id: 'vocal-model',
      label: 'Локальная модель выделения вокала для точной разметки русской песни',
      bundled: false,
      productionOnly: true,
      detail: ENVIRONMENT_STORY_LONG_PATH
    })
  }
};
export const CheckingAuth: Story = {
  name: 'Проверяется вход · действие недоступно',
  render: () => <EnvironmentProviderStory initialStatus="checking" />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const button = canvas.getByRole('button', { name: environmentTexts.checkingLogin });
    await expect(button).toBeDisabled();
    await userEvent.hover(button.parentElement!);
    const tooltip = await within(canvasElement.ownerDocument.body).findByRole('tooltip');
    await expect(tooltip).toHaveTextContent(environmentTexts.waitForAuth);
  }
};
export const WaitingLogin: Story = {
  name: 'Ожидание входа · ссылка и отмена',
  render: () => <EnvironmentProviderStory initialWaiting />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const link = canvas.getByRole('link', { name: environmentTexts.openLogin });
    await expect(link).toHaveAttribute('href', ENVIRONMENT_STORY_LOGIN_URL);
    await expect(link).toHaveAttribute('target', '_blank');
    await expect(link).toHaveAttribute('rel', 'noreferrer');
    await userEvent.click(canvas.getByRole('button', { name: environmentTexts.cancelLogin }));
    await expect(canvas.queryByRole('link')).not.toBeInTheDocument();
    await expect(canvas.getByRole('button', { name: environmentTexts.login })).toBeEnabled();
    await expect(canvas.getByText('Вход отменён. Демонстрационный аккаунт не подключён.')).toBeVisible();
  }
};
export const LoginAndCancel: Story = {
  name: 'Начать вход → отменить → повторить → подтвердить',
  render: () => <EnvironmentProviderStory allowCompletion />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: environmentTexts.login }));
    await expect(canvas.getByRole('link', { name: environmentTexts.openLogin })).toHaveAttribute('href', ENVIRONMENT_STORY_LOGIN_URL);
    await userEvent.click(canvas.getByRole('button', { name: environmentTexts.cancelLogin }));
    await expect(canvas.queryByRole('link')).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: environmentTexts.login }));
    await userEvent.click(canvas.getByRole('button', { name: 'Подтвердить вход в модели' }));
    await expect(canvas.getByText(environmentTexts.authenticated)).toBeVisible();
    await expect(canvas.getByRole('button', { name: environmentTexts.changeAccount })).toBeEnabled();
    await expect(canvas.queryByRole('link')).not.toBeInTheDocument();
    await expect(canvas.queryByRole('button', { name: environmentTexts.cancelLogin })).not.toBeInTheDocument();
  }
};
export const CheckRetry: Story = {
  name: 'Проверить вход → ошибка → повтор → аккаунт доступен',
  render: () => <EnvironmentProviderStory initialStatus="unknown" failCheckOnce />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: environmentTexts.checkLogin }));
    await expect(canvas.getByRole('button', { name: environmentTexts.checkingLogin })).toBeDisabled();
    await expect(await canvas.findByText('Не удалось проверить вход: демонстрационный ответ недоступен. Повторите проверку.')).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: environmentTexts.checkLogin }));
    await waitFor(() => expect(canvas.getByRole('button', { name: environmentTexts.changeAccount })).toBeEnabled());
    await expect(canvas.getByText(environmentTexts.authenticated)).toBeVisible();
  }
};
export const Offline: Story = {
  name: 'Нет сети · вход недоступен с объяснением',
  render: () => <EnvironmentProviderStory offline />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const button = canvas.getByRole('button', { name: environmentTexts.login });
    await expect(button).toBeDisabled();
    const wrapper = button.parentElement!;
    wrapper.focus();
    await expect(wrapper).toHaveFocus();
    const tooltip = await within(canvasElement.ownerDocument.body).findByRole('tooltip');
    await expect(tooltip).toHaveTextContent(OFFLINE_MESSAGE);
    await expect(canvas.queryByRole('link')).not.toBeInTheDocument();
  }
};
export const CheckPendingLoginBlocked: Story = {
  name: 'Среда ещё не проверена · вход недоступен',
  render: () => <EnvironmentProviderStory checkStatus="pending" />,
  play: async ({ canvasElement }) => {
    const button = within(canvasElement).getByRole('button', { name: environmentTexts.login });
    await expect(button).toBeDisabled();
    await expect(button).toHaveAttribute('title', environmentTexts.waitForEnvironment);
  }
};
export const ClientUnavailable: Story = {
  name: 'Клиент недоступен · вход требует исправления среды',
  render: () => <EnvironmentProviderStory checkOk={false} />,
  play: async ({ canvasElement }) => {
    const button = within(canvasElement).getByRole('button', { name: environmentTexts.login });
    await expect(button).toBeDisabled();
    await expect(button).toHaveAttribute('title', environmentTexts.fixCheckProblem);
  }
};
export const BalanceShown: Story = {
  name: 'Вход выполнен · остаток кредитов со временем запроса',
  tags: ['ci'],
  render: () => <EnvironmentProviderStory initialStatus="authenticated" balance={STORY_BALANCE} />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(environmentTexts.authenticated)).toBeVisible();
    const balance = canvas.getByText(STORY_BALANCE_TEXT);
    await expect(balance).toBeVisible();
    await expect(balance).toHaveTextContent(/1\s250 кредитов/);
    await expect(balance).toHaveTextContent('2026');
    await expect(canvas.getByRole('button', { name: environmentTexts.changeAccount })).toBeEnabled();
  }
};
export const BalanceUnavailable: Story = {
  name: 'Вход выполнен · остаток недоступен, строки нет',
  tags: ['ci'],
  render: () => <EnvironmentProviderStory initialStatus="authenticated" balance={null} />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(environmentTexts.authenticated)).toBeVisible();
    await expect(canvas.queryByText(/Остаток/)).not.toBeInTheDocument();
    await expect(canvas.queryByText(STORY_BALANCE_TEXT)).not.toBeInTheDocument();
  }
};
export const BalanceHiddenWithoutLogin: Story = {
  name: 'Вход не выполнен · остаток не показывается',
  render: () => <EnvironmentProviderStory initialStatus="unauthenticated" balance={STORY_BALANCE} />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(environmentTexts.unauthenticated)).toBeVisible();
    await expect(canvas.queryByText(/Остаток/)).not.toBeInTheDocument();
    await expect(canvas.queryByText(STORY_BALANCE_TEXT)).not.toBeInTheDocument();
  }
};
