CREATE TABLE scans (
    id             UUID PRIMARY KEY,
    repository     TEXT NOT NULL,
    scanned_at     TIMESTAMPTZ NOT NULL,
    file_count     INT NOT NULL CHECK (file_count > 0),
    resource_count INT NOT NULL CHECK (resource_count >= 0)
);

CREATE TABLE violations (
    scan_id  UUID NOT NULL REFERENCES scans (id),
    position INT NOT NULL, -- order of the violation within its scan
    rule_id  TEXT NOT NULL,
    severity TEXT NOT NULL CHECK (severity IN ('LOW', 'MEDIUM', 'HIGH', 'CRITICAL')),
    file     TEXT NOT NULL,
    line     INT NOT NULL,
    resource TEXT NOT NULL,
    message  TEXT NOT NULL,
    PRIMARY KEY (scan_id, position)
);

-- One row per used Idempotency-Key: a retried request returns the scan it started.
-- The key is claimed before its scan is saved, in the same transaction, hence the deferred check.
CREATE TABLE idempotency_keys (
    user_id      BIGINT NOT NULL,
    key          TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    scan_id      UUID NOT NULL REFERENCES scans (id) DEFERRABLE INITIALLY DEFERRED,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, key)
);

-- Events saved together with the scan and delivered later by the relay (transactional outbox).
-- An event is pending until it is delivered or rejected for good.
CREATE TABLE outbox (
    id              UUID PRIMARY KEY,
    type            TEXT NOT NULL,
    payload         JSONB NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    attempts        INT NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_error      TEXT,
    delivered_at    TIMESTAMPTZ,
    rejected_at     TIMESTAMPTZ
);

CREATE INDEX outbox_pending_idx ON outbox (next_attempt_at, created_at)
    WHERE delivered_at IS NULL AND rejected_at IS NULL;
