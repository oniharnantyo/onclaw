# Tasks

## 1. Loader

- [x] 1.1 Add `github.com/joho/godotenv` dependency and `internal/cli/envfile.go` (`//go:build server`): load a dotenv file into the process environment behind the real environment, silent no-op on a missing default path, wrapped named-path error otherwise, one path-only log line on success
- [x] 1.2 `envfile_test.go`: file fills env gaps; inherited variables survive a conflicting file value; missing default is a no-op; missing explicit path errors naming it; parse sanity (quotes, `export`, comments); success log names the path and no values

## 2. Serve wiring

- [x] 2.1 Extend `ParseServerOptions`: resolve the dotenv path (`--env-file` flag scan — both argv forms — over `BUDDIES_ENV_FILE` over the `.env` default), load before reading any serve env, error return; update the main_server.go call site
- [x] 2.2 `ParseServerOptions` tests: precedence end-to-end (file behind OS env behind flag), explicit path overrides a default `.env` present, missing explicit file fails startup

## 3. Docs + gates

- [x] 3.1 README server-mode section + docs/deploy-server.md: dotenv file, precedence, `--env-file`/`BUDDIES_ENV_FILE`
- [x] 3.2 Gates: `gofmt -w .`, `go vet ./...`, `go test ./...`, server build, `openspec validate add-server-env-file`
