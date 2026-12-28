/** Настоящая справка работает без проекта и API; поиск сохраняет нейтральные статьи и имена из реестра. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { AGENT_PROVIDER_IDS, AGENT_PROVIDERS } from '@shared/agent-providers';
import { helpTexts } from '@shared/texts/help';
import type { StoryOptions } from '../../testing/storybook';
import { HelpPage } from './HelpPage';
import { ANCHOR_HIGHLIGHT_ATTR } from '../../hooks/useAnchorTarget';

const meta = {
  title: 'Страницы/Справка',
  component: HelpPage,
  tags: ['!autodocs'],
  parameters: { songframe: { route: '/help', shell: 'page' } satisfies StoryOptions }
} satisfies Meta<typeof HelpPage>;
export default meta;
type Story = StoryObj<typeof meta>;

export const NeutralInstructions: Story = {
  name: 'Общие инструкции · агент и медиапровайдер',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const search = canvas.getByRole('searchbox', { name: helpTexts.search });
    await userEvent.type(search, 'предложения ИИ');
    const setup = canvasElement.querySelector<HTMLElement>('#agent-setup')!;
    await expect(setup).toBeVisible();
    const settings = within(setup).getByRole('link', { name: '«Настройках»' });
    await expect(settings).toBeVisible();
    await expect(settings).toHaveAttribute('href', '/settings');
    await expect(setup).toHaveTextContent('Установите внешнего агента, выполните вход и выберите его в «Настройках».');
    await expect(setup).toHaveTextContent('Нажмите «Сохранить настройки агента».');
    await expect(setup).toHaveTextContent('После входа в другой аккаунт нажмите «Проверить агента и лимиты».');
    await userEvent.clear(search);
    await userEvent.type(search, 'Подготовка приложения и вход');
    const environment = canvasElement.querySelector('#environment-check');
    await expect(environment).toBeVisible();
    await expect(environment).toHaveTextContent('Внешнего агента нужно установить и авторизовать отдельно, если нужны его предложения.');
    await expect(environment).toHaveTextContent('Внешний агент запускается из приложения в Linux и Windows.');
    await userEvent.clear(search);
    await userEvent.type(search, 'провайдер');
    const provider = canvasElement.querySelector('#provider');
    await expect(provider).toBeVisible();
    await expect(provider).toHaveTextContent('Провайдер изображений, которого исполняет программа-агент, доступен при любом выбранном агенте и без агента');
    // Имена допустимы в найденных синонимах, а общие объяснения не зависят от состава реестра.
    for (const id of AGENT_PROVIDER_IDS) {
      await expect(setup).not.toHaveTextContent(AGENT_PROVIDERS[id].title);
      await expect(environment).not.toHaveTextContent(AGENT_PROVIDERS[id].title);
      await expect(provider).not.toHaveTextContent(AGENT_PROVIDERS[id].title);
    }
    await userEvent.clear(search);
    await userEvent.type(search, 'стоимость генерации');
    await expect(canvasElement.querySelector('#generation-cost')).toHaveTextContent('Нажмите на миниатюру');
    await expect(canvasElement.querySelector('#generation-cost')).toHaveTextContent('Сервис может списать больше или меньше.');
    await userEvent.clear(search);
    await userEvent.type(search, 'расход плана и клипа');
    await expect(canvasElement.querySelector('#spend')).toHaveTextContent('В итог входит списание за вычетом подтверждённого возврата.');
    await userEvent.clear(search);
    await userEvent.type(search, 'автоматически по задаче');
    const generation = canvasElement.querySelector('#project-generation-settings');
    await expect(generation).toBeVisible();
    await expect(generation).toHaveTextContent('Конкретную модель для опоры приложение не заменит');
    await expect(generation).toHaveTextContent('Для видео модель остаётся предпочтением');
  }
};

export const SearchByAgentName: Story = {
  name: 'Поиск по имени агента из реестра',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const search = within(canvasElement).getByRole('searchbox', { name: helpTexts.search });
    for (const id of AGENT_PROVIDER_IDS) {
      await userEvent.clear(search);
      await userEvent.type(search, AGENT_PROVIDERS[id].title);
      for (const articleId of ['agent', 'agent-setup']) {
        const article = canvasElement.querySelector(`#${articleId}`);
        await expect(article).toBeVisible();
        await expect(article).toHaveTextContent(helpTexts.aliases.replace('{aliases}', AGENT_PROVIDERS[id].title));
      }
    }
  }
};

export const ArticleLink: Story = {
  name: 'Переход к статье по ссылке с другой страницы',
  tags: ['ci'],
  parameters: { songframe: { route: '/help?anchor=saved-looks', shell: 'page' } satisfies StoryOptions },
  play: async ({ canvasElement }) => {
    const article = canvasElement.querySelector('#saved-looks');
    await expect(article).toBeVisible();
    await expect(article).toHaveTextContent('Сохранённый образ');
    await waitFor(() => expect(article).toHaveAttribute(ANCHOR_HIGHLIGHT_ATTR));
  }
};
