-- Notifications, issue #62. Push tokens, each person's settings, and one
-- row per (event, person) so an event is notified once however often a
-- producer repeats it.
CREATE TABLE devices (
    id         uuid        PRIMARY KEY,
    user_id    text        NOT NULL,
    platform   text        NOT NULL CHECK (platform IN ('IOS', 'ANDROID')),
    token      text        NOT NULL CHECK (token <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    removed_at timestamptz
);
-- A token belongs to one person at a time.
CREATE UNIQUE INDEX devices_active_token ON devices (token) WHERE removed_at IS NULL;
CREATE INDEX devices_by_user ON devices (user_id) WHERE removed_at IS NULL;

CREATE TABLE preferences (
    user_id             text        PRIMARY KEY,
    locale              text        NOT NULL CHECK (locale IN ('en', 'am', 'om', 'ti')),
    push_enabled        boolean     NOT NULL,
    quiet_start_minutes integer     NOT NULL CHECK (quiet_start_minutes BETWEEN -1 AND 1439),
    quiet_end_minutes   integer     NOT NULL CHECK (quiet_end_minutes BETWEEN -1 AND 1439),
    utc_offset_minutes  integer     NOT NULL CHECK (utc_offset_minutes BETWEEN -840 AND 840),
    updated_at          timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE deliveries (
    event_id   text        NOT NULL,
    user_id    text        NOT NULL,
    kind       text        NOT NULL,
    params     jsonb       NOT NULL DEFAULT '{}',
    status     text        NOT NULL CHECK (status IN ('SENT', 'DEFERRED', 'SUPPRESSED', 'NO_DEVICE', 'FAILED', 'CLAIMED')),
    deliver_at timestamptz,
    provider   text        NOT NULL DEFAULT '',
    detail     text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, user_id)
);
CREATE INDEX deliveries_due ON deliveries (deliver_at) WHERE status = 'DEFERRED';
