-- Independent feed lifecycle flags. Paused and archived stop scheduling; archive also freezes
-- automatic retention cleanup. Unpublished disables public RSS/OPML/enclosure access while
-- keeping media and history. saved_opml is NULL until a preference is saved, so false is a real
-- saved preference. retired_at and deleting_at keep their P7-4/P7-5 meaning.
ALTER TABLE feeds ADD COLUMN paused_at TEXT NOT NULL DEFAULT '';
ALTER TABLE feeds ADD COLUMN archived_at TEXT NOT NULL DEFAULT '';
ALTER TABLE feeds ADD COLUMN unpublished_at TEXT NOT NULL DEFAULT '';
ALTER TABLE feeds ADD COLUMN saved_opml INTEGER;
