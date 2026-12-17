# Hanabi Live for local policy play

This directory contains the editable game source. It is maintained here as part of Hanabi Policy Play. Run `uv run hanabi-live` from the [repository root](../../README.md). No separate checkout or Git history is needed.

## Origin and changes

The game is based on [Hanabi Live by Zamiell and contributors](https://github.com/Hanabi-Live/hanabi-live/tree/36cd88492fc222cc46131f40c39fee54fa91e066), distributed under the [GNU General Public License v3](LICENSE). The starting integration revision was `65fd05ac75ffc71e32b310e61b37da6bc19e26eb`. It supplied the custom deal, seat assignment and private invitations.

The local edition (December 2026) builds the browser and Go server together. It serves one game for a human and one to four policy teammates, accepts the resolved deck from the launcher and sends policy moves through the normal game rules. The public site, account management, remote tunnels and administrative routes are disabled or removed. Only the launcher can create a game.

## Maintenance

- Edit the client, game rules and shared data under `packages/`. The root npm manifest and lockfile in this directory supply the browser build.
- The Go server lives under `server/src/`. Start with `http.go` for browser routes and `http_research.go` for local game control. PostgreSQL loads `install/database_schema.sql` on startup.
- Keep `VERSION` a positive integer. The [Dockerfile](../../docker/hanabi-live.Dockerfile) writes the same value to the browser bundle and server version file.
- Run `go test -mod=readonly .` from `server/src/` and `node --test packages/client/src/websocketHost.test.ts` here with Node 22.19 or later. The normal launcher rebuilds changed source.
