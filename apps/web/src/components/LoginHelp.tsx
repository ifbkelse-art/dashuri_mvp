import { useEffect, useRef } from 'react';
import { DEMO_CODE } from '../demo/DemoApi';

const SEEN = 'dashuri-login-help-seen';

/** Information pop-up for the preview build: how to sign in. Opens once per visit; the ⓘ button reopens it. */
export function LoginHelp() {
  const ref = useRef<HTMLDialogElement>(null);
  const open = () => { const d = ref.current; if (d && !d.open) d.showModal?.(); };
  useEffect(() => {
    let seen = false;
    try { seen = sessionStorage.getItem(SEEN) === '1'; sessionStorage.setItem(SEEN, '1'); } catch { /* ignore */ }
    if (!seen) open();
  }, []);
  return (
    <>
      <button type="button" className="info-btn" onClick={open} aria-label="How to sign in" title="How to sign in">i</button>
      <dialog ref={ref} className="info-dialog" aria-labelledby="lh-title" onClick={(e) => { if (e.target === ref.current) ref.current?.close(); }}>
        <h2 id="lh-title" className="serif">How to sign in</h2>
        <p>Enter <strong>any 10-digit mobile number</strong>, then use <strong>{DEMO_CODE}</strong> as the OTP.</p>
        <p className="muted">This preview uses sample data. No SMS is sent and no real account is created.</p>
        <button className="btn" onClick={() => ref.current?.close()}>Got it</button>
      </dialog>
    </>
  );
}
