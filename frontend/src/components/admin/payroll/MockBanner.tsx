import { Icon } from '@/components/ui/Icon';

/** Payroll maths and payouts run against mocks until a licensed provider is configured. */
export function MockBanner({ provider }: { provider?: string | null }) {
  return (
    <div
      data-testid="mock-banner"
      role="note"
      className="flex items-start gap-3 rounded-xl border border-[#F2DFA2] bg-warn-bg px-4 py-3 text-[13px] text-warn"
    >
      <Icon name="info" size={18} className="mt-0.5 flex-none" />
      <p>
        <strong className="font-extrabold">Mock mode.</strong> Calculations and payouts are simulated
        {provider ? ` (provider: ${provider})` : ''}. No money moves and results are not statutory filings.
      </p>
    </div>
  );
}
