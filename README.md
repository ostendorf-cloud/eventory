# eventory

Inventory and rental management for event technology, with a customer-facing rental shop.

## What it does

Event rental stock is usually tracked outside any system. Eventory is a Go API and Vue single
page application on `govue`, backed by Postgres. It identifies every physical unit, computes
availability from committed jobs and hands a confirmed job to the accounting system. See
`docs/concepts/eventory.md` for the full design.

Only the foundation exists so far: the repository baseline, database access behind repository
interfaces and the tenancy schema with row level security. The API, login, frontend and
deployment follow in the later steps of issue 2.

## Install

```sh
task setup
```

Installs the pinned toolchain (Go, dbmate, sqlc and the lint tooling) through `mise`.

## Use

There is nothing to run yet. The packages under `internal/storage` are the first layer the
service builds on.

## Configuration

The integration test and `dbmate` read one variable:

- `DATABASE_URL`: connection URL of a Postgres 18 database. The role needs the right to create
  roles and tables, because the test creates its own restricted role.

## Development

```sh
task setup
task check
```

`task check` runs every lint, build and test target one after another. `task --list` shows them
individually.

`task check` never needs a database. `task generate:check` parses `db/migrations` statically to
confirm the sqlc output in `internal/storage/postgres/sqlcgen` is up to date. The row level
security isolation test needs a real Postgres 18, so it runs separately:

```sh
dbmate up
task test:integration
```

Both commands read `DATABASE_URL`. Without it, the integration tests skip.

## Releasing

Releases are driven by [release-me](https://github.com/ostendorf-cloud/release-me). Conventional
Commits decide the version. Merging the release pull request it maintains cuts the release.
`CHANGELOG.md` is generated and never hand edited.

## License

Elastic License 2.0, see `LICENSE`.
