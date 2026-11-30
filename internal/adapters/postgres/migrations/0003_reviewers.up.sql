-- One row per person per bill who took a review action on it (M2-08b). Like
-- signals it holds no account id: reviewer_key is HMAC(k_reviewer, account_id
-- || bill_id) and uses a different key from signal_key, so no stored value
-- joins this table to signals or to an account. The primary key makes one row
-- per person per bill; first_day is the day of the first action.
CREATE TABLE reviewers (
    reviewer_key     text    PRIMARY KEY,
    reviewer_key_ver integer NOT NULL,
    bill_id          text    NOT NULL,
    first_day        date    NOT NULL
);
CREATE INDEX reviewers_bill_idx ON reviewers (bill_id, first_day);

-- The share of reviewers of a published count, in basis points; null when the
-- count or the reviewer total of the batch is suppressed.
ALTER TABLE snapshots
    ADD COLUMN share_bp integer NULL CHECK (share_bp IS NULL OR (share_bp >= 0 AND share_bp <= 10000)),
    ADD CONSTRAINT snapshots_share_published CHECK (NOT (suppressed AND share_bp IS NOT NULL));
