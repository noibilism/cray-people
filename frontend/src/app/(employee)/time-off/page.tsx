import { TimeOffView } from '@/components/employee/timeoff/TimeOffView';
import { holidaySchema, leaveBalanceSchema, leaveRequestSchema } from '@/features/timeoff/schemas';
import { listOf } from '@/features/selfservice/common';
import { Prefetched } from '@/lib/server/prefetch';

export const metadata = { title: 'Time off' };

const balances = listOf(leaveBalanceSchema);
const requests = listOf(leaveRequestSchema);
const holidays = listOf(holidaySchema);

export default function Page() {
  const year = new Date().getUTCFullYear();
  return (
    <Prefetched
      entries={[
        { key: ['timeoff', 'balances'], path: '/me/leave/balances', parse: (j) => balances.parse(j) },
        { key: ['timeoff', 'requests'], path: '/me/leave/requests?limit=100', parse: (j) => requests.parse(j) },
        { key: ['timeoff', 'holidays', year], path: `/holidays?year=${year}`, parse: (j) => holidays.parse(j) },
      ]}
    >
      <TimeOffView />
    </Prefetched>
  );
}
