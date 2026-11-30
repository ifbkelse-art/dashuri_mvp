import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { useAuth } from '../auth/AuthContext';
import { describeError } from '../lib/api';
import type { AccountStatus } from '../lib/types';
import { Skeleton } from './ui';
import { AgeGate, CommunityRules, CreateProfile } from '../pages/Onboarding';

/** Same order as the app's route guard: age → profile → community rules. Server state decides, never the client. */
export function Gate({ children }: { children: ReactNode }) {
  const { api, signOut } = useAuth();
  const [me, setMe] = useState<AccountStatus | null>(null);
  const [err, setErr] = useState<string | null>(null);

  const load = useCallback(() => {
    setErr(null);
    api.me().then(setMe).catch((e) => setErr(describeError(e)));
  }, [api]);
  useEffect(load, [load]);

  if (err) return <main className="signin"><div className="card signin-box"><div className="banner error" role="alert">{err}</div><button className="btn" onClick={load}>Try again</button><button className="link" onClick={() => void signOut()}>Sign out</button></div></main>;
  if (!me) return <main className="signin"><Skeleton rows={2} /></main>;
  if (me.restriction === 'suspended' || me.restriction === 'banned') {
    return (
      <main className="signin"><div className="card signin-box">
        <h1 className="serif">Account {me.restriction}</h1>
        <p className="muted">Your account is {me.restriction} for breaking our community rules. You can appeal by contacting us.</p>
        <p><a href="/grievance/">Grievance and appeals</a> · <a href="/contact/">Contact support</a></p>
        <button className="btn ghost" onClick={() => void signOut()}>Sign out</button>
      </div></main>
    );
  }
  if (!me.age_eligible) return <AgeGate onDone={load} />;
  if (me.profile_complete === false) return <CreateProfile onDone={load} />;
  if (me.rules_accepted === false) return <CommunityRules onDone={load} />;
  return <>{children}</>;
}
