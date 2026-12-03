-- Diamond package prices are final (founder, 2 Dec 2026). Production was set
-- by hand on 2 Dec; this makes every new or restored database match, so the
-- app's "Prices are provisional" notice never shows (checklist #24).
update economy.diamond_packages set provisional = false where provisional;
alter table economy.diamond_packages alter column provisional set default false;
