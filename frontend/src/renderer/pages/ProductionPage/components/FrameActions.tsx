import { productionTexts } from '@shared/texts/production';
/**
 * Действия одной опоры на её карточке: создать следующую по порядку или поставить свой файл.
 * Файл сразу становится кандидатом; утверждение остаётся отдельным вопросом шага. Опору своего описания без промпта
 * создать нечем: кнопка создания недоступна с причиной, остаётся свой файл. «Взять кадр» ставит кандидатом кадр
 * принятого плана клипа тем же путём, что свой файл. У копии другой опоры действий нет.
 */
import { useRef, useState, type ReactElement } from 'react';
import EditNoteIcon from '@mui/icons-material/EditNote';
import FolderOpenIcon from '@mui/icons-material/FolderOpen';
import { Button, Stack, TextField } from '@mui/material';
import type { ProductionFrameCandidate, ProductionWorkflowView } from '@shared/production-workflow';
import type { KeyframeNoteScope, PackageKeyframe } from '@shared/types';
import { useApp } from '../../../state';
import { ActionButton } from '../../../components/ActionButton';
import { BUSY_REASON } from '../constants';
import { KeyframeNoteScopeField } from './KeyframeNoteScopeField';
import { FrameReferencesAlert } from './InputLimitAlerts';
import { ProductionFrameGenerationButton } from './ProductionFrameGenerationButton';
import { ShotFrameButton, type ShotFrameSource } from './ShotFrameDialog';

/** Необязательное указание к опоре перед её созданием. */
export interface FrameInstruction {
  note: string;
  scope: KeyframeNoteScope;
}

export function FrameActions({
  frame,
  view,
  busy: externalBusy,
  onGenerate,
  onImport,
  shotFrames
}: {
  frame: PackageKeyframe;
  view: ProductionWorkflowView;
  busy: boolean;
  onGenerate(instruction?: FrameInstruction): Promise<boolean>;
  onImport(images: ProductionFrameCandidate[]): Promise<boolean>;
  /** Принятые планы для «Взять кадр»; без них кнопки нет. */
  shotFrames?: ShotFrameSource;
}): ReactElement | null {
  const { notify, describeError } = useApp();
  const [instructionOpen, setInstructionOpen] = useState(false);
  const [note, setNote] = useState('');
  const [scope, setScope] = useState<KeyframeNoteScope>('frame');
  // Запись указания предшествует запуску: её ожидание тоже блокирует повтор и редактирование.
  const [pending, setPending] = useState(false);
  const launching = useRef(false);
  const busy = externalBusy || pending;
  // Копию другой опоры не создают и не загружают: её файл приходит при утверждении источника.
  if (frame.approved || view.framePrompts.some((prompt) => prompt.id === frame.id && prompt.copyOf)) return null;
  const replacing = view.replaceFrame === frame.id;
  const available = replacing || view.canGenerateFrames;
  const reason = busy ? BUSY_REASON : !available ? (view.reasons.frames ?? productionTexts.productionWorkflowPanel.descriptionRequired) : null;
  // Пустой промпт бывает только у своего описания; опоры вне плана опор кнопки создания не получают и без этой проверки.
  const framePrompt = view.framePrompts.find((prompt) => prompt.id === frame.id);
  const hasPrompt = !framePrompt || framePrompt.prompt.trim() !== '';
  const generateReason = busy
    ? BUSY_REASON
    : !view.canGenerateFrames
      ? view.reasons.frames
      : !hasPrompt
        ? productionTexts.frameActions.noPrompt({ id: frame.id })
        : null;
  const choose = async (): Promise<void> => {
    try {
      const files = await window.api.dialog.pickFiles({
        title: productionTexts.frameActions.title({ id: frame.id }),
        multiple: false,
        filters: [{ name: productionTexts.frameActions.images, extensions: ['png', 'jpg', 'jpeg', 'webp'] }]
      });
      if (files[0]) await onImport([{ id: frame.id, path: files[0] }]);
    } catch (reason) {
      notify(describeError(reason), 'error');
    }
  };
  return (
    <Stack spacing={0.5} sx={{ mt: 0.5, alignItems: 'flex-start' }}>
      {view.nextFrame === frame.id && !replacing && view.frameReferences?.frame === frame.id ? (
        <FrameReferencesAlert references={view.frameReferences} imageProvider={view.imageProvider} />
      ) : null}
      {view.nextFrame === frame.id && !replacing && hasPrompt && instructionOpen ? (
        <Stack spacing={1} sx={{ alignSelf: 'stretch' }}>
          <TextField
            label={productionTexts.frameActions.instruction}
            multiline
            fullWidth
            minRows={2}
            maxRows={6}
            autoFocus
            disabled={busy}
            helperText={productionTexts.frameActions.instructionHint}
            value={note}
            onChange={(event) => setNote(event.target.value)}
          />
          <KeyframeNoteScopeField scope={frame.role === 'last' ? 'frame' : scope} onChange={setScope} disabled={busy} last={frame.role === 'last'} />
        </Stack>
      ) : null}
      {view.nextFrame === frame.id && !replacing ? (
        <ProductionFrameGenerationButton
          provider={view.imageProvider}
          disabled={busy || !view.canGenerateFrames || !hasPrompt}
          disabledReason={generateReason}
          frame={frame.id}
          title={productionTexts.productionWorkflowPanel.frameHint({ nextFrame: frame.id })}
          onGenerate={async () => {
            if (launching.current || busy) return;
            launching.current = true;
            setPending(true);
            try {
              const text = note.trim();
              if (await onGenerate(text ? { note: text, scope } : undefined)) {
                setNote('');
                setInstructionOpen(false);
              }
            } catch (reason) {
              notify(describeError(reason), 'error');
            } finally {
              launching.current = false;
              setPending(false);
            }
          }}
        />
      ) : null}
      {view.nextFrame === frame.id && !replacing && hasPrompt && !instructionOpen ? (
        <Button size="small" startIcon={<EditNoteIcon />} disabled={busy} onClick={() => setInstructionOpen(true)}>
          {productionTexts.frameActions.instructionOpen}
        </Button>
      ) : null}
      <ActionButton startIcon={<FolderOpenIcon />} size="small" disabled={busy || !available} disabledReason={reason} onClick={() => void choose()}>
        {frame.imagePath ? productionTexts.frameActions.other : productionTexts.frameActions.own}
      </ActionButton>
      {shotFrames ? (
        <ShotFrameButton
          frame={frame.id}
          source={shotFrames}
          disabled={busy || !available}
          disabledReason={reason}
          onPicked={(path) => onImport([{ id: frame.id, path }])}
        />
      ) : null}
    </Stack>
  );
}
