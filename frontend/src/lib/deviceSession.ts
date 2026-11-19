/**
 * Device session (add-device-pairing tasks 4.1–4.3): credential storage, the
 * enroll/re-mint lifecycle, and the wire attachment that carries the session
 * token on the runtime's calls.
 *
 * Storage (design D6): one JSON record under `buddies.device.v1` in
 * localStorage — `{domain, curve, publicKey, privateKeyJwk,
 * pinnedFingerprint, name, pairedAt}`. Per-origin isolation is inherent to
 * localStorage, so two gateways on different origins never share a device.
 * The session token is MEMORY ONLY: it is minted through challenge-response
 * on every page load and never persisted, so localStorage never holds a
 * usable credential beyond the device key itself.
 *
 * Enrollment pairs once (code → keypair → /v1/pair → pin the server identity
 * fingerprint → persist); re-minting answers a challenge WITHOUT re-pairing,
 * verifying the server's signature against the PINNED fingerprint before any
 * device credential is sent (spec "Server identity pinning": a mismatch
 * refuses and clears nothing automatically — re-pairing is the user's
 * explicit choice).
 *
 * Wire attachment: the Wails runtime (dist/runtime.js) issues every binding
 * call as a `fetch` POST to `<origin>/wails/runtime`, the server-mode event
 * socket and stream WS are same-origin `/wails/*` WebSocket endpoints, and
 * browsers cannot set headers on a WebSocket handshake — so the token rides
 * `Authorization: Bearer` on same-origin `/wails/*` fetches and a `?token=`
 * query parameter on same-origin `/wails/*` WebSocket URLs. The runtime
 * offers no fetch hook (its `setTransport` replaces the whole call transport
 * — chunking, error parsing, the Android bridge — far more than auth), so
 * wrapping `window.fetch`/`window.WebSocket` scoped strictly to same-origin
 * `/wails/*` is the interception point. Installation happens at this
 * module's evaluation, which main.tsx imports BEFORE the app tree, so the
 * wrappers are live before the runtime issues any call. Nothing is attached
 * unless a token is held — the desktop webview never holds one, so the
 * native path is untouched.
 */
import {
  base64ToBytes,
  bytesToBase64,
  concatBytes,
  deviceCrypto,
  generateDeviceKey,
  sha256Hex,
  signDeviceBytes,
  verifyServerIdentitySignature,
  type DeviceCurve,
} from "./deviceKeys";
import {
  createPairingClient,
  FingerprintMismatchError,
  type PairResponse,
  type SessionResponse,
} from "./pairingClient";

/** localStorage key of the per-origin device record (design D6). */
export const DEVICE_STORAGE_KEY = "buddies.device.v1";

/** The persisted enrollment record; the private JWK is its only secret. */
export interface DeviceRecord {
  /** The gateway origin this device enrolled with. */
  domain: string;
  curve: DeviceCurve;
  /** Base64 std raw device public key. */
  publicKey: string;
  privateKeyJwk: JsonWebKey;
  /** 64 lowercase hex — the pinned server identity fingerprint. */
  pinnedFingerprint: string;
  /** The device's display name on the server's Devices pane. */
  name: string;
  /** RFC3339 enrollment time. */
  pairedAt: string;
}

/** The gateway-bound dependencies one lifecycle call needs. */
export interface SessionDeps {
  crypto: Crypto;
  fetchImpl: typeof fetch;
  storage: Storage;
  /** The gateway origin (same origin as the served app). */
  origin: string;
}

/** Inputs for one enrollment: the one-time code and this device's name. */
export interface EnrollInput {
  code: string;
  name: string;
}

function defaultStorage(): Storage {
  const storage = globalThis.localStorage;

  if (!storage) {
    throw new Error("device session: no localStorage in this environment");
  }

  return storage;
}

/** The deps a production caller uses; tests inject every field instead. */
export function defaultSessionDeps(): SessionDeps {
  return {
    crypto: deviceCrypto(),
    // Indirection keeps the handle fresh even if the attach wrapper is
    // (re)installed after these deps were built; /v1/* is passthrough.
    fetchImpl: (...args: Parameters<typeof fetch>) => globalThis.fetch(...args),
    storage: defaultStorage(),
    origin: window.location.origin,
  };
}

/**
 * Decodes a stored device record from JSON.parse output; every field is
 * validated before the predicate narrows it, and any deviation reads as
 * "no record" rather than a crash.
 */
function isDeviceRecord(value: unknown): value is DeviceRecord {
  // SAFETY: `value` is JSON.parse output of stored text; the predicate
  // validates every field before the caller sees the record.
  const fields = (value ?? {}) as Partial<DeviceRecord>;

  if (fields.curve !== "ed25519" && fields.curve !== "p256") {
    return false;
  }

  if (typeof fields.domain !== "string" || fields.domain.length === 0) {
    return false;
  }

  if (typeof fields.publicKey !== "string" || fields.publicKey.length === 0) {
    return false;
  }

  if (
    typeof fields.pinnedFingerprint !== "string" ||
    !/^[0-9a-f]{64}$/.test(fields.pinnedFingerprint)
  ) {
    return false;
  }

  if (typeof fields.name !== "string" || typeof fields.pairedAt !== "string") {
    return false;
  }

  return (
    fields.privateKeyJwk !== null && typeof fields.privateKeyJwk === "object"
  );
}

/**
 * Reads the stored device record; null means this origin has no enrollment
 * (first contact). A corrupted record reads as absent — the enrollment flow
 * simply runs again — rather than bricking the gate.
 */
export function loadDeviceRecord(
  storage: Storage = defaultStorage()
): DeviceRecord | null {
  const raw = storage.getItem(DEVICE_STORAGE_KEY);

  if (raw === null) {
    return null;
  }

  try {
    const parsed: unknown = JSON.parse(raw);

    return isDeviceRecord(parsed) ? parsed : null;
  } catch {
    return null;
  }
}

/** Persists the device record (overwrites any previous enrollment). */
export function saveDeviceRecord(
  record: DeviceRecord,
  storage: Storage = defaultStorage()
): void {
  storage.setItem(DEVICE_STORAGE_KEY, JSON.stringify(record));
}

/** Drops the device record — the explicit re-pair entry point. */
export function clearDeviceRecord(storage: Storage = defaultStorage()): void {
  storage.removeItem(DEVICE_STORAGE_KEY);
}

// The session token lives in memory only: never persisted, re-minted on
// every page load (task 4.3). A module slot is enough — one page, one token.
let sessionToken: string | null = null;

/** Stores the freshly minted session token for wire attachment. */
export function setSessionToken(token: string): void {
  sessionToken = token;
}

/** The held session token, or null before minting / after clearing. */
export function getSessionToken(): string | null {
  return sessionToken;
}

/** Drops the held token (a revoked device's local half of lockout). */
export function clearSessionToken(): void {
  sessionToken = null;
}

/**
 * Enrolls this device: generates the keypair, redeems the one-time code,
 * pins the server identity fingerprint, persists the record, and holds the
 * first session token. Nothing is persisted when pairing fails. The pair
 * response (fingerprint included) is the return value — SessionResponse is
 * its strict subset.
 */
export async function enroll(
  deps: SessionDeps,
  input: EnrollInput
): Promise<PairResponse> {
  const key = await generateDeviceKey({}, deps.crypto);

  const pairing = createPairingClient({
    origin: deps.origin,
    fetchImpl: deps.fetchImpl,
  });

  const paired = await pairing.pair({
    code: input.code,
    name: input.name,
    publicKey: key.publicKey,
    curve: key.curve,
  });

  saveDeviceRecord(
    {
      domain: deps.origin,
      curve: key.curve,
      publicKey: key.publicKey,
      privateKeyJwk: key.privateKeyJwk,
      pinnedFingerprint: paired.fingerprint,
      name: input.name,
      pairedAt: new Date().toISOString(),
    },
    deps.storage
  );
  setSessionToken(paired.sessionToken);

  return paired;
}

/**
 * Re-mints a session for the stored device WITHOUT re-pairing: issues a
 * challenge, verifies the server identity against the pinned fingerprint
 * (BEFORE any device credential is sent), signs the nonce with the device
 * key, and exchanges it for a fresh token. Storage is never cleared here —
 * a mismatch leaves the record for the user's explicit re-pair decision.
 */
export async function remint(deps: SessionDeps): Promise<SessionResponse> {
  const record = loadDeviceRecord(deps.storage);

  if (record === null) {
    throw new Error("device session: no paired device on this origin");
  }

  const pairing = createPairingClient({
    origin: deps.origin,
    fetchImpl: deps.fetchImpl,
  });

  const challenge = await pairing.challenge({
    publicKey: record.publicKey,
    curve: record.curve,
  });

  // Pin check first: the response's server key must hash to the fingerprint
  // this device pinned at enrollment (spec "Server identity pinning" — the
  // refusal happens before any device credential is sent).
  const serverRaw = base64ToBytes(challenge.serverPublicKey);
  const digest = await sha256Hex(serverRaw, deps.crypto);

  if (digest !== record.pinnedFingerprint) {
    throw new FingerprintMismatchError(
      "server identity does not match the pinned fingerprint"
    );
  }

  const deviceRaw = base64ToBytes(record.publicKey);

  const proved = await verifyServerIdentitySignature(
    serverRaw,
    base64ToBytes(challenge.serverSignature),
    concatBytes(base64ToBytes(challenge.nonce), deviceRaw),
    deps.crypto
  );

  if (!proved) {
    throw new FingerprintMismatchError(
      "server did not prove possession of the pinned identity key"
    );
  }

  const signature = await signDeviceBytes(
    record.privateKeyJwk,
    record.curve,
    base64ToBytes(challenge.nonce),
    deps.crypto
  );

  const session = await pairing.sessions({
    publicKey: record.publicKey,
    curve: record.curve,
    nonce: challenge.nonce,
    signature: bytesToBase64(signature),
  });

  setSessionToken(session.sessionToken);

  return session;
}

/** One same-origin /wails/* response the auth gate reacts to (401s only). */
export interface WailsFailure {
  status: number;
  /** The request's path, e.g. "/wails/runtime". */
  path: string;
}

type WailsFailureListener = (failure: WailsFailure) => void;

const failureListeners = new Set<WailsFailureListener>();

/**
 * Subscribes to 401s observed on same-origin /wails/* responses — the boot
 * gate's signal that the gateway's bearer gate is active (or a held token
 * expired). Returns the unsubscribe function.
 */
export function onWailsFailure(listener: WailsFailureListener): () => void {
  failureListeners.add(listener);

  return (): void => {
    failureListeners.delete(listener);
  };
}

function notifyWailsFailure(failure: WailsFailure): void {
  for (const listener of [...failureListeners]) {
    listener(failure);
  }
}

/**
 * Parses a request target and reports it when it is a same-origin /wails/*
 * URL. WebSocket origins serialize with the ws/wss scheme, so the expected
 * origin is derived from the page's with the same rewrite the URL parser
 * applies (http→ws, https→wss).
 */
function sameOriginWailsURL(target: string): URL | null {
  let url: URL;

  try {
    url = new URL(target, window.location.href);
  } catch {
    return null;
  }

  const expected =
    url.protocol === "ws:" || url.protocol === "wss:"
      ? window.location.origin.replace(/^http/, "ws")
      : window.location.origin;

  const sameOrigin =
    url.origin === expected ||
    // Defensive: an engine may serialize an unfamiliar scheme's origin as
    // "null"; scheme + host comparison decides those.
    (url.origin === "null" && `${url.protocol}//${url.host}` === expected);

  if (!sameOrigin || !url.pathname.startsWith("/wails/")) {
    return null;
  }

  return url;
}

/** Type-guard boundary for the fetch input union's string member. */
function isStringTarget(input: RequestInfo | URL): input is string {
  // The runtime `typeof` rides the predicate, the sanctioned boundary.
  return typeof input === "string";
}

function requestTarget(input: RequestInfo | URL): string | null {
  if (isStringTarget(input)) {
    return input;
  }

  if (input instanceof URL) {
    return input.toString();
  }

  // SAFETY: the remaining RequestInfo member is a Request; its url is the
  // absolute request target.
  return (input as Request).url;
}

function observedFailure(
  input: RequestInfo | URL,
  response: Response
): WailsFailure | null {
  if (response.status !== 401) {
    return null;
  }

  const target = requestTarget(input);

  if (target === null) {
    return null;
  }

  const url = sameOriginWailsURL(target);

  return url === null ? null : { status: response.status, path: url.pathname };
}

function mergeHeaders(input: RequestInfo | URL, init?: RequestInit): Headers {
  const headers = new Headers();

  if (input instanceof Request) {
    for (const [name, value] of input.headers) {
      headers.set(name, value);
    }
  }

  if (init?.headers !== undefined) {
    for (const [name, value] of new Headers(init.headers)) {
      headers.set(name, value);
    }
  }

  return headers;
}

/**
 * Wraps a base fetch: same-origin /wails/* requests gain the Bearer token
 * when one is held, and every same-origin /wails/* response feeds the 401
 * listeners. Everything else is a byte-for-byte passthrough.
 */
function wrapFetch(base: typeof fetch): typeof fetch {
  return async (
    input: RequestInfo | URL,
    init?: RequestInit
  ): Promise<Response> => {
    const token = getSessionToken();
    const target = requestTarget(input);
    const wails = target !== null ? sameOriginWailsURL(target) : null;
    const attach = token !== null && wails !== null;

    let response: Response;

    if (attach) {
      // SAFETY: mergeHeaders already merged init-over-request headers; the
      // token overlays them last, as the credential of record.
      const headers = mergeHeaders(input, init);

      headers.set("Authorization", `Bearer ${token}`);
      response = await base(input, { ...init, headers });
    } else {
      response = await base(input, init);
    }

    if (wails !== null) {
      const failure = observedFailure(input, response);

      if (failure !== null) {
        notifyWailsFailure(failure);
      }
    }

    return response;
  };
}

/**
 * Appends `?token=` to a same-origin /wails/* WebSocket URL when a token is
 * held and the URL does not already carry one — browsers cannot set headers
 * on the WS handshake. Other URLs pass through untouched.
 */
function injectTokenParam(raw: string | URL): string | URL {
  const token = getSessionToken();

  if (token === null) {
    return raw;
  }

  const url = sameOriginWailsURL(raw.toString());

  if (url === null || url.searchParams.has("token")) {
    return raw;
  }

  url.searchParams.set("token", token);

  return url.toString();
}

function wrapWebSocket(base: typeof WebSocket): typeof WebSocket {
  return class TokenWebSocket extends base {
    constructor(url: string | URL, protocols?: string | string[]) {
      super(injectTokenParam(url), protocols);
    }
  };
}

interface Installed {
  previousFetch: typeof fetch;
  previousWebSocket: typeof WebSocket;
}

let installed: Installed | null = null;

export interface AttachOverrides {
  /** The fetch the wrapper delegates to; defaults to the current one. */
  fetchBase?: typeof fetch;
  /** The WebSocket constructor the wrapper extends; defaults to the current. */
  webSocketBase?: typeof WebSocket;
}

/**
 * Installs the session-attach wrappers over window.fetch/window.WebSocket.
 * Re-installing replaces an existing install cleanly; the returned function
 * restores whatever was installed before this call.
 */
export function installSessionAttach(
  overrides: AttachOverrides = {}
): () => void {
  uninstallSessionAttach();

  const previousFetch = window.fetch;
  const previousWebSocket = window.WebSocket;
  window.fetch = wrapFetch(overrides.fetchBase ?? previousFetch);
  window.WebSocket = wrapWebSocket(
    overrides.webSocketBase ?? previousWebSocket
  );
  installed = { previousFetch, previousWebSocket };

  return uninstallSessionAttach;
}

/** Restores the fetch/WebSocket pair captured by the active install. */
export function uninstallSessionAttach(): void {
  if (installed === null) {
    return;
  }

  window.fetch = installed.previousFetch;
  window.WebSocket = installed.previousWebSocket;
  installed = null;
}

// Boot-path installation (design: attach before the runtime issues calls):
// main.tsx imports this module FIRST, ahead of the app tree, so the wrappers
// are live before @wailsio/runtime evaluates (its optional /wails/custom.js
// load included). Outside a DOM (SSR, node tools) there is nothing to wrap.
if (typeof window !== "undefined") {
  installSessionAttach();
}
