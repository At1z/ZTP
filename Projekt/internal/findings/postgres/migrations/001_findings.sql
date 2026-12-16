CREATE TABLE findings (
    id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repository       TEXT NOT NULL,
    fingerprint      TEXT NOT NULL,
    rule_id          TEXT NOT NULL,
    severity         TEXT NOT NULL CHECK (severity IN ('LOW', 'MEDIUM', 'HIGH', 'CRITICAL')),
    file             TEXT NOT NULL,
    resource         TEXT NOT NULL,
    message          TEXT NOT NULL,
    status           TEXT NOT NULL CHECK (status IN ('open', 'acknowledged', 'accepted_risk', 'resolved')),
    risk_reason      TEXT,
    risk_until       TIMESTAMPTZ,
    risk_accepted_by BIGINT,
    risk_accepted_at TIMESTAMPTZ,
    first_seen       TIMESTAMPTZ NOT NULL,
    last_seen        TIMESTAMPTZ NOT NULL,
    version          BIGINT NOT NULL CHECK (version > 0),
    -- Deduplication: one finding per problem in a repository.
    CONSTRAINT findings_fingerprint_key UNIQUE (repository, fingerprint),
    -- A risk acceptance exists exactly while the status is accepted_risk.
    CONSTRAINT findings_acceptance_check CHECK (
        (status = 'accepted_risk') = (risk_reason IS NOT NULL AND risk_until IS NOT NULL
                                      AND risk_accepted_by IS NOT NULL AND risk_accepted_at IS NOT NULL)
    )
);

CREATE INDEX findings_severity_idx ON findings (severity);

-- Every received ScanCompleted event, so a redelivered event is skipped.
CREATE TABLE processed_events (
    event_id     TEXT PRIMARY KEY,
    scan_id      TEXT NOT NULL,
    repository   TEXT NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX processed_events_scan_idx ON processed_events (scan_id);

-- The latest scan applied to each repository; an older scan arriving late is not applied.
CREATE TABLE repo_scan_state (
    repository      TEXT PRIMARY KEY,
    last_scan_id    TEXT NOT NULL,
    last_scanned_at TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
