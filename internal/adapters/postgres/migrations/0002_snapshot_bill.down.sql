DROP INDEX IF EXISTS snapshots_bill_idx;
ALTER TABLE snapshots
    DROP CONSTRAINT IF EXISTS snapshots_eligible_published,
    DROP COLUMN IF EXISTS brief_eligible,
    DROP COLUMN IF EXISTS threshold,
    DROP COLUMN IF EXISTS bill_id;
