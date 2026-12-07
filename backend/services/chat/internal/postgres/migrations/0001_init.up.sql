CREATE TABLE threads (
    id         uuid PRIMARY KEY,
    pair_key   text UNIQUE,            -- set for direct threads: the two member ids, sorted
    last_seq   bigint NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE thread_members (
    thread_id uuid NOT NULL REFERENCES threads (id),
    user_id   text NOT NULL,
    read_seq  bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (thread_id, user_id)
);
CREATE INDEX thread_members_user ON thread_members (user_id);

-- Messages are ordered by seq within a thread (allocated under the thread row
-- lock). A money request's status is the only thing that changes afterwards.
CREATE TABLE messages (
    id              uuid PRIMARY KEY,
    thread_id       uuid   NOT NULL REFERENCES threads (id),
    seq             bigint NOT NULL,
    sender_id       text   NOT NULL,
    kind            text   NOT NULL CHECK (kind IN ('TEXT','TRANSFER_CARD','MONEY_REQUEST','BILL_PHOTO','VOICE_NOTE')),
    body            text   NOT NULL DEFAULT '',
    idempotency_key text   NOT NULL,
    amount_minor    bigint NOT NULL DEFAULT 0,
    currency        text   NOT NULL DEFAULT '',
    purpose         text   NOT NULL DEFAULT '',
    request_status  text   NOT NULL DEFAULT '' CHECK (request_status IN ('','PENDING','APPROVED','DECLINED')),
    decline_reason  text   NOT NULL DEFAULT '',
    decided_by      text   NOT NULL DEFAULT '',
    transfer_id     text   NOT NULL DEFAULT '',
    media_id        uuid,
    filename        text   NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (thread_id, seq),
    UNIQUE (thread_id, sender_id, idempotency_key)
);

-- Insert-only. Bytes live here until the write-once bucket is wired (README).
CREATE TABLE media (
    id           uuid PRIMARY KEY,
    thread_id    uuid   NOT NULL REFERENCES threads (id),
    uploader_id  text   NOT NULL,
    kind         text   NOT NULL,
    content_type text   NOT NULL,
    size_bytes   bigint NOT NULL,
    sha256       text   NOT NULL,
    data         bytea  NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
