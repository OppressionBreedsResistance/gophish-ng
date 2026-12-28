# Contributing

Issues and pull requests are welcome, in English. Leave out names, addresses and domains of real clients, also in screenshots and logs.

## Building and testing

You need Go 1.26 or newer and gcc. Node 26 is only needed for changes to the admin panel.

```bash
go build
go vet ./...
go test ./...
```

The admin panel is in `ui/` and its build in `static/ui/` is committed, see [ui/README.md](ui/README.md). After a change there:

```bash
cd ui
npm ci --ignore-scripts
npm run check && npm test && npm run build
```

`tests/smoke/` has tests in a real browser. The beginning of each file says how to run it.

## Changes

- One change per commit, with a test that fails without it.
- A new migration goes to both `db/db_sqlite3` and `db/db_mysql`. Migrations that were released are never edited.

Report security problems [in private](SECURITY.md).
