# Proposal

## Why

Server-mode configuration (`BUDDIES_ADDR` / `BUDDIES_TOKEN`) is OS-environment
only, so every launch recipe must export vars by hand (`set -a; source .env;
set +a` in one shell, forgotten in the next, invisible in Docker/systemd
units). A `.env` file the server loads itself makes deployment config a
checked-in-shape file instead of shell state.

## What Changes

- The server binary loads a dotenv file at startup and applies it to the
  process environment **behind** the real environment: a variable already set
  in the OS environment always wins, the file only fills gaps.
- Default file is `.env` in the working directory; a missing default is a
  silent no-op (the zero-config loopback flow stays untouched).
- New `--env-file <path>` serve flag (env form `BUDDIES_ENV_FILE`) points at
  an explicit file; an explicitly requested file that cannot be read or
  parsed fails startup with a named-path error.
- Logged on load: the file path only — never key values (secrets).
- Desktop mode is unchanged: it reads no `BUDDIES_*` serve config, so it does
  not load a dotenv file.

## Capabilities

### New Capabilities
- `server-host`: the server build's serve front — how the public address and
  bearer token resolve (defaults, dotenv file, OS environment, flags), and
  the dotenv-loading contract (precedence, missing-file behavior, logging).

### Modified Capabilities

## Impact

- `internal/cli/server_host.go` — `ParseServerOptions` gains dotenv loading
  and the `--env-file` scan; signature grows an error return.
- `main_server.go` — the single call site propagates the error.
- `go.mod` — new direct dependency `github.com/joho/godotenv` (stdlib-only
  transitive graph).
- `README.md`, `docs/deploy-server.md` — server-mode config docs.
