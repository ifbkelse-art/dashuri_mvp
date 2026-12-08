import { useState, type FormEvent, type ReactNode } from 'react';
import { signInError, useAuth } from '../auth/AuthContext';
import { Banner } from '../components/ui';

/** Brand header and card shared by sign-in and first-time setup. */
export function AuthFrame({ title, lede, children }: { title: string; lede: string; children: ReactNode }) {
  return (
    <main className="signin">
      <div className="signin-box">
        <div className="brand" style={{ padding: 0 }}>
          <img src="/icon-192.png" alt="" width={44} height={44} style={{ borderRadius: 12 }} />
          <div style={{ display: 'flex', flexDirection: 'column' }}>
            <span className="brand-name" style={{ fontSize: 28 }}>
              Dashuri
            </span>
            <span className="brand-sub">Admin</span>
          </div>
        </div>
        <section className="card" style={{ padding: 28, gap: 20 }}>
          <div>
            <h1 className="serif" style={{ fontSize: 34, lineHeight: 1.1 }}>
              {title}
            </h1>
            <p className="lede" style={{ lineHeight: 1.5 }}>
              {lede}
            </p>
          </div>
          {children}
        </section>
        <p className="small muted" style={{ lineHeight: 1.5, margin: 0 }}>
          Dashuri Admin accounts are separate from Dashuri app accounts. Every action is written to the audit log.
        </p>
      </div>
    </main>
  );
}

const form = { display: 'flex', flexDirection: 'column', gap: 14 } as const;

export function CodeInput({ value, onChange, label }: { value: string; onChange: (v: string) => void; label: string }) {
  return (
    <div className="field">
      <label htmlFor="code">{label}</label>
      <input
        id="code"
        className="code-input"
        inputMode="numeric"
        autoComplete="one-time-code"
        maxLength={6}
        value={value}
        onChange={(e) => onChange(e.target.value.replace(/\D/g, ''))}
        autoFocus
      />
    </div>
  );
}

export function SignIn() {
  const { signIn, verifyCode, notice, status } = useAuth();
  const [challenge, setChallenge] = useState<string | null>(null);
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const run = async (fn: () => Promise<void>) => {
    setError(null);
    setBusy(true);
    try {
      await fn();
    } catch (err) {
      setError(signInError(err));
    } finally {
      setBusy(false);
    }
  };

  const submitPassword = (e: FormEvent) => {
    e.preventDefault();
    if (!email.trim() || !password) {
      setError('Enter your email and password.');
      return;
    }
    void run(async () => {
      setChallenge(await signIn(email.trim(), password));
      setPassword('');
    });
  };

  const submitCode = (e: FormEvent) => {
    e.preventDefault();
    if (!/^\d{6}$/.test(code)) {
      setError('Enter the 6-digit code from your authenticator app.');
      return;
    }
    void run(async () => {
      try {
        await verifyCode(challenge!, code);
      } catch (err) {
        setCode('');
        // The challenge has expired or was used up: start again.
        if ((err as { code?: string }).code === 'challenge_expired') setChallenge(null);
        throw err;
      }
    });
  };

  const waiting = busy || status === 'checking';
  return (
    <AuthFrame
      title={challenge ? 'Enter your code' : 'Sign in'}
      lede={
        challenge
          ? 'Open your authenticator app and enter the 6-digit code for Dashuri Admin.'
          : 'Sign in with your Dashuri Admin email and password.'
      }
    >
      {notice && !error && <Banner tone="warn">{notice}</Banner>}
      {error && <Banner tone="error">{error}</Banner>}
      {!challenge ? (
        <form onSubmit={submitPassword} style={form} noValidate>
          <div className="field">
            <label htmlFor="email">Email</label>
            <input id="email" type="email" autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} autoFocus />
          </div>
          <div className="field">
            <label htmlFor="password">Password</label>
            <input id="password" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </div>
          <button type="submit" className="btn btn-primary btn-tall" disabled={waiting}>
            {waiting ? 'Checking…' : 'Continue'}
          </button>
        </form>
      ) : (
        <form onSubmit={submitCode} style={form} noValidate>
          <CodeInput value={code} onChange={setCode} label="Authenticator code" />
          <button type="submit" className="btn btn-primary btn-tall" disabled={waiting}>
            {waiting ? 'Checking…' : 'Sign in'}
          </button>
          <button
            type="button"
            className="btn btn-ghost"
            style={{ alignSelf: 'flex-start' }}
            onClick={() => {
              setChallenge(null);
              setCode('');
              setError(null);
            }}
          >
            Back
          </button>
        </form>
      )}
      <p className="small muted" style={{ margin: 0 }}>
        Lost your phone or forgot your password? Ask the owner to reset your account.
      </p>
    </AuthFrame>
  );
}
