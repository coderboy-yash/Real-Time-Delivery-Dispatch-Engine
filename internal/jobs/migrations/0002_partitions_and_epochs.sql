-- +goose Up

-- The Kafka partition of the job's zone in job-events. A dispatch instance
-- that is given a partition loads exactly these jobs (docs/decisions/0007).
ALTER TABLE jobs ADD COLUMN partition integer NOT NULL DEFAULT -1;
CREATE INDEX jobs_open_by_partition ON jobs (partition)
    WHERE status IN ('SEARCHING', 'OFFERED');

-- Fencing tokens. Each time a dispatch instance is given a partition, the
-- epoch goes up by one. Owner-only writes must present the current epoch,
-- so an instance that lost the partition (e.g. after a long pause) can no
-- longer change its jobs.
CREATE TABLE partition_epochs (
    partition   integer PRIMARY KEY,
    epoch       bigint NOT NULL,
    owner       text NOT NULL,
    acquired_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE partition_epochs;
DROP INDEX jobs_open_by_partition;
ALTER TABLE jobs DROP COLUMN partition;
