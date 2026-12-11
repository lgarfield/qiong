-- +goose Up
CREATE TABLE users (
    id uuid PRIMARY KEY,
    nickname text,
    status text NOT NULL DEFAULT 'active',
    created_at timestamptz NOT NULL,
    deleted_at timestamptz,
    CHECK (
        (status = 'active' AND deleted_at IS NULL)
        OR (status = 'deleted' AND deleted_at IS NOT NULL AND deleted_at >= created_at)
    )
);

CREATE TABLE auth_identities (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id),
    channel text NOT NULL CHECK (channel <> ''),
    subject text NOT NULL CHECK (subject <> ''),
    verified_email_key text COLLATE "C" UNIQUE CHECK (verified_email_key <> ''),
    delivery_ciphertext bytea CHECK (octet_length(delivery_ciphertext) > 0),
    created_at timestamptz NOT NULL,
    UNIQUE (channel, subject),
    CHECK (channel <> 'email' OR (verified_email_key IS NOT NULL AND delivery_ciphertext IS NOT NULL))
);
CREATE INDEX auth_identities_user_idx ON auth_identities (user_id);

CREATE TABLE auth_email_batches (
    email_key text COLLATE "C" NOT NULL CHECK (email_key <> ''),
    purpose text COLLATE "C" NOT NULL CHECK (purpose IN ('community', 'admin')),
    current_batch bigint NOT NULL DEFAULT 0 CHECK (current_batch >= 0),
    PRIMARY KEY (email_key, purpose)
);

CREATE TABLE auth_login_challenges (
    id uuid PRIMARY KEY,
    token_digest bytea NOT NULL UNIQUE CHECK (octet_length(token_digest) = 32),
    email_key text COLLATE "C" NOT NULL,
    purpose text COLLATE "C" NOT NULL,
    issued_batch bigint NOT NULL CHECK (issued_batch >= 0),
    delivery_ciphertext bytea NOT NULL CHECK (octet_length(delivery_ciphertext) > 0),
    return_to text,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at),
    consumed_at timestamptz CHECK (consumed_at >= created_at AND consumed_at < expires_at),
    FOREIGN KEY (email_key, purpose) REFERENCES auth_email_batches (email_key, purpose)
);
CREATE INDEX auth_login_challenges_batch_idx ON auth_login_challenges (email_key, purpose);
CREATE INDEX auth_login_challenges_expiry_idx ON auth_login_challenges (expires_at, id);

CREATE TABLE auth_sessions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id),
    token_digest bytea NOT NULL UNIQUE CHECK (octet_length(token_digest) = 32),
    purpose text NOT NULL CHECK (purpose IN ('community', 'admin')),
    created_at timestamptz NOT NULL,
    idle_expires_at timestamptz NOT NULL CHECK (idle_expires_at > created_at),
    absolute_expires_at timestamptz NOT NULL CHECK (absolute_expires_at >= idle_expires_at),
    revoked_at timestamptz CHECK (revoked_at >= created_at)
);
CREATE INDEX auth_sessions_user_idx ON auth_sessions (user_id, id);
CREATE INDEX auth_sessions_expiry_idx ON auth_sessions (idle_expires_at, id);

CREATE TABLE auth_email_outbox (
    id uuid PRIMARY KEY,
    challenge_id uuid NOT NULL UNIQUE REFERENCES auth_login_challenges (id),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'expired')),
    payload_ciphertext bytea CHECK (octet_length(payload_ciphertext) > 0),
    available_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    lease_token uuid,
    leased_until timestamptz,
    CHECK ((lease_token IS NULL) = (leased_until IS NULL)),
    CHECK (
        (status = 'pending' AND payload_ciphertext IS NOT NULL AND available_at < expires_at)
        OR (status IN ('sent', 'expired') AND payload_ciphertext IS NULL AND lease_token IS NULL)
    )
);
CREATE INDEX auth_email_outbox_available_idx ON auth_email_outbox (available_at, id)
    WHERE status = 'pending';
CREATE INDEX auth_email_outbox_lease_idx ON auth_email_outbox (leased_until, id)
    WHERE status = 'pending' AND leased_until IS NOT NULL;
CREATE INDEX auth_email_outbox_expiry_idx ON auth_email_outbox (expires_at, id)
    WHERE status = 'pending';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    RAISE EXCEPTION 'Email auth data must be retained. Roll back the application or use an approved database recovery.';
END;
$$;
-- +goose StatementEnd
