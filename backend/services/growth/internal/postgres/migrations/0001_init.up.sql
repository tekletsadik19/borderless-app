CREATE TABLE referral_codes (
    user_id    text PRIMARY KEY,
    code       text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- One row per referred user: referee_id is unique, so a person can be
-- referred once, and so be rewarded for once.
CREATE TABLE referrals (
    id          uuid PRIMARY KEY,
    referrer_id text NOT NULL,
    referee_id  text NOT NULL UNIQUE,
    code        text NOT NULL,
    status      text NOT NULL CHECK (status IN ('PENDING','REWARDED','REJECTED')),
    reason      text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    settled_at  timestamptz,
    CHECK (referrer_id <> referee_id)
);
CREATE INDEX referrals_referrer ON referrals (referrer_id);
CREATE INDEX referrals_pending ON referrals (created_at) WHERE status = 'PENDING';

-- Insert-only: (referral, party) is the pay-once record of each reward.
CREATE TABLE rewards (
    referral_id  uuid   NOT NULL REFERENCES referrals (id),
    party        text   NOT NULL CHECK (party IN ('REFERRER','REFEREE')),
    user_id      text   NOT NULL,
    amount_minor bigint NOT NULL CHECK (amount_minor > 0),
    currency     text   NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (referral_id, party)
);
CREATE INDEX rewards_user ON rewards (user_id);
