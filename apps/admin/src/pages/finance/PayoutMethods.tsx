import { useState } from 'react';
import { useAuth } from '../../auth/AuthContext';
import { Banner, ErrorBanner, PageHead, Pill, Skeleton } from '../../components/ui';
import { describeError } from '../../lib/api';
import { formatDateTime } from '../../lib/format';
import { useLoad } from '../../lib/useLoad';
import { FinanceNav, StatusPill } from './common';

const FILTERS: [string, string][] = [
  ['pending_review', 'Awaiting name check'],
  ['verified', 'Verified'],
  ['failed', 'Failed or rejected'],
  ['', 'All'],
];

export function PayoutMethods() {
  const { api, has, staff } = useAuth();
  const [status, setStatus] = useState('pending_review');
  const list = useLoad(() => api.beneficiaries(status), [api, status]);
  const [notes, setNotes] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const decide = async (hostId: string, decision: 'approve' | 'reject') => {
    const note = (notes[hostId] ?? '').trim();
    if (note.length < 5) return setMsg({ ok: false, text: 'Write what you compared (at least 5 characters).' });
    setBusy(hostId);
    setMsg(null);
    try {
      await api.reviewBeneficiary(hostId, decision, note);
      setMsg({ ok: true, text: decision === 'approve' ? 'Payout method verified.' : 'Payout method rejected. The host must add another.' });
      await list.reload();
    } catch (e) {
      setMsg({ ok: false, text: describeError(e) });
    } finally {
      setBusy(null);
    }
  };

  return (
    <>
      <PageHead
        title="Payout methods"
        lede="Razorpay checks the account exists (penny drop). You check that the name the bank returned belongs to the KYC-verified host."
      />
      <FinanceNav />
      {msg && <Banner tone={msg.ok ? 'ok' : 'error'}>{msg.text}</Banner>}
      <div className="chips" role="group" aria-label="Filter">
        {FILTERS.map(([v, label]) => (
          <button key={v} type="button" className="chip" aria-pressed={status === v} onClick={() => setStatus(v)}>
            {label}
          </button>
        ))}
      </div>
      <ErrorBanner error={list.error} onRetry={list.reload} />
      {list.loading && !list.data ? (
        <Skeleton rows={3} />
      ) : list.data?.items.length === 0 ? (
        <p className="muted">Nothing here.</p>
      ) : (
        list.data?.items.map((b) => {
          const canDecide = has('finance') && b.host_id !== staff?.user_id && b.name_review === 'pending';
          const validated = b.validation_status === 'completed' && b.account_status === 'active';
          return (
            <section key={b.host_id} className="card">
              <div className="row" style={{ justifyContent: 'space-between' }}>
                <strong>{b.host_name ?? b.host_id}</strong>
                <span style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
                  <Pill tone={b.kyc_state === 'approved' ? 'ok' : 'danger'}>KYC {b.kyc_state ?? '—'}</Pill>
                  <StatusPill value={b.validation_status} />
                  {b.account_status && <Pill tone={b.account_status === 'active' ? 'ok' : 'danger'}>Account {b.account_status}</Pill>}
                  <Pill tone={b.verified ? 'ok' : 'warn'}>{b.verified ? 'Verified' : `Name ${b.name_review}`}</Pill>
                </span>
              </div>
              <dl className="small" style={{ display: 'grid', gridTemplateColumns: 'max-content 1fr', gap: '6px 16px', margin: 0 }}>
                <dt className="muted">Method</dt>
                <dd style={{ margin: 0 }}>{b.method === 'vpa' ? `UPI ${b.vpa}` : `Bank ${b.ifsc ?? ''} ••${b.account_last4 ?? ''}`}</dd>
                <dt className="muted">Name the host typed</dt>
                <dd style={{ margin: 0 }}>{b.holder_name ?? '—'}</dd>
                <dt className="muted">Name the bank returned</dt>
                <dd style={{ margin: 0 }}>
                  <strong>{b.registered_name ?? '— (not returned yet)'}</strong>
                </dd>
                <dt className="muted">Updated</dt>
                <dd style={{ margin: 0 }}>{formatDateTime(b.updated_at)}</dd>
              </dl>
              {canDecide && (
                <>
                  <div className="field">
                    <label htmlFor={`bn-${b.host_id}`}>What did you compare?</label>
                    <input
                      id={`bn-${b.host_id}`}
                      value={notes[b.host_id] ?? ''}
                      onChange={(e) => setNotes({ ...notes, [b.host_id]: e.target.value })}
                      placeholder="e.g. matches the name on the verified ID"
                    />
                  </div>
                  <div style={{ display: 'flex', gap: 8 }}>
                    <button type="button" className="btn btn-primary" disabled={busy === b.host_id || !validated} onClick={() => void decide(b.host_id, 'approve')}>
                      Name matches
                    </button>
                    <button type="button" className="btn btn-danger-outline" disabled={busy === b.host_id} onClick={() => void decide(b.host_id, 'reject')}>
                      Doesn't match
                    </button>
                  </div>
                  {!validated && <span className="small muted">Approval unlocks once Razorpay confirms the account is active.</span>}
                </>
              )}
            </section>
          );
        })
      )}
    </>
  );
}
