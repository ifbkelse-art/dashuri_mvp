// Shapes of the existing Dashuri API (api/openapi/dashuri.v1.yaml). No new endpoints.
export interface AccountStatus {
  user_id: string; age_eligible: boolean; is_host: boolean; restriction: string | null;
  profile_complete?: boolean; rules_accepted?: boolean; host_state?: string | null;
}
export const RULES_VERSION = '2026-11'; // accounts.CurrentRulesVersion on the server
export interface City { id: string; name: string; state: string }
export interface Profile {
  user_id: string; display_name: string; bio: string | null; languages: string[]; photo_urls: string[];
  is_host: boolean; level: number; gender?: string | null; city?: City | null;
}
export interface ProfileUpdate { display_name?: string; bio?: string; languages?: string[]; gender?: string; city_id?: string | null }
export interface AgeStatus { eligible: boolean; method?: string | null }
export interface Consents { analytics: boolean; marketing: boolean; updated_at?: string }
export interface MessagingPrivacy { who_can_message: 'everyone' | 'past_call_partners' }
export interface ChatMessage {
  id: string; conversation_id: string; sender_id: string; body: string; sent_at: string;
  kind?: 'text' | 'gift'; context?: 'chat' | 'call'; read_by_peer?: boolean;
}
export interface BlockedUser { user_id: string; display_name: string; blocked_at: string }
export type ReportCategory = 'nudity' | 'sexual_content' | 'minor_safety' | 'harassment' | 'spam_or_scam' | 'fake_profile' | 'other';
export interface HostDetail extends HostCard { bio: string | null; photo_urls: string[] }
export interface HostCard {
  user_id: string; display_name: string; photo_url: string | null; languages: string[]; level: number;
  rate_per_minute: number; availability: string; city: string | null; age: number | null; is_verified: boolean;
}
export interface WalletSummary {
  purchased_diamonds: number; promotional_diamonds: number; reserved_diamonds: number; available_diamonds: number;
  beans_on_hold: number; beans_available: number; beans_pending_payout: number;
}
export interface WalletEntry { id: string; currency: string; kind: string; amount: number; created_at: string; reference: string | null }
export interface DiamondPackageItem {
  product_id: string; diamonds: number; price_paise: number; label: string; badge?: string | null; provisional?: boolean;
  /** What paying on the web credits (Economy V2); `diamonds` is the Google Play amount. */
  direct_diamonds?: number;
}
export interface PackageList {
  items: DiamondPackageItem[]; rails: string[];
  /** Present only while the server accepts website (Razorpay, channel `web`) orders: RAZORPAY_WEB_CHECKOUT_ENABLED. */
  direct_checkout?: { bonus_bps: number } | null;
}
/** A Razorpay order (POST/GET /v1/purchases/orders). Never contains a secret: key_id is Razorpay's public key id. */
export interface GatewayOrder {
  order_id: string; provider: string; provider_order_id: string; key_id: string; product_id: string;
  amount_paise: number; currency: string; diamonds: number; environment: string;
  state: 'created' | 'credited' | 'failed' | 'expired'; refund_state: string; channel: string;
  diamonds_credited: number; checkout_name: string; description: string; contact?: string;
}
/** Razorpay Checkout's success response, passed to the server for verification (never trusted on its own). */
export interface CheckoutSuccess { provider_order_id: string; provider_payment_id: string; provider_signature: string }
export interface PurchaseHistoryItem {
  purchase_id: string; product_id: string; diamonds: number; price_paise: number | null; rail: string;
  state: 'credited' | 'reversed' | 'pending' | 'rejected'; order_id: string | null; created_at: string; refund_state: string | null;
}
export interface Conversation {
  id: string; peer_user_id: string; peer_display_name: string; last_message_preview: string | null; unread_count: number; updated_at: string;
}
export interface Page<T> { items: T[]; next_cursor?: string | null }
