import { useEffect, useRef, type KeyboardEvent, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { describeError } from '../lib/api';

/** Sets the browser tab title ("Asha · Dashuri Admin"). */
export function useTitle(title: string | null | undefined) {
  useEffect(() => {
    if (title) document.title = `${title} · Dashuri Admin`;
  }, [title]);
}

/** Page title (also the browser tab title, so history and tabs read well). */
export function PageHead({ title, lede, aside }: { title: string; lede?: ReactNode; aside?: ReactNode }) {
  useTitle(title);
  return (
    <header className="page-head">
      <div className="page-head-text">
        <h1>{title}</h1>
        {lede && <p className="lede">{lede}</p>}
      </div>
      {aside && <div className="page-head-aside">{aside}</div>}
    </header>
  );
}

/** "← Back to …" link above a detail page. */
export function BackLink({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link to={to} className="back-link">
      <span aria-hidden="true">←</span> {children}
    </Link>
  );
}

export function Banner({ tone, children }: { tone: 'ok' | 'error' | 'info' | 'warn'; children: ReactNode }) {
  return (
    <div className={`banner ${tone}`} role={tone === 'error' ? 'alert' : 'status'}>
      {children}
    </div>
  );
}

export function ErrorBanner({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  if (!error) return null;
  return (
    <Banner tone="error">
      <span style={{ flex: 1 }}>{describeError(error)}</span>
      {onRetry && (
        <button type="button" className="btn btn-danger-outline btn-sm" onClick={onRetry}>
          Try again
        </button>
      )}
    </Banner>
  );
}

export function Skeleton({ rows = 3 }: { rows?: number }) {
  return (
    <div role="status" aria-busy="true" aria-label="Loading" className="skeleton-stack">
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="skeleton" style={{ width: `${90 - i * 12}%` }} />
      ))}
    </div>
  );
}

/** One consistent "nothing here" state for lists, tables and queues. */
export function EmptyState({ title, hint, action, bare }: { title: string; hint?: ReactNode; action?: ReactNode; bare?: boolean }) {
  return (
    <div className={`empty-state${bare ? ' bare' : ''}`} role="status">
      <strong>{title}</strong>
      {hint && <span>{hint}</span>}
      {action}
    </div>
  );
}

/**
 * A WAI-ARIA tab list: arrow keys, Home and End move between tabs (roving
 * tabindex), so the keyboard works the way screen-reader users expect.
 */
export function TabList<T extends string>({
  label,
  tabs,
  value,
  onChange,
}: {
  label: string;
  tabs: { id: T; label: ReactNode }[];
  value: T;
  onChange: (id: T) => void;
}) {
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const onKey = (e: KeyboardEvent<HTMLButtonElement>, i: number) => {
    const last = tabs.length - 1;
    const next = e.key === 'ArrowRight' ? (i === last ? 0 : i + 1) : e.key === 'ArrowLeft' ? (i === 0 ? last : i - 1) : e.key === 'Home' ? 0 : e.key === 'End' ? last : -1;
    if (next < 0) return;
    e.preventDefault();
    refs.current[next]?.focus();
    onChange(tabs[next].id);
  };
  return (
    <div className="tabs" role="tablist" aria-label={label}>
      {tabs.map((t, i) => (
        <button
          key={t.id}
          ref={(el) => {
            refs.current[i] = el;
          }}
          type="button"
          role="tab"
          className="tab"
          aria-selected={value === t.id}
          tabIndex={value === t.id ? 0 : -1}
          onClick={() => onChange(t.id)}
          onKeyDown={(e) => onKey(e, i)}
        >
          {t.label}
        </button>
      ))}
    </div>
  );
}

export function Avatar({ name, large }: { name: string | null | undefined; large?: boolean }) {
  return (
    <span className={`avatar${large ? ' lg' : ''}`} aria-hidden="true">
      {(name ?? '?').trim().charAt(0).toUpperCase() || '?'}
    </span>
  );
}

export type Tone = 'brand' | 'warn' | 'ok' | 'info' | 'neutral' | 'danger' | 'high';

export function Pill({ tone, children }: { tone: Tone; children: ReactNode }) {
  return <span className={`pill ${tone}`}>{children}</span>;
}

/** Account status (active, restricted, suspended, banned, deleted) as a pill. */
export function AccountPill({ status }: { status: string | null | undefined }) {
  if (!status) return null;
  const tone: Tone = status === 'active' ? 'ok' : status === 'suspended' || status === 'banned' || status === 'deleted' ? 'danger' : 'warn';
  return <Pill tone={tone}>{status.charAt(0).toUpperCase() + status.slice(1)}</Pill>;
}

export function verificationTone(status: string): 'brand' | 'warn' | 'ok' | 'info' | 'neutral' | 'danger' {
  switch (status) {
    case 'submitted':
      return 'brand';
    case 'under_review':
    case 'info_required':
      return 'warn';
    case 'approved':
    case 'verified':
      return 'info';
    case 'suspended':
    case 'revoked':
      return 'danger';
    default:
      return 'neutral';
  }
}
