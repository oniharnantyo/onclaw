# Proposal: add-remote-file-transfer

## Why

Every file that moves between the frontend and backend rides base64 through the `/wails/runtime` binding POST — attachments, knowledge uploads, document previews. This is the known large-PDF break (data-URL payloads splicing/failing at multi-MB sizes), and remote use makes it worse: reverse-proxy body limits compound the binding path's ceiling. Files need a real transport: chunked, size-capped, and behind the same gate as everything else on the public surface, with the existing binding path retained as the fallback for hosts that do not advertise the route.

## What Changes

- New public HTTP routes behind BearerGate (in a new `internal/httpapi` package): chunked upload (init → chunk PUTs → commit) and jailed download by key.
- Upload init carries name/mime/declared size; the server enforces the existing lane size caps and per-file/per-message budgets; commit produces the same opaque capability keys the attachment store already uses — no new storage semantics.
- Download honors the existing capability-URL contract and the jailed workspace-reader rules; no raw path exposure.
- Frontend `lib/files.ts`: chunked upload/download client with progress; the composer, knowledge upload, and document previews switch to the chunked path when the host advertises `files-v1` and fall back to the binding path when it does not.
- Artifact delivery on capability-absent hosts: Save-As resolves to a download through the route instead of the native dialog.
- Per-host concurrency and total-bytes limits so the route cannot become an unbounded surface.

## Capabilities

### New Capabilities
- `remote-file-transfer`: the chunked file routes, their size/jail/concurrency rules, the client fallback to the binding path, and capability-gated artifact delivery.

### Modified Capabilities
- *(none — existing attachment, knowledge, and artifact requirements are transport-agnostic and unchanged; the route is additive)*

## Impact

- `internal/httpapi` (new package: routes, size/jail enforcement, concurrency limits), reuse of `internal/attachments` and the knowledge/document stores (no new storage semantics).
- `frontend/src/lib/files.ts` (new), call-site switches in the chat composer, knowledge pane, and document preview/download surfaces — all behind the `files-v1` capability check.
- BearerGate already fronts the whole public server, so the routes are gated by construction; route tests join `server_gate_test.go` precedent.
- Tests: route happy path, cap enforcement, resume/abort of chunk sequences, jailed download rules, frontend fallback selection.
