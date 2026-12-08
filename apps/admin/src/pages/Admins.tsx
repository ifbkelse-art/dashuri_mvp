import { useState, type FormEvent } from 'react';
import { useAuth } from '../auth/AuthContext';
import { Banner, ErrorBanner, PageHead, Pill, Skeleton } from '../components/ui';
import { describeError } from '../lib/api';
import { formatDateTime } from '../lib/format';
import type { StaffInvite, StaffMember } from '../lib/types';
import { useLoad } from '../lib/useLoad';

export function setupLink(token: string, origin = window.location.origin): string {
  return `${origin}/setup#token=${token}`;
}

const STATUS: Record<StaffMember['status'], { label: string; tone: 'ok' | 'warn' | 'neutral' | 'danger' }> = {
  active: { label: 'Active', tone: 'ok' },
  invited: { label: 'Waiting for setup', tone: 'warn' },
  disabled: { label: 'Disabled', tone: 'danger' },
  removed: { label: 'Removed', tone: 'neutral' },
};

/** The one-time setup link: shown once, never stored by the app. */
function LinkCard({ invite, onDone }: { invite: StaffInvite; onDone: () => void }) {
  const link = setupLink(invite.setup_token);
  const [copied, setCopied] = useState(false);
  return (
    <section className="card" style={{ gap: 12 }} aria-live="polite">
      <strong>Setup link for {invite.member.name}</strong>
      <span className="small muted">
        Send this link to {invite.member.email} yourself (for example on WhatsApp). It works once, until {formatDateTime(invite.setup_expires_at)}. It is shown
        only now.
      </span>
      <input readOnly value={link} onFocus={(e) => e.target.select()} aria-label="Setup link" style={{ fontFamily: 'monospace', fontSize: 13 }} />
      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
        <button
          type="button"
          className="btn btn-primary"
          onClick={() => {
            void navigator.clipboard?.writeText(link).then(() => setCopied(true));
          }}
        >
          {copied ? 'Copied' : 'Copy link'}
        </button>
        <button type="button" className="btn btn-ghost" onClick={onDone}>
          Done
        </button>
      </div>
    </section>
  );
}

/** Owner only (server-enforced): add, disable, reset and remove admins. */
export function Admins() {
  const { api, staff } = useAuth();
  const list = useLoad(() => api.staffMembers(), [api]);
  const [email, setEmail] = useState('');
  const [name, setName] = useState('');
  const [invite, setInvite] = useState<StaffInvite | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);

  const act = async (key: string, fn: () => Promise<void>) => {
    setError(null);
    setDone(null);
    setBusy(key);
    try {
      await fn();
      await list.reload();
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(null);
    }
  };

  const add = (e: FormEvent) => {
    e.preventDefault();
    void act('add', async () => {
      setInvite(await api.inviteStaff(email.trim(), name.trim()));
      setEmail('');
      setName('');
    });
  };

  const confirmAnd = (message: string, key: string, fn: () => Promise<void>) => {
    if (window.confirm(message)) void act(key, fn);
  };

  const items = list.data?.items ?? [];
  return (
    <>
      <PageHead
        title="Admins"
        lede="Who can sign in to Dashuri Admin. Admins can do everything except manage this list. Disabling, resetting or removing an admin signs them out at once."
      />
      {error && <Banner tone="error">{error}</Banner>}
      {done && <Banner tone="ok">{done}</Banner>}
      {invite && <LinkCard invite={invite} onDone={() => setInvite(null)} />}
      <ErrorBanner error={list.error} onRetry={list.reload} />
      {list.loading && !list.data ? (
        <Skeleton rows={3} />
      ) : (
        <div className="member-list">
          {items.map((m) => {
            const me = m.id === staff?.user_id;
            const st = STATUS[m.status];
            return (
              <article key={m.id} className="card member">
                <div style={{ display: 'flex', flexDirection: 'column', gap: 4, minWidth: 0 }}>
                  <strong>
                    {m.name} {me && <span className="muted">(you)</span>}
                  </strong>
                  <span className="small muted" style={{ overflowWrap: 'anywhere' }}>
                    {m.email}
                  </span>
                  <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                    <Pill tone={m.role === 'owner' ? 'brand' : 'info'}>{m.role === 'owner' ? 'Owner' : 'Admin'}</Pill>
                    <Pill tone={st.tone}>{st.label}</Pill>
                    {m.locked && <Pill tone="danger">Locked 15 min</Pill>}
                  </div>
                  <span className="small muted">
                    {m.status === 'invited'
                      ? `Link valid until ${formatDateTime(m.setup_expires_at)}`
                      : m.last_sign_in_at
                        ? `Last sign-in ${formatDateTime(m.last_sign_in_at)}`
                        : 'Never signed in'}
                  </span>
                </div>
                {m.role !== 'owner' && (
                  <div className="member-actions">
                    {m.status === 'active' && (
                      <button
                        type="button"
                        className="btn btn-ghost"
                        disabled={!!busy}
                        onClick={() =>
                          confirmAnd(`Disable ${m.name}? They are signed out at once and cannot sign in until you enable them.`, `d-${m.id}`, async () => {
                            await api.staffAction(m.id, 'disable');
                            setDone(`${m.name} is disabled.`);
                          })
                        }
                      >
                        Disable
                      </button>
                    )}
                    {m.status === 'disabled' && (
                      <button
                        type="button"
                        className="btn btn-ghost"
                        disabled={!!busy}
                        onClick={() =>
                          void act(`e-${m.id}`, async () => {
                            await api.staffAction(m.id, 'enable');
                            setDone(`${m.name} can sign in again.`);
                          })
                        }
                      >
                        Enable
                      </button>
                    )}
                    <button
                      type="button"
                      className="btn btn-ghost"
                      disabled={!!busy}
                      onClick={() =>
                        confirmAnd(
                          `Reset ${m.name}? Their password and authenticator stop working, and you get a new setup link to send them.`,
                          `r-${m.id}`,
                          async () => setInvite(await api.resetStaff(m.id)),
                        )
                      }
                    >
                      {m.status === 'invited' ? 'New link' : 'Reset'}
                    </button>
                    <button
                      type="button"
                      className="btn btn-danger"
                      disabled={!!busy}
                      onClick={() =>
                        confirmAnd(`Remove ${m.name} from Dashuri Admin? Their past actions stay in the audit log.`, `x-${m.id}`, async () => {
                          await api.staffAction(m.id, 'remove');
                          setDone(`${m.name} was removed.`);
                        })
                      }
                    >
                      Remove
                    </button>
                  </div>
                )}
              </article>
            );
          })}
        </div>
      )}
      <section className="card" style={{ gap: 12 }}>
        <strong>Add an admin</strong>
        <form onSubmit={add} className="two" style={{ alignItems: 'end' }}>
          <div className="field">
            <label htmlFor="admin-name">Name</label>
            <input id="admin-name" maxLength={60} value={name} onChange={(e) => setName(e.target.value)} required />
          </div>
          <div className="field">
            <label htmlFor="admin-email">Email</label>
            <input id="admin-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
          </div>
          <button type="submit" className="btn btn-primary" disabled={busy === 'add' || !email.trim() || !name.trim()}>
            {busy === 'add' ? 'Adding…' : 'Add and get setup link'}
          </button>
        </form>
      </section>
    </>
  );
}
