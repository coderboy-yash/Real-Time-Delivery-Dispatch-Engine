-- +goose Up

-- Dispatch Engine stores no master data (docs/decisions/0010): the platform
-- sends its restaurant/store and customer details with each job, and its
-- drivers' details inside their signed tokens. The engine keeps only the
-- working state of deliveries, for a limited time.

-- Pickup and drop details travel with the job.
ALTER TABLE jobs
    ADD COLUMN pickup_name text NOT NULL DEFAULT '',  -- e.g. the restaurant's name (shown to the customer)
    ADD COLUMN pickup_ref  text NOT NULL DEFAULT '',  -- the platform's own ID for the pickup place
    ADD COLUMN drop_name   text NOT NULL DEFAULT '',
    ADD COLUMN drop_ref    text NOT NULL DEFAULT '';
UPDATE jobs j SET pickup_name = s.name, pickup_ref = coalesce(s.external_id, '')
    FROM sites s WHERE j.site_id = s.id;

DROP INDEX jobs_by_site;
ALTER TABLE jobs DROP COLUMN site_id;
DROP TABLE sites;
DROP TABLE agents;

-- Retention: deleting a finished job takes its offers and timeline with it.
ALTER TABLE offers DROP CONSTRAINT offers_job_id_fkey,
    ADD CONSTRAINT offers_job_id_fkey FOREIGN KEY (job_id) REFERENCES jobs (id) ON DELETE CASCADE;
ALTER TABLE job_history DROP CONSTRAINT job_history_job_id_fkey,
    ADD CONSTRAINT job_history_job_id_fkey FOREIGN KEY (job_id) REFERENCES jobs (id) ON DELETE CASCADE;
CREATE INDEX jobs_finished ON jobs (finished_at) WHERE finished_at IS NOT NULL;
CREATE INDEX outbox_published ON outbox (published_at) WHERE published_at IS NOT NULL;
CREATE INDEX processed_events_age ON processed_events (processed_at);

-- +goose Down
-- Restores the schema shape only; the dropped agents and sites are not recovered.
DROP INDEX processed_events_age;
DROP INDEX outbox_published;
DROP INDEX jobs_finished;
ALTER TABLE job_history DROP CONSTRAINT job_history_job_id_fkey,
    ADD CONSTRAINT job_history_job_id_fkey FOREIGN KEY (job_id) REFERENCES jobs (id);
ALTER TABLE offers DROP CONSTRAINT offers_job_id_fkey,
    ADD CONSTRAINT offers_job_id_fkey FOREIGN KEY (job_id) REFERENCES jobs (id);
CREATE TABLE agents (
    id text PRIMARY KEY, app_id text NOT NULL REFERENCES apps (id), external_id text, name text NOT NULL,
    phone text NOT NULL DEFAULT '', vehicle text NOT NULL DEFAULT 'bike', active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(), deactivated_at timestamptz);
CREATE TABLE sites (
    id text PRIMARY KEY, app_id text NOT NULL REFERENCES apps (id), external_id text, name text NOT NULL,
    address text NOT NULL DEFAULT '', lat double precision NOT NULL, lng double precision NOT NULL,
    region_id text NOT NULL, active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
ALTER TABLE jobs ADD COLUMN site_id text REFERENCES sites (id);
CREATE INDEX jobs_by_site ON jobs (site_id, created_at DESC) WHERE site_id IS NOT NULL;
ALTER TABLE jobs DROP COLUMN drop_ref, DROP COLUMN drop_name, DROP COLUMN pickup_ref, DROP COLUMN pickup_name;
