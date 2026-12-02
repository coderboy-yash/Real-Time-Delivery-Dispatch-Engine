# 0002 — PostgreSQL without PostGIS (for now)

Status: accepted · Phase 0

## Context

The plan listed PostgreSQL + PostGIS. The official `postgis/postgis` image has
no native ARM64 build, so on Apple Silicon it runs under emulation (slower,
more memory).

## Decision

Use the official `postgres:17-alpine` image (native ARM64). Store locations
as plain latitude/longitude columns.

## Why

- Live "who is near this point?" queries run in **Valkey** (GEOSEARCH), not
  PostgreSQL.
- PostgreSQL's job here is **transactions**: orders, the outbox, assignments,
  region epochs. None of that needs spatial SQL.
- Adding a component only because it looks good on a resume goes against the
  project's rules.

## When to revisit

If a real need appears (for example, delivery zones stored as polygons and
queried with `ST_Contains`), switch to a multi-arch PostGIS image. It is the
same PostgreSQL, so the schema and code stay the same.
