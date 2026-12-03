-- Calls when the app goes to the background (checklist #27, founder 3 Dec
-- 2026): the app checks in once with away = true when it leaves the
-- foreground. Billing pauses at once, and the call ends and is settled if
-- the person is still away after 45 seconds.
-- away_since is when the current away spell began; null while present.
alter table calls.participant_presence
  add column if not exists away_since timestamptz;
