ALTER TABLE snapshots
    DROP CONSTRAINT IF EXISTS snapshots_share_published,
    DROP COLUMN IF EXISTS share_bp;
DROP TABLE IF EXISTS reviewers;
