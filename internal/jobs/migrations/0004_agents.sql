-- +goose Up

-- Agents: an app's own riders. Each app sees and dispatches only its own.
CREATE TABLE agents (
    id             text PRIMARY KEY,              -- agt_<random>; also the rider ID everywhere else
    app_id         text NOT NULL REFERENCES apps (id),
    external_id    text,                          -- the app's own ID for this agent (optional)
    name           text NOT NULL,
    phone          text NOT NULL DEFAULT '',
    vehicle        text NOT NULL DEFAULT 'bike',
    active         boolean NOT NULL DEFAULT true,
    created_at     timestamptz NOT NULL DEFAULT now(),
    deactivated_at timestamptz,
    CONSTRAINT agents_vehicle_valid CHECK (vehicle IN ('bicycle', 'bike', 'scooter', 'car'))
);
CREATE UNIQUE INDEX agents_external_id_per_app ON agents (app_id, external_id);
CREATE INDEX agents_by_app ON agents (app_id, created_at);

-- +goose Down
DROP TABLE agents;
