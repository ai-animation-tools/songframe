/** Предложение границ на настоящей странице: только синтетические документы и локальный исполнитель. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, spyOn, userEvent, waitFor, within } from 'storybook/test';
import { aiAccessTexts } from '@shared/texts/ai-access';
import { commonTexts } from '@shared/texts/common';
import { scenarioTexts } from '@shared/texts/scenario';
import { SCENARIO_STORY_PROJECT } from '../../testing/scenarioWorkflowStories';
import { ScenarioPageStory, scenarioPageOptions, scenarioStateInspection } from '../../testing/scenarioPageStories';

const meta = {
  title: 'Страницы/Сценарий/Нарезка агентом',
  component: ScenarioPageStory,
  tags: ['!autodocs', 'ci'],
  parameters: { songframe: scenarioPageOptions(), controls: { disable: true } }
} satisfies Meta<typeof ScenarioPageStory>;
export default meta;
type Story = StoryObj<typeof meta>;
type Context = Parameters<NonNullable<Story['play']>>[0];
const screenOf = ({ canvasElement }: Context) => within(canvasElement.ownerDocument.body);

/** Подтверждение предупреждает о запуске агента; никакого локального инструмента за ним нет. */
async function propose(context: Context, dirty = false): Promise<void> {
  const screen = screenOf(context);
  const button = await screen.findByRole('button', { name: scenarioTexts.workflow.proposeBounds });
  await waitFor(() => expect(button).toBeEnabled());
  await userEvent.click(button);
  const confirmation = within(await screen.findByRole('dialog', { name: scenarioTexts.workflow.confirmTitle.bounds }));
  await expect(confirmation.getByText(scenarioTexts.workflow.confirmDescription.bounds)).toBeVisible();
  await userEvent.click(confirmation.getByRole('button', { name: scenarioTexts.workflow.proposeBounds }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: scenarioTexts.workflow.confirmTitle.bounds })).not.toBeInTheDocument());
  // При несохранённых правках следующее окно закрывает доступ к кнопкам страницы до выбора пользователя.
  if (dirty) return;
  // Заголовок исчезает раньше завершения MUI-перехода: ждём доступности основного окна.
  await screen.findByRole('button', { name: scenarioTexts.workflow.proposeBounds });
}

export const ReviewAndApply: Story = {
  name: 'Границы · сравнение до записи, состав и состояния сохраняются',
  play: async (context) => {
    const screen = screenOf(context);
    await screen.findByRole('button', { name: scenarioTexts.workflow.proposeBounds });
    const before = scenarioStateInspection().saved.scenes!;
    await propose(context);
    await userEvent.click(await screen.findByRole('button', { name: scenarioTexts.workflow.reviewProposal }));
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.proposal.scenarioTitle({ pass: scenarioTexts.proposal.boundaries }) }));
    await expect(dialog.getByText(/Общий стык сдвинут на полсекунды/)).toBeVisible();
    await expect(dialog.getAllByText(scenarioTexts.fields.durationSeconds).length).toBeGreaterThan(0);
    await expect(scenarioStateInspection().saved.scenes).toEqual(before);
    // Закрытие сравнения не применяет результат; предложение можно открыть повторно.
    await userEvent.click(dialog.getByRole('button', { name: scenarioTexts.proposal.close }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await userEvent.click(screen.getByRole('button', { name: scenarioTexts.workflow.reviewProposal }));
    const reopened = within(await screen.findByRole('dialog', { name: scenarioTexts.proposal.scenarioTitle({ pass: scenarioTexts.proposal.boundaries }) }));
    await userEvent.click(reopened.getByRole('button', { name: scenarioTexts.proposal.applyBounds }));
    const confirmation = within(await screen.findByRole('dialog', { name: `${scenarioTexts.proposal.applyBounds}?` }));
    await userEvent.click(confirmation.getByRole('button', { name: commonTexts.apply }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    const after = scenarioStateInspection().saved.scenes!;
    await expect(after.scenes.map(({ id }) => id)).toEqual(before.scenes.map(({ id }) => id));
    await expect(after.scenes[0].end_frame_exclusive).toBe(before.scenes[0].end_frame_exclusive + 15);
    await expect(after.scenes[1].start_frame).toBe(before.scenes[1].start_frame + 15);
    const staging = (shots: typeof after.scenes) => shots.map(({ start_frame: _start, end_frame_exclusive: _end, ...shot }) => shot);
    await expect(staging(after.scenes)).toEqual(staging(before.scenes));
    await expect(screen.getByTestId('page-model-scaffold')).toHaveTextContent('Пересчётов границ: 0.');
  }
};

export const IncompatibleComposition: Story = {
  name: 'Границы · несовместимый состав отклонён без записи',
  parameters: { songframe: scenarioPageOptions({ boundsResult: 'incompatible' }) },
  play: async (context) => {
    const screen = screenOf(context);
    await screen.findByRole('button', { name: scenarioTexts.workflow.proposeBounds });
    const before = scenarioStateInspection().saved.scenes!;
    await propose(context);
    await expect(await screen.findByText(/Сохранить состав планов не удаётся/)).toBeVisible();
    await expect(screen.queryByRole('button', { name: scenarioTexts.workflow.reviewProposal })).not.toBeInTheDocument();
    await expect(await screen.findByRole('button', { name: scenarioTexts.workflow.createScenes })).toBeEnabled();
    await expect(scenarioStateInspection().saved.scenes).toEqual(before);
    await expect(screen.getByTestId('page-model-agent')).toHaveTextContent('Применений: 0.');
  }
};

export const UnchangedBoundaries: Story = {
  name: 'Границы · подходящий сценарий остаётся без изменений',
  parameters: { songframe: scenarioPageOptions({ boundsResult: 'unchanged' }) },
  play: async (context) => {
    const screen = screenOf(context);
    await screen.findByRole('button', { name: scenarioTexts.workflow.proposeBounds });
    const before = scenarioStateInspection().saved.scenes;
    await propose(context);
    await userEvent.click(await screen.findByRole('button', { name: scenarioTexts.workflow.reviewProposal }));
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.proposal.scenarioTitle({ pass: scenarioTexts.proposal.boundaries }) }));
    await expect(dialog.getByText('Границы уже подходят к разметке; изменений нет.')).toBeVisible();
    await expect(dialog.getByText(scenarioTexts.proposal.changedShots({ ids: [] }))).toBeVisible();
    await expect(scenarioStateInspection().saved.scenes).toEqual(before);
    await userEvent.click(dialog.getByRole('button', { name: scenarioTexts.proposal.close }));
  }
};

export const DirtyInputAndRetry: Story = {
  name: 'Границы · черновик сохраняется до запуска, отказ допускает повтор',
  parameters: { songframe: scenarioPageOptions({ failStartOnce: true }) },
  play: async (context) => {
    const screen = screenOf(context);
    const start = spyOn(window.api.scenarioWorkflow, 'start');
    const action = await screen.findByRole('textbox', { name: scenarioTexts.fields.action });
    const edited = (action as HTMLTextAreaElement).value + ' Продолжение действия.';
    await userEvent.type(action, ' Продолжение действия.');
    await propose(context, true);
    const conflict = within(await screen.findByRole('dialog', { name: commonTexts.unsavedChanges }));
    await userEvent.click(conflict.getByRole('button', { name: scenarioTexts.drafts.returnToEditor }));
    await expect(await screen.findByRole('textbox', { name: scenarioTexts.fields.action })).toHaveValue(edited);
    await expect(scenarioStateInspection().saves).toHaveLength(0);
    await expect(start).not.toHaveBeenCalled();
    await propose(context, true);
    const again = within(await screen.findByRole('dialog', { name: commonTexts.unsavedChanges }));
    await expect(start).not.toHaveBeenCalled();
    await userEvent.click(again.getByRole('button', { name: scenarioTexts.drafts.saveAndContinue }));
    await expect(await screen.findByText('Не удалось запустить доработку. Повторите запуск.')).toBeVisible();
    await expect(scenarioStateInspection().saved.scenes!.scenes[0].action).toBe(edited);
    await expect(start).toHaveBeenCalledTimes(1);
    await expect(start).toHaveBeenCalledWith(expect.objectContaining({ project: SCENARIO_STORY_PROJECT, pass: 'bounds' }));
    await propose(context);
    await expect(await screen.findByRole('button', { name: scenarioTexts.workflow.reviewProposal })).toBeEnabled();
    await expect(start).toHaveBeenCalledTimes(2);
    await expect(start.mock.calls[1]).toEqual(start.mock.calls[0]);
    await expect(scenarioStateInspection().saves).toHaveLength(1);
    await expect(screen.getByTestId('page-model-agent')).toHaveTextContent('Запусков агента: 1.');
  }
};

export const ExistingStepPreserved: Story = {
  name: 'Части · прежний шаг сохраняется в документе, поле не навязывает нарезку',
  play: async (context) => {
    const screen = screenOf(context);
    await screen.findByRole('button', { name: scenarioTexts.workflow.proposeBounds });
    const before = scenarioStateInspection().saved.scenes!;
    await userEvent.click(screen.getByRole('button', { name: scenarioTexts.treatment.title({ count: 3 }) }));
    await expect(screen.queryByRole('spinbutton', { name: scenarioTexts.fields.maxShotShortSeconds })).not.toBeInTheDocument();
    await userEvent.type(screen.getAllByRole('textbox', { name: scenarioTexts.fields.title })[0], ' Уточнение.');
    await userEvent.click(screen.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(scenarioStateInspection().saves).toHaveLength(1));
    await expect(scenarioStateInspection().saved.scenes!.sequences[0].max_shot_seconds).toBe(before.sequences[0].max_shot_seconds);
    await expect(scenarioStateInspection().saved.scenes!.scenes).toEqual(before.scenes);
  }
};

export const AcceptedBoundaryWarning: Story = {
  name: 'Границы · принятые планы названы перед применением',
  parameters: { songframe: scenarioPageOptions({ accepted: ['M01', 'M02'] }) },
  play: async (context) => {
    const screen = screenOf(context);
    await propose(context);
    await userEvent.click(await screen.findByRole('button', { name: scenarioTexts.workflow.reviewProposal }));
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.proposal.scenarioTitle({ pass: scenarioTexts.proposal.boundaries }) }));
    await expect(dialog.getByText(scenarioTexts.proposal.boundsAccepted({ ids: ['M01', 'M02'] }))).toBeVisible();
    await userEvent.click(dialog.getByRole('button', { name: scenarioTexts.proposal.applyBounds }));
    const confirmation = within(await screen.findByRole('dialog', { name: `${scenarioTexts.proposal.applyBounds}?` }));
    await expect(confirmation.getByText(scenarioTexts.proposal.applyBoundsDescription)).toBeVisible();
    await userEvent.click(confirmation.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: `${scenarioTexts.proposal.applyBounds}?` })).not.toBeInTheDocument());
    await expect(scenarioStateInspection().saves).toHaveLength(0);
    await userEvent.click(await dialog.findByRole('button', { name: scenarioTexts.proposal.close }));
  }
};

export const CancelBoundaryJob: Story = {
  name: 'Границы · ожидание и отмена сохраняют сценарий',
  parameters: { songframe: scenarioPageOptions({ boundsResult: 'running' }) },
  play: async (context) => {
    const screen = screenOf(context);
    await screen.findByRole('button', { name: scenarioTexts.workflow.proposeBounds });
    const before = scenarioStateInspection().saved.scenes;
    await propose(context);
    await expect(screen.getByRole('button', { name: scenarioTexts.workflow.proposeBounds })).toBeDisabled();
    await userEvent.click(await screen.findByRole('button', { name: commonTexts.stop }));
    await waitFor(() => expect(screen.getByTestId('page-model-agent')).toHaveTextContent('Остановок: 1.'));
    await expect(scenarioStateInspection().saved.scenes).toEqual(before);
    await expect(screen.queryByRole('button', { name: scenarioTexts.workflow.reviewProposal })).not.toBeInTheDocument();
    await expect(screen.getByRole('button', { name: scenarioTexts.workflow.proposeBounds })).toBeEnabled();
  }
};

const missingAgent = scenarioPageOptions();
export const AgentRequired: Story = {
  name: 'Границы · без выбранного агента запуск закрыт с причиной',
  parameters: { songframe: { ...missingAgent, app: { ...missingAgent.app, agentProvider: null } } },
  play: async (context) => {
    const screen = screenOf(context);
    const button = await screen.findByRole('button', { name: scenarioTexts.workflow.proposeBounds });
    await expect(button).toBeDisabled();
    await expect(button).toHaveAttribute('title', expect.stringContaining(aiAccessTexts.agentRequired));
    await expect(screen.getByTestId('page-model-agent')).toHaveTextContent('Запусков агента: 0.');
    await expect(scenarioStateInspection().saves).toHaveLength(0);
  }
};
