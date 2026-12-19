import { settingsTexts } from '@shared/texts/settings';
import { commonTexts } from '@shared/texts/common';
/**
 * Блок агента страницы настроек. Вынесен отдельно, чтобы при ошибке методов агентов страница
 * показывала причину, но оставалась доступной (переход к компонентам и обновлениям).
 */
import type { ReactElement } from 'react';
import { Alert, LinearProgress, Paper, Stack, Typography } from '@mui/material';
import SaveIcon from '@mui/icons-material/Save';
import { AgentInstructions } from './AgentInstructions';
import { AgentSettingsForm } from './AgentSettingsForm';
import { AgentAccountPanel } from './AgentAccountPanel';
import { useAgentSettings } from '../useAgentSettings';
import { ActionButton, AgentButton } from '../../../components';
import { useApp } from '../../../state';
import { useAgentAccount } from '../useAgentAccount';
import { useInstalledAgents } from '../useInstalledAgents';

/** Настройки агента: форма, проверка программы и аккаунт; ошибка загрузки показывается внутри блока. */
export function AgentSettingsSection(): ReactElement {
  const form = useAgentSettings();
  const { online } = useApp();
  const accountReady = !form.loading && !form.loadError && !form.profileLoading && !form.profileError;
  const account = useAgentAccount(form.settings, accountReady);
  const { models } = account;
  const diagnostic = account.result?.diagnostic ?? account.local;
  const installed = useInstalledAgents();
  // Причины блокировки кнопок формы: сначала идущая операция, затем состояние профиля.
  const profileReason = form.profileLoading ? settingsTexts.profileLoading : form.profileError ? settingsTexts.profileFailed : null;
  const saveReason = form.saving ? commonTexts.waitForSaving : profileReason;
  const checkReason = !form.settings ? settingsTexts.selectAgent : (saveReason ?? (account.loading ? commonTexts.waitForCheck : null));
  return (
    <>
      {form.loading && <LinearProgress aria-label={settingsTexts.loadingSettings} />}
      {form.loadError && <Alert severity="error">{form.loadError}</Alert>}
      {!form.loading && !form.loadError && (
        <Paper variant="outlined" sx={{ p: 2 }}>
          <Stack spacing={2}>
            <AgentSettingsForm
              settings={form.settings}
              disabled={form.saving}
              fieldsDisabled={form.profileLoading || !!form.profileError}
              models={models.models}
              modelsLoading={models.loading}
              modelsMessage={models.message}
              installed={installed}
              onChange={form.change}
            />
            {form.profileLoading && <LinearProgress aria-label={settingsTexts.loadingProfile} />}
            {form.profileError && <Alert severity="error">{form.profileError}</Alert>}
            <Typography variant="body2" color="text.secondary">
              {settingsTexts.checkExplanation}
            </Typography>
            <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
              <ActionButton
                variant="contained"
                startIcon={<SaveIcon />}
                onClick={form.save}
                disabled={form.saving || form.profileLoading || !!form.profileError}
                disabledReason={saveReason}
              >
                {form.saving ? commonTexts.saving : settingsTexts.saveAgent}
              </ActionButton>
              <AgentButton
                setup
                provider={form.settings?.provider}
                variant="outlined"
                onClick={account.refresh}
                disabled={!!checkReason}
                disabledReason={checkReason}
              >
                {account.loading ? commonTexts.checking : online ? settingsTexts.checkAgentAndLimits : settingsTexts.checkAgent}
              </AgentButton>
            </Stack>
            {form.settings && accountReady && (
              <AgentAccountPanel
                provider={form.settings.provider}
                result={account.result}
                local={account.local}
                loading={account.loading}
                failed={account.failed}
                online={online}
              />
            )}
            {form.settings && diagnostic && <AgentInstructions provider={form.settings.provider} result={diagnostic} />}
          </Stack>
        </Paper>
      )}
    </>
  );
}
