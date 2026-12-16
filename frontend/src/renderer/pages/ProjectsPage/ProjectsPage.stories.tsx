/** Выбор проекта и повтор запуска проходят через настоящий AppProvider с локальным API. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { Route, Routes } from 'react-router-dom';
import { commonTexts } from '@shared/texts/common';
import { projectsTexts } from '@shared/texts/projects';
import { shellTexts } from '@shared/texts/shell';
import { navigationTexts } from '@shared/texts/navigation';
import { Layout, RequireProject } from '../../components';
import { NAV_PAGES } from '../../navigation';
import { AppProvider } from '../../state';
import { storyAccess } from '../../testing/commonStories';
import { DRAFT_NAME, DRAFT_PROJECT, draftDialogOptions } from '../../testing/dialogDraftStories';
import { historyApi } from '../../testing/projectHistoryStories';
import type { ApiOverrides, StoryOptions } from '../../testing/storybook';
import { ProjectPage } from '../ProjectPage';
import { ProjectsPage } from './ProjectsPage';

const otherProject = '/mock/project-after-repair';
const otherName = 'Клип у воды';
const openFailure = 'Путь плана должен быть строкой.';
const startupFailure = 'Неверный формат /mock/state/projects.json. Исправьте список проектов.';

/** После первого отказа модель имитирует исправление файла между попытками пользователя. */
function openingOptions(startupFails = false, initialProject: string | null = DRAFT_PROJECT): StoryOptions {
  const base = draftDialogOptions();
  const baseStatus = base.app!.status!;
  const baseState = base.app!.state!;
  const first = { path: DRAFT_PROJECT, name: DRAFT_NAME, exists: true, lastOpened: '' };
  const other = { path: otherProject, name: otherName, exists: true, lastOpened: '' };
  const status = (path: string) => ({ ...baseStatus, path, name: path === otherProject ? otherName : DRAFT_NAME });
  return {
    route: '/projects',
    createApi: () => {
      const defaults = base.createApi!() as ApiOverrides;
      let repairProfile = startupFails;
      let repairProject = true;
      let current = initialProject;
      return {
        ...defaults,
        app: {
          state: async () => {
            if (repairProfile) {
              repairProfile = false;
              throw new Error(startupFailure);
            }
            return { ...baseState, current, history: current === otherProject ? [other, first] : [first] };
          }
        },
        ai: { access: async () => storyAccess },
        agents: { list: async () => [], getSettings: async () => null },
        diagnostics: { crashNotice: async () => null, previousSession: async () => null },
        dialog: { pickFolder: async () => otherProject },
        projects: {
          ...defaults.projects,
          status: async (path) => status(path),
          open: async (path) => {
            if (path === otherProject && repairProject) {
              repairProject = false;
              throw new Error(openFailure);
            }
            current = path;
            return status(path);
          },
          settings: async (path) => ({ name: status(path).name, animaticVideo: 'animatic.mp4', generation: null })
        },
        projectHistory: historyApi({ available: false, points: [] })
      };
    }
  };
}

const meta = {
  title: 'Страницы/Проекты',
  component: ProjectsPage,
  tags: ['!autodocs', 'ci'],
  render: () => (
    <AppProvider>
      <Routes>
        <Route element={<Layout />}>
          <Route path="projects" element={<ProjectsPage />} />
          <Route
            path="project"
            element={
              <RequireProject>
                <ProjectPage />
              </RequireProject>
            }
          />
        </Route>
      </Routes>
    </AppProvider>
  )
} satisfies Meta<typeof ProjectsPage>;
export default meta;
type Story = StoryObj<typeof meta>;

export const RetryFolderOpen: Story = {
  name: 'Проекты · отказ открытия сохраняет выбор, повтор открывает другую папку',
  parameters: { songframe: openingOptions() },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const list = within(canvas.getByRole('main'));
    await expect(await list.findByText(DRAFT_NAME)).toBeVisible();
    await userEvent.click(list.getByRole('button', { name: commonTexts.openFolder }));
    await expect(await canvas.findByText(openFailure)).toBeVisible();
    await expect(canvas.getByRole('link', { name: navigationTexts.pages.projects })).toHaveAttribute('aria-current', 'page');
    await expect(list.getByText(DRAFT_NAME)).toBeVisible();
    await expect(list.getByText(projectsTexts.current)).toBeVisible();
    await expect(list.queryByText(otherName)).not.toBeInTheDocument();

    await userEvent.click(list.getByRole('button', { name: commonTexts.openFolder }));
    await expect(await list.findByRole('heading', { name: otherName })).toBeVisible();
    const menu = within(canvas.getByRole('navigation'));
    await expect(menu.getByRole('link', { name: navigationTexts.pages.project })).toHaveAttribute('aria-current', 'page');
    await expect(menu.getByRole('link', { name: navigationTexts.pages.production })).toHaveAttribute('href', '/project/production');
    const projects = menu.getByRole('link', { name: navigationTexts.pages.projects });
    projects.focus();
    await userEvent.keyboard('{Enter}');
    await waitFor(() => expect(projects).toHaveAttribute('aria-current', 'page'));
    await expect(await list.findByText(otherName)).toBeVisible();
  }
};

export const RetryStartup: Story = {
  name: 'Проекты · после ошибки чтения профиля повтор возвращает прежний выбор',
  parameters: { songframe: openingOptions(true) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText(shellTexts.startupError)).toBeVisible();
    await expect(canvas.getAllByText(startupFailure).length).toBeGreaterThan(0);
    await expect(canvas.queryByRole('main')).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: shellTexts.retry }));
    const list = within(await canvas.findByRole('main'));
    await expect(await list.findByText(DRAFT_NAME)).toBeVisible();
    await expect(list.getByText(projectsTexts.current)).toBeVisible();
  }
};

export const SidebarWithoutProject: Story = {
  name: 'Боковое меню · переходы и пункты без проекта',
  parameters: { songframe: openingOptions(false, null) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const menu = within(await canvas.findByRole('navigation'));
    const projects = menu.getByRole('link', { name: navigationTexts.pages.projects });
    const production = menu.getByRole('link', { name: navigationTexts.pages.production });
    const jobs = menu.getByRole('link', { name: navigationTexts.pages.jobs });
    await expect(menu.getAllByRole('listitem')).toHaveLength(NAV_PAGES.length);
    await expect(menu.queryByRole('separator')).toBeNull();
    await expect(projects).toHaveAttribute('aria-current', 'page');
    await expect(production).toHaveAttribute('aria-disabled', 'true');
    await expect(production).not.toHaveAttribute('href');
    await expect(production).toHaveAccessibleDescription(commonTexts.shell.selectProject);
    const hoverTarget = production.parentElement!;
    await userEvent.hover(hoverTarget);
    await expect(await within(canvasElement.ownerDocument.body).findByRole('tooltip')).toHaveTextContent(commonTexts.shell.selectProject);
    await userEvent.unhover(hoverTarget);
    projects.focus();
    await userEvent.tab();
    await expect(jobs).toHaveFocus();
    await userEvent.tab({ shift: true });
    await expect(projects).toHaveFocus();
    await expect(projects).toHaveClass('Mui-focusVisible');
  }
};
