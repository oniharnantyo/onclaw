# Tasks: add-remote-file-transfer

## 1. HTTP API package

- [x] 1.1 Create `internal/httpapi`: route registration mounted by the server entrypoint behind BearerGate; desktop builds mount nothing
- [x] 1.2 Upload flow: init (name/mime/declared size, lane-cap reservation), ordered chunk PUTs, commit → capability key from the existing attachment store
- [x] 1.3 Cap enforcement at the earliest violating chunk; per-sequence retention expiry for uncommitted partials
- [x] 1.4 Download route: by capability key and jailed workspace path; fixed refusals, no path disclosure
- [x] 1.5 Resource bounds: concurrent-sequence and in-flight-bytes caps with fixed refusals
- [x] 1.6 Route tests (gate-inclusive): happy path, early rejection, expiry vs committed-file safety, jail refusal, bounds refusal, auth coverage on every route

## 2. Client transport

- [x] 2.1 `frontend/src/lib/files.ts`: chunked upload with progress + download client; per-session transport selection on `files-v1`
- [x] 2.2 Transport-agnostic upload function consumed by the composer, knowledge pane upload, and document previews; binding path unchanged as fallback
- [x] 2.3 Artifact Save-As: capability-gated alternative — download route when `save-dialog` is absent, native dialog otherwise
- [x] 2.4 Frontend tests: selection logic, chunk progress on attachment chips, Save-As degradation, fallback path equality of downstream state

## 3. Parity

- [x] 3.1 Downstream-state equality test: same file through binding path and chunked path produces the same capability key semantics, store state, and workspace mirror
- [x] 3.2 Attachments spec scenarios re-run against the chunked path (lane caps, send-blocked-while-uploading, mirror landing)

## 4. Verification

- [x] 4.1 `gofmt -w .`, `go vet ./...`, `go test ./...` pass
- [x] 4.2 `vp check src` passes
- [ ] 4.3 Smoke: through the server build behind a proxy — 20 MB PDF chunked upload with progress, download by capability key, Save-As download on a `save-dialog`-less host
