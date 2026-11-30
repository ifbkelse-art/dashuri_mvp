import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router-dom';
import { AuthContext } from '../auth/AuthContext';
import type { ApiClient } from '../lib/api';

/** Renders UI with a fake API. Tests only: the product always talks to the real API. */
export function withAuth(api: Partial<ApiClient>, ui: ReactNode, route = '/') {
  const value = { status: 'ready' as const, api: api as ApiClient, myId: 'me', sendCode: async () => {}, verifyCode: async () => {}, signOut: async () => {} };
  return <AuthContext.Provider value={value}><MemoryRouter initialEntries={[route]}>{ui}</MemoryRouter></AuthContext.Provider>;
}
