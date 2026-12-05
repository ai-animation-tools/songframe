/** Возврат сохраняет замечание и объясняет запуск доработки в приложении. */
import { Children, createElement, isValidElement, type ReactElement, type ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { Button } from '@mui/material';
import { describe, expect, it, vi } from 'vitest';
import type { PackageView } from '@shared/types';
import { PackageRevisionNotice } from './PackageRevisionNotice';
import { PackageNotices } from './PackageNotices';
import { PackageSceneChanged } from './PackageSceneChanged';

vi.mock('../../../state', () => ({ useApp: () => ({ agentProvider: null, aiAccess: null }) }));

const note = 'Изменить движение героя.\nСохранить одежду и направление камеры.';
const fixture = (overrides: Partial<PackageView> = {}): PackageView => ({
  dir: '/fixture/package',
  relative: 'package',
  shot: 'M44',
  stage: 'prompt_review',
  stageLabel: 'Промпт возвращён',
  waitReason: null,
  mode: null,
  retryOf: null,
  batch: null,
  timing: null,
  keyframes: [],
  description: null,
  prompt: null,
  request: null,
  pendingDecision: null,
  decision: { stage: 'prompt_review', verdict: 'revise', note },
  keyframeNotes: [],
  sceneChanged: false,
  preview: [],
  problems: [],
  ...overrides
});

const render = (pkg = fixture(), onOpenRevision?: () => void): string => renderToStaticMarkup(createElement(PackageRevisionNotice, { pkg, onOpenRevision }));

describe('Продолжение после возврата пакета', () => {
  it('показывает сохранённый текст и объясняет запуск доработки на текущем шаге', () => {
    const html = render(fixture(), vi.fn());
    expect(html).toContain('Попытка возвращена с замечанием');
    expect(html).toContain(note);
    expect(html).toContain('Если агент ещё не запускался, откройте доработку и запустите её на текущем шаге.');
    expect(html).not.toContain('Доработка не запущена');
    expect(html).toContain('white-space:pre-wrap');
    expect(html).toContain('overflow-wrap:anywhere');
  });

  it('показывает обычную навигацию и передаёт нажатие в переход к подготовке', () => {
    const onOpenRevision = vi.fn();
    const element = PackageRevisionNotice({ pkg: fixture(), onOpenRevision });
    expect(isValidElement<{ children: ReactNode }>(element)).toBe(true);
    if (!isValidElement<{ children: ReactNode }>(element)) throw new Error('Пояснение возврата должно быть видимо');
    const actionBox = Children.toArray(element.props.children).find(
      (child) => isValidElement<{ children?: unknown }>(child) && isValidElement(child.props.children) && child.props.children.type === Button
    );
    expect(isValidElement<{ children: { props: { onClick(): void; children: string } } }>(actionBox)).toBe(true);
    if (isValidElement<{ children: { props: { onClick(): void; children: string } } }>(actionBox)) {
      expect(actionBox.props.children.props.children).toBe('Открыть доработку');
      actionBox.props.children.props.onClick();
    }
    expect(onOpenRevision).toHaveBeenCalledOnce();
    const html = render(fixture(), onOpenRevision);
    expect(html).toContain('data-testid="ArrowForwardIcon"');
    expect(html).not.toContain('Claude');
    expect(html).not.toContain('Codex');
    expect(html).not.toContain('disabled=""');
  });

  it('сохраняет пояснение без необязательного перехода', () => {
    const html = render();
    expect(html).toContain('откройте доработку');
    expect(html).not.toContain('<button');
  });

  it.each([
    { decision: null },
    { decision: { stage: 'prompt_review', verdict: 'approve' } },
    { pendingDecision: { stage: 'prompt_review', question: 'Проверить новый промпт?', options: ['approve', 'revise'] } }
  ])('не смешивает старое замечание с другим решением или новым вопросом: %j', (overrides) => {
    expect(render(fixture(overrides))).toBe('');
  });

  it('возврат опоры: совет создать её заново скрыт, пока опора уже создаётся', () => {
    const frame = fixture({ stage: 'keyframes_review', decision: { stage: 'keyframes_review', verdict: 'revise', note } });
    const shown = renderToStaticMarkup(createElement(PackageRevisionNotice, { pkg: frame, onOpenRevision: vi.fn() }));
    expect(shown).toContain('Опора возвращена на доработку');
    expect(shown).toContain('Доработать описание');
    expect(renderToStaticMarkup(createElement(PackageRevisionNotice, { pkg: frame, frameRunning: true, onOpenRevision: vi.fn() }))).toBe('');
    // Возврат других материалов от задания опоры не зависит.
    expect(renderToStaticMarkup(createElement(PackageRevisionNotice, { pkg: fixture(), frameRunning: true }))).toContain(note.split('\n')[0]);
  });

  it('в карточке показывает сохранённый возврат без дублирования последнего ответа', () => {
    const html = renderToStaticMarkup(createElement(PackageNotices, { pkg: fixture(), busy: false, onKeepForScene: vi.fn(), onOpenRevision: vi.fn() }));
    expect(html).toContain(note);
    expect(html).not.toContain('последний ответ:');
    expect(html).toContain('Открыть доработку');
  });

  it('пока доработка недоступна (агент работает или ждёт ответа), кнопка перехода к ней скрыта, замечание видно', () => {
    const props = { pkg: fixture(), busy: false, onKeepForScene: vi.fn(), onOpenRevision: vi.fn() };
    expect(renderToStaticMarkup(createElement(PackageNotices, props))).toContain('Открыть доработку');
    const closed = renderToStaticMarkup(createElement(PackageNotices, { ...props, canOpenRevision: false }));
    expect(closed).not.toContain('Открыть доработку');
    expect(closed).toContain(note.split('\n')[0]);
  });

  describe('смена постановки при открытом вопросе попытки', () => {
    const asked = fixture({
      sceneChanged: true,
      decision: null,
      stage: 'keyframes_review',
      pendingDecision: { stage: 'keyframes_review', question: 'Утвердить опору K01?', options: ['approve', 'revise'], frame: 'K01' }
    });
    const base = { pkg: asked, busy: false, onKeepForScene: vi.fn(), onOpenRevision: vi.fn() };

    it('вместо недоступной доработки ведёт в новую попытку с описания', () => {
      const onNewAttempt = vi.fn();
      const html = renderToStaticMarkup(createElement(PackageNotices, { ...base, canOpenRevision: false, onNewAttempt }));
      expect(html).toContain('Новая попытка с описания');
      expect(html).not.toContain('Доработать описание');
      // Карточка передаёт переход в предупреждение как есть: нажатие кнопки вызывает именно его.
      const notices = PackageNotices({ ...base, canOpenRevision: false, onNewAttempt }) as ReactElement<{ children: ReactNode }>;
      const scene = Children.toArray(notices.props.children).find(
        (child) => isValidElement<{ onNewAttempt?(): void }>(child) && child.type === PackageSceneChanged
      );
      expect(isValidElement<{ onNewAttempt?(): void }>(scene) && scene.props.onNewAttempt).toBe(onNewAttempt);
      onNewAttempt();
      expect(onNewAttempt).toHaveBeenCalledOnce();
    });

    it('без перехода в новую попытку доработка выключена с причиной, а не нажимается вхолостую', () => {
      const html = renderToStaticMarkup(
        createElement(PackageSceneChanged, { pkg: asked, busy: false, busyReason: '', onKeep: vi.fn(), onOpenRevision: vi.fn() })
      );
      expect(html).toContain('Доработать описание');
      expect(html).toContain('disabled');
    });

    it('без вопроса остаётся доработка описания', () => {
      const html = renderToStaticMarkup(
        createElement(PackageNotices, { ...base, pkg: fixture({ sceneChanged: true, decision: null }), onNewAttempt: vi.fn() })
      );
      expect(html).toContain('Доработать описание');
      expect(html).not.toContain('Новая попытка с описания');
    });
  });
});
