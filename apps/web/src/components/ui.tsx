import type { ReactNode } from 'react';
import type { Load } from '../lib/useLoad';

export function Skeleton({ rows = 3 }: { rows?: number }) {
  return <div aria-busy="true" aria-label="Loading">{Array.from({ length: rows }, (_, i) => <div key={i} className="skeleton" />)}</div>;
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return <div className="empty"><h3 className="serif">{title}</h3>{children && <p>{children}</p>}</div>;
}

/** Loading, error (with retry) and the loaded view in one place. */
export function Async<T>({ load, rows, children }: { load: Load<T>; rows?: number; children: (d: T) => ReactNode }) {
  if (load.loading && !load.data) return <Skeleton rows={rows} />;
  if (load.error) return <div className="banner error" role="alert">{load.error} <button className="link" onClick={load.reload}>Try again</button></div>;
  return load.data ? <>{children(load.data)}</> : null;
}
