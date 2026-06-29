# SQLite (not Postgres) as the database

The petition site is read-heavy, low-write, and runs as a single process on a single VPS, so SQLite in WAL mode is sufficient and removes an entire moving part (no DB server to install, secure, tune, or run out of connections) — directly serving the "simplest thing that works" goal. Postgres would only earn its keep with multiple app servers or Postgres-specific features, neither of which apply.

## Consequences

- The app is pinned to one machine by design (SQLite is a local file); horizontal scaling is not an option without revisiting this.
- The single VPS disk is a single point of failure for irreplaceable, legally meaningful signature data, so off-server backup via **Litestream** is mandatory, not optional.
