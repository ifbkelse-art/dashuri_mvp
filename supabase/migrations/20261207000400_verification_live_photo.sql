-- Verified Host asks for a face video and a live photo, compared by staff;
-- ID documents are no longer collected (founder, 7 Dec 2026). The old ID
-- kinds stay allowed so existing rows remain valid until they are purged.
alter table hosting.verification_evidence
  drop constraint if exists verification_evidence_kind_check;
alter table hosting.verification_evidence
  add constraint verification_evidence_kind_check
  check (kind in ('face_video','live_photo','id_document_front','id_document_back'));
