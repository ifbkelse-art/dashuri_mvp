import { NavLink, Outlet } from 'react-router-dom';
import { LegalFooter } from './LegalFooter';
import { BalancePill } from './BalancePill';
import { IconDiscover, IconMessages, IconProfile, IconWallet } from './icons';

const tabs = [
  { to: '/', label: 'Discover', end: true, icon: <IconDiscover /> },
  { to: '/messages', label: 'Messages', icon: <IconMessages /> },
  { to: '/wallet', label: 'Wallet', icon: <IconWallet /> },
  { to: '/profile', label: 'Profile', icon: <IconProfile /> },
];

export function Layout() {
  return (
    <div className="shell">
      <nav className="nav" aria-label="Main">
        <div className="brand serif">Dashuri</div>
        {tabs.map((t) => (
          <NavLink key={t.to} to={t.to} end={t.end} className={({ isActive }) => (isActive ? 'tab on' : 'tab')}>
            {t.icon}<span>{t.label}</span>
          </NavLink>
        ))}
      </nav>
      <div className="main">
        <header className="topbar"><span className="brand-m serif">Dashuri</span><BalancePill /></header>
        <main className="content"><Outlet /><LegalFooter /></main>
      </div>
    </div>
  );
}
