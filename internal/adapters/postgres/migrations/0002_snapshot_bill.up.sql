-- A snapshot names the bill of its item (a suggestion id does not say) so a
-- bill's counts can be listed, and records whether the item reached the brief
-- minimum in that batch, and the small-count threshold in force (M2-08). Existing rows read as no bill, not eligible.
ALTER TABLE snapshots
    ADD COLUMN bill_id        text    NOT NULL DEFAULT '',
    ADD COLUMN brief_eligible boolean NOT NULL DEFAULT false,
    ADD COLUMN threshold      integer NOT NULL DEFAULT 0 CHECK (threshold >= 0),
    ADD CONSTRAINT snapshots_eligible_published CHECK (NOT (suppressed AND brief_eligible));
CREATE INDEX snapshots_bill_idx ON snapshots (bill_id, batch);
