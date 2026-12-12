import { createContext, useCallback, useContext, useEffect, useState } from 'react';
import { NavLink, Outlet, useLocation } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';

export interface Counts {
  hosts: number | null;
  photos: number | null;
  reports: number | null;
}

const CountsCtx = createContext<{ counts: Counts; refresh: () => void; setPhotos: (n: number) => void }>({
  counts: { hosts: null, photos: null, reports: null },
  refresh: () => {},
  setPhotos: () => {},
});

export const useCounts = () => useContext(CountsCtx);

const OPEN_VERIFICATION = new Set(['submitted', 'under_review', 'info_required']);

export function Layout() {
  const { api, staff, has, signOut, isOwner } = useAuth();
  // Phone: the menu folds away and closes after each navigation.
  const [menuOpen, setMenuOpen] = useState(false);
  const { pathname } = useLocation();
  useEffect(() => setMenuOpen(false), [pathname]);
  const reviewer = has('moderator', 'admin');
  const finance = has('finance', 'admin');
  const isAdmin = has('admin');
  const [counts, setCounts] = useState<Counts>({ hosts: null, photos: null, reports: null });

  const refresh = useCallback(() => {
    if (!reviewer) return;
    // Counts are a convenience: a failure leaves the badge empty, never blocks
    // the page. The photo queue is NOT read here: opening it is an audited
    // view (photos.review_queue_viewed), so only the Photos page sets its count.
    void Promise.allSettled([api.verificationQueue(), api.hostApplications(), api.moderationQueue(), api.appeals()]).then(([v, h, m, a]) => {
      const ok = <T,>(r: PromiseSettledResult<T>) => (r.status === 'fulfilled' ? r.value : null);
      const ver = ok(v);
      const apps = ok(h);
      const mod = ok(m);
      const appeals = ok(a);
      setCounts((c) => ({
        ...c,
        hosts: ver && apps ? ver.items.filter((i) => OPEN_VERIFICATION.has(i.status)).length + apps.items.filter((a) => a.state === 'kyc_pending').length : null,
        reports: mod && appeals ? mod.items.length + appeals.items.length : null,
      }));
    });
  }, [api, reviewer]);

  // On load and after each decision only (no polling), so an idle console
  // makes no background requests.
  useEffect(() => {
    refresh();
  }, [refresh]);
  const setPhotos = useCallback((n: number) => setCounts((c) => ({ ...c, photos: n })), []);

  const badge = (n: number | null) => (n ? <span className="count">{n}</span> : null);

  return (
    <CountsCtx.Provider value={{ counts, refresh, setPhotos }}>
      <a href="#main" className="skip-link">
        Skip to content
      </a>
      <div className="shell">
        <aside className={`side${menuOpen ? ' open' : ''}`}>
          <div className="side-top">
            <div className="brand">
              <img src="/icon-192.png" alt="" width={36} height={36} style={{ borderRadius: 10 }} />
              <div style={{ display: 'flex', flexDirection: 'column' }}>
                <span className="brand-name">Dashuri</span>
                <span className="brand-sub">Admin</span>
              </div>
            </div>
            <button type="button" className="btn btn-ghost menu-btn" aria-expanded={menuOpen} aria-controls="admin-nav" onClick={() => setMenuOpen((o) => !o)}>
              {menuOpen ? 'Close' : 'Menu'}
              {!menuOpen && (counts.hosts || counts.reports) ? <span className="count">{(counts.hosts ?? 0) + (counts.reports ?? 0)}</span> : null}
            </button>
          </div>
          <nav className="nav" id="admin-nav" aria-label="Admin sections">
            <NavLink to="/" end>
              Overview
            </NavLink>
            {reviewer && (
              <>
                <span className="nav-group" aria-hidden="true">
                  Review
                </span>
                <NavLink to="/hosts">Verified Hosts {badge(counts.hosts)}</NavLink>
                <NavLink to="/photos">Profile photos {badge(counts.photos)}</NavLink>
                <NavLink to="/arrival-photos">Arrival photos</NavLink>
                <NavLink to="/reels">Reels</NavLink>
                <span className="nav-group" aria-hidden="true">
                  Safety
                </span>
                <NavLink to="/reports">Reports &amp; appeals {badge(counts.reports)}</NavLink>
                <NavLink to="/moderation">Strikes &amp; suspensions</NavLink>
              </>
            )}
            {(finance || reviewer) && (
              <span className="nav-group" aria-hidden="true">
                Money
              </span>
            )}
            {finance && <NavLink to="/finance">Finance</NavLink>}
            {(finance || reviewer) && <NavLink to="/gifts">Gifts</NavLink>}
            {(isAdmin || isOwner) && (
              <span className="nav-group" aria-hidden="true">
                Staff
              </span>
            )}
            {isAdmin && <NavLink to="/audit">Audit log</NavLink>}
            {isOwner && <NavLink to="/admins">Admins</NavLink>}
          </nav>
          <div className="who">
            <strong>{staff?.display_name ?? 'Staff'}</strong>
            <span>
              {isOwner ? 'Owner' : 'Admin'}
              {staff?.email ? ` · ${staff.email}` : ''}
            </span>
            <button type="button" className="btn btn-ghost btn-sm" style={{ marginTop: 8, alignSelf: 'flex-start' }} onClick={() => void signOut()}>
              Sign out
            </button>
          </div>
        </aside>
        <main className="main" id="main" tabIndex={-1}>
          <div className="main-inner">
            <Outlet />
          </div>
        </main>
      </div>
    </CountsCtx.Provider>
  );
}
