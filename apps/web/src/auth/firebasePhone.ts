// Firebase phone sign-in for the web client (docs/auth/PHONE_OTP.md).
// Firebase texts and checks the code (with an invisible reCAPTCHA); the Go
// API checks the number's daily SMS allowance first and afterwards exchanges
// the Firebase ID token for a normal Supabase session.
import { initializeApp, getApps, type FirebaseApp } from 'firebase/app';
import {
  getAuth, RecaptchaVerifier, signInWithPhoneNumber, signOut,
  type Auth, type ConfirmationResult,
} from 'firebase/auth';
import { ApiError } from '../lib/api';

export interface FirebaseWebConfig { apiKey: string; authDomain: string; projectId: string; appId: string }

/** DOM id of the (invisible) reCAPTCHA host element on the sign-in page. */
export const RECAPTCHA_CONTAINER_ID = 'recaptcha-container';

/** Maps Firebase auth error codes to the API's codes the UI understands. */
export function firebaseError(e: unknown): ApiError {
  const code = (e as { code?: string } | null)?.code ?? '';
  switch (code) {
    case 'auth/invalid-verification-code': return new ApiError(409, 'otp_invalid', 'The code is not correct');
    case 'auth/code-expired':
    case 'auth/session-expired':
    case 'auth/missing-verification-id': return new ApiError(409, 'otp_expired', 'The code has expired');
    case 'auth/invalid-phone-number': return new ApiError(422, 'invalid_phone', 'Invalid phone number');
    case 'auth/too-many-requests':
    case 'auth/quota-exceeded': return new ApiError(429, 'rate_limited', 'Too many attempts');
    case 'auth/network-request-failed': return new ApiError(0, 'network', 'Network error');
    default: return new ApiError(503, 'otp_provider_unavailable', code || 'Firebase error');
  }
}

export class FirebasePhone {
  private readonly auth: Auth;
  private verifier: RecaptchaVerifier | null = null;
  private readonly pending = new Map<string, ConfirmationResult>();

  constructor(config: FirebaseWebConfig) {
    const app: FirebaseApp = getApps()[0] ?? initializeApp(config);
    this.auth = getAuth(app);
  }

  /** Texts a code to an E.164 number. */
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

  /** Checks the code and returns the Firebase ID token. */
  async verify(e164: string, code: string): Promise<string> {
    const confirmation = this.pending.get(e164);
    if (!confirmation) throw new ApiError(409, 'otp_expired', 'No code was sent');
    try {
      const cred = await confirmation.confirm(code);
      const token = await cred.user.getIdToken(true);
      this.pending.delete(e164);
      return token;
    } catch (e) {
      throw firebaseError(e);
    }
  }

  /** Drops Firebase's own session after the exchange. */
  async signOut(): Promise<void> {
    try { await signOut(this.auth); } catch { /* nothing to clean up */ }
  }
}
