import { schemesTexts } from '@shared/texts/schemes';
import { Fragment, useState, type ReactElement } from 'react';
import { ListSubheader, Menu, MenuItem, Stack } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import type { SchemePoint } from '@shared/schemes';
import { buildRoom, DEFAULT_ROOM, ROOM_LIMITS, SCHEME_PRESET_GROUPS, SCHEME_PRESETS, type RoomSize, type SchemePresetObject } from '@shared/scheme-presets';
import { ActionButton } from '../../../components/ActionButton';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { NumberField } from '../../../components/NumberField';

/** Заготовка к добавлению: объекты вокруг точки и название каждого по коду части. */
export interface PresetAddition {
  objects: SchemePresetObject[];
  name(part: string | undefined): string;
}

/**
 * Кнопка «Добавить из набора»: меню заготовок по группам и окно ввода размеров «Комнаты». Сама схему не меняет:
 * готовые объекты вокруг центра at отдаёт в onAdd, а редактор вносит их в схему одной правкой.
 */
export function SchemePresetMenu({
  at,
  onAdd,
  disabledReason
}: {
  at: SchemePoint;
  onAdd(addition: PresetAddition): void;
  disabledReason: string | null;
}): ReactElement {
  const texts = schemesTexts.presets;
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const [roomSession, setRoomSession] = useState<object | null>(null);
  const [room, setRoom] = useState<RoomSize>(DEFAULT_ROOM);
  const [invalidFields, setInvalidFields] = useState<ReadonlySet<keyof RoomSize>>(() => new Set());
  const fieldValidity = (field: keyof RoomSize, valid: boolean): void => {
    setInvalidFields((current) => {
      if (current.has(field) === !valid) return current;
      const next = new Set(current);
      if (valid) next.delete(field);
      else next.add(field);
      return next;
    });
  };
  const roomValid = invalidFields.size === 0;
  // При повторном открытии остаются последние допустимые размеры, а ошибочная строка сбрасывается.
  const closeRoom = (): void => setRoomSession(null);
  const close = (): void => setAnchor(null);

  return (
    <>
      <ActionButton
        startIcon={<AddIcon />}
        title={texts.hint}
        disabled={!!disabledReason}
        disabledReason={disabledReason}
        onClick={(event) => setAnchor(event.currentTarget)}
      >
        {texts.add}
      </ActionButton>
      <Menu anchorEl={anchor} open={!!anchor} onClose={close} slotProps={{ list: { dense: true } }}>
        {SCHEME_PRESET_GROUPS.map((group) => (
          <Fragment key={group}>
            <ListSubheader sx={{ lineHeight: '32px' }}>{texts.groups[group]}</ListSubheader>
            {SCHEME_PRESETS.filter((preset) => preset.group === group).map((preset) => (
              <MenuItem
                key={preset.id}
                data-preset={preset.id}
                onClick={() => {
                  close();
                  onAdd({
                    objects: preset.build(at),
                    name: (part) =>
                      part
                        ? (texts.parts[preset.id]?.[part] ?? texts.names[preset.id as keyof typeof texts.names])
                        : texts.names[preset.id as keyof typeof texts.names]
                  });
                }}
              >
                {texts.names[preset.id as keyof typeof texts.names]}
              </MenuItem>
            ))}
            {group === 'interior' ? (
              <MenuItem
                data-preset="room"
                onClick={() => {
                  close();
                  setRoomSession({});
                }}
              >
                {texts.room.menu}
              </MenuItem>
            ) : null}
          </Fragment>
        ))}
      </Menu>
      <ConfirmationDialog
        open={!!roomSession}
        title={texts.room.title}
        description={texts.room.hint}
        confirmLabel={texts.room.confirm}
        confirmIcon={<AddIcon />}
        confirmDisabled={!roomValid}
        confirmDisabledReason={texts.room.invalidSizes}
        onClose={closeRoom}
        onConfirm={() => {
          if (!roomValid) return;
          closeRoom();
          onAdd({ objects: buildRoom(at, room), name: (part) => texts.parts.room[part ?? 'floor'] });
        }}
      >
        <Stack spacing={2} sx={{ pt: 1 }}>
          <NumberField
            label={texts.room.width}
            value={room.width}
            min={ROOM_LIMITS.min}
            max={ROOM_LIMITS.max}
            step={0.5}
            resetKey={roomSession}
            onValidityChange={(valid) => fieldValidity('width', valid)}
            onChange={(value) => value !== undefined && setRoom((current) => ({ ...current, width: value }))}
          />
          <NumberField
            label={texts.room.length}
            value={room.length}
            min={ROOM_LIMITS.min}
            max={ROOM_LIMITS.max}
            step={0.5}
            resetKey={roomSession}
            onValidityChange={(valid) => fieldValidity('length', valid)}
            onChange={(value) => value !== undefined && setRoom((current) => ({ ...current, length: value }))}
          />
          <NumberField
            label={texts.room.height}
            value={room.height}
            min={ROOM_LIMITS.minHeight}
            max={ROOM_LIMITS.maxHeight}
            step={0.1}
            resetKey={roomSession}
            onValidityChange={(valid) => fieldValidity('height', valid)}
            onChange={(value) => value !== undefined && setRoom((current) => ({ ...current, height: value }))}
          />
        </Stack>
      </ConfirmationDialog>
    </>
  );
}
