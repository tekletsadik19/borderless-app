CREATE TABLE users (
    id                    uuid PRIMARY KEY,
    identifier            text        NOT NULL UNIQUE,
    pin_hash              text        NOT NULL,
    language              integer     NOT NULL DEFAULT 0,
    status                text        NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'FROZEN')),
    pin_failures          integer     NOT NULL DEFAULT 0,
    locked_until          timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE otp_requests (
    id          uuid PRIMARY KEY,
    identifier  text        NOT NULL,
    code_hash   bytea       NOT NULL,
    expires_at  timestamptz NOT NULL,
    attempts    integer     NOT NULL DEFAULT 0,
    consumed    boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL
);
CREATE INDEX otp_requests_identifier_created_idx ON otp_requests (identifier, created_at DESC);

CREATE TABLE pre_auth_tokens (
    token_hash  bytea PRIMARY KEY,
    identifier  text        NOT NULL,
    is_new_user boolean     NOT NULL,
    expires_at  timestamptz NOT NULL,
    spent_at    timestamptz
);

CREATE TABLE devices (
    id           uuid PRIMARY KEY,
    user_id      uuid        NOT NULL REFERENCES users (id),
    platform     text        NOT NULL,
    display_name text        NOT NULL,
    public_key   bytea       NOT NULL UNIQUE,
    last_seen_at timestamptz NOT NULL,
    revoked_at   timestamptz
);
CREATE INDEX devices_user_idx ON devices (user_id);

CREATE TABLE sessions (
    id         uuid PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id),
    device_id  uuid        REFERENCES devices (id),
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user_idx ON sessions (user_id);
CREATE INDEX sessions_device_idx ON sessions (device_id);

CREATE TABLE refresh_tokens (
    id         uuid PRIMARY KEY,
    session_id uuid        NOT NULL REFERENCES sessions (id),
    token_hash bytea       NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    rotated_at timestamptz
);
CREATE INDEX refresh_tokens_session_idx ON refresh_tokens (session_id);

CREATE TABLE login_challenges (
    id         uuid PRIMARY KEY,
    device_id  uuid        NOT NULL REFERENCES devices (id),
    bytes      bytea       NOT NULL,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz
);
