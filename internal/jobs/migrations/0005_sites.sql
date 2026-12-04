-- +goose Up

-- Sites: an app's fixed pickup points — restaurants, dark stores,
-- warehouses. A job's pickup is either a site or any coordinates.
CREATE TABLE sites (
    id          text PRIMARY KEY,                 -- site_<random>
    app_id      text NOT NULL REFERENCES apps (id),
    external_id text,                             -- the app's own ID (optional)
    name        text NOT NULL,
    address     text NOT NULL DEFAULT '',
    lat         double precision NOT NULL,
    lng         double precision NOT NULL,
    region_id   text NOT NULL,
    active      boolean NOT NULL DEFAULT true,    -- archived sites take no new jobs
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX sites_external_id_per_app ON sites (app_id, external_id);
CREATE INDEX sites_by_app ON sites (app_id, created_at);

ALTER TABLE jobs ADD COLUMN site_id text REFERENCES sites (id);
CREATE INDEX jobs_by_site ON jobs (site_id, created_at DESC) WHERE site_id IS NOT NULL;

-- +goose Down
DROP INDEX jobs_by_site;
ALTER TABLE jobs DROP COLUMN site_id;
DROP TABLE sites;
