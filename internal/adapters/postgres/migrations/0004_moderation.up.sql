-- Private moderation data (M2-28): flags and a moderator's own action history.
-- Flags carry the reporter only as HMAC(k_author, account_id) beside its key
-- version; moderator actions carry the actor the same way. Neither table holds
-- an account id, and neither is readable by read-api (it links no Postgres).
CREATE TABLE flags (
    id               text    PRIMARY KEY,
    reporter_key     text    NOT NULL,
    reporter_key_ver integer NOT NULL,
    target           text    NOT NULL,
    rule             text    NOT NULL,
    day              date    NOT NULL,
    state            text    NOT NULL CHECK (state IN ('open', 'upheld', 'dismissed')),
    -- One flag per reporter and target.
    CONSTRAINT flags_one_per_reporter_target UNIQUE (reporter_key, target)
);
CREATE INDEX flags_state_idx ON flags (state, day, id);

CREATE TABLE mod_actions (
    id            text        PRIMARY KEY,
    actor_key     text        NOT NULL,
    actor_key_ver integer     NOT NULL,
    kind          text        NOT NULL CHECK (kind IN ('removal', 'suspension', 'dismissal', 'steward-note')),
    target        text        NOT NULL,
    rule          text        NOT NULL,
    at            timestamptz NOT NULL,
    undone_at     timestamptz NULL
);
CREATE INDEX mod_actions_actor_idx ON mod_actions (actor_key, at DESC, id DESC);
