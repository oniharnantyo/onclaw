# remote-file-transfer Specification

## Purpose

Give files a real transport — chunked, size-capped, gated — between clients and the backend, replacing base64-through-the-binding for large files while preserving the existing storage semantics, lane caps, and fallback behavior for hosts that lack the route.

## Requirements

### Requirement: Chunked upload route

The public surface SHALL expose a chunked upload flow behind the same authentication as every other route: an init request carrying the original name, MIME type, and declared size; one or more ordered chunk uploads; and a commit that finalizes the file. The commit SHALL produce the same opaque capability-key storage the attachment store uses — no new storage semantics, no raw filesystem path ever returned or exposed. The server SHALL enforce the existing lane size caps and budgets against the declared and actual byte counts, and SHALL reject a sequence that exceeds them at the earliest violating chunk.

#### Scenario: Upload a large PDF in chunks

- **WHEN** a client uploads a 20 MB PDF as ordered chunks and commits
- **THEN** the file is stored under a capability key identical in semantics to a binding-path upload, and the send path consumes it unchanged

#### Scenario: Over-cap file rejected early

- **WHEN** an upload's declared size or accumulated chunks exceed the lane cap
- **THEN** the server rejects at the earliest violating request and discards partial data

#### Scenario: Abandoned uploads do not accumulate

- **WHEN** an upload sequence is never committed
- **THEN** its partial chunks are cleaned up by the server after a bounded retention period

### Requirement: Jailed download route

The public surface SHALL expose a download route that serves files by capability key and by jailed workspace path. The route SHALL enforce the same visibility rules as the existing jailed workspace reader — the frontend resolves capability URLs and workspace-relative paths only, and no route yields a raw filesystem path or escapes its jail root.

#### Scenario: Download an attachment by capability key

- **WHEN** a client requests a stored attachment's capability URL through the download route
- **THEN** the bytes are served with the stored MIME type, authenticated like every other route

#### Scenario: Jail escape refused

- **WHEN** a download request names a path outside the allowed workspace roots
- **THEN** the route refuses with a fixed error and exposes no filesystem detail

### Requirement: Client fallback by capability

A client SHALL use the chunked routes when the host advertises `files-v1` and SHALL fall back to the existing binding path when it does not. The fallback SHALL be decided per host at session start and MUST NOT be re-evaluated mid-session. Both paths SHALL produce identical downstream state (same capability keys, same workspace mirrors).

#### Scenario: Desktop host keeps the binding path

- **WHEN** a host does not advertise `files-v1`
- **THEN** uploads proceed exactly as today through the binding, with no attempt to reach the chunked routes

#### Scenario: Route host uses chunks transparently

- **WHEN** a host advertises `files-v1`
- **THEN** large uploads flow through the chunked route with progress surfaced on the same attachment chips

### Requirement: Artifact delivery without a native dialog

On a host whose capabilities exclude `save-dialog`, artifact Save-As SHALL resolve to a download delivered through the file route; on hosts that include `save-dialog`, the native dialog behavior is unchanged. The user-facing intent (choose where the artifact lands) SHALL degrade to "download to the device" without error.

#### Scenario: Save As on a remote host

- **WHEN** the user invokes artifact Save-As against a host without `save-dialog`
- **THEN** the artifact downloads to the client device through the file route instead of opening a server-side dialog

### Requirement: Route resource bounds

The file routes SHALL bound concurrent upload sequences and total in-flight bytes per host so the route cannot become an unbounded surface. Requests beyond the bounds SHALL be refused with a fixed error; existing sequences are unaffected.

#### Scenario: Concurrent limit refuses new sequences

- **WHEN** a client starts an upload sequence while the host is already at its concurrent-sequence limit
- **THEN** the init request is refused with a fixed error and running sequences continue to completion
