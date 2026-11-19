/**
 * REST client for the pairing surface (add-device-pairing task 4.2, locked
 * wire contract): plain fetch POSTs against the gateway origin — these three
 * routes are the ONE part of the client that never rides the Wails runtime
 * or its bindings. All three routes are POST + JSON on the same origin the
 * app is served from:
 *
 * - `POST /v1/pair`      `{code, name, publicKey, curve}` →
 *                        `{serverPublicKey, fingerprint, sessionToken,
 *                        sessionExpiresAt}`
 * - `POST /v1/challenge` `{publicKey, curve}` →
 *                        `{nonce, serverPublicKey, serverSignature}`
 * - `POST /v1/sessions`  `{publicKey, curve, nonce, signature}` →
 *                        `{sessionToken, sessionExpiresAt}`
 *
 * Failure indistinguishability is part of the contract: any 401 from a route
 * becomes ONE typed error for that route (`PairingFailedError` /
 * `AuthFailedError`) with a fixed message — the client never reveals whether
 * the code was unknown, expired, or consumed. Each success body is decoded
 * by a contract predicate at this module's I/O boundary before it reaches
 * any caller, and the enrollment response's fingerprint is cross-checked
 * against the server public key it claims to describe (SHA-256 over the raw
 * 32 bytes) — a self-inconsistent identity refuses as
 * `FingerprintMismatchError`.
 */
import { base64ToBytes, sha256Hex, type DeviceCurve } from "./deviceKeys";

/** 401 from /v1/pair — the indistinguishable pairing failure. */
export class PairingFailedError extends Error {
  constructor() {
    super("pairing failed");
    this.name = "PairingFailedError";
  }
}

/** 401 from /v1/challenge or /v1/sessions — unknown, revoked, or bad proof. */
export class AuthFailedError extends Error {
  constructor() {
    super("authentication failed");
    this.name = "AuthFailedError";
  }
}

/** The server's presented identity does not match the pinned fingerprint. */
export class FingerprintMismatchError extends Error {
  constructor(reason: string) {
    super(reason);
    this.name = "FingerprintMismatchError";
  }
}

/** The /v1/pair success shape (locked wire contract). */
export interface PairResponse {
  /** Base64 std raw 32-byte Ed25519 server identity public key. */
  serverPublicKey: string;
  /** 64 lowercase hex chars — SHA-256 over the raw server public bytes. */
  fingerprint: string;
  sessionToken: string;
  /** RFC3339. */
  sessionExpiresAt: string;
}

/** The /v1/challenge success shape (locked wire contract). */
export interface ChallengeResponse {
  nonce: string;
  serverPublicKey: string;
  /** Base64 std Ed25519 signature over `nonce || publicKey` raw bytes. */
  serverSignature: string;
}

/** The /v1/sessions success shape (locked wire contract). */
export interface SessionResponse {
  sessionToken: string;
  /** RFC3339. */
  sessionExpiresAt: string;
}

/** Inputs for one enrollment attempt (device name defaults ride the caller). */
export interface PairInput {
  code: string;
  name: string;
  /** Base64 std raw device public key. */
  publicKey: string;
  curve: DeviceCurve;
}

export interface ChallengeInput {
  /** Base64 std raw device public key. */
  publicKey: string;
  curve: DeviceCurve;
}

export interface SessionInput {
  /** Base64 std raw device public key. */
  publicKey: string;
  curve: DeviceCurve;
  /** The base64 nonce exactly as the challenge returned it. */
  nonce: string;
  /** Base64 std device-key signature over the nonce's raw bytes. */
  signature: string;
}

/** The three pairing routes, bound to one origin. */
export interface PairingClient {
  pair(input: PairInput): Promise<PairResponse>;
  challenge(input: ChallengeInput): Promise<ChallengeResponse>;
  sessions(input: SessionInput): Promise<SessionResponse>;
}

export interface PairingDeps {
  /** The gateway origin the routes post to (same origin as the served app). */
  origin: string;
  /** Injectable fetch; defaults to the global one (tests mock per call). */
  fetchImpl?: typeof fetch;
}

const PAIR_PATH = "/v1/pair";

const CHALLENGE_PATH = "/v1/challenge";

const SESSIONS_PATH = "/v1/sessions";

const FINGERPRINT_PATTERN = /^[0-9a-f]{64}$/;

function pairFetch(deps: PairingDeps): typeof fetch {
  return deps.fetchImpl ?? globalThis.fetch;
}

/** Decodes a base64 std field; false when it is not base64 at all. */
function isBase64Field(text: string): boolean {
  try {
    base64ToBytes(text);

    return true;
  } catch {
    return false;
  }
}

/**
 * Decodes the /v1/pair success body (locked wire contract): a base64 raw
 * 32-byte Ed25519 server identity key, its 64-hex SHA-256 fingerprint, a
 * non-empty session token, and an RFC3339 expiry.
 */
function isPairResponse(value: unknown): value is PairResponse {
  // SAFETY: `value` is the route's untyped JSON body; the predicate
  // validates every field before the caller sees any of them.
  const fields = (value ?? {}) as Partial<PairResponse>;
  const serverPublicKey = fields.serverPublicKey;

  if (
    typeof serverPublicKey !== "string" ||
    !isBase64Field(serverPublicKey) ||
    base64ToBytes(serverPublicKey).length !== 32
  ) {
    return false;
  }

  const fingerprint = fields.fingerprint;

  if (
    typeof fingerprint !== "string" ||
    !FINGERPRINT_PATTERN.test(fingerprint)
  ) {
    return false;
  }

  if (
    typeof fields.sessionToken !== "string" ||
    fields.sessionToken.length === 0
  ) {
    return false;
  }

  const expiresAt = fields.sessionExpiresAt;

  if (typeof expiresAt !== "string" || Number.isNaN(Date.parse(expiresAt))) {
    return false;
  }

  return true;
}

/**
 * Decodes the /v1/challenge success body (locked wire contract): a
 * non-empty base64 nonce, the raw 32-byte server identity key, and a
 * non-empty base64 server signature.
 */
function isChallengeResponse(value: unknown): value is ChallengeResponse {
  // SAFETY: `value` is the route's untyped JSON body; the predicate
  // validates every field before the caller sees any of them.
  const fields = (value ?? {}) as Partial<ChallengeResponse>;
  const serverPublicKey = fields.serverPublicKey;

  if (
    typeof serverPublicKey !== "string" ||
    !isBase64Field(serverPublicKey) ||
    base64ToBytes(serverPublicKey).length !== 32
  ) {
    return false;
  }

  const nonce = fields.nonce;

  if (
    typeof nonce !== "string" ||
    !isBase64Field(nonce) ||
    base64ToBytes(nonce).length === 0
  ) {
    return false;
  }

  const serverSignature = fields.serverSignature;

  if (
    typeof serverSignature !== "string" ||
    !isBase64Field(serverSignature) ||
    base64ToBytes(serverSignature).length === 0
  ) {
    return false;
  }

  return true;
}

/**
 * Decodes the /v1/sessions success body (locked wire contract): a non-empty
 * session token and an RFC3339 expiry.
 */
function isSessionResponse(value: unknown): value is SessionResponse {
  // SAFETY: `value` is the route's untyped JSON body; the predicate
  // validates every field before the caller sees any of them.
  const fields = (value ?? {}) as Partial<SessionResponse>;

  if (
    typeof fields.sessionToken !== "string" ||
    fields.sessionToken.length === 0
  ) {
    return false;
  }

  const expiresAt = fields.sessionExpiresAt;

  if (typeof expiresAt !== "string" || Number.isNaN(Date.parse(expiresAt))) {
    return false;
  }

  return true;
}

/** A route's contract predicate, applied to the raw JSON answer. */
type ContractGuard<T> = (value: unknown) => value is T;

/**
 * POSTs one JSON body and maps failures to the route's typed error. Body
 * fields are emitted in contract order with undefined keys omitted — an
 * empty string is never sent where the backend expects a value. The JSON
 * answer is decoded by the route's contract guard before it leaves the
 * boundary.
 */
async function postRoute<T>(
  deps: PairingDeps,
  path: string,
  body: Record<string, string>,
  onUnauthorized: () => Error,
  accepts: ContractGuard<T>
): Promise<T> {
  let response: Response;

  try {
    response = await pairFetch(deps)(`${deps.origin}${path}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  } catch (cause) {
    throw new Error(`${path}: request failed`, { cause });
  }

  if (!response.ok) {
    if (response.status === 401) {
      // The contract makes every 401 from a route indistinguishable — the
      // body (`{"error": …}`) is deliberately not inspected.
      throw onUnauthorized();
    }

    throw new Error(`${path}: unexpected status ${response.status}`);
  }

  let parsed: unknown;

  try {
    parsed = await response.json();
  } catch (cause) {
    throw new Error(`${path}: response was not JSON`, { cause });
  }

  if (!accepts(parsed)) {
    throw new Error(`${path}: response did not match the contract`);
  }

  return parsed;
}

/** Creates the route client bound to `deps.origin`. */
export function createPairingClient(deps: PairingDeps): PairingClient {
  return {
    pair: async (input: PairInput): Promise<PairResponse> => {
      const parsed = await postRoute(
        deps,
        PAIR_PATH,
        {
          code: input.code,
          name: input.name,
          publicKey: input.publicKey,
          curve: input.curve,
        },
        () => new PairingFailedError(),
        isPairResponse
      );

      // The fingerprint must describe the key it arrived with — a server
      // that signs one identity and claims another is refusing itself.
      const digest = await sha256Hex(base64ToBytes(parsed.serverPublicKey));

      if (digest !== parsed.fingerprint) {
        throw new FingerprintMismatchError(
          "enrollment fingerprint does not match the server public key"
        );
      }

      return parsed;
    },
    challenge: async (input: ChallengeInput): Promise<ChallengeResponse> => {
      return postRoute(
        deps,
        CHALLENGE_PATH,
        { publicKey: input.publicKey, curve: input.curve },
        () => new AuthFailedError(),
        isChallengeResponse
      );
    },
    sessions: async (input: SessionInput): Promise<SessionResponse> => {
      return postRoute(
        deps,
        SESSIONS_PATH,
        {
          publicKey: input.publicKey,
          curve: input.curve,
          nonce: input.nonce,
          signature: input.signature,
        },
        () => new AuthFailedError(),
        isSessionResponse
      );
    },
  };
}
