import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { AuthContext } from '../auth/AuthContext';
import { DEMO_CODE, DemoApi } from './DemoApi';

/** Frontend-only sign-in for the demo build: any 10-digit number, fixed code. No server is involved. */
export function DemoAuthProvider({ children }: { children: ReactNode }) {
  const api = useMemo(() => new DemoApi(), []);
  const [signedIn, setSignedIn] = useState(api.isSignedIn());
  useEffect(() => { setSignedIn(api.isSignedIn()); }, [api]);

  const value = {
    status: signedIn ? ('ready' as const) : ('signed_out' as const),
    api,
    myId: signedIn ? 'demo-user' : null,
    sendCode: async (phone: string) => {
      if (phone.replace(/\D/g, '').replace(/^91(?=\d{10}$)/, '').length !== 10) throw new Error('invalid number');
    },
    verifyCode: async (_phone: string, code: string) => {
      if (code.trim() !== DEMO_CODE) throw new Error('invalid code');
      api.signIn(); setSignedIn(true);
    },
    signOut: async () => { api.signOut(); setSignedIn(false); },
  };
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function resetDemo() {
  new DemoApi().reset();
  window.location.assign('/app/');
}
