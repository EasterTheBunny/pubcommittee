-- Private SQL of the write side (architecture § SQL). No column holds a raw
-- provider subject, email, IP address, or provider name. Every HMAC value has a
-- key-version column beside it so a re-keying job can find old results.
-- Days are date columns, not timestamps.

CREATE TABLE accounts (
    id           text PRIMARY KEY,
    created_on   date    NOT NULL,
    tier         integer NOT NULL CHECK (tier >= 0),
    display_name text    NOT NULL CHECK (display_name <> ''),
    us_at_signup boolean NOT NULL,
    status       text    NOT NULL CHECK (status IN ('active', 'suspended'))
);

CREATE TABLE identities (
    provider        text    NOT NULL,
    subject_hmac    text    NOT NULL,
    subject_key_ver integer NOT NULL,
    account_id      text    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    PRIMARY KEY (provider, subject_hmac)
);
CREATE INDEX identities_account_idx ON identities (account_id);

-- The primary key on signal_key is what makes one signal per person per item.
-- The table holds no account id.
CREATE TABLE signals (
    signal_key     text    PRIMARY KEY,
    signal_key_ver integer NOT NULL,
    item_kind      text    NOT NULL,
    item_id        text    NOT NULL,
    value          text    NOT NULL CHECK (value IN ('support', 'oppose')),
    tier_at_signal integer NOT NULL CHECK (tier_at_signal >= 0),
    created_day    date    NOT NULL,
    withdrawn      boolean NOT NULL DEFAULT false
);
CREATE INDEX signals_item_idx ON signals (item_kind, item_id, created_day) WHERE NOT withdrawn;
CREATE INDEX signals_item_key_idx ON signals (item_kind, item_id, signal_key);

CREATE TABLE my_signals (
    account_id      text    PRIMARY KEY,
    items_encrypted bytea   NOT NULL,
    key_ver         integer NOT NULL
);

-- No account id: shown to stewards without names, deleted with the request.
CREATE TABLE request_reasons (
    signal_key     text    PRIMARY KEY,
    signal_key_ver integer NOT NULL,
    jurisdiction   text    NOT NULL,
    session        text    NOT NULL,
    bill_type      text    NOT NULL,
    bill_number    integer NOT NULL,
    reason         text    NOT NULL,
    created_day    date    NOT NULL
);
CREATE INDEX request_reasons_bill_idx ON request_reasons (jurisdiction, session, bill_type, bill_number, signal_key);

CREATE TABLE push_subscriptions (
    id                 text    PRIMARY KEY,
    account_id         text    NOT NULL,
    endpoint_encrypted bytea   NOT NULL,
    endpoint_key_ver   integer NOT NULL,
    keys_encrypted     bytea   NOT NULL,
    keys_key_ver       integer NOT NULL,
    created_day        date    NOT NULL,
    last_ok_day        date    NOT NULL
);
CREATE INDEX push_subscriptions_account_idx ON push_subscriptions (account_id);

CREATE TABLE notify_state (
    account_id        text PRIMARY KEY,
    last_event_cursor text NOT NULL,
    last_read_cursor  text NOT NULL
);

-- Write-once per (item, batch).
CREATE TABLE snapshots (
    item_kind       text        NOT NULL,
    item_id         text        NOT NULL,
    batch           timestamptz NOT NULL,
    published_count integer     NOT NULL CHECK (published_count >= 0),
    suppressed      boolean     NOT NULL,
    PRIMARY KEY (item_kind, item_id, batch)
);

CREATE TABLE roles (
    id         text        PRIMARY KEY,
    account_id text        NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    role       text        NOT NULL,
    scope      text        NOT NULL,
    granted_by text        NOT NULL,
    start_at   timestamptz NOT NULL,
    end_at     timestamptz,
    CHECK (end_at IS NULL OR end_at > start_at)
);
CREATE INDEX roles_account_idx ON roles (account_id, start_at, id);
CREATE INDEX roles_role_idx ON roles (role, id);

-- id_hash is SHA-256 of the cookie value, so a copy of the table holds no usable session id.
CREATE TABLE sessions (
    id_hash    text        PRIMARY KEY,
    account_id text        NOT NULL,
    csrf_token text        NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    CHECK (expires_at > created_at)
);
CREATE INDEX sessions_account_idx ON sessions (account_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);
