import { productionTexts } from '@shared/texts/production';
/**
 * Вопрос пакета и варианты ответа; ответ сразу выполняет приложение. На вопросе «Отправить» доработка
 * подготовленного запроса — «Изменить» (onChangeRequest): окно выбора модели и параметров, без агента.
 */
import { useState, type ReactElement, type ReactNode } from 'react';
import CheckCircleIcon from '@mui/icons-material/CheckCircle';
import EditIcon from '@mui/icons-material/Edit';
import SendIcon from '@mui/icons-material/Send';
import SaveIcon from '@mui/icons-material/Save';
import MovieIcon from '@mui/icons-material/Movie';
import ReplayIcon from '@mui/icons-material/Replay';
import AutoFixHighIcon from '@mui/icons-material/AutoFixHigh';
import { Alert, Box, Paper, TextField, Typography } from '@mui/material';
import type { KeyframeNoteScope, PackageView } from '@shared/types';
import { BUSY_REASON, VERDICT_HINTS, VERDICT_LABELS } from '../constants';
import { useApp } from '../../../state';
import { aiActionProblem } from '@shared/ai-access';
import type { AiActionKind } from '@shared/ai-access';
import { ActionButton } from '../../../components/ActionButton';
import { AgentButton } from '../../../components';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { KeyframeNoteScopeField } from './KeyframeNoteScopeField';

/** Пример относится к текущему согласованию и помогает описать конкретное изменение. */
const REVISION_EXAMPLES: Record<string, string> = productionTexts.revisionExamples;

/**
 * Решение о полученном видео (шаг «Результат»): «Принять» отдельно, а ответы «Что не так?» — равными карточками с
 * последствием под каждой. «Исправить деталь» на вопрос не отвечает: оно открывает окно правки, которое создаёт
 * новую попытку; недоступная правка остаётся видимой с причиной.
 */
export interface ResultDecisionProps {
  /** Вместо приёмки черновика — переход к отдельному заказу по выбранной работе. */
  draft?: { expireTip?: string; problem?: string; disabledReason?: string; onPrepare(): void };
  /** Способ попытки: от него зависят последствия повтора и доработки. */
  inputs: 'frames' | 'references' | 'edit' | 'sheet';
  /** Открыть окно правки готового видео; без обработчика карточки нет (у результата нечего править). */
  onEdit?(): void;
  /** Почему правка сейчас недоступна; null — доступна. */
  editReason?: string | null;
}

/** Вопрос об одной опоре: ответы касаются только её, замечание уходит в следующее создание опоры. */
function frameHints(frame: string): Record<string, string> {
  return {
    approve: productionTexts.packageDecision.approveHint({ frame }),
    revise: productionTexts.packageDecision.reviseHint({ frame })
  };
}

export function PackageDecision({
  pending,
  aiKind,
  sendingBlocked,
  finalRequest,
  note,
  setNote,
  busy,
  busyReason = BUSY_REASON,
  revisionByAgent = false,
  approveLabel,
  approveHint,
  onChangeRequest,
  verdictReasons,
  suggestedNote,
  result,
  lastFrame = false,
  onDecide
}: {
  pending: PackageView['pendingDecision'];
  aiKind: AiActionKind;
  sendingBlocked?: boolean;
  /** На вопросе о финале можно отправить заказ или отложить его, без правки запроса. */
  finalRequest?: boolean;
  note: string;
  setNote(value: string): void;
  busy: boolean;
  /** Почему busy блокирует ответы: идёт операция. */
  busyReason?: string;
  /** Доработка сразу запускает агента: кнопка с полем замечания становится кнопкой агента. */
  revisionByAgent?: boolean;
  /** Подпись и подсказка ответа «утвердить» этого вопроса, если общие не подходят (описание попытки по референсам). */
  approveLabel?: string;
  approveHint?: string;
  /** Ответ «доработать» заменяется кнопкой «Изменить»: запрос собирает приложение с выбранной моделью и параметрами. */
  onChangeRequest?(): void;
  /** Ответы, недоступные по содержанию вопроса, с причиной: например, утверждение промпта сверх предела провайдера. */
  verdictReasons?: Partial<Record<string, string>>;
  /** Замечание, которым заполняется пустое поле при открытии доработки; пользователь может его изменить. */
  suggestedNote?: string;
  /** Раскладка решения о полученном видео; без неё ответы идут одним рядом. */
  result?: ResultDecisionProps;
  /** Вопрос о последней опоре попытки: замечание к ней действует только на неё. */
  lastFrame?: boolean;
  /** Для вопроса об опоре передаётся охват замечания: только эта опора или и следующие. */
  onDecide(verdict: string, noteScope?: KeyframeNoteScope): void;
}): ReactElement {
  const { aiAccess } = useApp();
  const problem = aiActionProblem(aiAccess, aiKind);
  const options = pending?.options ?? [];
  const frame = pending?.frame;
  // Отметка охвата относится к показанному вопросу: новый вопрос об опоре снова начинает с «и для следующих».
  const questionKey = `${frame ?? ''}\0${pending?.asked_at ?? ''}`;
  const [scopeDraft, setScopeDraft] = useState<{ key: string; scope: KeyframeNoteScope }>({ key: questionKey, scope: 'following' });
  const scope = lastFrame ? 'frame' : scopeDraft.key === questionKey ? scopeDraft.scope : 'following';
  const hints: Record<string, string> = { ...VERDICT_HINTS, ...(frame ? frameHints(frame) : {}), ...(approveHint ? { approve: approveHint } : {}) };
  // Поле замечания открывается «Доработать…»: пока решение не про доработку, оно только мешает.
  const [revisingKey, setRevisingKey] = useState<string | null>(null);
  // «Доработать с агентом» сразу записывает ответ и запускает агента, поэтому сначала спрашивает подтверждение.
  const [confirmRevise, setConfirmRevise] = useState(false);
  const revising = !onChangeRequest && (revisingKey === questionKey || !!note.trim());
  // Введённое замечание теряется при другом ответе: пока оно есть, отвечать можно только доработкой.
  // Сборка пробы стыков вопрос не закрывает и замечание не трогает.
  const noteFilled = revising && !!note.trim();
  const label = (verdict: string): string =>
    frame && verdict === 'approve'
      ? productionTexts.packageDecision.approve({ frame })
      : frame && verdict === 'revise'
        ? productionTexts.packageDecision.revise({ frame })
        : verdict === 'approve' && approveLabel
          ? approveLabel
          : result && verdict === 'revise'
            ? productionTexts.resultDecision.revise
            : (VERDICT_LABELS[verdict]?.label ?? verdict);
  /** Кнопка одного ответа на вопрос: доработка с замечанием становится кнопкой агента. */
  const button = (verdict: string): ReactNode => {
    const paid = ['send', 'retry'].includes(verdict);
    const reason = paid ? problem : (verdictReasons?.[verdict] ?? null);
    const noteBlocks = noteFilled && verdict !== 'revise' && verdict !== 'review';
    const disabledReason =
      reason ??
      (busy
        ? busyReason
        : sendingBlocked && paid
          ? productionTexts.packageDecision.submissionUnknown
          : noteBlocks
            ? productionTexts.packageDecision.noteFilled
            : verdict === 'revise' && revising && !note.trim()
              ? frame
                ? productionTexts.packageDecision.frameNoteRequired({ frame })
                : productionTexts.packageDecision.noteRequired
              : null);
    if (verdict === 'revise' && onChangeRequest)
      return (
        <ActionButton
          key={verdict}
          size="small"
          variant="outlined"
          color={VERDICT_LABELS[verdict]?.color ?? 'inherit'}
          startIcon={<EditIcon />}
          title={productionTexts.requestChangeDialog.openHint}
          disabled={busy}
          disabledReason={busy ? busyReason : null}
          onClick={onChangeRequest}
        >
          {productionTexts.requestChangeDialog.open}
        </ActionButton>
      );
    if (verdict === 'revise' && revising && revisionByAgent)
      return (
        <AgentButton
          key={verdict}
          size="small"
          disabled={!!reason || busy || !note.trim()}
          disabledReason={disabledReason}
          onClick={() => setConfirmRevise(true)}
        >
          {result ? productionTexts.resultDecision.reviseNow : productionTexts.productionWorkflowPanel.reviseNow}
        </AgentButton>
      );
    return (
      <ActionButton
        key={verdict}
        title={hints[verdict]}
        disabledReason={disabledReason}
        size="small"
        variant={!result?.draft && verdict === options[0] ? 'contained' : 'outlined'}
        color={VERDICT_LABELS[verdict]?.color ?? 'inherit'}
        disabled={
          !!reason || busy || noteBlocks || (sendingBlocked && ['send', 'retry'].includes(verdict)) || (verdict === 'revise' && revising && !note.trim())
        }
        onClick={() => {
          if (verdict !== 'revise' || revising) return onDecide(verdict, frame && verdict === 'revise' ? scope : undefined);
          setRevisingKey(questionKey);
          if (suggestedNote && !note.trim()) setNote(suggestedNote);
        }}
        startIcon={
          verdict === 'send' ? (
            <SendIcon />
          ) : verdict === 'park' ? (
            <SaveIcon />
          ) : verdict === 'review' ? (
            <MovieIcon />
          ) : verdict === 'retry' ? (
            <ReplayIcon />
          ) : verdict === 'revise' ? (
            <EditIcon />
          ) : (
            <CheckCircleIcon />
          )
        }
      >
        {label(verdict)}
      </ActionButton>
    );
  };
  const texts = productionTexts.resultDecision;
  const draftTexts = productionTexts.videoDraft;
  /** Поле замечания доработки: у решения о результате — под карточками, иначе над ответами. */
  const noteField =
    pending && options.includes('revise') && revising ? (
      <TextField
        size="small"
        fullWidth
        multiline
        autoFocus
        minRows={3}
        maxRows={8}
        label={frame ? productionTexts.packageDecision.frameNote({ frame }) : productionTexts.packageDecision.note}
        placeholder={frame ? productionTexts.packageDecision.frameExample : (REVISION_EXAMPLES[pending.stage] ?? productionTexts.packageDecision.example)}
        helperText={
          frame
            ? productionTexts.packageDecision.frameNoteHint({ frame })
            : result
              ? result.draft
                ? draftTexts.reviseHint
                : productionTexts.resultDecision.noteHint
              : productionTexts.packageDecision.noteHint
        }
        value={note}
        onChange={(e) => setNote(e.target.value)}
        sx={{ mb: 1, ...(result ? { mt: 1.5 } : {}) }}
      />
    ) : null;
  /** Карточка ответа «Что не так?»: кнопка и последствие под ней. */
  const consequence = (key: string, action: ReactNode, effect: string): ReactNode => (
    <Paper key={key} variant="outlined" sx={{ p: 1.5, display: 'flex', flexDirection: 'column', alignItems: 'flex-start', gap: 1 }}>
      {action}
      <Typography variant="caption" color="text.secondary">
        {effect}
      </Typography>
    </Paper>
  );
  const resultLayout = (decision: ResultDecisionProps): ReactNode => {
    const draft = decision.draft;
    const finalReason = draft?.disabledReason || (busy ? busyReason : noteFilled ? productionTexts.packageDecision.noteFilled : null);
    const wrong = [
      decision.onEdit
        ? consequence(
            'edit',
            <ActionButton
              size="small"
              variant="outlined"
              startIcon={<AutoFixHighIcon />}
              title={productionTexts.editVideo.openHint}
              disabled={busy || !!decision.editReason}
              disabledReason={busy ? busyReason : (decision.editReason ?? null)}
              onClick={decision.onEdit}
            >
              {texts.edit}
            </ActionButton>,
            texts.editEffect
          )
        : null,
      options.includes('retry') ? consequence('retry', button('retry'), texts.retryEffect({ inputs: decision.inputs })) : null,
      options.includes('revise')
        ? consequence(
            'revise',
            button('revise'),
            decision.inputs === 'sheet' ? texts.reviseSheetEffect : texts.reviseEffect({ references: decision.inputs === 'references' })
          )
        : null
    ].filter(Boolean);
    return (
      <>
        {draft ? (
          <Box sx={{ mb: 2 }}>
            <Typography variant="body2" sx={{ mb: 1, overflowWrap: 'anywhere' }}>
              {draft.expireTip ? draftTexts.expires(draft.expireTip) : draftTexts.unknownExpiry}
            </Typography>
            {draft.disabledReason || draft.problem ? (
              <Alert severity="warning" sx={{ mb: 1 }}>
                {draft.disabledReason ?? draftTexts.recheck(draft.problem!)}
              </Alert>
            ) : null}
            <ActionButton
              size="small"
              variant="contained"
              startIcon={<MovieIcon />}
              title={draftTexts.orderHint}
              disabled={!!finalReason}
              disabledReason={finalReason}
              onClick={draft.onPrepare}
            >
              {draftTexts.order}
            </ActionButton>
          </Box>
        ) : options.includes('accept') ? (
          <Box sx={{ mb: wrong.length ? 2 : 0 }}>{button('accept')}</Box>
        ) : null}
        {wrong.length ? (
          <>
            <Typography variant="subtitle2" gutterBottom>
              {texts.wrong}
            </Typography>
            <Box sx={{ display: 'grid', gridTemplateColumns: `repeat(${wrong.length}, minmax(0, 1fr))`, gap: 1.5 }}>{wrong}</Box>
          </>
        ) : null}
        {noteField}
      </>
    );
  };
  return (
    <>
      {pending ? (
        <Alert severity="info" sx={{ mb: 2 }} icon={false}>
          {frame ? (
            <Typography variant="overline" color="text.secondary" display="block" sx={{ lineHeight: 1.6 }}>
              {productionTexts.packageDecision.frame({ frame })}
            </Typography>
          ) : null}
          <Typography fontWeight={600} gutterBottom>
            {/* У решения о результате вопрос свой: попытки, спрошенные раньше, хранят в файле прежнюю формулировку. */}
            {result ? productionTexts.planPath.resultQuestion : pending.question}
          </Typography>
          {frame ? (
            <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 1 }}>
              {productionTexts.packageDecision.candidateHint({ frame })}
            </Typography>
          ) : (
            <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 1 }}>
              {result?.draft
                ? draftTexts.resultHint
                : result
                  ? texts.hint
                  : finalRequest
                    ? draftTexts.requestHint
                    : productionTexts.packageDecision.workflowHint}
            </Typography>
          )}
          {result ? null : noteField}
          {frame && options.includes('revise') && revising ? (
            <Box sx={{ mb: 1 }}>
              <KeyframeNoteScopeField scope={scope} last={lastFrame} onChange={(next) => setScopeDraft({ key: questionKey, scope: next })} />
            </Box>
          ) : null}
          {result ? resultLayout(result) : <Box sx={{ display: 'flex', gap: 1, flexWrap: 'wrap' }}>{options.map((verdict) => button(verdict))}</Box>}
        </Alert>
      ) : null}
      {/* Окно принадлежит кнопке «Доработать с агентом» и есть только вместе с ней. */}
      {revising && revisionByAgent ? (
        <ConfirmationDialog
          open={confirmRevise}
          title={result ? productionTexts.resultDecision.reviseConfirmTitle : productionTexts.packageDecision.reviseConfirmTitle}
          description={result ? productionTexts.resultDecision.reviseConfirmDescription : productionTexts.packageDecision.reviseConfirmDescription}
          confirmLabel={productionTexts.packageDecision.reviseConfirm}
          confirmAgent={{}}
          confirmDisabled={busy || !note.trim()}
          confirmDisabledReason={busy ? busyReason : productionTexts.productionWorkflowPanel.noteReason}
          cancelAutoFocus
          onClose={() => setConfirmRevise(false)}
          onConfirm={() => {
            setConfirmRevise(false);
            onDecide('revise');
          }}
        />
      ) : null}
    </>
  );
}
