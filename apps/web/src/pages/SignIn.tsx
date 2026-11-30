import { useState, type FormEvent } from 'react';
import { useAuth } from '../auth/AuthContext';
import { LegalFooter } from '../components/LegalFooter';
import { LoginHelp } from '../components/LoginHelp';
import { RECAPTCHA_CONTAINER_ID } from '../auth/firebasePhone';
import { ApiError } from '../lib/api';

/** Customer-facing message. Never shows provider internals (SMS gateway errors). */
export function signInError(x: unknown, sent: boolean): string {
  const code = x instanceof ApiError ? x.code : '';
  const status = x instanceof ApiError ? x.status : -1;
  if (status === 0) return "Can't reach the server. Check your connection and try again.";
  if (code === 'otp_daily_limit') return "This number has used today's sign-in codes. Please try again tomorrow.";
  if (status === 429) return 'Too many attempts. Please wait a few minutes before trying again.';
  if (code === 'otp_provider_unavailable') return "We couldn't reach the SMS service. Try again in a minute.";
  if (code === 'account_banned') return 'This account has been banned. Contact support if you think this is a mistake.';
  if (!sent) return "We couldn't send a code to this number. Check the number and try again.";
  const m = x instanceof Error ? x.message.toLowerCase() : '';
  if (code === 'otp_expired' || m.includes('expired')) return 'That code has expired. Go back and request a new one.';
  return 'That code is not right. Please check it and try again.';
}

export function SignIn() {
  const { sendCode, verifyCode, api } = useAuth();
  const [phone, setPhone] = useState('');
  const [code, setCode] = useState('');
  const [sent, setSent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  async function submit(e: FormEvent) {
    e.preventDefault(); setBusy(true); setErr(null);
    try { if (!sent) { await sendCode(phone); setSent(true); } else await verifyCode(phone, code); }
    catch (x) {
      setErr(signInError(x, sent));
    }
    finally { setBusy(false); }
  }
  return (
    <main className="signin">
      <form className="card signin-box" onSubmit={submit}>
        <div className="signin-head"><h1 className="serif">Dashuri</h1>{api.isDemo && <LoginHelp />}</div>
        <p className="muted">Live video calls with hosts. You must be 18 or older.</p>
        <label>Mobile number
          <input inputMode="tel" autoComplete="tel" value={phone} onChange={(e) => setPhone(e.target.value)} disabled={sent} placeholder="98765 43210" required />
        </label>
        {sent && <label>6-digit code
          <input inputMode="numeric" autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value)} required />
        </label>}
        {err && <div className="banner error" role="alert">{err}</div>}
        <div id={RECAPTCHA_CONTAINER_ID} />
        <button className="btn" disabled={busy}>{busy ? 'Please wait…' : sent ? 'Verify and continue' : 'Send code'}</button>
        <p className="fine">By continuing you accept our <a href="/terms/" target="_blank" rel="noopener">Terms of Service</a> and <a href="/privacy/" target="_blank" rel="noopener">Privacy Policy</a>.</p>
      </form>
      <LegalFooter />
    </main>
  );
}
