import { NavLink } from 'react-router-dom';
import { Pill } from '../../components/ui';

/** Sub-navigation for the finance area. */
export function FinanceNav() {
  // Google Play Billing is the only way to buy in the app (0.1.0+32 on);
  // Razorpay is dormant and Play user-choice reports stay empty, so both sit
  // at the end of the bar.
  const links: [string, string][] = [
    ['/finance', 'Overview'],
    ['/finance/credits', 'Diamond credits'],
    ['/finance/withdrawals', 'Withdrawals'],
    ['/finance/payout-methods', 'Payout methods'],
    ['/finance/reconciliation', 'Reconciliation'],
    ['/finance/activity', 'Webhooks & audit'],
    ['/finance/payments', 'Razorpay (dormant)'],
    ['/finance/play-reports', 'User-choice reports'],
  ];
  return (
    <nav className="tabs" aria-label="Finance sections">
      {links.map(([to, label]) => (
        <NavLink key={to} to={to} end className="tab">
          {label}
        </NavLink>
      ))}
    </nav>
  );
}

type Tone = 'brand' | 'warn' | 'ok' | 'info' | 'neutral' | 'danger';

const toneOf: Record<string, Tone> = {
  credited: 'ok',
  paid: 'ok',
  processed: 'ok',
  completed: 'ok',
  approved: 'ok',
  applied: 'ok',
  created: 'neutral',
  requested: 'brand',
  pending: 'warn',
  queued: 'warn',
  processing: 'info',
  creating: 'info',
  attention: 'danger',
  failed: 'danger',
  error: 'danger',
  reversed: 'danger',
  rejected: 'neutral',
  cancelled: 'neutral',
  expired: 'neutral',
  ignored: 'neutral',
  partial: 'warn',
  full: 'danger',
  open: 'danger',
  lost: 'danger',
  won: 'ok',
  reported: 'ok',
  retrying: 'warn',
};

export const providerLabel: Record<string, string> = {
  google_play: 'Google Play',
  razorpay: 'Razorpay (dormant)',
  cashfree: 'Cashfree (legacy)',
};

const labelOf: Record<string, string> = {
  attention: 'Needs attention',
  requested: 'Awaiting review',
  created: 'Not paid yet',
  partial: 'Partly refunded',
  full: 'Refunded',
};

export function StatusPill({ value }: { value: string | null | undefined }) {
  if (!value) return <Pill tone="neutral">—</Pill>;
  const label = labelOf[value] ?? value.charAt(0).toUpperCase() + value.slice(1).replace(/_/g, ' ');
  return <Pill tone={toneOf[value] ?? 'neutral'}>{label}</Pill>;
}

export function shortId(id: string | null | undefined): string {
  if (!id) return '—';
  return id.length > 14 ? `${id.slice(0, 6)}…${id.slice(-6)}` : id;
}
