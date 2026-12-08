import { useEffect, useState, type FormEvent } from 'react';
import QRCode from 'qrcode';
import { signInError, useAuth, type SetupInfo } from '../auth/AuthContext';
import { Banner, Skeleton } from '../components/ui';
import { AuthFrame, CodeInput } from './SignIn';

/** The token travels in the URL fragment (#token=…), never to a server log. */
export function setupToken(hash = window.location.hash): string {
  return new URLSearchParams(hash.replace(/^#/, '')).get('token') ?? '';
}

/** First-time setup from the owner's one-time link: authenticator, then password. */
export function Setup() {
  const { setupStart, setupComplete } = useAuth();
  const [token] = useState(setupToken);
  const [info, setInfo] = useState<SetupInfo | null>(null);
  const [qr, setQr] = useState<string | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!token) {
      setLoadError('This setup link is incomplete. Open the full link the owner sent you.');
      return;
    }
    let alive = true;
    setupStart(token)
      .then(async (i) => {
        if (!alive) return;
        setInfo(i);
        setQr(await QRCode.toDataURL(i.otpauth_uri, { margin: 1, width: 220 }));
      })
      .catch((e) => alive && setLoadError(signInError(e)));
    return () => {
      alive = false;
    };
  }, [token, setupStart]);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    if (password.length < 12) return setError('Use at least 12 characters for the password.');
    if (password !== confirm) return setError("The two passwords don't match.");
    if (!/^\d{6}$/.test(code)) return setError('Enter the 6-digit code your authenticator app shows for Dashuri Admin.');
    setBusy(true);
    try {
      await setupComplete(token, password, code);
      // Signed in: drop the used link from the address bar and history.
      window.history.replaceState(null, '', '/');
      window.dispatchEvent(new PopStateEvent('popstate'));
    } catch (err) {
      setError(signInError(err));
      setCode('');
    } finally {
      setBusy(false);
    }
  };

  if (loadError) {
    return (
      <AuthFrame title="Set up your account" lede="Use the one-time link the owner sent you.">
        <Banner tone="error">{loadError}</Banner>
        <a className="btn btn-ghost" href="/">
          Go to sign in
        </a>
      </AuthFrame>
    );
  }
  if (!info) {
    return (
      <AuthFrame title="Set up your account" lede="Checking your link…">
        <Skeleton rows={3} />
      </AuthFrame>
    );
  }
  return (
    <AuthFrame title={`Welcome, ${info.name}`} lede={`Set up ${info.email} as ${info.role === 'owner' ? 'the owner' : 'an admin'} of Dashuri Admin. This link works once.`}>
      {error && <Banner tone="error">{error}</Banner>}
      <form onSubmit={submit} style={{ display: 'flex', flexDirection: 'column', gap: 16 }} noValidate>
        <div>
          <strong>1. Add Dashuri Admin to your authenticator app</strong>
          <p className="small muted" style={{ margin: '6px 0 10px' }}>
            In Google Authenticator (or any authenticator app), tap + and scan this code. On the same phone? Tap “Enter a setup key” and type the key below.
          </p>
          <div style={{ display: 'flex', gap: 16, alignItems: 'center', flexWrap: 'wrap' }}>
            {qr && <img src={qr} alt="QR code for your authenticator app" width={180} height={180} style={{ borderRadius: 8, background: '#fff' }} />}
            <div className="field" style={{ flex: 1, minWidth: 180 }}>
              <label htmlFor="secret">Setup key</label>
              <input id="secret" readOnly value={info.secret.replace(/(.{4})/g, '$1 ').trim()} onFocus={(e) => e.target.select()} style={{ fontFamily: 'monospace' }} />
            </div>
          </div>
        </div>
        <div>
          <strong>2. Choose a password</strong>
          <div className="field" style={{ marginTop: 8 }}>
            <label htmlFor="new-password">Password (at least 12 characters)</label>
            <input id="new-password" type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </div>
          <div className="field" style={{ marginTop: 8 }}>
            <label htmlFor="confirm-password">Type it again</label>
            <input id="confirm-password" type="password" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} />
          </div>
          {/* Lets password managers save the login against the email. */}
          <input type="email" autoComplete="username" value={info.email} readOnly hidden />
        </div>
        <div>
          <strong>3. Confirm with a code</strong>
          <div style={{ marginTop: 8 }}>
            <CodeInput value={code} onChange={setCode} label="6-digit code from the app" />
          </div>
        </div>
        <button type="submit" className="btn btn-primary btn-tall" disabled={busy}>
          {busy ? 'Setting up…' : 'Finish and sign in'}
        </button>
      </form>
    </AuthFrame>
  );
}
