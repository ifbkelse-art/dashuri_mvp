import type { ReactNode } from 'react';
import { BrowserRouter, Navigate, Route, Routes, useLocation } from 'react-router-dom';
import { useAuth } from './auth/AuthContext';
import { Layout } from './components/Layout';
import { Banner, Skeleton } from './components/ui';
import type { Role } from './lib/types';
import { ArrivalPhotos } from './pages/ArrivalPhotos';
import { AuditLog } from './pages/AuditLog';
import { ReelsModeration } from './pages/ReelsModeration';
import { Finance } from './pages/Finance';
import { Activity } from './pages/finance/Activity';
import { Credits } from './pages/finance/Credits';
import { PlayReports } from './pages/finance/PlayReports';
import { PaymentDetail } from './pages/finance/PaymentDetail';
import { Payments } from './pages/finance/Payments';
import { PayoutMethods } from './pages/finance/PayoutMethods';
import { Reconciliation } from './pages/finance/Reconciliation';
import { WithdrawalDetail } from './pages/finance/WithdrawalDetail';
import { Withdrawals } from './pages/finance/Withdrawals';
import { Gifts } from './pages/Gifts';
import { HostActivation } from './pages/HostActivation';
import { HostReview } from './pages/HostReview';
import { Moderation } from './pages/Moderation';
import { Hosts } from './pages/Hosts';
import { Overview } from './pages/Overview';
import { Photos } from './pages/Photos';
import { Reports } from './pages/Reports';
import { SignIn } from './pages/SignIn';
import { Admins } from './pages/Admins';
import { Setup } from './pages/Setup';
import { MediaProvider } from './components/MediaViewer';

/** Hides a section from staff without the role. The server enforces it again. */
function Guard({ roles, children }: { roles: Role[]; children: ReactNode }) {
  const { has } = useAuth();
  if (!has(...roles)) {
    return <Banner tone="warn">Your account doesn't have access to this section.</Banner>;
  }
  return <>{children}</>;
}

export function AppRoutes() {
  const { status, isOwner } = useAuth();
  const { pathname } = useLocation();
  // A setup link always shows setup (a signed-in owner may open one to test).
  if (pathname === '/setup' && status !== 'ready') return <Setup />;
  if (status === 'loading' || status === 'checking') {
    return (
      <main className="signin">
        <div className="signin-box">
          <Skeleton rows={3} />
        </div>
      </main>
    );
  }
  if (status === 'signed_out') return <SignIn />;
  const reviewers: Role[] = ['moderator', 'admin'];
  const finance: Role[] = ['finance', 'admin'];
  return (
    <Routes>
      <Route element={<Layout />}>
        <Route index element={<Overview />} />
        <Route path="hosts" element={<Guard roles={reviewers}><Hosts /></Guard>} />
        <Route path="hosts/:hostId/verification" element={<Guard roles={reviewers}><HostReview /></Guard>} />
        <Route path="hosts/:userId/activation" element={<Guard roles={reviewers}><HostActivation /></Guard>} />
        <Route path="photos" element={<Guard roles={reviewers}><Photos /></Guard>} />
        <Route path="reports" element={<Guard roles={reviewers}><Reports /></Guard>} />
        <Route path="finance" element={<Guard roles={finance}><Finance /></Guard>} />
        <Route path="finance/credits" element={<Guard roles={finance}><Credits /></Guard>} />
        <Route path="finance/play-reports" element={<Guard roles={finance}><PlayReports /></Guard>} />
        <Route path="finance/payments" element={<Guard roles={finance}><Payments /></Guard>} />
        <Route path="finance/payments/:orderId" element={<Guard roles={finance}><PaymentDetail /></Guard>} />
        <Route path="finance/withdrawals" element={<Guard roles={finance}><Withdrawals /></Guard>} />
        <Route path="finance/withdrawals/:id" element={<Guard roles={finance}><WithdrawalDetail /></Guard>} />
        <Route path="finance/payout-methods" element={<Guard roles={finance}><PayoutMethods /></Guard>} />
        <Route path="finance/reconciliation" element={<Guard roles={finance}><Reconciliation /></Guard>} />
        <Route path="finance/activity" element={<Guard roles={finance}><Activity /></Guard>} />
        <Route path="arrival-photos" element={<Guard roles={reviewers}><ArrivalPhotos /></Guard>} />
        <Route path="gifts" element={<Guard roles={['admin', 'finance', 'moderator']}><Gifts /></Guard>} />
        <Route path="moderation" element={<Guard roles={reviewers}><Moderation /></Guard>} />
        <Route path="reels" element={<Guard roles={reviewers}><ReelsModeration /></Guard>} />
        <Route path="audit" element={<Guard roles={['admin']}><AuditLog /></Guard>} />
        <Route path="admins" element={isOwner ? <Admins /> : <Banner tone="warn">Only the owner can manage admins.</Banner>} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  );
}

export function App() {
  return (
    <BrowserRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
      <MediaProvider>
        <AppRoutes />
      </MediaProvider>
    </BrowserRouter>
  );
}
