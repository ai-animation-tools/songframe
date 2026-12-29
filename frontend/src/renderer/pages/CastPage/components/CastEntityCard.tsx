import { castTexts } from '@shared/texts/cast';
import { sourcesTexts } from '@shared/texts/sources';
import type { ReactElement } from 'react';
import { Accordion, AccordionDetails, AccordionSummary, Avatar, Box, Chip, Stack, TextField, Typography } from '@mui/material';
import FaceRetouchingNaturalOutlinedIcon from '@mui/icons-material/FaceRetouchingNaturalOutlined';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import { DestructiveButton } from '../../../components/DestructiveButton';
import type { CastEntity, CastProperty, SourceKind } from '@shared/types';
import { ImageGenerateButton } from '../../../components/ImageGenerateButton';
import { AiProblemAlert } from '../../../components/AiProblemAlert';
import { StateEditor } from '../../../components';
import { VEHICLE, WORLD, hasHeight } from '../constants';
import type { CastImageOption } from '../../../castImages';
import { CastEntityIdentityFields } from './CastEntityIdentityFields';
import { CastEntityImages } from './CastEntityImages';
import { LinkedText } from '../../../components/LinkedText';
import { NumberField } from '../../../components/NumberField';
import { SavedLookChip } from '../../../components/SavedLookChip';
import type { SavedLookState } from '@shared/saved-looks';
import { savedLooksTexts } from '@shared/texts/saved-looks';
import { ActionButton } from '../../../components/ActionButton';

interface CastEntityCardProps {
  entity: CastEntity;
  entities: CastEntity[];
  kinds: SourceKind[];
  properties: CastProperty[];
  stateResetKey?: object | null;
  onNumberValidityChange: (field: string, valid: boolean) => void;
  imagePaths: Record<string, string>;
  imageOptions: CastImageOption[];
  expanded: boolean;
  onExpandedChange: (expanded: boolean) => void;
  onUpdate: (patch: Partial<CastEntity>) => void;
  onRename: (id: string) => void;
  onRemove: () => void;
  onGenerate: () => void;
  generationDisabledReason?: string | null;
  /** Общее описание есть только при совпадении кода сущности с референсом исходников. */
  hasSharedDescription?: boolean;
  /** Статус сохранённого образа референса с тем же кодом; нет — провайдер видео образов не хранит. */
  savedLook?: SavedLookState;
  /** Переход к референсу на «Исходниках», где образ создаётся и привязывается (кнопка в раскрытой карточке). */
  onOpenSavedLook?: () => void;
  /** Несохранённые правки всей страницы запрещают уход через кнопку образа и ссылку общего описания. */
  leaveDisabledReason?: string | null;
}

/** Карточка объединяет сведения о сущности, её изображения и редактор начального состояния. */
export function CastEntityCard({
  entity,
  entities,
  kinds,
  properties,
  stateResetKey,
  onNumberValidityChange,
  imagePaths,
  imageOptions,
  expanded,
  onExpandedChange,
  onUpdate,
  onRename,
  onRemove,
  onGenerate,
  generationDisabledReason,
  hasSharedDescription = false,
  savedLook,
  onOpenSavedLook,
  leaveDisabledReason
}: CastEntityCardProps): ReactElement {
  const thumb = entity.images[0] ? window.api.shell.fileUrl(imagePaths[entity.images[0]] ?? '') : undefined;
  const stateCount = Object.keys(entity.initial_state).length;
  // Допустимая мера совпадает с validMeasure в internal/cast/validate.go: любое положительное число до 500 м включительно.
  const measureInput = {
    optional: true,
    max: 500,
    validateValue: (value: number) => (value <= 0 ? castTexts.measurementPositive : null),
    resetKey: stateResetKey
  };
  return (
    <Accordion
      expanded={expanded}
      onChange={(_e, open) => onExpandedChange(open)}
      disableGutters
      variant="outlined"
      // По этой метке «Кастинг» прокручивает к карточке при переходе с ?entity=.
      data-cast-entity={entity.id}
      // Свёрнутое содержимое не держим в DOM: скрытые поля и кнопки не попадают в обход и проверки доступности.
      slotProps={{ transition: { unmountOnExit: true } }}
      sx={{ minWidth: 0, m: '0 !important', gridColumn: expanded ? '1 / -1' : undefined }}
    >
      {/* Содержимое заголовка может сжиматься внутри колонки, не выталкивая изображение за край карточки. */}
      <AccordionSummary expandIcon={<ExpandMoreIcon />} sx={{ '& .MuiAccordionSummary-content': { minWidth: 0 } }}>
        {/* На узкой рабочей области сведения занимают три строки: длинное имя и код не вытесняют статус и стрелку за рамку карточки. */}
        <Box
          sx={{
            display: 'grid',
            gridTemplateColumns: '40px minmax(0, 1fr) auto',
            gridTemplateAreas: '"avatar name kind" "avatar id state" "avatar role state"',
            '@container workspace (min-width: 900px)': {
              gridTemplateColumns: '40px minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1fr) minmax(0, 2fr) auto',
              gridTemplateAreas: '"avatar name kind id role state"'
            },
            alignItems: 'center',
            columnGap: 1.5,
            rowGap: 0.5,
            flex: 1,
            minWidth: 0
          }}
        >
          {/* Имя сущности видно рядом, поэтому миниатюра декоративна и не дублирует его для чтения с экрана. */}
          <Avatar
            src={thumb}
            alt=""
            variant="rounded"
            sx={{ gridArea: 'avatar', width: 40, height: 40, bgcolor: 'action.hover', color: 'text.secondary', fontSize: 14 }}
          >
            {entity.kind === WORLD ? '🌍' : entity.name.slice(0, 1)}
          </Avatar>
          <Typography fontWeight={600} noWrap title={entity.name || undefined} sx={{ gridArea: 'name', minWidth: 0 }}>
            {entity.name || castTexts.unnamedEntity}
          </Typography>
          <Chip
            size="small"
            variant="outlined"
            label={kinds.find((kind) => kind.id === entity.kind)?.label ?? entity.kind}
            sx={{ gridArea: 'kind', minWidth: 0, maxWidth: 160 }}
          />
          <Typography variant="caption" color="text.secondary" noWrap title={entity.id} sx={{ gridArea: 'id', fontFamily: 'monospace', minWidth: 0 }}>
            {entity.id}
          </Typography>
          <Typography variant="caption" color="text.secondary" noWrap title={entity.role || undefined} sx={{ gridArea: 'role', minWidth: 0 }}>
            {entity.role}
          </Typography>
          <Stack direction="row" spacing={0.5} sx={{ gridArea: 'state', minWidth: 0, flexWrap: 'wrap', justifyContent: 'flex-end' }} useFlexGap>
            {/* В заголовке-кнопке статус только показывается: переход — кнопкой внутри карточки, без вложенных элементов управления. */}
            {savedLook ? <SavedLookChip state={savedLook} /> : null}
            <Chip
              size="small"
              label={stateCount ? castTexts.stateCount({ count: stateCount }) : castTexts.noState}
              color={stateCount ? 'default' : 'warning'}
              variant="outlined"
              sx={{ minWidth: 0 }}
            />
          </Stack>
        </Box>
      </AccordionSummary>
      <AccordionDetails>
        <Stack spacing={2}>
          <CastEntityIdentityFields entity={entity} entities={entities} kinds={kinds} onUpdate={onUpdate} onRename={onRename} />
          {entity.kind === VEHICLE ? (
            <Stack spacing={1.5}>
              <TextField
                label={castTexts.role}
                value={entity.role}
                onChange={(e) => onUpdate({ role: e.target.value })}
                placeholder={castTexts.rolePlaceholder}
              />
              <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', md: 'repeat(3, 1fr)' }, gap: 1.5, alignItems: 'start' }}>
                <NumberField
                  {...measureInput}
                  label={castTexts.vehicleLength}
                  value={entity.length}
                  helperText={castTexts.vehicleLengthHint}
                  onChange={(length) => onUpdate({ length })}
                  onValidityChange={(valid) => onNumberValidityChange('length', valid)}
                />
                <NumberField
                  {...measureInput}
                  label={castTexts.vehicleWidth}
                  value={entity.width}
                  helperText={castTexts.vehicleWidthHint}
                  onChange={(width) => onUpdate({ width })}
                  onValidityChange={(valid) => onNumberValidityChange('width', valid)}
                />
                <NumberField
                  {...measureInput}
                  label={castTexts.vehicleHeight}
                  value={entity.height}
                  helperText={castTexts.vehicleHeightHint}
                  onChange={(height) => onUpdate({ height })}
                  onValidityChange={(valid) => onNumberValidityChange('vehicleHeight', valid)}
                />
              </Box>
            </Stack>
          ) : hasHeight(entity.kind) ? (
            <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', md: '1fr 220px' }, gap: 1.5, alignItems: 'start' }}>
              <TextField
                label={castTexts.role}
                value={entity.role}
                onChange={(e) => onUpdate({ role: e.target.value })}
                placeholder={castTexts.rolePlaceholder}
              />
              <NumberField
                {...measureInput}
                label={castTexts.height}
                value={entity.height}
                helperText={castTexts.heightHint}
                onChange={(height) => onUpdate({ height })}
                onValidityChange={(valid) => onNumberValidityChange('height', valid)}
              />
            </Box>
          ) : (
            <TextField
              label={castTexts.role}
              value={entity.role}
              onChange={(e) => onUpdate({ role: e.target.value })}
              placeholder={castTexts.rolePlaceholder}
            />
          )}
          <TextField
            label={castTexts.appearance}
            multiline
            minRows={2}
            value={entity.appearance}
            onChange={(e) => onUpdate({ appearance: e.target.value })}
            placeholder={entity.kind === WORLD ? castTexts.worldAppearancePlaceholder : castTexts.appearancePlaceholder}
            helperText={
              hasSharedDescription ? <LinkedText text={castTexts.sharedDescriptionHint} disabledReason={leaveDisabledReason} /> : castTexts.localDescriptionHint
            }
          />
          <CastEntityImages images={entity.images} imagePaths={imagePaths} imageOptions={imageOptions} onChange={(images) => onUpdate({ images })} />
          <AiProblemAlert kinds={['image']} />
          <Box sx={{ display: 'flex', gap: 1, flexWrap: 'wrap' }}>
            <ImageGenerateButton onClick={onGenerate} disabledReason={generationDisabledReason}>
              {sourcesTexts.generateReferenceImage}
            </ImageGenerateButton>
            {savedLook && onOpenSavedLook ? (
              <ActionButton
                variant="outlined"
                startIcon={<FaceRetouchingNaturalOutlinedIcon />}
                disabled={!!leaveDisabledReason}
                disabledReason={leaveDisabledReason}
                onClick={onOpenSavedLook}
              >
                {savedLooksTexts.openFromCast}
              </ActionButton>
            ) : null}
          </Box>
          <Box>
            <Typography variant="subtitle2" gutterBottom>
              {castTexts.initialState}
            </Typography>
            <StateEditor
              resetKey={stateResetKey}
              properties={properties}
              value={entity.initial_state}
              onChange={(next) => onUpdate({ initial_state: Object.fromEntries(Object.entries(next).filter(([, v]) => v !== null)) as Record<string, string> })}
            />
          </Box>
          <Box>
            {/* Мир сцены обязателен для состояния сцены: выключенная кнопка объясняет причину. */}
            <DestructiveButton
              label={castTexts.removeEntity({ name: entity.name || entity.id })}
              description={castTexts.removeEntityDescription}
              disabled={entity.kind === WORLD}
              disabledReason={castTexts.worldCannotBeRemoved}
              onConfirm={onRemove}
              startIcon={<DeleteOutlineIcon />}
            />
          </Box>
        </Stack>
      </AccordionDetails>
    </Accordion>
  );
}
