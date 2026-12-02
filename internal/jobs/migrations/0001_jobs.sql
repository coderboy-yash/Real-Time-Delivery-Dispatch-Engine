-- +goose Up

-- A job: move something (or someone) from a pickup point to a drop point.
CREATE TABLE jobs (
    id               uuid PRIMARY KEY,
    idempotency_key  text UNIQUE,              -- retried API calls return the same job
    source           text NOT NULL DEFAULT 'api',  -- api | console | simulator
    status           text NOT NULL,
    pickup_lat       double precision NOT NULL,
    pickup_lng       double precision NOT NULL,
    drop_lat         double precision NOT NULL,
    drop_lng         double precision NOT NULL,
    region_id        text NOT NULL,             -- zone of the pickup; Kafka key
    route_polyline   text,                      -- pickup -> drop road shape (polyline6)
    route_distance_m integer,
    route_duration_s integer,
    rider_id         text,
    offer_id         uuid,                      -- the open offer while OFFERED
    attempts         integer NOT NULL DEFAULT 0, -- offers made so far
    pickup_eta_s     integer,                   -- assigned rider's road ETA to pickup
    created_at       timestamptz NOT NULL DEFAULT now(),
    assigned_at      timestamptz,
    picked_up_at     timestamptz,
    finished_at      timestamptz,
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT jobs_status_valid CHECK (status IN (
        'SEARCHING', 'OFFERED', 'ASSIGNED', 'AT_PICKUP', 'PICKED_UP',
        'DELIVERED', 'CANCELLED', 'UNASSIGNED'))
);

-- THE double-assignment guard: a rider can have at most one active job.
-- Even a bug in dispatch cannot assign the same rider twice — the database
-- rejects the second write.
CREATE UNIQUE INDEX jobs_one_active_job_per_rider
    ON jobs (rider_id)
    WHERE status IN ('ASSIGNED', 'AT_PICKUP', 'PICKED_UP');

CREATE INDEX jobs_open ON jobs (status)
    WHERE status IN ('SEARCHING', 'OFFERED', 'ASSIGNED', 'AT_PICKUP', 'PICKED_UP');
CREATE INDEX jobs_recent ON jobs (updated_at DESC);

-- An offer: "rider X, will you take job Y?" — open for a few seconds.
CREATE TABLE offers (
    id           uuid PRIMARY KEY,
    job_id       uuid NOT NULL REFERENCES jobs (id),
    rider_id     text NOT NULL,
    status       text NOT NULL,
    pickup_eta_s integer,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    answered_at  timestamptz,
    CONSTRAINT offers_status_valid CHECK (status IN ('PENDING', 'ACCEPTED', 'REJECTED', 'EXPIRED', 'WITHDRAWN'))
);

-- A rider holds at most one open offer; a job has at most one open offer.
CREATE UNIQUE INDEX offers_one_pending_per_rider ON offers (rider_id) WHERE status = 'PENDING';
CREATE UNIQUE INDEX offers_one_pending_per_job   ON offers (job_id)   WHERE status = 'PENDING';
CREATE INDEX offers_by_job ON offers (job_id, created_at);

-- Every status change, for the job timeline.
CREATE TABLE job_history (
    id      bigserial PRIMARY KEY,
    job_id  uuid NOT NULL REFERENCES jobs (id),
    status  text NOT NULL,
    detail  text NOT NULL DEFAULT '',
    at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX job_history_by_job ON job_history (job_id, id);

-- Transactional outbox: events written in the SAME transaction as the
-- change they describe; a publisher sends them to Kafka afterwards.
CREATE TABLE outbox (
    id           bigserial PRIMARY KEY,
    topic        text NOT NULL,
    key          text NOT NULL,
    payload      bytea NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);
CREATE INDEX outbox_unpublished ON outbox (id) WHERE published_at IS NULL;

-- Idempotent consumers: an event ID recorded here, in the same transaction
-- as its effect, is never applied twice.
CREATE TABLE processed_events (
    consumer     text NOT NULL,
    event_id     text NOT NULL,
    processed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer, event_id)
);

-- +goose Down
DROP TABLE processed_events;
DROP TABLE outbox;
DROP TABLE job_history;
DROP TABLE offers;
DROP TABLE jobs;
