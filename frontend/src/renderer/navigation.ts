/** Страницы боковой навигации: подписи и маршруты одни для меню и ссылок в текстах сообщений. */
import { navigationTexts } from '@shared/texts/navigation';

export interface NavPage {
  to: string;
  label: string;
  needsProject?: boolean;
  /** Заголовок над первой страницей группы. */
  group?: string;
}

export const NAV_PAGES: readonly NavPage[] = [
  { to: '/projects', label: navigationTexts.pages.projects, group: navigationTexts.groups.project },
  { to: '/project', label: navigationTexts.pages.project, needsProject: true },
  { to: '/project/sources', label: navigationTexts.pages.sources, needsProject: true },
  { to: '/project/timing', label: navigationTexts.pages.timing, needsProject: true, group: navigationTexts.groups.preparation },
  { to: '/project/cast', label: navigationTexts.pages.cast, needsProject: true },
  { to: '/project/schemes', label: navigationTexts.pages.schemes, needsProject: true },
  { to: '/project/scenario', label: navigationTexts.pages.scenario, needsProject: true },
  { to: '/project/production', label: navigationTexts.pages.production, needsProject: true, group: navigationTexts.groups.production },
  { to: '/project/effects', label: navigationTexts.pages.effects, needsProject: true },
  { to: '/project/montage', label: navigationTexts.pages.montage, needsProject: true },
  { to: '/project/checks', label: navigationTexts.pages.checks, needsProject: true },
  { to: '/project/animatic', label: navigationTexts.pages.animatic, needsProject: true },
  { to: '/project/spend', label: navigationTexts.pages.spend, needsProject: true, group: navigationTexts.groups.accounting },
  { to: '/jobs', label: navigationTexts.pages.jobs },
  { to: '/tools', label: navigationTexts.pages.tools, group: navigationTexts.groups.app },
  { to: '/settings', label: navigationTexts.pages.settings },
  { to: '/help', label: navigationTexts.pages.help }
];
