import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode, type PointerEvent as RPointerEvent } from 'react';

/**
 * Full-screen viewer for review media, inside the app (no new browser tab):
 * photos zoom (wheel, pinch, double-tap, buttons) and pan by dragging;
 * videos play with sound, seek, fullscreen and speed. Arrow keys or the
 * side buttons move through a gallery; Esc closes.
 */
export interface MediaItem {
  kind: 'image' | 'video';
  url: string;
  poster?: string;
  title?: string;
}

interface Open {
  items: MediaItem[];
  index: number;
}

const Ctx = createContext<(items: MediaItem[], index?: number) => void>(() => {});

/** Opens the viewer: useMedia()([{ kind: 'image', url }], 0). */
export const useMedia = () => useContext(Ctx);

export function guessKind(url: string, contentType?: string): 'image' | 'video' {
  if (contentType) return contentType.startsWith('video/') ? 'video' : 'image';
  return /\.(mp4|mov|webm|m4v)(\?|$)/i.test(url) ? 'video' : 'image';
}

export function MediaProvider({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState<Open | null>(null);
  const show = useCallback((items: MediaItem[], index = 0) => {
    if (items.length) setOpen({ items, index: Math.min(Math.max(index, 0), items.length - 1) });
  }, []);
  return (
    <Ctx.Provider value={show}>
      {children}
      {open && <Viewer open={open} onIndex={(index) => setOpen({ ...open, index })} onClose={() => setOpen(null)} />}
    </Ctx.Provider>
  );
}

const MIN = 1;
const MAX = 8;

function Viewer({ open, onIndex, onClose }: { open: Open; onIndex: (i: number) => void; onClose: () => void }) {
  const { items, index } = open;
  const item = items[index];
  const many = items.length > 1;
  const go = useCallback((d: number) => onIndex((index + d + items.length) % items.length), [index, items.length, onIndex]);
  const closeRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    const prev = document.activeElement as HTMLElement | null;
    closeRef.current?.focus();
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
      else if (many && e.key === 'ArrowRight') go(1);
      else if (many && e.key === 'ArrowLeft') go(-1);
    };
    window.addEventListener('keydown', key);
    const overflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      window.removeEventListener('keydown', key);
      document.body.style.overflow = overflow;
      prev?.focus();
    };
  }, [go, many, onClose]);

  return (
    <div className="viewer" role="dialog" aria-modal="true" aria-label={item.title ?? (item.kind === 'video' ? 'Video' : 'Photo')}>
      <div className="viewer-top">
        <span className="viewer-title">
          {item.title}
          {many && ` · ${index + 1} of ${items.length}`}
        </span>
        <button ref={closeRef} type="button" className="viewer-btn" onClick={onClose} aria-label="Close">
          ✕
        </button>
      </div>
      <div className="viewer-stage">
        {item.kind === 'image' ? <ZoomImage key={item.url} item={item} /> : <VideoPlayer key={item.url} item={item} />}
        {many && (
          <>
            <button type="button" className="viewer-btn viewer-prev" onClick={() => go(-1)} aria-label="Previous">
              ‹
            </button>
            <button type="button" className="viewer-btn viewer-next" onClick={() => go(1)} aria-label="Next">
              ›
            </button>
          </>
        )}
      </div>
    </div>
  );
}

function ZoomImage({ item }: { item: MediaItem }) {
  const [scale, setScale] = useState(1);
  const [pos, setPos] = useState({ x: 0, y: 0 });
  const [failed, setFailed] = useState(false);
  const pointers = useRef(new Map<number, { x: number; y: number }>());
  const pinch = useRef<{ dist: number; scale: number } | null>(null);

  const zoomTo = (s: number | ((cur: number) => number)) => {
    setScale((cur) => {
      const next = Math.min(MAX, Math.max(MIN, typeof s === 'function' ? s(cur) : s));
      if (next === 1) setPos({ x: 0, y: 0 });
      return next;
    });
  };

  const down = (e: RPointerEvent) => {
    (e.target as Element).setPointerCapture?.(e.pointerId);
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (pointers.current.size === 2) {
      const [a, b] = [...pointers.current.values()];
      pinch.current = { dist: Math.hypot(a.x - b.x, a.y - b.y), scale };
    }
  };
  const move = (e: RPointerEvent) => {
    const prev = pointers.current.get(e.pointerId);
    if (!prev) return;
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (pointers.current.size === 2 && pinch.current) {
      const [a, b] = [...pointers.current.values()];
      zoomTo((pinch.current.scale * Math.hypot(a.x - b.x, a.y - b.y)) / pinch.current.dist);
    } else if (pointers.current.size === 1 && scale > 1) {
      setPos((p) => ({ x: p.x + e.clientX - prev.x, y: p.y + e.clientY - prev.y }));
    }
  };
  const up = (e: RPointerEvent) => {
    pointers.current.delete(e.pointerId);
    if (pointers.current.size < 2) pinch.current = null;
  };

  if (failed) return <p className="viewer-msg">This photo could not be loaded. The link may have expired: close and open it again.</p>;
  return (
    <>
      <div
        className="viewer-zoom"
        onWheel={(e) => zoomTo((c) => c * (e.deltaY < 0 ? 1.2 : 1 / 1.2))}
        onDoubleClick={() => zoomTo((c) => (c > 1 ? 1 : 2.5))}
        onPointerDown={down}
        onPointerMove={move}
        onPointerUp={up}
        onPointerCancel={up}
        style={{ cursor: scale > 1 ? 'grab' : 'zoom-in' }}
      >
        <img
          src={item.url}
          alt={item.title ?? 'Photo under review'}
          draggable={false}
          onError={() => setFailed(true)}
          style={{ transform: `translate(${pos.x}px, ${pos.y}px) scale(${scale})` }}
        />
      </div>
      <div className="viewer-tools" role="toolbar" aria-label="Zoom">
        <button type="button" className="viewer-btn" onClick={() => zoomTo((c) => c / 1.5)} disabled={scale <= MIN} aria-label="Zoom out">
          −
        </button>
        <span className="viewer-zoom-level">{Math.round(scale * 100)}%</span>
        <button type="button" className="viewer-btn" onClick={() => zoomTo((c) => c * 1.5)} disabled={scale >= MAX} aria-label="Zoom in">
          +
        </button>
        <button type="button" className="viewer-btn viewer-wide" onClick={() => zoomTo(1)} disabled={scale === 1}>
          Fit
        </button>
      </div>
    </>
  );
}

function VideoPlayer({ item }: { item: MediaItem }) {
  const [failed, setFailed] = useState(false);
  const [rate, setRate] = useState(1);
  const ref = useRef<HTMLVideoElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.playbackRate = rate;
  }, [rate]);
  if (failed) return <p className="viewer-msg">This video could not be played. The link may have expired: close and open it again.</p>;
  return (
    <>
      <video
        ref={ref}
        className="viewer-video"
        src={item.url}
        poster={item.poster}
        controls
        autoPlay
        playsInline
        preload="auto"
        onError={() => setFailed(true)}
        aria-label={item.title ?? 'Video under review'}
      />
      <div className="viewer-tools" role="toolbar" aria-label="Playback speed">
        {[0.5, 1, 1.5, 2].map((r) => (
          <button key={r} type="button" className={`viewer-btn viewer-wide${r === rate ? ' on' : ''}`} onClick={() => setRate(r)} aria-pressed={r === rate}>
            {r}×
          </button>
        ))}
      </div>
    </>
  );
}

/** A thumbnail that opens the viewer. Video thumbnails get a play badge. */
export function MediaThumb({ items, index = 0, className, children }: { items: MediaItem[]; index?: number; className?: string; children: ReactNode }) {
  const show = useMedia();
  const item = items[index];
  return (
    <button type="button" className={`media-thumb ${className ?? ''}`} onClick={() => show(items, index)} aria-label={`${item.kind === 'video' ? 'Play' : 'Open'} ${item.title ?? (item.kind === 'video' ? 'video' : 'photo')}`}>
      {children}
      {item.kind === 'video' && (
        <span className="media-play" aria-hidden="true">
          ▶
        </span>
      )}
    </button>
  );
}
