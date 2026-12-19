/** Текущий маршрут показывает фактический результат перехода без настоящего приложения. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, within } from 'storybook/test';
import { useLocation } from 'react-router-dom';
import { Alert, Stack } from '@mui/material';
import type { StoryOptions } from '../testing/storybook';
import { LinkedText } from './LinkedText';
import { castTexts } from '@shared/texts/cast';
function LinkPreview({ text, disabledReason }: { text: string; disabledReason?: string | null }) {
  const location = useLocation();
  return (
    <Stack spacing={2}>
      <Alert severity="warning">
        <LinkedText text={text} disabledReason={disabledReason} />
      </Alert>
      <Alert severity="info">
        Маршрут: {location.pathname}
        {location.search}
      </Alert>
    </Stack>
  );
}
const meta: Meta<typeof LinkedText> = {
  title: 'Общие/Ссылки в сообщениях',
  component: LinkedText,
  render: (args) => <LinkPreview {...args} />,
  args: { text: 'Источник недоступен. Проверьте его на странице «Производство» или перейдите на страницу «Инструменты».' },
  parameters: { songframe: { route: '/project/scenario?shot=M01' } satisfies StoryOptions }
};
export default meta;
type Story = StoryObj<typeof meta>;
export const Navigation: Story = { name: 'Переходы по страницам' };
export const Plain: Story = { name: 'Текст без ссылок', args: { text: 'Предпросмотр устарел: источник изменился. После проверки соберите новый результат.' } };

export const DisabledNavigation: Story = {
  name: 'Несохранённые правки · ссылка объясняет запрет и сохраняет страницу',
  tags: ['ci'],
  args: { text: castTexts.sharedDescriptionHint, disabledReason: castTexts.saveFirst },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const link = canvas.getByRole('link', { name: '«Исходники»' });
    await expect(link).toHaveAttribute('aria-disabled', 'true');
    await expect(link).not.toHaveAttribute('href');
    await userEvent.click(link);
    link.focus();
    await userEvent.keyboard('{Enter}');
    await expect(link).toHaveFocus();
    await expect(await within(canvasElement.ownerDocument.body).findByRole('tooltip')).toHaveTextContent(castTexts.saveFirst);
    await expect(canvas.getByText('Маршрут: /project/scenario?shot=M01')).toBeVisible();
  }
};
