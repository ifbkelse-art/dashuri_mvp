import { Link } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { useLoad } from '../lib/useLoad';
import { IconDiamond } from './icons';

/** Diamond balance, always one tap from the wallet (as in the app's header). */
export function BalancePill() {
  const { api } = useAuth();
  const w = useLoad(() => api.wallet(), [api]);
  return (
    <Link to="/wallet" className="pill" aria-label="Diamond balance, open wallet">
      <IconDiamond /> {w.data ? w.data.available_diamonds.toLocaleString('en-IN') : '–'}
    </Link>
  );
}
