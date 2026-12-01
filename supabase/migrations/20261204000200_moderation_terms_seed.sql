-- Starter dictionary for the chat prohibited-term check (1 Dec 2026).
-- Admins manage it in the console (Moderation → Word list); this seed only
-- adds missing rows and never re-enables a term an admin switched off.
--
-- match: word   = whole word (plus s/es/ing/er/ed/y), safe for short words
--        phrase = consecutive words
--        strong = distinctive terms, also caught when split by spaces,
--                 symbols or across a sender's consecutive messages
-- Spelling variants (e.g. "fck", "phuck") are separate rows.
insert into moderation.blocked_terms (term, match, category) values
  -- English abuse
  ('fuck', 'strong', 'abuse'), ('fck', 'word', 'abuse'), ('fuk', 'word', 'abuse'), ('phuck', 'word', 'abuse'),
  ('motherfucker', 'strong', 'abuse'), ('fucker', 'strong', 'abuse'),
  ('bitch', 'strong', 'abuse'), ('bastard', 'strong', 'abuse'), ('asshole', 'strong', 'abuse'),
  ('cunt', 'strong', 'abuse'), ('slut', 'word', 'abuse'), ('whore', 'strong', 'abuse'),
  ('dickhead', 'strong', 'abuse'), ('retard', 'word', 'abuse'),
  -- masked spellings (the * splits the word into tokens)
  ('f*ck', 'phrase', 'abuse'), ('f**k', 'phrase', 'abuse'), ('b*tch', 'phrase', 'abuse'), ('sh*t', 'phrase', 'abuse'),
  -- Hindi / Hinglish abuse
  ('madarchod', 'strong', 'abuse'), ('maderchod', 'strong', 'abuse'), ('mc bc', 'phrase', 'abuse'),
  ('behenchod', 'strong', 'abuse'), ('bhenchod', 'strong', 'abuse'), ('benchod', 'strong', 'abuse'),
  ('chutiya', 'strong', 'abuse'), ('chutiye', 'strong', 'abuse'), ('bhosdike', 'strong', 'abuse'),
  ('bhosdi', 'strong', 'abuse'), ('bhosda', 'strong', 'abuse'), ('randi', 'word', 'abuse'),
  ('gaandu', 'strong', 'abuse'), ('gandu', 'word', 'abuse'), ('harami', 'word', 'abuse'),
  ('lavde', 'word', 'abuse'), ('lauda', 'word', 'abuse'), ('lund', 'word', 'sexual'), ('chut', 'word', 'sexual'),
  ('kamina', 'word', 'abuse'),
  -- Tamil / Telugu / Kannada / Malayalam abuse (common romanised forms)
  ('thevidiya', 'strong', 'abuse'), ('thevdiya', 'strong', 'abuse'), ('punda', 'word', 'abuse'),
  ('pundai', 'word', 'sexual'), ('otha', 'word', 'abuse'), ('oombu', 'word', 'sexual'),
  ('koothi', 'word', 'sexual'), ('lanja', 'word', 'abuse'), ('dengu', 'word', 'abuse'),
  ('myre', 'word', 'abuse'), ('poorimone', 'strong', 'abuse'),
  -- Sexual content
  ('cock', 'word', 'sexual'), ('pussy', 'strong', 'sexual'), ('boobs', 'word', 'sexual'),
  ('tits', 'word', 'sexual'), ('blowjob', 'strong', 'sexual'), ('handjob', 'strong', 'sexual'),
  ('masturbate', 'strong', 'sexual'), ('cum', 'word', 'sexual'), ('horny', 'word', 'sexual'), ('porn', 'word', 'sexual'),
  ('sex chat', 'phrase', 'sexual'), ('sexchat', 'strong', 'sexual'), ('video sex', 'phrase', 'sexual'),
  ('show boobs', 'phrase', 'sexual'), ('remove your clothes', 'phrase', 'sexual'), ('take off your clothes', 'phrase', 'sexual'),
  ('open your dress', 'phrase', 'sexual'), ('show your body', 'phrase', 'sexual'),
  -- Solicitation (sexual services, nudes, moving off-platform for sex)
  ('send nudes', 'phrase', 'solicitation'), ('nude video', 'phrase', 'solicitation'), ('nude pic', 'phrase', 'solicitation'),
  ('nudes', 'word', 'solicitation'), ('escort service', 'phrase', 'solicitation'), ('call girl', 'phrase', 'solicitation'),
  ('callgirl', 'strong', 'solicitation'), ('sugar daddy', 'phrase', 'solicitation'), ('hookup', 'word', 'solicitation'),
  ('one night stand', 'phrase', 'solicitation'), ('full service', 'phrase', 'solicitation'),
  -- Violence / threats
  ('i will kill you', 'phrase', 'violence'), ('kill yourself', 'phrase', 'violence'), ('kys', 'word', 'violence'),
  ('acid attack', 'phrase', 'violence'), ('i will rape', 'phrase', 'violence'), ('rape you', 'phrase', 'violence')
on conflict (term, match) do nothing;
