/** Проверяем подтверждение разблокировки и начальное readOnly без настоящего агента. */
import * as React from 'react';
import { createElement, type ComponentProps, type ReactElement, type ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createTheme, TextField, ThemeProvider } from '@mui/material';
import { describe, expect, it, vi } from 'vitest';
import { projectTexts } from '@shared/texts/project';
import { ProjectAgentInstructions } from './ProjectAgentInstructions';
import { ActionButton } from '../../../components/ActionButton';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { HookHarness, hookMocks } from '../../../testing/hookHarness';
import { instructionEditor } from './instructionEditor';

// В статической разметке работает React. Только при прямом вызове редактора состояние хранит HookHarness.
vi.mock('react', async (original) => {
  const react = await original<typeof React>();
  return { ...react, useReducer: vi.fn(react.useReducer) };
});

const texts = projectTexts.agentInstructions;

describe('блокировка постоянных инструкций', () => {
  it('отмена не разблокирует поле, а подтверждение без открытого диалога ничего не меняет', () => {
    expect(instructionEditor('locked', 'confirm')).toBe('locked');
    expect(instructionEditor(instructionEditor('locked', 'request'), 'cancel')).toBe('locked');
    expect(instructionEditor(instructionEditor('locked', 'request'), 'confirm')).toBe('editing');
    expect(instructionEditor('editing', 'lock')).toBe('locked');
  });

  it('показывает точное предупреждение пользователя', () => {
    expect(projectTexts.agentInstructions.warning).toBe('Изменяйте содержимое этого поля только если точно понимаете что делаете.');
  });

  it.each(['light', 'dark'] as const)('%s: поле изначально readOnly, выбранный агент разрешает только запрос разблокировки', (mode) => {
    const render = (agentProvider: 'codex' | null): string =>
      renderToStaticMarkup(
        createElement(
          ThemeProvider,
          { theme: createTheme({ palette: { mode } }) },
          createElement(ProjectAgentInstructions, { value: '  Инструкция <&>\nСтрока 2  ', agentProvider, busy: false, onChange: vi.fn() })
        )
      ).replace(/<style[^>]*>[\s\S]*?<\/style>/g, '');
    for (const agent of ['codex', null] as const) {
      const html = render(agent);
      // MUI добавляет скрытую textarea для замера высоты. Она всегда readOnly и не доказывает блокировку ввода.
      const field = html.match(/<textarea(?![^>]*aria-hidden="true")[^>]*>[\s\S]*?<\/textarea>/)?.[0];
      expect(field).toContain('readOnly=""');
      expect(field).toContain('  Инструкция &lt;&amp;&gt;\nСтрока 2  ');
      expect(html).toContain(agent ? texts.locked : texts.chooseAgent);
      const button = html.match(/<button[^>]*>[\s\S]*?<\/button>/)?.[0];
      expect(button).toContain(texts.unlock);
      expect(button?.includes('disabled=""')).toBe(!agent);
    }
  });
});

// Вызовы принадлежат редактору. Дочерние компоненты и портал диалога при этом обходе не запускаются.
function element<P>(node: ReactNode, component: React.JSXElementConstructor<P>): ReactElement<P> | undefined {
  for (const child of React.Children.toArray(node)) {
    if (!React.isValidElement<{ children?: ReactNode }>(child)) continue;
    if (child.type === component) return child as ReactElement<P>;
    const found = element(child.props.children, component);
    if (found) return found;
  }
}

it('передаёт ввод только после подтверждения и защищает поле во время записи', () => {
  const harness = new HookHarness();
  const reducer = vi.mocked(React.useReducer).mockImplementation((reduce, initial) => {
    const [state, set] = hookMocks.useState(initial);
    return [state, (...args) => set((previous: unknown) => reduce(previous, ...args))];
  });
  const value = '  Строка 1\r\nСтрока 2  ';
  const onChange = vi.fn();
  const draw = (busy = false, agentProvider: ComponentProps<typeof ProjectAgentInstructions>['agentProvider'] = 'codex') => {
    const tree = harness.render(() => ProjectAgentInstructions({ value, agentProvider, busy, onChange }));
    const field = element(tree, TextField)!.props;
    return {
      input: field.slotProps?.input,
      request: () => element(tree, ActionButton)!.props.onClick!({} as never),
      dialog: element(tree, ConfirmationDialog)!.props,
      change: () => field.onChange!({ target: { value: '  Строка 1\nСтрока 3  ' } } as never)
    };
  };
  try {
    const locked = draw();
    expect(locked.dialog.open).toBe(false);
    locked.change();
    locked.request();
    const pending = draw();
    expect(pending.dialog).toMatchObject({ open: true, description: texts.warning, confirmDisabled: false });
    pending.change();
    pending.dialog.onClose();
    const cancelled = draw();
    expect(cancelled.dialog.open).toBe(false);
    cancelled.change();
    cancelled.request();
    for (const [blocked, reason] of [
      [draw(true), projectTexts.settings.waitSaving],
      [draw(false, null), texts.chooseAgent]
    ] as const) {
      expect(blocked.dialog.confirmDisabledReason).toBe(reason);
      expect(blocked.dialog.confirmDisabled).toBe(true);
      blocked.dialog.onConfirm();
      expect(draw().dialog.open).toBe(true);
    }
    draw().dialog.onConfirm();
    const editing = draw();
    expect(editing.dialog.open).toBe(false);
    expect(editing.input).toMatchObject({ readOnly: false });
    for (const blocked of [draw(true), draw(false, null)]) {
      expect(blocked.input).toMatchObject({ readOnly: true });
      blocked.change();
    }
    expect(onChange).not.toHaveBeenCalled();
    draw().change();
    expect(onChange).toHaveBeenCalledExactlyOnceWith('  Строка 1\r\nСтрока 3  ');
  } finally {
    reducer.mockReset();
    harness.unmount();
  }
});
