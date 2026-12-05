-- +goose Up
-- How long the platform lets a job look for a rider before it becomes
-- UNASSIGNED (seconds). NULL: the engine's default (5 min). Food can wait
-- longer than a 10-minute grocery order.
ALTER TABLE jobs ADD COLUMN search_timeout_s int;

-- +goose Down
ALTER TABLE jobs DROP COLUMN search_timeout_s;
