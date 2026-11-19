# Design

## Context

`ParseServerOptions` (internal/cli/server_host.go, `//go:build server`)
resolves the serve options today: `BUDDIES_ADDR` / `BUDDIES_TOKEN` from the
OS environment, then a hand-rolled scan of the post-`--` argv for
`--addr`/`--token` (both `--k v` and `--k=v`). The scan exists because the
serve subcommand defines no urfave flags — the entrypoint owns everything
after `--`. One call site: main_server.go's runner. Errors propagate through
`cmd.Run` to `log.Fatal`.

## Goals / Non-Goals

**Goals:**
- A `.env` file the server loads itself; OS environment always wins over it.
- Explicit `--env-file` / `BUDDIES_ENV_FILE` with fail-fast on a bad path.
- Secrets never logged.

**Non-Goals:**
- Desktop-mode dotenv loading (the desktop host reads no `BUDDIES_*` serve
  config; a GUI app launched from Finder has no meaningful working dir).
- Multi-file loading, variable expansion beyond what the library does,
  overriding the real environment, a `.env.example` checked into the repo.

## Decisions

- **D1 — Library: `github.com/joho/godotenv`.** Parsing edge cases (quotes,
  `export` prefix, comments, multiline values) are solved knowledge; a
  hand-rolled parser re-implements a known-good 300-line problem for zero
  product value. godotenv's `Load` already has exactly the precedence we
  want: it never overrides variables already present in the environment.
  Stdlib-only transitive graph.
- **D2 — Loading happens inside `ParseServerOptions`.** It is the single
  choke point every env read flows through, so file-before-env ordering
  cannot drift out of place at another call site. The signature grows an
  error return; the one call site (main_server.go) propagates it.
- **D3 — The `--env-file` flag joins the existing hand-rolled argv scan** —
  same pattern as `--addr`/`--token` (the serve subcommand has no urfave
  flag definitions; introducing one flag framework for one flag would split
  the serve surface across two parsers). Both `--env-file path` and
  `--env-file=path` forms, matching the existing scanner. `BUDDIES_ENV_FILE`
  is the env form, read like `BUDDIES_ADDR`/`BUDDIES_TOKEN` are.
- **D4 — Resolution:** flag value → env `BUDDIES_ENV_FILE` → default `.env`
  (working directory). Empty/missing default is a silent no-op (os.Stat
  guard); a non-empty configured path is loaded unconditionally and a
  failure is returned wrapped with the path.
- **D5 — Application + logging:** one parse via `godotenv.Read` (the library
  owns parsing; quotes, `export`, comments), then a precedence-guarded
  `os.Setenv` loop — skip any key the environment already has — so the
  "never override the real environment" contract is testable line-by-line
  rather than delegated to library semantics. One
  `log.Printf("serve: loaded env file %s (%d variables)", ...)` on success,
  matching the host's `log.Printf` style. No per-variable logging at any
  level.

## Risks / Trade-offs

- **Silent-shape risk:** a file with a typo'd key loads fine and does
  nothing (dotenv semantics everywhere; not validated against a key list).
  Accepted — the same is true of OS environment variables today.
- **Working-directory dependence:** the default path resolves against the
  process CWD, which for systemd units is whatever the unit says. Documented
  in the deploy docs; explicit `--env-file` is the answer for services.
- **New dependency:** one small, ubiquitous library; justified in D1.
