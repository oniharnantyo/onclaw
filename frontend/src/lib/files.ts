/**
 * Transport-agnostic file transfer (add-remote-file-transfer design D4,
 * spec remote-file-transfer "Client fallback by capability"): uploads flow
 * through the chunked /v1/files/* routes when the host advertises
 * `files-v1` and fall back to the existing binding path when it does not.
 * The selection is a per-session decision — decided ONCE on the module
 * snapshot (`hasCapability`, the non-React reader the capability provider
 * syncs) and frozen for the page's lifetime; a reconnect to a different
 * host remounts the app shell and with it a fresh module graph, so
 * page-lifetime equals session-lifetime. Fallback-first discipline: both
 * paths land in identical downstream state, so a wrong detection only
 * costs throughput, never correctness — the binding path always works.
 *
 * Auth: the device-session attach wrapper scopes `Authorization: Bearer`
 * to same-origin /wails/* only, and these routes are /v1/files/*, so every
 * fetch this module issues attaches the header itself when a session token
 * is held — browser pages only; the desktop webview never holds a token
 * and sends none.
 *
 * Downloads degrade to "save to the device" (design D5): fetchFileBytes
 * returns the bytes as a Blob and the download* helpers deliver it through
 * an object URL and a synthesized anchor click — the defined alternative
 * on a `save-dialog`-less host, never an error.
 */
import { hasCapability } from "./capabilities";
import { client, type KnowledgeScope } from "./client";
import { bytesToBase64, type Bytes } from "./deviceKeys";
import { getSessionToken } from "./deviceSession";

/** The two upload targets the routes and bindings serve. */
export type UploadTarget = "attachment" | "knowledge";

/** An attachment upload: the session folders it under the open chat. */
export interface AttachmentUpload {
  name: string;
  mime: string;
  size: number;
  /** Omitted/empty keeps the flat layout (the fresh-chat flow). */
  sessionID?: string;
}

/** A knowledge upload: scope and target agent ride the request. */
export interface KnowledgeUpload {
  name: string;
  mime: string;
  size: number;
  scope: string;
  agentID: string;
  description?: string;
}

/** Cumulative upload progress: sent bytes against the declared size. */
export interface UploadProgress {
  loaded: number;
  total: number;
}

/**
 * What an upload produced: the attachment shape the send path consumes, or
 * the knowledge document's identity. The kind mirrors the request's target.
 */
export type UploadResult =
  | {
      kind: "attachment";
      key: string;
      name: string;
      mime: string;
      size: number;
    }
  | { kind: "knowledge"; id: string; name: string; mime: string };

/** Chunk size: matches the server's max chunk and survives conservative
 * proxies (design "Risks / Trade-offs"). */
const CHUNK_SIZE = 4 * 1024 * 1024;

/**
 * The per-session transport decision: null until the first read, then
 * frozen — the spec's "decided per host at session start and MUST NOT be
 * re-evaluated mid-session". `resetFileTransportForTests` is the only reset.
 */
let transport: "chunked" | "binding" | null = null;

/**
 * Read-once-per-session transport selection on the host's files-v1
 * capability: "chunked" when the host advertises it, "binding" otherwise —
 * including before any provider has synced (the safe default, D4).
 */
export function fileTransport(): "chunked" | "binding" {
  if (transport === null) {
    transport = hasCapability("files-v1") ? "chunked" : "binding";
  }

  return transport;
}

/** Test seam: clears the module-level transport memo. */
export function resetFileTransportForTests(): void {
  transport = null;
}

/**
 * The Authorization header for /v1/files/* fetches: Bearer when a session
 * token is held (browser pages), nothing when not (the desktop webview —
 * the same-origin path needs no token by construction).
 */
function authHeaders(): Record<string, string> {
  const token = getSessionToken();

  return token === null ? {} : { Authorization: `Bearer ${token}` };
}

/**
 * Normalizes the caller's buffer into an ArrayBuffer-backed byte view (the
 * shape the wire fetch's body and the base64 helper both pin): an
 * ArrayBuffer wraps whole; a caller-supplied view re-wraps its window, and
 * only a non-ArrayBuffer backing pays a copy.
 */
function asBytes(data: ArrayBuffer | Uint8Array): Bytes {
  if (data instanceof Uint8Array) {
    return data.buffer instanceof ArrayBuffer
      ? new Uint8Array(data.buffer, data.byteOffset, data.byteLength)
      : data.slice();
  }

  return new Uint8Array(data);
}

/**
 * Reads a refusal's fixed body as the thrown message (design D6: fixed
 * errors, no filesystem or internal detail) — the body text IS the
 * contract's match key.
 */
async function refusalMessage(response: Response): Promise<string> {
  return response.text();
}

/**
 * The init request's wire shape: the target plus its specific fields. The
 * knowledge description rides INSIDE the knowledge block — the backend's
 * nested-object-wins precedence would overwrite a flat `description` with
 * "" — keeping one authoritative location (design D2 parity with the
 * binding path, which always carries the description).
 */
function initBody(
  req: AttachmentUpload | KnowledgeUpload
): Record<string, unknown> {
  if ("scope" in req) {
    return {
      name: req.name,
      mime: req.mime,
      size: req.size,
      target: "knowledge" satisfies UploadTarget,
      knowledge: {
        scope: req.scope,
        agentID: req.agentID,
        ...(req.description === undefined
          ? {}
          : { description: req.description }),
      },
    };
  }

  return {
    name: req.name,
    mime: req.mime,
    size: req.size,
    target: "attachment" satisfies UploadTarget,
    ...(req.sessionID === undefined ? {} : { sessionID: req.sessionID }),
  };
}

/** The commit response's attachment shape. */
interface CommitAttachment {
  key: string;
  name: string;
  mime: string;
  size: number;
}

/**
 * The commit response's knowledge shape: the route's OWN {id, name, mime} —
 * the route maps services.KnowledgeDocument (which names the file
 * `filename`) onto this before answering, and the raw document is never
 * written.
 */
interface CommitKnowledge {
  id: string;
  name: string;
  mime: string;
}

/** Maps the commit response into the result kind the request named. */
function mapCommit(
  raw: CommitAttachment | CommitKnowledge,
  req: AttachmentUpload | KnowledgeUpload
): UploadResult {
  if ("scope" in req) {
    const doc = raw as CommitKnowledge;

    return { kind: "knowledge", id: doc.id, name: doc.name, mime: doc.mime };
  }

  const stored = raw as CommitAttachment;

  return {
    kind: "attachment",
    key: stored.key,
    name: stored.name,
    mime: stored.mime,
    size: stored.size,
  };
}

/** The chunked flow (spec "Chunked upload route"): init, ordered PUTs,
 * commit — with a best-effort discard of the sequence on any failure. */
async function uploadChunked(
  req: AttachmentUpload | KnowledgeUpload,
  bytes: Bytes,
  onProgress?: (p: UploadProgress) => void
): Promise<UploadResult> {
  const init = await fetch("/v1/files/uploads", {
    method: "POST",
    headers: { "Content-Type": "application/json", ...authHeaders() },
    body: JSON.stringify(initBody(req)),
  });

  if (!init.ok) {
    throw new Error(await refusalMessage(init));
  }

  // SAFETY: the route answers {uploadId} on 2xx; the fixed-body refusals
  // never reach this read.
  const { uploadId } = (await init.json()) as { uploadId: string };

  try {
    let sent = 0;

    for (let index = 0; sent < bytes.length; index += 1) {
      const chunk = bytes.subarray(
        sent,
        Math.min(sent + CHUNK_SIZE, bytes.length)
      );

      const put = await fetch(
        `/v1/files/uploads/${encodeURIComponent(uploadId)}/chunks/${index}`,
        {
          method: "PUT",
          headers: {
            "Content-Type": "application/octet-stream",
            ...authHeaders(),
          },
          body: chunk,
        }
      );

      if (!put.ok) {
        throw new Error(await refusalMessage(put));
      }

      sent += chunk.length;

      // Cumulative sent bytes against the declared size, after each PUT.
      onProgress?.({ loaded: sent, total: req.size });
    }

    const commit = await fetch(
      `/v1/files/uploads/${encodeURIComponent(uploadId)}/commit`,
      { method: "POST", headers: authHeaders() }
    );

    if (!commit.ok) {
      throw new Error(await refusalMessage(commit));
    }

    // SAFETY: the commit answers the attachment or knowledge shape the
    // request's target names; refusals threw above.
    return mapCommit(
      (await commit.json()) as CommitAttachment | CommitKnowledge,
      req
    );
  } catch (err: unknown) {
    // Best-effort discard of the abandoned sequence (design D3 bounds
    // partial data to genuinely aborted sequences); a failed discard never
    // masks the real error.
    try {
      await fetch(`/v1/files/uploads/${encodeURIComponent(uploadId)}`, {
        method: "DELETE",
        headers: authHeaders(),
      });
    } catch {
      // Advisory cleanup only — the upload error is the one that matters.
    }

    throw err;
  }
}

/** The binding fallback: the existing base64-through-the-binding calls. */
async function uploadBinding(
  req: AttachmentUpload | KnowledgeUpload,
  bytes: Bytes,
  onProgress?: (p: UploadProgress) => void
): Promise<UploadResult> {
  // The binding path cannot report chunk progress: a start and an end
  // callback so call sites see a sane progression.
  onProgress?.({ loaded: 0, total: req.size });

  const base64 = bytesToBase64(bytes);

  if ("scope" in req) {
    // SAFETY: the request contract types scope as string while the binding
    // pins the two-value KnowledgeScope; the backend validates the value
    // and rejects unknown ones, so the narrowing is wire-shaped only.
    const doc = await client.knowledge.upload(
      req.name,
      req.mime,
      base64,
      req.scope as KnowledgeScope,
      req.agentID,
      req.description ?? ""
    );

    onProgress?.({ loaded: req.size, total: req.size });

    // The binding's document view names the file `filename`.
    return {
      kind: "knowledge",
      id: doc.id,
      name: doc.filename,
      mime: doc.mime,
    };
  }

  // An upload in a fresh chat sends the empty id and keeps the flat
  // layout (the composer's binding-path precedent).
  const stored = await client.chat.saveAttachment(
    req.sessionID ?? "",
    req.name,
    req.mime,
    base64
  );

  onProgress?.({ loaded: req.size, total: req.size });

  return {
    kind: "attachment",
    key: stored.key,
    name: stored.name,
    mime: stored.mime,
    size: stored.size,
  };
}

/**
 * Transport-agnostic upload: the chunked route when `fileTransport()`
 * selected it, the binding fallbacks otherwise. `data` is the file's
 * CONTENT — ArrayBuffer or a Uint8Array view of it; `req` declares the
 * name/mime/size (and the session or knowledge placement) the chosen path
 * needs. Progress reports cumulative sent bytes against the declared size.
 */
export async function uploadFile(
  req: AttachmentUpload | KnowledgeUpload,
  data: ArrayBuffer | Uint8Array,
  onProgress?: (p: UploadProgress) => void
): Promise<UploadResult> {
  const bytes = asBytes(data);

  return fileTransport() === "chunked"
    ? uploadChunked(req, bytes, onProgress)
    : uploadBinding(req, bytes, onProgress);
}

/**
 * Auth-attached GET of a /v1/files/... URL returning a Blob. Non-OK
 * responses throw the body text — the fixed bodies are the contract's
 * match keys.
 */
export async function fetchFileBytes(url: string): Promise<Blob> {
  const response = await fetch(url, { headers: authHeaders() });

  if (!response.ok) {
    throw new Error(await refusalMessage(response));
  }

  return response.blob();
}

/**
 * Delivers fetched bytes to the device: object URL → synthesized anchor
 * click (the transcript image-download pattern). The revoke is deferred —
 * an engine may cancel a download whose URL dies under the click.
 */
function saveBlobToDevice(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");

  anchor.href = url;
  anchor.download = name;
  anchor.rel = "noopener";
  document.body.appendChild(anchor);
  anchor.click();
  document.body.removeChild(anchor);

  setTimeout((): void => {
    URL.revokeObjectURL(url);
  }, 40_000);
}

/**
 * Artifact Save-As degradation (design D5): downloads the artifact named
 * the way saveGeneratedDocumentAs resolves it (the route applies the same
 * order) to the device via an anchor click — the defined alternative on a
 * host without `save-dialog`.
 */
export async function downloadArtifact(
  agentID: string,
  sessionID: string,
  name: string
): Promise<void> {
  const params = new URLSearchParams({ agentID, sessionID, name });

  saveBlobToDevice(await fetchFileBytes(`/v1/files/artifact?${params}`), name);
}

/** Attachment download by capability key to the device. */
export async function downloadAttachment(
  key: string,
  name: string
): Promise<void> {
  saveBlobToDevice(
    await fetchFileBytes(`/v1/files/attachments/${encodeURIComponent(key)}`),
    name
  );
}
