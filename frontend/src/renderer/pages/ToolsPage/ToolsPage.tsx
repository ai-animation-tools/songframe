import { useId } from 'react';
import { Alert, Stack, Tab, Tabs, Typography } from '@mui/material';
import ArrowBackIcon from '@mui/icons-material/ArrowBack';
import { useLocation, useNavigate } from 'react-router-dom';
import { componentTexts } from '@shared/texts/component-manager';
import { navigationTexts } from '@shared/texts/navigation';
import { toolsTexts } from '@shared/texts/tools';
import { ActionButton } from '../../components/ActionButton';
import { PageActionBar } from '../../components/PageActionBar';
import { ANCHOR_PARAM } from '../../components/linkTargets';
import { withoutAnchor } from '../../hooks/useAnchorTarget';
import { EnvironmentPanel } from './EnvironmentPanel';
import { ComponentsPanel } from './ComponentsPanel';

const tabs = [
  { id: 'overview', path: '/tools', label: toolsTexts.overview },
  { id: 'components', path: '/tools/components', label: navigationTexts.pages.components },
  { id: 'diagnostics', path: '/tools/diagnostics', label: toolsTexts.diagnostics }
] as const;

/** Инструменты объединяют состояние аккаунтов, установку компонентов и диагностику.
 * Переходы по вкладкам сохраняют требования исходной операции и путь назад.
 */
export function ToolsPage() {
  const panelId = useId();
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  const current = tabs.find((tab) => tab.path === pathname) ?? tabs[0];
  const params = withoutAnchor(new URLSearchParams(search));
  const returnTo = params.get('returnTo');
  const safeReturn = returnTo?.startsWith('/project/') && !returnTo.includes('://') ? returnTo : null;

  function openComponent(id: string) {
    const target = new URLSearchParams(params);
    // Открываем полный каталог: фильтр исходной операции может скрывать нужный компонент.
    target.delete('operation');
    target.set(ANCHOR_PARAM, id);
    navigate({ pathname: '/tools/components', search: target.toString() });
  }

  return (
    <Stack spacing={2} sx={{ width: '100%', minWidth: 0 }}>
      <PageActionBar>
        <Typography variant="h5" sx={{ flex: 1 }}>
          {navigationTexts.pages.tools}
        </Typography>
        {safeReturn && (
          <ActionButton startIcon={<ArrowBackIcon />} onClick={() => navigate(safeReturn)}>
            {componentTexts.return}
          </ActionButton>
        )}
        <Tabs
          sx={{ width: '100%' }}
          aria-label={navigationTexts.pages.tools}
          value={current.path}
          onChange={(_, path: string) => navigate({ pathname: path, search: params.toString() })}
        >
          {tabs.map(({ id, path, label }) => (
            <Tab key={path} id={`${panelId}-${id}`} aria-controls={panelId} value={path} label={label} />
          ))}
        </Tabs>
      </PageActionBar>
      {safeReturn && <Alert severity="info">{componentTexts.returnHint}</Alert>}
      <Stack role="tabpanel" id={panelId} aria-labelledby={`${panelId}-${current.id}`} spacing={2}>
        <EnvironmentPanel tab={current.id} />
        {current.id !== 'diagnostics' && <ComponentsPanel openComponent={current.id === 'overview' ? openComponent : undefined} />}
      </Stack>
    </Stack>
  );
}
