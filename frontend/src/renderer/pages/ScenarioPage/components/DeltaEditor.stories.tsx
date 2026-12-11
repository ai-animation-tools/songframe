/** Выбор сущности и пустого поля остаётся локальным и не создаёт пробелов в state_changes. */
import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { Stack, Typography } from '@mui/material';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { scenarioTexts } from '@shared/texts/scenario';
import { componentsTexts } from '@shared/texts/components';
import type { StateDelta } from '@shared/types';
import { DeltaEditor } from './DeltaEditor';

function Preview({ constructorMode }: { constructorMode?: 'manual' | 'dictionary' | 'owned' }) {
  const [delta, setDelta] = useState<StateDelta>(constructorMode === 'owned' ? { hero: { constructor: 'собственная строка' } } : {});
  return (
    <Stack spacing={2}>
      <DeltaEditor
        phase="after"
        reveal={constructorMode === 'owned' ? 'hero' : null}
        delta={delta}
        baseline={constructorMode ? { hero: constructorMode === 'owned' ? { constructor: 'унаследованная строка' } : {} } : { hero: { coat: 'сухая' } }}
        entities={[
          { id: 'hero', label: 'Герой' },
          { id: 'neighbor', label: 'Сосед' }
        ]}
        propertiesOf={() =>
          constructorMode === 'manual'
            ? []
            : constructorMode
              ? [{ key: 'constructor', label: 'Конструктор' }]
              : [
                  { key: 'coat', label: 'Куртка' },
                  { key: 'helmet', label: 'Шлем' }
                ]
        }
        onChange={(entity, value) =>
          setDelta((current) => {
            const next = { ...current };
            if (Object.keys(value).length) next[entity] = value;
            else delete next[entity];
            return next;
          })
        }
      />
      <Typography data-testid="delta-value">{JSON.stringify(delta)}</Typography>
    </Stack>
  );
}
const meta = { title: 'Сценарий/Изменения состояния', component: Preview } satisfies Meta<typeof Preview>;
export default meta;
type Story = StoryObj<typeof meta>;
export const EmptyEntityAndFields: Story = {
  name: 'Добавить сущность и пустое поле без изменения документа',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const texts = componentsTexts.stateEditor;
    await userEvent.click(canvas.getByRole('combobox', { name: scenarioTexts.delta.entity }));
    await userEvent.click(await screen.findByRole('option', { name: 'Герой' }));
    await userEvent.click(canvas.getByRole('button', { name: scenarioTexts.delta.addEntity }));
    await expect(canvas.getByRole('combobox', { name: 'Куртка' })).toHaveAttribute('placeholder', 'сухая');
    await expect(canvas.queryByRole('combobox', { name: 'Шлем' })).not.toBeInTheDocument();
    await expect(canvas.getByTestId('delta-value')).toHaveTextContent('{}');
    await userEvent.click(canvas.getByRole('combobox', { name: texts.dictionaryProperty }));
    await userEvent.click(await screen.findByRole('option', { name: 'Шлем' }));
    await userEvent.click(canvas.getByRole('button', { name: texts.addDictionaryProperty }));
    await expect(canvas.getByRole('combobox', { name: 'Шлем' })).toHaveFocus();
    await expect(canvas.getByTestId('delta-value')).toHaveTextContent('{}');
    await userEvent.type(canvas.getByRole('combobox', { name: 'Шлем' }), 'красный');
    await expect(canvas.getByTestId('delta-value')).toHaveTextContent('"hero":{"helmet":"красный"}');
    await expect(canvas.getByRole('combobox', { name: 'Куртка' })).toHaveAttribute('placeholder', 'сухая');
  }
};

/** Новый ключ остаётся локальным до ввода, затем сохраняется в изменениях именно выбранной сущности. */
async function addConstructor(canvasElement: HTMLElement, dictionary: boolean): Promise<void> {
  const canvas = within(canvasElement);
  const screen = within(canvasElement.ownerDocument.body);
  const texts = componentsTexts.stateEditor;
  await userEvent.click(canvas.getByRole('combobox', { name: scenarioTexts.delta.entity }));
  await userEvent.click(await screen.findByRole('option', { name: 'Герой' }));
  await userEvent.click(canvas.getByRole('button', { name: scenarioTexts.delta.addEntity }));
  if (dictionary) {
    await userEvent.click(canvas.getByRole('combobox', { name: texts.dictionaryProperty }));
    await userEvent.click(await screen.findByRole('option', { name: 'Конструктор' }));
    await userEvent.click(canvas.getByRole('button', { name: texts.addDictionaryProperty }));
  } else {
    await userEvent.type(canvas.getByRole('textbox', { name: texts.customKey }), 'constructor');
    await userEvent.click(canvas.getByRole('button', { name: texts.addCustomProperty }));
  }
  const input = canvas.getByRole('combobox', { name: dictionary ? 'Конструктор' : 'constructor' });
  await expect(input).toHaveValue('');
  await expect(input).toHaveFocus();
  await expect(canvas.getByTestId('delta-value')).toHaveTextContent(/^\{\}$/);
  await userEvent.type(input, 'своя строка');
  await expect(canvas.getByTestId('delta-value')).toHaveTextContent('{"hero":{"constructor":"своя строка"}}');
}

export const G20ConstructorManual: Story = {
  name: 'Г20 · constructor вручную · пустые изменения и пустой источник',
  tags: ['ci'],
  args: { constructorMode: 'manual' },
  play: async ({ canvasElement }) => addConstructor(canvasElement, false)
};

export const G20ConstructorDictionary: Story = {
  name: 'Г20 · constructor из словаря · пустые изменения и пустой источник',
  tags: ['ci'],
  args: { constructorMode: 'dictionary' },
  play: async ({ canvasElement }) => addConstructor(canvasElement, true)
};

export const G20ConstructorInheritance: Story = {
  name: 'Г20 · constructor в изменениях · null и возврат строки источника',
  tags: ['ci'],
  args: { constructorMode: 'owned' },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const texts = componentsTexts.stateEditor;
    const input = () => canvas.getByRole('combobox', { name: 'Конструктор' });
    await expect(await canvas.findByRole('combobox', { name: 'Конструктор' })).toHaveValue('собственная строка');
    await expect(input()).toHaveAttribute('placeholder', 'унаследованная строка');
    await userEvent.click(canvas.getByRole('button', { name: texts.removeProperty({ label: 'Конструктор' }) }));
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('button', { name: texts.remove }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(input()).toBeDisabled();
    await expect(canvas.getByTestId('delta-value')).toHaveTextContent('{"hero":{"constructor":null}}');
    await userEvent.click(canvas.getByRole('button', { name: texts.restoreProperty({ label: 'Конструктор' }) }));
    await expect(input()).toBeEnabled();
    await expect(input()).toHaveValue('');
    await expect(input()).toHaveAttribute('placeholder', 'унаследованная строка');
    await expect(canvas.getByTestId('delta-value')).toHaveTextContent(/^\{\}$/);
  }
};
