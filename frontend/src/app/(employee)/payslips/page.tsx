import { PayslipsView } from '@/components/employee/payslips/PayslipsView';
import { paySummarySchema, payslipDetailSchema, payslipSummarySchema } from '@/features/payslips/schemas';
import { listOf } from '@/features/selfservice/common';
import { oneOf } from '@/lib/schemas';
import { Prefetched } from '@/lib/server/prefetch';

export const metadata = { title: 'Payslips' };

const list = listOf(payslipSummarySchema);
const detail = oneOf(payslipDetailSchema);
const summary = oneOf(paySummarySchema);

export default function Page() {
  return (
    <Prefetched
      entries={[
        {
          key: ['payslips', 'list'],
          path: '/me/payslips?limit=60',
          parse: (j) => list.parse(j),
          // The view opens the newest unlocked payslip; fetch it now so the page paints complete.
          then: (rows) => {
            const first = (rows as { id: string; locked?: boolean }[]).find((p) => !p.locked);
            return first
              ? [
                  {
                    key: ['payslips', 'detail', first.id],
                    path: `/me/payslips/${first.id}`,
                    parse: (j) => detail.parse(j),
                  },
                ]
              : [];
          },
        },
        { key: ['payslips', 'summary'], path: '/me/pay-summary', parse: (j) => summary.parse(j) },
      ]}
    >
      <PayslipsView />
    </Prefetched>
  );
}
