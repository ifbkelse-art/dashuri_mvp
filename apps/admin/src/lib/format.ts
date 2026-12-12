const IST = 'Asia/Kolkata';

export function formatDateTime(iso: string | null | undefined): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '—';
  return d.toLocaleString('en-IN', { timeZone: IST, day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
}

export function timeAgo(iso: string, now: Date = new Date()): string {
  const s = Math.max(0, Math.round((now.getTime() - new Date(iso).getTime()) / 1000));
  if (s < 60) return 'just now';
  const m = Math.round(s / 60);
  if (m < 60) return `${m} min ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h} h ago`;
  const days = Math.round(h / 24);
  return days === 1 ? 'yesterday' : `${days} days ago`;
}

export function formatNumber(n: number): string {
  return new Intl.NumberFormat('en-IN').format(n);
}

export function formatRupeesFromPaise(paise: number): string {
  return new Intl.NumberFormat('en-IN', { style: 'currency', currency: 'INR', maximumFractionDigits: 2 }).format(paise / 100);
}

/** "host.kyc_approved" → "Host kyc approved" for the audit list. */
export function humanizeAction(action: string): string {
  const s = action.replace(/[._]/g, ' ').trim();
  return s.charAt(0).toUpperCase() + s.slice(1);
}

/**
 * Call price per minute by level (Economy V2, 10 Dec 2026): L1–L5 =
 * 600 / 900 / 1,200 / 1,800 / 2,400 Diamonds; above level 5 counts as L5.
 * Hosts can't set their own price, and verification doesn't change it.
 * Mirrors backend economy.Rules.LevelPrices (the server is authoritative).
 */
export const LEVEL_PRICES = [600, 900, 1200, 1800, 2400] as const;
export function levelPrice(level: number): number {
  return LEVEL_PRICES[Math.min(Math.max(level, 1), LEVEL_PRICES.length) - 1];
}

/** Unverified hosts may take this many connected calls in their lifetime, then are hidden until verified. */
export const UNVERIFIED_CALL_LIMIT = 5;

/** Payout processing fee on withdrawals (PAYOUT_FEE_BPS=500 in production). */
export const PAYOUT_FEE_PERCENT = 5;

/** Age on a date in whole years from YYYY-MM-DD (the server re-checks 18+ authoritatively). */
export function ageOn(dob: string, today = new Date()): number {
  const [y, m, d] = dob.split('-').map(Number);
  if (!y || !m || !d) return NaN;
  let age = today.getFullYear() - y;
  if (today.getMonth() + 1 < m || (today.getMonth() + 1 === m && today.getDate() < d)) age--;
  return age;
}

/** Gender chosen at sign-up; locked afterwards (server answers 409 gender_locked). */
export const genderLabels: Record<string, string> = {
  man: 'Man',
  woman: 'Woman',
  non_binary: 'Non-binary',
  prefer_not_to_say: 'Prefers not to say',
};

/** "26 · Woman", "26", "Woman" or "—" for tables and headers. */
export function ageGender(age: number | null | undefined, gender: string | null | undefined): string {
  const parts = [age != null ? String(age) : null, gender ? genderLabels[gender] ?? gender : null].filter(Boolean);
  return parts.length ? parts.join(' · ') : '—';
}

/** "message_rejected" → "Message rejected" for raw enums shown to staff. */
export function labelize(v: string | null | undefined): string {
  if (!v) return '—';
  const s = v.replace(/_/g, ' ');
  return s.charAt(0).toUpperCase() + s.slice(1);
}

export const verificationLabels: Record<string, string> = {
  not_applied: 'Not applied',
  submitted: 'Submitted',
  under_review: 'Under review',
  info_required: 'Info requested',
  approved: 'Verified Host',
  verified: 'Verified Host',
  rejected: 'Rejected',
  suspended: 'Suspended',
  revoked: 'Revoked',
};

export const categoryLabels: Record<string, string> = {
  nudity: 'Nudity',
  sexual_content: 'Sexual content',
  minor_safety: 'Minor safety',
  harassment: 'Harassment',
  spam_or_scam: 'Spam or scam',
  fake_profile: 'Fake profile',
  other: 'Other',
};

export const evidenceLabels: Record<string, string> = {
  face_video: 'Face verification video',
  live_photo: 'Live photo (taken in the app)',
  id_document_front: 'ID document (front)',
  id_document_back: 'ID document (back)',
};

/** Staff actions allowed from a host's verification status (mirrors backend adminTransitions). */
export const verificationActions: Record<string, ('start_review' | 'request_info' | 'approve' | 'reject' | 'under_age' | 'suspend' | 'reinstate' | 'revoke')[]> = {
  submitted: ['start_review', 'request_info', 'reject', 'under_age'],
  under_review: ['approve', 'request_info', 'reject', 'under_age'],
  info_required: ['reject', 'under_age'],
  verified: ['suspend', 'revoke'],
  suspended: ['reinstate', 'revoke'],
};

export const reasonRequired = new Set(['reject', 'under_age', 'suspend', 'reinstate', 'revoke']);
