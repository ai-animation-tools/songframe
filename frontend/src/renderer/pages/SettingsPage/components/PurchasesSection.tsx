import { useState, type ReactElement } from 'react';
import {
  Alert,
  IconButton,
  LinearProgress,
  Paper,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import DeleteIcon from '@mui/icons-material/Delete';
import EditIcon from '@mui/icons-material/Edit';
import { purchasesTexts } from '@shared/texts/purchases';
import type { SpendPurchase } from '@shared/types';
import { ActionButton } from '../../../components/ActionButton';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { dateLabel, draftFromPurchase, newDraft, purchaseKind, purchaseTitle, type PurchaseDraft } from '../purchases';
import { usePurchases } from '../usePurchases';
import { PurchaseDialog } from './PurchaseDialog';

/** Покупки для курса в долларах: список по месяцам, добавление и изменение в диалоге, удаление с подтверждением. */
export function PurchasesSection(): ReactElement {
  const { list, loading, loadError, saving, save } = usePurchases();
  const [draft, setDraft] = useState<PurchaseDraft | null>(null);
  const [removing, setRemoving] = useState<SpendPurchase | null>(null);
  const [removeError, setRemoveError] = useState<string | null>(null);

  const saveOne = (purchase: SpendPurchase) => save(purchase.id ? list.map((item) => (item.id === purchase.id ? purchase : item)) : [...list, purchase]);

  const remove = async () => {
    if (!removing) return;
    const message = await save(list.filter((item) => item.id !== removing.id));
    setRemoveError(message);
    setRemoving(null);
  };

  const columns = purchasesTexts.columns;
  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Stack spacing={1.5}>
        <Typography fontWeight={600}>{purchasesTexts.title}</Typography>
        <Typography variant="body2" color="text.secondary">
          {purchasesTexts.hint}
        </Typography>
        {loading && <LinearProgress aria-label={purchasesTexts.loading} />}
        {loadError && <Alert severity="error">{purchasesTexts.loadFailed(loadError)}</Alert>}
        {removeError && <Alert severity="error">{purchasesTexts.saveFailed(removeError)}</Alert>}
        {!loading && !loadError && !list.length && <Alert severity="info">{purchasesTexts.empty}</Alert>}
        {list.length > 0 && (
          <TableContainer>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell>{columns.date}</TableCell>
                  <TableCell>{columns.purchase}</TableCell>
                  <TableCell>{columns.rate}</TableCell>
                  <TableCell align="right">{columns.actions}</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {list.map((purchase) => {
                  const title = purchaseTitle(purchase);
                  return (
                    <TableRow key={purchase.id}>
                      <TableCell>{dateLabel(purchase.date)}</TableCell>
                      <TableCell>
                        <Typography variant="body2" fontWeight={600}>
                          {title} · {purchaseKind(purchase)}
                        </Typography>
                        <Typography variant="body2">{purchasesTexts.amount(purchase)}</Typography>
                      </TableCell>
                      <TableCell>{purchasesTexts.rate(purchase)}</TableCell>
                      <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                        <Tooltip title={purchasesTexts.edit}>
                          <span>
                            <IconButton
                              aria-label={purchasesTexts.editPurchase(`${title} ${dateLabel(purchase.date)}`)}
                              disabled={saving}
                              onClick={() => setDraft(draftFromPurchase(purchase))}
                            >
                              <EditIcon />
                            </IconButton>
                          </span>
                        </Tooltip>
                        <Tooltip title={purchasesTexts.delete}>
                          <span>
                            <IconButton
                              color="error"
                              aria-label={purchasesTexts.deletePurchase(`${title} ${dateLabel(purchase.date)}`)}
                              disabled={saving}
                              onClick={() => setRemoving(purchase)}
                            >
                              <DeleteIcon />
                            </IconButton>
                          </span>
                        </Tooltip>
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </TableContainer>
        )}
        <Stack direction="row">
          <ActionButton
            variant="contained"
            color="success"
            startIcon={<AddIcon />}
            disabled={loading || !!loadError || saving}
            disabledReason={loadError ? purchasesTexts.loadFailed(loadError) : null}
            onClick={() => {
              setRemoveError(null);
              setDraft(newDraft());
            }}
          >
            {purchasesTexts.add}
          </ActionButton>
        </Stack>
      </Stack>
      {draft && <PurchaseDialog initial={draft} editing={!!draft.id} saving={saving} onClose={() => setDraft(null)} onSave={saveOne} />}
      <ConfirmationDialog
        open={!!removing}
        title={purchasesTexts.deleteTitle}
        description={removing ? purchasesTexts.deleteText(`${purchaseTitle(removing)} · ${dateLabel(removing.date)}`) : undefined}
        onClose={() => setRemoving(null)}
        onConfirm={() => void remove()}
        confirmLabel={purchasesTexts.delete}
        confirmIcon={<DeleteIcon />}
        confirmColor="error"
      />
    </Paper>
  );
}
