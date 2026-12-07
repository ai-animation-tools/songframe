import { productionTexts } from '@shared/texts/production';
/**
 * Предупреждения о тихих пределах входа агента: что приложение не передаст из-за предела, пока это ещё можно
 * поправить. Списки отбирает Go (вид плана), здесь только подпись.
 */
import type { ReactElement } from 'react';
import { Alert, AlertTitle } from '@mui/material';
import { mediaProviderTitle } from '@shared/media-providers';
import type { ProductionDroppedShotFrames, ProductionFrameReferences } from '@shared/production-workflow';

/** Шаг описания: кадры принятых планов из «Непрерывности» сверх предела задания описания. */
export function ShotFramesLimitAlert({ dropped }: { dropped: ProductionDroppedShotFrames }): ReactElement {
  return (
    <Alert severity="warning" data-testid="shot-frames-limit">
      <AlertTitle>{productionTexts.inputLimits.shotFramesTitle}</AlertTitle>
      {productionTexts.inputLimits.shotFrames(dropped)}
    </Alert>
  );
}

/** Карточка следующей опоры: референсы, которые не войдут во вход генератора опор агента. */
export function FrameReferencesAlert({ references, imageProvider }: { references: ProductionFrameReferences; imageProvider?: string | null }): ReactElement {
  return (
    <Alert severity="warning" data-testid="frame-references-limit" sx={{ alignSelf: 'stretch' }}>
      <AlertTitle>
        {productionTexts.inputLimits.referencesTitle({
          frame: references.frame,
          kept: references.total - references.dropped.length,
          total: references.total
        })}
      </AlertTitle>
      {productionTexts.inputLimits.references({
        names: references.dropped.map((reference) => reference.name),
        limit: references.limit,
        mandatory: references.mandatory,
        provider: mediaProviderTitle(imageProvider)
      })}
    </Alert>
  );
}
