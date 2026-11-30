import { useCallback, useEffect, useState } from 'react';
import { describeError } from './api';

export interface Load<T> { data: T | null; error: string | null; loading: boolean; reload: () => void }

export function useLoad<T>(fn: () => Promise<T>, deps: unknown[]): Load<T> {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [n, setN] = useState(0);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const run = useCallback(fn, deps);
  useEffect(() => {
    let alive = true;
    setLoading(true); setError(null);
    run().then((d) => { if (alive) { setData(d); setLoading(false); } })
      .catch((e) => { if (alive) { setError(describeError(e)); setLoading(false); } });
    return () => { alive = false; };
  }, [run, n]);
  return { data, error, loading, reload: () => setN((x) => x + 1) };
}
