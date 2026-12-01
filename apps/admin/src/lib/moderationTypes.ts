// Moderation strikes, suspensions and the chat word list
// (backend/internal/modules/moderation/strikes.go).

export type ModerationSource = 'chat' | 'in_call_chat' | 'arrival_photo' | 'video_call' | 'admin';

export interface ModerationEvent {
  id: string;
  user_id: string;
  display_name?: string | null;
  source: ModerationSource;
  category: string;
  related_type?: string | null;
  related_id?: string | null;
  strike: boolean;
  provider?: string | null;
  confidence?: number | null;
  details: Record<string, unknown>;
  enforcement?: string | null;
  created_at: string;
  reversed_at?: string | null;
  reversed_by?: string | null;
  reversal_reason?: string | null;
}

export interface StrikeSummary {
  user_id: string;
  display_name?: string | null;
  account_status: string;
  active_strikes: number;
  total_events: number;
  last_event_at?: string | null;
  suspended_at?: string | null;
  suspension_reason?: string | null;
}

export interface StrikePolicy {
  suspend_threshold: number;
  chat_strikes: boolean;
  photo_strikes: boolean;
  video_strikes: boolean;
  updated_at?: string | null;
}

export interface BlockedTerm {
  id: string;
  term: string;
  match: 'word' | 'phrase' | 'strong';
  category: string;
  enabled: boolean;
  created_at: string;
}

export const SOURCE_LABEL: Record<ModerationSource, string> = {
  chat: 'Chat',
  in_call_chat: 'In-call chat',
  arrival_photo: 'Arrival photo',
  video_call: 'Video call',
  admin: 'Staff action',
};
