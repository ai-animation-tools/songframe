/** Проверки решений используют рабочий диалог и видимый итог локальной модели, без файлового проекта. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { commonTexts } from '@shared/texts/common';
import { scenarioTexts } from '@shared/texts/scenario';
import { SHOT_STATE_LABELS } from '../../../components/shotState';
import { SCENARIO_DRAFT, SCENARIO_SAVE_ERROR, ScenesSaveStory, scenarioSaveShots } from '../../../testing/scenarioSaveStories';
import { ScenesSaveDialog, type ShotsSaveRequest } from '../../../components/ScenesSaveDialog';

const meta = {
  title: 'Сценарий/Сохранение/Последствия для производства',
  component: ScenesSaveStory,
  // Модальные окна и клавиатурные последовательности выполняются в собственном Canvas.
  tags: ['!autodocs'],
  parameters: { controls: { disable: true } },
  render: (args) => <ScenesSaveStory key={JSON.stringify(args)} {...args} />
} satisfies Meta<typeof ScenesSaveStory>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Та же версия сохраняет выбор при ответе родителя; новая оценка тех же планов требует нового решения. */
function ProductionVersionStory() {
  const [request, setRequest] = useState<ShotsSaveRequest | null>(() => ({
    mode: 'production',
    shots: scenarioSaveShots(),
    productionVersion: 'production-1'
  }));
  const [confirmations, setConfirmations] = useState<string[][]>([]);
  return (
    <>
      <div data-testid="version-confirmations">{JSON.stringify(confirmations)}</div>
      <ScenesSaveDialog
        request={request}
        busy={false}
        onClose={() => setRequest(null)}
        onConfirm={(keep) => {
          setConfirmations([...confirmations, keep]);
          if (confirmations.length === 1 && request) setRequest({ ...request, productionVersion: 'production-2' });
          if (confirmations.length === 2) setRequest(null);
        }}
      />
    </>
  );
}

export const ProductionVersionChoice: Story = {
  name: 'Версия производства · тот же расчёт сохраняет выбор, новый сбрасывает',
  tags: ['ci'],
  render: () => <ProductionVersionStory />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.save.productionTitle }));
    const group = () => within(dialog.getByRole('radiogroup', { name: 'M01' }));
    await userEvent.click(group().getByRole('radio', { name: scenarioTexts.check.dialog.keep }));
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.save }));
    await expect(canvas.getByTestId('version-confirmations')).toHaveTextContent('[["M01"]]');
    await expect(group().getByRole('radio', { name: scenarioTexts.check.dialog.keep })).toBeChecked();
    // Набор планов не изменился: новая версия всё равно отменяет согласие о прежних материалах.
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(group().getByRole('radio', { name: scenarioTexts.check.dialog.reshoot })).toBeChecked());
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('version-confirmations')).toHaveTextContent('[["M01"],["M01"],[]]');
  }
};

export const Production: Story = {
  name: 'Обычное сохранение · комплект устарел, пакет требует согласования',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = await screen.findByRole('dialog', { name: scenarioTexts.save.productionTitle });
    await expect(within(dialog).getByText('M01')).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('saved-scenes')).toHaveTextContent(SCENARIO_DRAFT);
    await expect(canvas.getByTestId('save-count')).toHaveTextContent(/^Успешных сохранений: 1$/);
    await expect(canvas.getByText(SHOT_STATE_LABELS.stale.label, { exact: true })).toBeInTheDocument();
    await expect(canvas.getByTestId('package-state')).toHaveTextContent('требуется новое согласование');
    await expect(canvas.getByTestId('animatic-state')).toHaveTextContent('устарел');
    await expect(canvas.getByTestId('media-history')).toHaveTextContent('assets/M01.mp4, source/M01-original.mp4. История: 3 попытки. Сохранены.');
  }
};

export const IncompatibleAcceptedVideo: Story = {
  name: 'Несовместимое видео · без приёмки, попытка отдельно',
  tags: ['ci'],
  render: () => (
    <ScenesSaveDialog
      request={{
        mode: 'production',
        productionVersion: 'compatible-window',
        shots: [
          {
            id: 'M01',
            reason: [scenarioTexts.main.impactViewpoint, scenarioTexts.main.impactBoundsChanged, scenarioTexts.main.impactPartDirection].join(', '),
            state: 'completed',
            produced: true,
            accepted: true,
            nothingToKeep: true
          },
          { id: 'M02', reason: 'Изменён источник производного плана.', state: 'completed', produced: true, accepted: true, acceptanceLost: true }
        ]
      }}
      busy={false}
      onConfirm={() => undefined}
      onClose={() => undefined}
    />
  ),
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.save.productionTitle }));
    await expect(
      dialog.getByText([scenarioTexts.main.impactViewpoint, scenarioTexts.main.impactBoundsChanged, scenarioTexts.main.impactPartDirection].join(', '))
    ).toBeVisible();
    // Текущая приёмка видна по статусу, но не обещает переноса в несовместимое будущее окно.
    await expect(dialog.getByText(scenarioTexts.save.nothingToKeep)).toBeVisible();
    await expect(dialog.queryByRole('radiogroup', { name: 'M01' })).not.toBeInTheDocument();
    const attempt = within(dialog.getByRole('radiogroup', { name: 'M02' }));
    await expect(attempt.queryByRole('radio', { name: scenarioTexts.check.dialog.keep })).not.toBeInTheDocument();
    await userEvent.click(attempt.getByRole('radio', { name: scenarioTexts.save.attemptContinue }));
    await expect(dialog.getByText(scenarioTexts.save.attemptContinueHint)).toBeVisible();
  }
};

export const ProductionKeepOne: Story = {
  name: 'Обычное сохранение · M01 оставлен принятым, M02 переснимается',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.save.productionTitle }));
    await expect(dialog.getByText(scenarioTexts.save.choiceHint)).toBeInTheDocument();
    const group = (shot: string) => within(dialog.getByRole('radiogroup', { name: shot }));
    // По умолчанию каждый принятый план переснимается; выбор меняет пояснение под ним.
    await expect(group('M01').getByRole('radio', { name: scenarioTexts.check.dialog.reshoot })).toBeChecked();
    await expect(dialog.getAllByText(scenarioTexts.check.dialog.reshootHint)).toHaveLength(3);
    await userEvent.click(group('M01').getByRole('radio', { name: scenarioTexts.check.dialog.keep }));
    await expect(dialog.getByText(scenarioTexts.save.keepHint)).toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('kept')).toHaveTextContent('Оставлены принятыми: M01.');
    await expect(canvas.getByText(SHOT_STATE_LABELS.completed.label, { exact: true })).toBeInTheDocument();
    await expect(canvas.getByTestId('package-state')).toHaveTextContent('требуется новое согласование');
  }
};

export const ProductionBulkChoice: Story = {
  name: 'Обычное сохранение · «Оставить все принятыми» и «Переснять все»',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.save.productionTitle }));
    const radio = (shot: string, name: string) => within(dialog.getByRole('radiogroup', { name: shot })).getByRole('radio', { name });
    const shots = ['M01', 'M02', 'M03'];
    // По умолчанию все планы переснимаются.
    for (const shot of shots) await expect(radio(shot, scenarioTexts.check.dialog.reshoot)).toBeChecked();
    await userEvent.click(dialog.getByRole('button', { name: scenarioTexts.save.keepAll }));
    for (const shot of shots) await expect(radio(shot, scenarioTexts.check.dialog.keep)).toBeChecked();
    await userEvent.click(dialog.getByRole('button', { name: scenarioTexts.save.reshootAll }));
    for (const shot of shots) await expect(radio(shot, scenarioTexts.check.dialog.reshoot)).toBeChecked();
    await userEvent.click(dialog.getByRole('button', { name: scenarioTexts.save.keepAll }));
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('kept')).toHaveTextContent('Оставлены принятыми: M01, M02, M03.');
  }
};

export const ProductionNothingToKeep: Story = {
  name: 'Обычное сохранение · M03 устарел до правки: выбора нет, причина показана',
  tags: ['ci'],
  args: { outdated: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.save.productionTitle }));
    // У устаревшего до правки плана нет переключателя: перенос ему ничего не даст, а сохранение его не ухудшит.
    await expect(dialog.queryByRole('radiogroup', { name: 'M03' })).not.toBeInTheDocument();
    await expect(dialog.getByText(scenarioTexts.save.nothingToKeep)).toBeVisible();
    await expect(dialog.getAllByRole('radiogroup')).toHaveLength(2);
    // Общие кнопки переключают только планы с выбором.
    await userEvent.click(dialog.getByRole('button', { name: scenarioTexts.save.keepAll }));
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('kept')).toHaveTextContent('Оставлены принятыми: M01, M02.');
  }
};

export const ProductionAcceptanceLost: Story = {
  name: 'Обычное сохранение · комплект M01 устарел до правки: выбор о попытке, не о видео',
  args: { lostAcceptance: true, stale: true },
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.save.productionTitle }));
    const group = (shot: string) => within(dialog.getByRole('radiogroup', { name: shot }));
    // Перенос сохранит только попытку M01: принятое видео не обещается.
    await expect(group('M01').getByRole('radio', { name: scenarioTexts.save.attemptRestart })).toBeChecked();
    await expect(group('M01').queryByRole('radio', { name: scenarioTexts.check.dialog.keep })).not.toBeInTheDocument();
    await expect(group('M02').getByRole('radio', { name: scenarioTexts.check.dialog.keep })).toBeInTheDocument();
    await expect(dialog.getByText(scenarioTexts.save.attemptChoiceHint)).toBeInTheDocument();
  }
};

export const KeepNothingToKeep: Story = {
  name: 'Без производства · у устаревшего до правки плана пояснение вместо обещания переноса',
  args: { mode: 'keep', outdated: true },
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.save.keepTitle }));
    await expect(dialog.getByText(scenarioTexts.save.nothingToKeep)).toBeInTheDocument();
    await expect(dialog.queryByRole('radiogroup')).not.toBeInTheDocument();
  }
};

export const ProductionBulkAttemptsOnly: Story = {
  name: 'Обычное сохранение · у всех планов только попытки: общие кнопки о попытках',
  args: { attemptOnly: true, onlyAttempts: true },
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.save.productionTitle }));
    await expect(dialog.queryByRole('button', { name: scenarioTexts.save.keepAll })).not.toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: scenarioTexts.save.attemptContinueAll }));
    await expect(within(dialog.getByRole('radiogroup', { name: 'M02' })).getByRole('radio', { name: scenarioTexts.save.attemptContinue })).toBeChecked();
    await userEvent.click(dialog.getByRole('button', { name: scenarioTexts.save.attemptRestartAll }));
    await expect(within(dialog.getByRole('radiogroup', { name: 'M02' })).getByRole('radio', { name: scenarioTexts.save.attemptRestart })).toBeChecked();
  }
};

export const ProductionAttemptOnly: Story = {
  name: 'Обычное сохранение · у M01 только попытка: подписи о попытке, у остальных о видео',
  tags: ['ci'],
  args: { attemptOnly: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.save.productionTitle }));
    await expect(dialog.getByText(scenarioTexts.save.attemptChoiceHint)).toBeInTheDocument();
    await expect(dialog.getByText(scenarioTexts.save.choiceHint)).toBeInTheDocument();
    const group = (shot: string) => within(dialog.getByRole('radiogroup', { name: shot }));
    // Принятое видео на M01 не упоминается: у плана только попытка.
    await expect(group('M01').getByRole('radio', { name: scenarioTexts.save.attemptRestart })).toBeChecked();
    await expect(group('M01').queryByRole('radio', { name: scenarioTexts.check.dialog.keep })).not.toBeInTheDocument();
    await expect(group('M02').getByRole('radio', { name: scenarioTexts.check.dialog.keep })).toBeInTheDocument();
    await expect(dialog.getAllByText(scenarioTexts.save.attemptRestartHint)).toHaveLength(1);
    await userEvent.click(group('M01').getByRole('radio', { name: scenarioTexts.save.attemptContinue }));
    await expect(dialog.getByText(scenarioTexts.save.attemptContinueHint)).toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    // Сохраняемый результат тот же, что у «оставить принятым»: план попадает в список keep.
    await expect(canvas.getByTestId('kept')).toHaveTextContent('Оставлены принятыми: M01.');
  }
};

export const Keep: Story = {
  name: 'Без производства · комплект и пакет сохраняют силу',
  args: { mode: 'keep' },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = await screen.findByRole('dialog', { name: scenarioTexts.save.keepTitle });
    await userEvent.click(within(dialog).getByRole('button', { name: scenarioTexts.toolbar.saveWithoutProduction }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('saved-scenes')).toHaveTextContent(SCENARIO_DRAFT);
    await expect(canvas.getByText(SHOT_STATE_LABELS.completed.label, { exact: true })).toBeInTheDocument();
    await expect(canvas.getByTestId('package-state')).toHaveTextContent('прежнее согласование сохраняется');
    await expect(canvas.getByTestId('old-stale')).toHaveTextContent('прежнее утверждение не восстановлено');
    await expect(canvas.getByTestId('animatic-state')).toHaveTextContent('устарел');
    await expect(canvas.getByTestId('media-history')).toHaveTextContent('История: 3 попытки. Сохранены.');
  }
};

export const AlreadyStale: Story = {
  name: 'Без производства · уже устаревшее не восстанавливается',
  args: { mode: 'keep', stale: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: scenarioTexts.toolbar.saveWithoutProduction }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByText(SHOT_STATE_LABELS.stale.label, { exact: true })).toBeInTheDocument();
    await expect(canvas.getByTestId('package-state')).toHaveTextContent('требуется новое согласование');
    await expect(canvas.getByTestId('save-count')).toHaveTextContent('1');
  }
};

export const CancelAndReopen: Story = {
  name: 'Отмена и Escape · повторное открытие сохраняет черновик',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByRole('textbox', { name: 'Черновик постановки' })).toHaveValue(SCENARIO_DRAFT);
    await expect(canvas.getByTestId('save-count')).toHaveTextContent('0');
    await expect(canvas.getByTestId('animatic-state')).toHaveTextContent('соответствует сохранённому сценарию');
    await userEvent.click(canvas.getByRole('button', { name: 'Открыть подтверждение сохранения' }));
    await screen.findByRole('dialog');
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('save-count')).toHaveTextContent('0');
    await userEvent.click(canvas.getByRole('button', { name: 'Открыть подтверждение сохранения' }));
    await expect(await screen.findByRole('dialog')).toBeInTheDocument();
  }
};

export const FailureAndRetry: Story = {
  name: 'Ошибка записи · повтор с прежним черновиком',
  args: { failFirst: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: commonTexts.save }));
    await screen.findByText(SCENARIO_SAVE_ERROR);
    await expect(dialog).toBeInTheDocument();
    await expect(canvas.getByLabelText('Черновик постановки')).toHaveValue(SCENARIO_DRAFT);
    await expect(canvas.getByTestId('save-count')).toHaveTextContent('0');
    await expect(canvas.getByTestId('saved-scenes')).not.toHaveTextContent(SCENARIO_DRAFT);
    await expect(canvas.getByTestId('media-history')).toHaveTextContent('История: 3 попытки. Сохранены.');
    await userEvent.click(within(dialog).getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('saved-scenes')).toHaveTextContent(SCENARIO_DRAFT);
    await expect(canvas.getByTestId('save-count')).toHaveTextContent('1');
    await expect(screen.queryByText(SCENARIO_SAVE_ERROR)).not.toBeInTheDocument();
  }
};

export const Busy: Story = {
  name: 'Занято · подтверждение, отмена и Escape заблокированы',
  args: { busy: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = await screen.findByRole('dialog');
    await expect(within(dialog).getByRole('button', { name: commonTexts.save })).toBeDisabled();
    await expect(within(dialog).getByRole('button', { name: commonTexts.cancel })).toBeDisabled();
    await expect(within(dialog).getByRole('button', { name: scenarioTexts.save.keepAll })).toBeDisabled();
    await expect(within(dialog).getByRole('button', { name: scenarioTexts.save.reshootAll })).toBeDisabled();
    await userEvent.keyboard('{Escape}');
    await expect(dialog).toBeInTheDocument();
    await expect(canvas.getByTestId('save-count')).toHaveTextContent('0');
  }
};

export const LongList: Story = {
  name: 'Длинный список · прокрутка причин и клавиатура',
  args: { longList: true },
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = await screen.findByRole('dialog');
    const list = within(dialog).getByRole('list');
    await expect(within(list).getAllByRole('listitem')).toHaveLength(28);
    // Прокручивается одно содержимое диалога; список внутри него собственной прокрутки не имеет.
    const region = within(dialog).getByRole('region', { name: scenarioTexts.save.affectedShotsRegion });
    await waitFor(() => expect(region.scrollHeight).toBeGreaterThan(region.clientHeight));
    await expect(list.scrollHeight).toBe(list.clientHeight);
    // Первый Tab приводит в область прокрутки: в фокусе её прокручивают клавишами браузера.
    await userEvent.tab();
    await expect(region).toHaveFocus();
    region.scrollTop = region.scrollHeight;
    await waitFor(() => expect(within(list).getByText('M28')).toBeVisible());
    await userEvent.tab();
    await expect(dialog.contains(canvasElement.ownerDocument.activeElement)).toBe(true);
    await expect(within(dialog).getByRole('button', { name: commonTexts.save })).toBeVisible();
  }
};
