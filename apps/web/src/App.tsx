import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom';
import { useAuth } from './auth/AuthContext';
import { Layout } from './components/Layout';
import { Skeleton } from './components/ui';
import { SignIn } from './pages/SignIn';
import { Discover } from './pages/Discover';
import { Messages } from './pages/Messages';
import { Wallet } from './pages/Wallet';
import { Buy } from './pages/Buy';
import { BuyResult } from './pages/BuyResult';
import { Profile } from './pages/Profile';
import { HostPage } from './pages/HostPage';
import { Thread } from './pages/Thread';
import { AccountSettings, BlockedUsers, EditProfile, PrivacySettings } from './pages/Settings';
import { Gate } from './components/Gate';
import { DemoCheckout } from './pages/DemoCheckout';

export function App() {
  const { status } = useAuth();
  if (status === 'loading') return <main className="signin"><Skeleton rows={2} /></main>;
  if (status === 'signed_out') return <SignIn />;
  return (
    <BrowserRouter basename="/app">
      <Routes>
        <Route element={<Gate><Layout /></Gate>}>
          <Route index element={<Discover />} />
          <Route path="host/:id" element={<HostPage />} />
          <Route path="messages" element={<Messages />} />
          <Route path="messages/:id" element={<Thread />} />
          <Route path="wallet" element={<Wallet />} />
          <Route path="buy" element={<Buy />} />
          <Route path="buy/result" element={<BuyResult />} />
          <Route path="buy/demo/:orderId" element={<DemoCheckout />} />
          <Route path="profile" element={<Profile />} />
          <Route path="profile/edit" element={<EditProfile />} />
          <Route path="profile/privacy" element={<PrivacySettings />} />
          <Route path="profile/blocked" element={<BlockedUsers />} />
          <Route path="profile/account" element={<AccountSettings />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    </BrowserRouter>
  );
}
