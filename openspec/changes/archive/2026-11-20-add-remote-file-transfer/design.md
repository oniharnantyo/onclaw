# Design: add-remote-file-transfer

## Context

Every file moves base64 through the `/wails/runtime` binding POST today. The lane caps already exist in spec (20 MB per file, per-message budgets) but the *transport* chokes before the caps do — the large-PDF break — and a remote client adds reverse-proxy body limits on top. The public front server (`internal/cli/server_host.go`) is a thin proxy today; this change gives it its first real routes, in a dedicated package, behind the gate that already wraps everything.

## Decisions

### D1 — `internal/httpapi` owns the public routes

A new package holds the upload/download handlers and their size/jail/concurrency enforcement, mounted by the server entrypoint alongside the proxy. The package is the beginning of buddies' real public API surface — routes are additive, capability-advertised (`files-v1`), and tested through the gate like `server_gate_test.go` does. Desktop builds do not mount the routes (they have no public server).

### D2 — Same storage semantics, new transport

Commit produces the same opaque capability keys the attachment store already issues; the workspace mirror at `uploads/` happens exactly as the turn assembler does today. Rationale: the spec explicitly keeps storage canonical and capability-URL-only — the transport change must not fork storage semantics. The chunked path is a different pipe into the same store.

### D3 — Enforce caps at the earliest violating chunk

Init declares size; the server reserves against the lane cap immediately and rejects at the first chunk that breaks the reservation. Rationale: rejecting a 20 MB file at byte 19 MB wastes the client's time and the server's buffer; early rejection also bounds partial-data cleanup to genuinely aborted sequences. Partial uploads expire on a bounded retention timer.

### D4 — Client-side selection is a per-session decision

`lib/files.ts` picks chunked vs binding from the host's `files-v1` capability, decided once per session (same read-once rule as the capability context). Both paths land in identical downstream state, so call sites (composer, knowledge pane, document previews) take a transport-agnostic upload function. Fallback-first discipline: if capability detection is ever wrong, the binding path always works — the chunked route is an optimization and a remote necessity, not a correctness dependency.

### D5 — Save-As degrades to download

Artifact Save-As on a `save-dialog`-less host resolves through the download route — the dialog path stays byte-identical on desktop. This is the first concrete "capability-gated alternative behavior" consumer and sets the pattern: capability absence means a defined alternative, never a hidden button with no substitute.

### D6 — Bounded by default

Concurrent sequences and in-flight bytes are capped per host (small constants, not config). The route is on the public surface; unbounded concurrency would make it the first DoS surface on a token-gated server. Refusals are fixed-error (no filesystem or internal detail).

## Risks / Trade-offs

- **Two upload paths to maintain**: the binding path stays indefinitely (older hosts, desktop correctness); the risk is drift between them. Mitigation: shared downstream store functions — only the pipe differs — and tests asserting both paths produce identical store state.
- **Proxy interaction**: chunk uploads multiply request counts; Caddy must not buffer-limit the chunk size (recipe documents the knob). Chunk size is small (default 1–4 MB) to survive conservative proxies.
- **Cleanup correctness**: abandoned-sequence expiry must not delete committed files — retention applies only to uncommitted sequences, and the test suite pins that line.
