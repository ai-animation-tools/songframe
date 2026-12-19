import { Alert, AlertTitle, Box, Typography } from '@mui/material';
import type { CleanupAttempt } from '@shared/types';
import { productionTexts } from '@shared/texts/production';
import { cleanupLines } from '../decisions';

/** Состав потерь до подтверждения обычной приёмки или сборки из опор. */
export function CleanupWarning({ attempts }: { attempts: CleanupAttempt[] }) {
  return (
    <Alert severity="warning" data-testid="accept-cleanup">
      <AlertTitle>{productionTexts.acceptResultDialog.cleanupHeading}</AlertTitle>
      <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
        {cleanupLines(attempts).map((line) => (
          <li key={line}>{line}</li>
        ))}
      </Box>
      <Typography variant="body2" sx={{ mt: 1 }}>
        {productionTexts.acceptResultDialog.cleanupFooter}
      </Typography>
    </Alert>
  );
}
