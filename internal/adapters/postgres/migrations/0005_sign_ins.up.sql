-- Sign-ins in flight (M2-27): provider, state, nonce, PKCE verifier, return
-- address, and the hash of the session to revoke when the sign-in completes
-- (the sessions table's id_hash, never the raw id). The browser
-- holds only a random key in its `__session` cookie; key_hash is SHA-256 of it,
-- so a copy of the table holds no usable cookie value. Rows expire in minutes
-- and are deleted on use and by a sweep.
CREATE TABLE sign_ins (
    key_hash    text        PRIMARY KEY,
    provider    text        NOT NULL,
    state       text        NOT NULL,
    nonce       text        NOT NULL,
    verifier    text        NOT NULL,
    next        text        NOT NULL DEFAULT '',
    old_session_hash text   NOT NULL DEFAULT '',
    expires_at  timestamptz NOT NULL
);
CREATE INDEX sign_ins_expires_idx ON sign_ins (expires_at);
