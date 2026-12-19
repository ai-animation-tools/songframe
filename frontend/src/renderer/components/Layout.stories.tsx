import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, within, waitFor } from 'storybook/test';
import { Route, Routes } from 'react-router-dom';
import { navigationTexts } from '@shared/texts/navigation';
import { Layout } from './Layout';
import { scenarioPageOptions, ScenarioPageStory } from '../testing/scenarioPageStories';
import { NAV_PAGES } from '../navigation';
import type { StoryOptions } from '../testing/storybook';

const meta = {
  title: 'Общие/Меню приложения',
  component: Layout,
  tags: ['!autodocs', 'ci'],
  render: () => (
    <Routes>
      <Route element={<Layout />}>
        <Route path="project/scenario" element={<ScenarioPageStory />} />
        <Route path="*" element={null} />
      </Route>
    </Routes>
  )
} satisfies Meta<typeof Layout>;
export default meta;
type Story = StoryObj<typeof meta>;
const options = { ...scenarioPageOptions({ route: '/project/scenario?shot=M02' }), shell: 'block', workspaceWidth: 1320 } satisfies StoryOptions;
export const Project: Story = {
  name: 'Сценарий и переходы по группам меню',
  parameters: { songframe: options },
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement);
    const menu = within(screen.getByRole('navigation', { name: navigationTexts.menu }));
    await screen.findByRole('heading', { name: 'M02' });
    for (const group of Object.values(navigationTexts.groups)) await expect(menu.getByRole('heading', { name: group })).toBeVisible();
    for (const page of NAV_PAGES) await expect(menu.getByRole('link', { name: page.label })).toHaveAttribute('href', page.to);
    for (const name of [navigationTexts.pages.jobs, navigationTexts.pages.tools, navigationTexts.pages.scenario]) {
      const link = menu.getByRole('link', { name });
      await userEvent.click(link);
      await waitFor(() => expect(link).toHaveAttribute('aria-current', 'page'));
    }
    await screen.findByRole('heading', { name: navigationTexts.pages.scenario });
  }
};
export const WithoutProject: Story = {
  name: 'Без открытого проекта',
  parameters: { songframe: { ...options, app: {}, route: '/tools/components' } },
  play: async ({ canvasElement }) => {
    const menu = within(within(canvasElement).getByRole('navigation', { name: navigationTexts.menu }));
    await expect(menu.getByRole('link', { name: navigationTexts.pages.scenario })).toHaveAttribute('aria-disabled', 'true');
    await expect(menu.getByRole('link', { name: navigationTexts.pages.tools })).toHaveAttribute('aria-current', 'page');
    await expect(menu.getByRole('link', { name: navigationTexts.pages.jobs })).toHaveAttribute('href', '/jobs');
  }
};
