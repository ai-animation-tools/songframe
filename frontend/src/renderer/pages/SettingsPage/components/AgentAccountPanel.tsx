import { settingsTexts } from '@shared/texts/settings';
import { technicalTexts } from '@shared/texts/technical';
/** Показываем только подтверждённые CLI поля; неизвестные значения не подменяем предположениями о подписке. */
import type { ReactElement } from 'react';
import { Accordion, AccordionDetails, AccordionSummary, Alert, Box, Divider, LinearProgress, Stack, Typography, type Theme } from '@mui/material';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import type { AgentAccountResult, AgentCheckResult } from '@shared/agents';
import { AGENT_PROVIDERS, type AgentProvider } from '@shared/agent-providers';
import { formatDateTime } from '../../../format';
import { AgentDiagnostics } from './AgentDiagnostics';
import { ExternalLink } from '../../../components/ExternalLink';

const unknown = settingsTexts.unknownAccount;
const percent = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 2 });
// Подробности аккаунта и окон лимитов используют одну сетку.
const fieldRowSx = { display: 'grid', gridTemplateColumns: { xs: '1fr', sm: 'minmax(140px, 0.65fr) minmax(0, 1fr)' }, columnGap: 2 };
const fieldListSx = { m: 0, display: 'grid', gap: 1 };

interface AccountField {
  label: string;
  value: string | null;
}

// warning.main на светлом фоне слишком бледен для текста, поэтому там берётся тёмный оттенок.
const toneColor = { warning: (theme: Theme) => theme.palette.warning[theme.palette.mode === 'light' ? 'dark' : 'main'], error: 'error.main' };

/** Порог считается от использованной доли: от 75% лимит заканчивается, от 90% почти исчерпан. */
function remaining(usedPercent: number): { value: string; tone?: 'warning' | 'error' } {
  const value = technicalTexts.percent(percent.format(100 - usedPercent));
  if (usedPercent >= 100) return { value: settingsTexts.limitExhausted(value), tone: 'error' };
  if (usedPercent >= 90) return { value: settingsTexts.limitAlmostExhausted(value), tone: 'error' };
  if (usedPercent >= 75) return { value: settingsTexts.limitRunningOut(value), tone: 'warning' };
  return { value };
}

function date(value: string | number | null): string {
  if (value === null || value === '') return unknown;
  // CLI отдаёт время сброса в секундах Unix, остальное — строками ISO.
  const parsed = new Date(typeof value === 'number' ? value * 1000 : value);
  return Number.isNaN(parsed.getTime()) ? unknown : formatDateTime(parsed);
}

interface Props {
  provider: AgentProvider;
  result: AgentAccountResult | null;
  loading: boolean;
  failed: boolean;
  online: boolean;
  local: AgentCheckResult | null;
}

/** Сводка остаётся видна при закрытых подробностях, в том числе когда CLI не возвращает лимиты. */
export function AgentAccountPanel({ provider, result, local, loading, failed, online }: Props): ReactElement {
  const account = loading ? null : result;
  const diagnostic = loading ? null : (account?.diagnostic ?? local);
  const available = diagnostic?.availability === 'available';
  const fields: AccountField[] =
    account && available
      ? [
          { label: settingsTexts.email, value: account.email },
          { label: settingsTexts.organization, value: account.organization },
          { label: settingsTexts.authenticationMethod, value: account.authenticationMethod },
          { label: settingsTexts.plan, value: account.plan },
          { label: settingsTexts.subscriptionStatus, value: account.subscriptionStatus },
          { label: settingsTexts.subscriptionExpires, value: date(account.subscriptionExpiresAt) },
          { label: settingsTexts.credits, value: account.credits }
        ]
      : [];
  const limits = account?.limits ?? [];
  const groups = [
    fields,
    ...limits.map((limit) => [
      { label: settingsTexts.limit, value: limit.label },
      { label: settingsTexts.used, value: technicalTexts.percent(percent.format(limit.usedPercent)) },
      { label: settingsTexts.window, value: limit.windowMinutes === null ? unknown : settingsTexts.minutes(limit.windowMinutes) }
    ])
  ];
  return (
    <Stack spacing={1.5} sx={{ overflowWrap: 'anywhere' }}>
      <Divider />
      <Stack direction="row" gap={1.5} alignItems="center" flexWrap="wrap">
        <Typography fontWeight={600}>{settingsTexts.accountTitle}</Typography>
        <ExternalLink href={AGENT_PROVIDERS[provider].accountUrl} sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5 }}>
          {settingsTexts.accountLink(AGENT_PROVIDERS[provider].title)}
          <OpenInNewIcon fontSize="inherit" aria-hidden="true" />
        </ExternalLink>
      </Stack>
      {!online && (
        <Typography variant="body2" color="text.secondary">
          {settingsTexts.offline}
        </Typography>
      )}
      {loading && <LinearProgress aria-label={settingsTexts.checkingAgent} />}
      {failed && <Alert severity="warning">{settingsTexts.checkFailed}</Alert>}
      {diagnostic && (
        <Stack role="status" direction="row" gap={1} alignItems="center" flexWrap="wrap">
          <AgentDiagnostics result={diagnostic} />
          {account && (
            <Typography variant="caption" color="text.secondary">
              {settingsTexts.checkedAt(date(account.checkedAt))}
            </Typography>
          )}
        </Stack>
      )}
      {/* Служебный вывод CLI не показываем. Сообщение аккаунта формирует приложение. */}
      {account && (account.message || account.usageAllowed === false) && (
        <Alert severity={account.usageAllowed === false ? 'error' : 'warning'}>
          {account.message || settingsTexts.usageRestricted(AGENT_PROVIDERS[provider].title)}
        </Alert>
      )}
      {account && available && !limits.length && (
        <Typography variant="body2" color="text.secondary">
          {settingsTexts.limitsUnknown}
        </Typography>
      )}
      {limits.map((limit, index) => {
        const { value, tone } = remaining(limit.usedPercent);
        const left = 100 - limit.usedPercent;
        return (
          <Stack key={index} spacing={0.75}>
            <Stack direction="row" gap={1} justifyContent="space-between" flexWrap="wrap">
              <Typography variant="body2" fontWeight={600}>
                {limit.label}
              </Typography>
              <Typography variant="body2" sx={{ color: tone ? toneColor[tone] : 'text.primary', fontWeight: tone ? 600 : undefined }}>
                {settingsTexts.remaining(value)}
              </Typography>
            </Stack>
            <LinearProgress
              variant="determinate"
              value={left}
              aria-label={limit.label}
              aria-valuetext={settingsTexts.remaining(value)}
              color={tone ?? 'primary'}
              sx={{ height: 8, borderRadius: 1 }}
            />
            <Typography variant="caption" color="text.secondary">
              {settingsTexts.resets(date(limit.resetsAt))}
            </Typography>
          </Stack>
        );
      })}
      {diagnostic && (available || diagnostic.executablePath) && (
        <Accordion disableGutters elevation={0} sx={{ bgcolor: 'transparent', '&:before': { display: 'none' } }}>
          <AccordionSummary expandIcon={<ExpandMoreIcon />} sx={{ px: 0 }}>
            <Typography variant="body2" fontWeight={600}>
              {settingsTexts.accountDetails}
            </Typography>
          </AccordionSummary>
          <AccordionDetails sx={{ px: 0, py: 0 }}>
            <Stack spacing={1.5}>
              <Typography variant="body2">{settingsTexts.version(diagnostic.version ?? settingsTexts.versionUnknown)}</Typography>
              {diagnostic.executablePath && <Typography variant="body2">{settingsTexts.executable(diagnostic.executablePath)}</Typography>}
              {groups.map(
                (group, index) =>
                  group.length > 0 && (
                    <Box key={index} component="dl" sx={fieldListSx}>
                      {group.map(({ label, value }) => (
                        <Box key={label} sx={fieldRowSx}>
                          <Typography component="dt" variant="body2" color="text.secondary" fontWeight={600}>
                            {label}
                          </Typography>
                          <Typography component="dd" variant="body2" sx={{ m: 0 }}>
                            {value || unknown}
                          </Typography>
                        </Box>
                      ))}
                    </Box>
                  )
              )}
            </Stack>
          </AccordionDetails>
        </Accordion>
      )}
    </Stack>
  );
}
