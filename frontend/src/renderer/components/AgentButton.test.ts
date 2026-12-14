/** Явный значок и настройки по умолчанию не заменяют сохранённый выбор доступных исполнителей. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { aiAccessTexts } from '@shared/texts/ai-access';
import { commonTexts } from '@shared/texts/common';
import { componentsTexts } from '@shared/texts/components';
import { storyAccess } from '../testing/commonStories';
import * as actions from './ActionButton';
import * as agents from './AgentButton';
import { buttonHint } from './buttonHint';
import type { AiAccess } from '@shared/ai-access';
import { AiButton } from './AiButton';
import { AgentJobCard } from './AgentJobCard';
import type { AgentJob } from '@shared/agents';

const context = vi.hoisted(() => ({ agentProvider: null as 'codex' | 'claude' | null, aiAccess: null as AiAccess | null }));
vi.mock('../state', () => ({ useApp: () => context }));
const render = (props: Parameters<typeof agents.AgentButton>[0] = {}): string => renderToStaticMarkup(createElement(agents.AgentButton, props, 'Создать'));
const disabled = (html: string): boolean => /<button[^>]*disabled=""/.test(html);

beforeEach(() => {
  context.agentProvider = 'codex';
  context.aiAccess = structuredClone(storyAccess);
  context.aiAccess.image.provider = 'codex';
});

describe('Общий запрет AI-действий', () => {
  it('блокирует действие без выбранного глобального агента даже при готовом ответе для Codex', () => {
    context.agentProvider = null;
    expect(disabled(render())).toBe(true);
    expect(render()).toContain(aiAccessTexts.agentRequired);
    expect(disabled(render({ aiKind: 'image' }))).toBe(false);
    expect(disabled(render({ aiKind: 'video' }))).toBe(false);
  });

  it('не считает provider по умолчанию явным выбором', () => {
    context.aiAccess!.agent.selected = false;
    context.aiAccess!.agent.message = 'Выберите агента в настройках.';
    expect(disabled(render({ provider: 'codex' }))).toBe(true);
  });

  it('блокирует выбранного агента без установленного CLI и объясняет причину', () => {
    context.aiAccess!.agent.available = false;
    context.aiAccess!.agent.message = 'Codex не найден.';
    const html = render();
    expect(disabled(html)).toBe(true);
    expect(html).toContain(context.aiAccess!.agent.message);
    expect(html).toContain('tabindex="0"');
  });

  it('блокирует генерацию до выбора провайдера изображений при доступном текстовом агенте', () => {
    context.aiAccess!.image.selected = false;
    context.aiAccess!.image.message = 'Выберите провайдера изображений.';
    expect(disabled(render({ aiKind: 'image' }))).toBe(true);
    expect(disabled(render())).toBe(false);
    const direct = renderToStaticMarkup(createElement(AiButton, { aiKind: 'image' }, 'Создать в сервисе'));
    expect(disabled(direct)).toBe(true);
    expect(direct).toContain(context.aiAccess!.image.message);
  });

  it('обе кнопки видео объясняют сначала запрет провайдера, затем собственную блокировку', () => {
    const video = context.aiAccess!.video;
    const disabledReason = 'Запись занята.';
    video.message = 'Вход не подтверждён.';
    video.available = false;
    const buttons = (disabled: boolean) => [
      render({ aiKind: 'video', disabled, disabledReason }),
      renderToStaticMarkup(createElement(AiButton, { aiKind: 'video', disabled, disabledReason }))
    ];
    for (const html of buttons(true)) {
      expect(disabled(html)).toBe(true);
      expect(html).toContain(video.message);
      expect(html).not.toContain(disabledReason);
    }
    video.available = true;
    for (const html of buttons(true)) {
      expect(disabled(html)).toBe(true);
      expect(html).toContain(disabledReason);
    }
    for (const html of buttons(false)) {
      expect(disabled(html)).toBe(false);
      expect(html).not.toContain(disabledReason);
      expect(html).not.toContain(video.message);
    }
  });

  it('разрешает действие только после явного выбора доступного исполнителя', () => {
    expect(disabled(render())).toBe(false);
    expect(disabled(render({ aiKind: 'image', provider: 'codex' }))).toBe(false);
    expect(disabled(render({ aiKind: 'video' }))).toBe(false);
    expect(disabled(render({ disabled: true }))).toBe(true);
  });

  it('явный provider задания не обходит глобальную блокировку и ожидание проверки', () => {
    context.aiAccess = null;
    expect(disabled(render({ provider: 'claude' }))).toBe(true);
    expect(render()).toContain(aiAccessTexts.checking);
    context.agentProvider = null;
    expect(disabled(render({ provider: 'codex' }))).toBe(true);
  });

  it('позволяет проверить явно выбранный профиль формы до сохранения и установки CLI', () => {
    context.agentProvider = null;
    context.aiAccess = null;
    expect(disabled(render({ setup: true, provider: 'codex' }))).toBe(false);
    expect(disabled(render({ setup: true }))).toBe(true);
    expect(disabled(render({ setup: true, provider: 'codex', disabled: true }))).toBe(true);
    context.agentProvider = 'claude';
    const missing = render({ setup: true });
    expect(disabled(missing)).toBe(true);
    expect(missing).toContain(buttonHint(null, componentsTexts.agent.chooseInSettings));
  });
});

describe('Знак агента на кнопке', () => {
  const icons = (html: string): string[] => [...html.matchAll(/data-agent-icon="([^"]+)"/g)].map((match) => match[1]);

  it('показывает ровно один знак сохранённого агента', () => {
    expect(icons(render())).toEqual(['codex']);
    context.agentProvider = 'claude';
    context.aiAccess!.agent.provider = 'claude';
    expect(icons(render())).toEqual(['claude']);
  });

  it('без выбранного агента показывает нейтральный значок вместо обоих логотипов', () => {
    context.agentProvider = null;
    const html = render();
    expect(icons(html)).toEqual([]);
    expect(html).toContain('data-testid="SmartToyOutlinedIcon"');
  });
});

it('позволяет остановить задание без агента и повторить его только при доступе к нужному исполнителю', async () => {
  context.agentProvider = null;
  context.aiAccess = null;
  const job = { id: 'job', provider: 'codex', status: 'running', task: 'Подготовить описание', startedAt: '2026-10-27T10:00:00Z' } as AgentJob;
  const onCancel = vi.fn();
  const onRetry = vi.fn();
  // Разметка проверяет доступность каждой кнопки. У доступной вызываем обработчик, переданный самой карточкой.
  const stop = vi.spyOn(actions, 'ActionButton');
  const retry = vi.spyOn(agents, 'AgentButton');
  try {
    const running = renderToStaticMarkup(createElement(AgentJobCard, { job, onCancel, onRetry }));
    expect(running).toContain(commonTexts.stop);
    expect(disabled(running)).toBe(false);
    expect(onCancel).not.toHaveBeenCalled();
    await stop.mock.lastCall![0].onClick!({} as never);
    expect(onCancel).toHaveBeenCalledExactlyOnceWith(job.id);

    const failed: AgentJob = { ...job, status: 'failed' };
    const draw = (retryKind: 'agent' | 'video') => renderToStaticMarkup(createElement(AgentJobCard, { job: failed, retryKind, onCancel, onRetry }));
    const blocked = draw('agent');
    expect(blocked).toContain(commonTexts.retry);
    expect(disabled(blocked)).toBe(true);
    context.aiAccess = structuredClone(storyAccess);
    expect(disabled(draw('agent'))).toBe(true);
    expect(disabled(draw('video'))).toBe(false);
    expect(onRetry).not.toHaveBeenCalled();
    retry.mock.lastCall![0].onClick!({} as never);
    expect(onRetry).toHaveBeenCalledExactlyOnceWith(failed);
    expect(onCancel).toHaveBeenCalledOnce();
  } finally {
    retry.mockRestore();
    stop.mockRestore();
  }
});
