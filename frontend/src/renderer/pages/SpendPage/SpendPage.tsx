/**
 * «Расход»: деньги клипа по журналу расходов. Сверху фильтры и итог, затем таблица по планам (с окном «Расход Mxx»
 * и переходом к плану на «Производстве»), записи без даты, где пользователь проставляет дни, и расход вне
 * приложения, который вносится вручную. Журнал и курс в долларах считает Go (spend.page); страница только
 * фильтрует, суммирует по единицам и показывает. «Экспорт CSV» передаёт Go строки в том порядке, в каком они показаны.
 */
import { useMemo, useState, type ReactElement } from 'react';
import { Alert, Box, Chip, Paper, Stack, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import FileDownloadIcon from '@mui/icons-material/FileDownload';
import { commonTexts } from '@shared/texts/common';
import { spendTexts as texts } from '@shared/texts/spend';
import type { SpendOutside, SpendRow } from '@shared/types';
import { ActionButton } from '../../components/ActionButton';
import { ConfirmationDialog } from '../../components/ConfirmationDialog';
import { PageActionBar } from '../../components/PageActionBar';
import { usePageLoading } from '../../components/PageLoader';
import { useApp } from '../../state';
import { ShotSpendDialog } from '../ProductionPage/components/ShotSpendDialog';
import { OutsideDialog } from './components/OutsideDialog';
import { SpendFilters } from './components/SpendFilters';
import { SpendOutsideSection } from './components/SpendOutsideSection';
import { SpendPlansTable } from './components/SpendPlansTable';
import { SpendSummary } from './components/SpendSummary';
import { SpendUndatedSection } from './components/SpendUndatedSection';
import {
  DEFAULT_SORT,
  EMPTY_FILTER,
  dayOf,
  filterRows,
  groupRows,
  monthsOf,
  shownRows,
  sortGroups,
  summarize,
  type SortColumn,
  type SortState,
  type SpendFilter
} from './spendTable';
import { useSpendPage } from './useSpendPage';

/** Строка вне приложения: правка (row) или новая (null). */
type OutsideEdit = { row: SpendRow | null } | null;

export function SpendPage(): ReactElement {
  const { state, describeError, notify } = useApp();
  const project = state?.current ?? '';
  const { page, error, reload } = useSpendPage(project);
  const [filter, setFilter] = useState<SpendFilter>(EMPTY_FILTER);
  const [sort, setSort] = useState<SortState>(DEFAULT_SORT);
  const [shotDialog, setShotDialog] = useState<string | null>(null);
  const [outsideEdit, setOutsideEdit] = useState<OutsideEdit>(null);
  const [outsideError, setOutsideError] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<SpendRow | null>(null);
  const [busy, setBusy] = useState(false);
  usePageLoading(page === null && !error);

  const rows = useMemo(() => page?.rows ?? [], [page]);
  const parts = useMemo(() => page?.parts ?? [], [page]);
  const partTitle = (id: string): string => parts.find((part) => part.id === id)?.title ?? id;
  const filtered = useMemo(() => filterRows(rows, filter), [rows, filter]);
  const groups = useMemo(() => sortGroups(groupRows(filtered), sort, (id) => parts.find((part) => part.id === id)?.title ?? id), [filtered, sort, parts]);
  const summary = useMemo(() => summarize(filtered), [filtered]);
  const months = useMemo(() => monthsOf(rows), [rows]);
  const undated = useMemo(() => rows.filter((row) => !dayOf(row.at)), [rows]);
  const outside = useMemo(() => rows.filter((row) => row.source === 'outside'), [rows]);
  // Записи без даты, которые прошли бы остальные фильтры, но скрыты фильтром по дате.
  const undatedHidden = useMemo(() => filterRows(rows, { ...filter, from: '', to: '' }).filter((row) => !dayOf(row.at)).length, [rows, filter]);

  /** Действие с записью: занятость, перечитывание таблицы и сообщение об ошибке. */
  const run = async (action: () => Promise<void>, done: string | null): Promise<boolean> => {
    setBusy(true);
    try {
      await action();
      if (done) notify(done, 'success');
      await reload();
      return true;
    } catch (reason) {
      notify(describeError(reason), 'error');
      return false;
    } finally {
      setBusy(false);
    }
  };

  const changeSort = (column: SortColumn): void =>
    setSort((current) =>
      current.column === column
        ? { column, direction: current.direction === 'asc' ? 'desc' : 'asc' }
        : { column, direction: column === 'shot' || column === 'part' ? 'asc' : 'desc' }
    );

  const exportCsv = async (): Promise<void> => {
    setBusy(true);
    try {
      const path = await window.api.spend.exportCsv(
        project,
        shownRows(groups).map((row) => row.id)
      );
      if (path !== null) notify(texts.exported({ path }), 'success');
    } catch (reason) {
      notify(describeError(reason), 'error');
    } finally {
      setBusy(false);
    }
  };

  const saveOutside = async (value: SpendOutside): Promise<void> => {
    const row = outsideEdit?.row ?? null;
    setBusy(true);
    try {
      if (row) await window.api.spend.updateOutside(project, row.outsideId, value);
      else await window.api.spend.addOutside(project, value);
      setOutsideEdit(null);
      setOutsideError(null);
      notify(row ? texts.dialog.saved : texts.dialog.added, 'success');
      await reload();
    } catch (reason) {
      // Окно остаётся открытым с черновиком, ошибка видна в нём.
      setOutsideError(describeError(reason));
    } finally {
      setBusy(false);
    }
  };

  const closeOutside = (): void => {
    setOutsideEdit(null);
    setOutsideError(null);
  };

  const confirmDelete = async (): Promise<void> => {
    const row = deleting;
    if (!row) return;
    setDeleting(null);
    await run(() => window.api.spend.deleteOutside(project, row.outsideId), texts.outside.deleted);
  };

  return (
    <Stack spacing={2} sx={{ width: '100%', minWidth: 0, pb: 4 }}>
      <PageActionBar>
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, flexWrap: 'wrap', flex: 1, minWidth: 0 }}>
          <Typography variant="h5" noWrap>
            {texts.heading}
          </Typography>
          {rows.length ? <Chip size="small" label={texts.count({ shown: filtered.length, total: rows.length })} /> : null}
          <Box sx={{ flex: 1 }} />
          <ActionButton
            variant="outlined"
            startIcon={<FileDownloadIcon />}
            title={texts.exportHint}
            disabled={busy || !filtered.length}
            disabledReason={busy ? commonTexts.waitForCurrentOperation : texts.exportEmpty}
            onClick={() => void exportCsv()}
          >
            {texts.exportCsv}
          </ActionButton>
          <ActionButton
            variant="contained"
            color="success"
            startIcon={<AddIcon />}
            title={texts.addHint}
            disabled={page === null}
            onClick={() => setOutsideEdit({ row: null })}
          >
            {texts.add}
          </ActionButton>
        </Box>
      </PageActionBar>
      {error ? <Alert severity="error">{texts.loadFailed({ reason: error })}</Alert> : null}
      {page && !rows.length ? (
        <Paper variant="outlined" sx={{ p: 3 }}>
          <Typography color="text.secondary">{texts.empty}</Typography>
        </Paper>
      ) : null}
      {page && rows.length ? (
        <>
          <SpendFilters filter={filter} months={months} parts={parts} undatedHidden={undatedHidden} onChange={setFilter} />
          <SpendSummary summary={summary} hasPurchases={page.hasPurchases} rows={filtered.length} />
          {filtered.length ? (
            <SpendPlansTable groups={groups} sort={sort} partTitle={partTitle} onSort={changeSort} onOpenSpend={setShotDialog} />
          ) : (
            <Paper variant="outlined" sx={{ p: 3 }}>
              <Typography color="text.secondary">{texts.emptyFiltered}</Typography>
            </Paper>
          )}
          <SpendUndatedSection
            rows={undated}
            busy={busy}
            onSave={(row, date) => void run(() => window.api.spend.setDate(project, row.ref, date), texts.undated.saved)}
          />
          <SpendOutsideSection rows={outside} busy={busy} onEdit={(row) => setOutsideEdit({ row })} onDelete={setDeleting} />
        </>
      ) : null}
      {shotDialog ? <ShotSpendDialog project={project} shot={shotDialog} onClose={() => setShotDialog(null)} onChanged={() => void reload()} /> : null}
      {outsideEdit ? (
        <OutsideDialog
          initial={outsideEdit.row?.outside ?? null}
          busy={busy}
          error={outsideError ? <Alert severity="error">{outsideError}</Alert> : null}
          onSave={(value) => void saveOutside(value)}
          onCancel={closeOutside}
        />
      ) : null}
      <ConfirmationDialog
        open={deleting !== null}
        title={texts.outside.deleteTitle}
        description={texts.outside.deleteDescription({ note: deleting?.note ?? '' })}
        confirmLabel={commonTexts.delete}
        confirmColor="error"
        onClose={() => setDeleting(null)}
        onConfirm={() => void confirmDelete()}
      />
    </Stack>
  );
}
