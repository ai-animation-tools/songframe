/** Запуск программы и вход — независимые факты, ни один из них не гарантирует доступ к модели. */
import type { ReactElement } from 'react';
import { Chip } from '@mui/material';
import type { AgentCheckResult } from '@shared/agents';
import { settingsTexts } from '@shared/texts/settings';

export function AgentDiagnostics({ result }: { result: AgentCheckResult }): ReactElement {
  if (result.availability !== 'available') {
    const status = result.availability === 'not_found' ? settingsTexts.notFound : settingsTexts.notRunning;
    return <Chip variant="outlined" size="small" color="error" label={settingsTexts.agentStatus(status)} />;
  }
  const authorization = {
    authenticated: settingsTexts.authenticated,
    unauthenticated: settingsTexts.unauthenticated,
    unknown: settingsTexts.authorizationUnknown
  }[result.authorization];
  return (
    <>
      <Chip variant="outlined" size="small" label={settingsTexts.agentStatus(settingsTexts.available)} />
      <Chip
        variant="outlined"
        size="small"
        color={result.authorization === 'authenticated' ? 'success' : result.authorization === 'unauthenticated' ? 'error' : 'default'}
        label={authorization}
      />
    </>
  );
}
