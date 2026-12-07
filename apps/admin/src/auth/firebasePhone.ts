// Firebase phone sign-in for the staff console (docs/auth/PHONE_OTP.md).
// Same flow as the mobile app and the web client: the API checks the
// number's daily SMS allowance, Firebase texts and checks the code (with an
// invisible reCAPTCHA), and the API exchanges the Firebase ID token for a
// normal Supabase session. The console never decides who is staff: the
// backend's GET /v1/admin/me does.
import { initializeApp, getApps, type FirebaseApp } from 'firebase/app';
import {
  getAuth, RecaptchaVerifier, signInWithPhoneNumber, signOut,
  type Auth, type ConfirmationResult,
} from 'firebase/auth';
import { ApiError } from '../lib/api';

export interface FirebaseWebConfig { apiKey: string; authDomain: string; projectId: string; appId: string }

/** DOM id of the (invisible) reCAPTCHA host element on the sign-in page. */
export const RECAPTCHA_CONTAINER_ID = 'recaptcha-container';

/** Maps Firebase auth error codes to messages staff can act on. */
export function firebaseError(e: unknown): ApiError {
  const code = (e as { code?: string } | null)?.code ?? '';
  switch (code) {
    case 'auth/invalid-verification-code': return new ApiError(409, 'otp_invalid', 'That code is not correct.');
    case 'auth/code-expired':
    case 'auth/session-expired':
    case 'auth/missing-verification-id': return new ApiError(409, 'otp_expired', 'That code has expired. Send a new one.');
    case 'auth/invalid-phone-number': return new ApiError(422, 'invalid_phone', 'Enter a valid Indian mobile number.');
    case 'auth/too-many-requests':
    case 'auth/quota-exceeded': return new ApiError(429, 'rate_limited', 'Too many attempts. Wait a few minutes and try again.');
    case 'auth/network-request-failed': return new ApiError(0, 'network', "Can't reach the sign-in service. Check your connection.");
    default: return new ApiError(503, 'otp_provider_unavailable', `Sign-in is unavailable right now (${code || 'Firebase error'}).`);
  }
}

/** Texts and checks codes through Firebase. */
export interface PhoneVerifier {
  send(e164: string): Promise<void>;
  /** Returns the Firebase ID token for the verified number. */
  verify(e164: string, code: string): Promise<string>;
  signOut(): Promise<void>;
}

export class FirebasePhone implements PhoneVerifier {
  private readonly auth: Auth;
  private verifier: RecaptchaVerifier | null = null;
  private readonly pending = new Map<string, ConfirmationResult>();

  constructor(config: FirebaseWebConfig) {
    const app: FirebaseApp = getApps()[0] ?? initializeApp(config);
    this.auth = getAuth(app);
  }

  async send(e164: string): Promise<void> {
    try {
      // A fresh invisible reCAPTCHA per send; Firebase requires one.
      this.verifier?.clear();
      this.verifier = new RecaptchaVerifier(this.auth, RECAPTCHA_CONTAINER_ID, { size: 'invisible' });
      this.pending.set(e164, await signInWithPhoneNumber(this.auth, e164, this.verifier));
    } catch (e) {
      throw firebaseError(e);
    }
  }

  async verify(e164: string, code: string): Promise<string> {
    const confirmation = this.pending.get(e164);
    if (!confirmation) throw new ApiError(409, 'otp_expired', 'No code was sent to this number. Send a new one.');
    try {
      const cred = await confirmation.confirm(code);
      const token = await cred.user.getIdToken(true);
      this.pending.delete(e164);
      return token;
    } catch (e) {
      throw firebaseError(e);
    }
  }

  /** Drops Firebase's own session once the API has issued ours. */
  async signOut(): Promise<void> {
    try { await signOut(this.auth); } catch { /* nothing to clean up */ }
  }
}

/** POSTs to a public (no bearer) API endpoint; throws ApiError on failure. */
export async function postPublic<T>(apiBaseUrl: string, path: string, body: unknown, http: typeof fetch = (...a) => fetch(...a)): Promise<T> {
  let res: Response;
  try {
    res = await http(apiBaseUrl + path, {
      method: 'POST',
      headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, 'network', "Can't reach the server. Check your connection and try again.");
  }
  let json: unknown = null;
  try { json = await res.json(); } catch { json = null; }
  if (!res.ok) {
    const p = (json ?? {}) as { rule?: string; code?: string; title?: string; detail?: string };
    throw new ApiError(res.status, p.rule ?? p.code ?? String(res.status), p.detail ?? p.title ?? `HTTP ${res.status}`);
  }
  return json as T;
}
