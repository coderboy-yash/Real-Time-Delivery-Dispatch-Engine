-- +goose Up

-- An app: one platform integrating Dispatch Engine (a food-delivery app,
-- a quick-commerce app, ...). Everything else belongs to exactly one app.
CREATE TABLE apps (
    id         text PRIMARY KEY,                -- app_<random>
    name       text NOT NULL,
    kind       text NOT NULL DEFAULT 'delivery',
    settings   jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT apps_kind_valid CHECK (kind IN ('delivery', 'rides'))
);

-- API keys. Only a SHA-256 hash is stored: the key itself is shown once at
-- creation, so a database leak does not leak usable keys.
--   secret      (sk_...) server-side: create jobs, manage agents and sites
--   publishable (pk_...) browser-safe: only with a per-job tracking token
CREATE TABLE api_keys (
    id           text PRIMARY KEY,              -- key_<random>, safe to show
    app_id       text NOT NULL REFERENCES apps (id),
    kind         text NOT NULL,
    hash         bytea NOT NULL UNIQUE,         -- sha256(key)
    prefix       text NOT NULL,                 -- e.g. "sk_test_7Hq2", for recognising a key in the console
    created_at   timestamptz NOT NULL DEFAULT now(),
    revoked_at   timestamptz,
    CONSTRAINT api_keys_kind_valid CHECK (kind IN ('secret', 'publishable'))
);
CREATE INDEX api_keys_by_app ON api_keys (app_id);

-- The local sandbox app: owns every job created before apps existed, and is
-- what the ops console and the simulator use in development.
INSERT INTO apps (id, name, kind) VALUES ('app_sandbox', 'Sandbox', 'delivery');

ALTER TABLE jobs ADD COLUMN app_id text NOT NULL DEFAULT 'app_sandbox' REFERENCES apps (id);
ALTER TABLE jobs ALTER COLUMN app_id DROP DEFAULT;
CREATE INDEX jobs_by_app ON jobs (app_id, created_at DESC);

-- Idempotency keys are per app: two apps may both use "order-1042".
ALTER TABLE jobs DROP CONSTRAINT jobs_idempotency_key_key;
CREATE UNIQUE INDEX jobs_idempotency_per_app ON jobs (app_id, idempotency_key);

-- +goose Down
DROP INDEX jobs_idempotency_per_app;
ALTER TABLE jobs ADD CONSTRAINT jobs_idempotency_key_key UNIQUE (idempotency_key);
DROP INDEX jobs_by_app;
ALTER TABLE jobs DROP COLUMN app_id;
DROP TABLE api_keys;
DROP TABLE apps;
