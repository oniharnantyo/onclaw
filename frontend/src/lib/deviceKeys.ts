/**
 * Device keypair (add-device-pairing task 4.1): the WebCrypto keys a client
 * enrolls and answers challenges with. The wire contract (add-device-pairing
 * design D2) fixes the SERVER identity key to Ed25519, but the DEVICE key
 * rides whichever curve the platform can do:
 *
 * - Ed25519 (`crypto.subtle.generateKey("Ed25519", …)`) when the platform
 *   ships it — raw 32-byte public key, raw 64-byte signatures.
 * - ECDSA P-256 fallback (SHA-256 digests) where it does not — raw public
 *   export is the 65-byte uncompressed point (`04 || X || Y`), signatures are
 *   the 64-byte IEEE P1363 `r || s` pair WebCrypto emits (NOT DER). Choice
 *   documented per design D6: every client shape uses the identical WebCrypto
 *   path, and the server accepts both curves, so no platform is locked out.
 *
 * Every function takes an optional `Crypto` (defaulting to the global one) so
 * tests drive real WebCrypto where the environment supports it and inject a
 * seam where it does not. Curve selection is inspectable and forceable
 * (`prefer`) — the rest of the client never branches on the curve: callers
 * hold a `DeviceKeyPair` and pass it around opaquely.
 *
 * Known consequence of the locked contract: server signatures are Ed25519
 * even when the device key is P-256, so an environment WITHOUT Ed25519
 * WebCrypto cannot verify the server identity at all. Verification then
 * answers false — the refusal path — rather than silently trusting the wire.
 */

/** The device key curves the gateway accepts (locked wire contract). */
export type DeviceCurve = "ed25519" | "p256";

/**
 * Byte buffers the crypto calls exchange: pinned to ArrayBuffer-backed
 * views, which is what BufferSource accepts and what every constructor in
 * this module produces.
 */
export type Bytes = Uint8Array<ArrayBuffer>;

/** One enrolled device key: opaque to callers beyond these fields. */
export interface DeviceKeyPair {
  curve: DeviceCurve;
  /** Base64 std (RFC 4648, padded) of the raw public bytes. */
  publicKey: string;
  /** The same raw bytes: 32B (Ed25519) or the 65B uncompressed point (P-256). */
  publicKeyRaw: Bytes;
  /** The private half as JWK — the only key material ever stored. */
  privateKeyJwk: JsonWebKey;
}

/** Curve-selection overrides; tests force the fallback with `prefer`. */
export interface GenerateKeyOptions {
  /** Skip the Ed25519 probe and generate this curve. */
  prefer?: DeviceCurve;
}

/** Resolves the WebCrypto handle or fails loudly when the host has none. */
export function deviceCrypto(): Crypto {
  const c: Crypto | undefined = globalThis.crypto;

  if (!c || !c.subtle) {
    // Every supported target (Wails webview, modern browsers, the Node-based
    // test env) exposes globalThis.crypto; this converts its absence into an
    // explicit error instead of a TypeError mid-sign.
    throw new Error("device keys: this environment has no WebCrypto");
  }

  return c;
}

/** Base64 std (padded) of raw bytes — the wire encoding for keys/sigs/nonces. */
export function bytesToBase64(bytes: Bytes): string {
  let binary = "";

  for (let i = 0; i < bytes.length; i += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }

  return btoa(binary);
}

/** Decodes base64 std (whitespace tolerated) back to raw bytes. */
export function base64ToBytes(text: string): Bytes {
  const binary = atob(text.replace(/\s+/g, ""));
  const bytes = new Uint8Array(binary.length);

  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }

  return bytes;
}

/** One buffer out of many (the challenge signs `nonce || publicKey`). */
export function concatBytes(...parts: Bytes[]): Bytes {
  const total = parts.reduce((n: number, p: Bytes) => n + p.length, 0);
  const out = new Uint8Array(total);
  let offset = 0;

  for (const part of parts) {
    out.set(part, offset);
    offset += part.length;
  }

  return out;
}

/** Lowercase hex of SHA-256 over raw bytes — the fingerprint encoding. */
export async function sha256Hex(
  bytes: Bytes,
  crypto: Crypto = deviceCrypto()
): Promise<string> {
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));

  return [...digest]
    .map((b: number) => b.toString(16).padStart(2, "0"))
    .join("");
}

/**
 * Whether this platform's WebCrypto implements Ed25519. Probed by actually
 * generating a key — feature detection by algorithm name alone lies on
 * older engines. No result cache: keygen happens once per enrollment, so
 * the probe cost is noise, and an uncached probe keeps injected cryptos
 * (tests) independent of each other.
 */
export async function ed25519Supported(
  crypto: Crypto = deviceCrypto()
): Promise<boolean> {
  try {
    await crypto.subtle.generateKey("Ed25519", true, ["sign", "verify"]);

    return true;
  } catch {
    return false;
  }
}

function assertRawPublicKey(bytes: Bytes, curve: DeviceCurve): void {
  const expected = curve === "ed25519" ? 32 : 65;

  if (bytes.length !== expected) {
    throw new Error(
      `device keys: ${curve} raw public key is ${bytes.length}B, want ${expected}B`
    );
  }
}

/**
 * Exports the public half as raw bytes. Ed25519 exports 32B directly; for
 * ECDSA the raw form is the 65B uncompressed point — `exportKey("raw")`
 * gives it where supported, otherwise the fixed P-256 SPKI header (26B) is
 * sliced off the SPKI encoding, which always ends with the point.
 */
async function exportRawPublicKey(
  publicKey: CryptoKey,
  curve: DeviceCurve,
  crypto: Crypto
): Promise<Bytes> {
  if (curve === "ed25519") {
    const raw = new Uint8Array(await crypto.subtle.exportKey("raw", publicKey));
    assertRawPublicKey(raw, curve);

    return raw;
  }

  try {
    const raw = new Uint8Array(await crypto.subtle.exportKey("raw", publicKey));

    if (raw.length === 65 && raw[0] === 0x04) {
      return raw;
    }
    // A platform that returns something else for "raw" falls through to
    // the SPKI slice below rather than trusting a non-point encoding.
  } catch {
    // Raw export unsupported for ECDSA here — the SPKI slice below is the
    // portable path.
  }

  const spki = new Uint8Array(await crypto.subtle.exportKey("spki", publicKey));

  // The last 65 bytes of a P-256 SPKI are the uncompressed point (the
  // fixed 26-byte algorithm header precedes it).
  const point = spki.slice(spki.length - 65);
  assertRawPublicKey(point, curve);

  return point;
}

/**
 * Generates the device keypair: Ed25519 when the platform ships it (or
 * `prefer` forces a curve — the test seam and a future server advertisement
 * share this knob), ECDSA P-256 otherwise.
 */
export async function generateDeviceKey(
  options: GenerateKeyOptions = {},
  crypto: Crypto = deviceCrypto()
): Promise<DeviceKeyPair> {
  const curve: DeviceCurve =
    options.prefer ?? ((await ed25519Supported(crypto)) ? "ed25519" : "p256");

  const algorithm: AlgorithmIdentifier | EcKeyGenParams =
    curve === "ed25519" ? "Ed25519" : { name: "ECDSA", namedCurve: "P-256" };

  // Extractable: the private half must export to JWK — that JWK is the
  // stored credential (design D2: no long-lived secret beyond the key).
  // SAFETY: generateKey with an asymmetric algorithm always yields a pair;
  // the union's symmetric single-key branch cannot occur here.
  const pair = (await crypto.subtle.generateKey(algorithm, true, [
    "sign",
    "verify",
  ])) as CryptoKeyPair;

  const publicKeyRaw = await exportRawPublicKey(pair.publicKey, curve, crypto);
  const privateKeyJwk = await crypto.subtle.exportKey("jwk", pair.privateKey);

  return {
    curve,
    publicKey: bytesToBase64(publicKeyRaw),
    publicKeyRaw,
    privateKeyJwk,
  };
}

/**
 * The import algorithm for a curve's key material: Ed25519 by name, ECDSA
 * with its curve — the JWK/raw import shape takes the named curve, while
 * the hash rides the SIGN/VERIFY algorithm, not the import one.
 */
function importAlgorithm(
  curve: DeviceCurve
): AlgorithmIdentifier | EcKeyImportParams {
  return curve === "ed25519"
    ? "Ed25519"
    : { name: "ECDSA", namedCurve: "P-256" };
}

/** The sign/verify algorithm for a curve (P-256 digests SHA-256). */
function signAlgorithm(curve: DeviceCurve): AlgorithmIdentifier | EcdsaParams {
  return curve === "ed25519" ? "Ed25519" : { name: "ECDSA", hash: "SHA-256" };
}

/**
 * Signs raw bytes with the stored private JWK. Ed25519 yields the raw
 * 64-byte signature; P-256 yields the 64-byte `r || s` P1363 pair (the
 * server parses that shape, not DER — noted for the route implementation).
 */
export async function signDeviceBytes(
  privateKeyJwk: JsonWebKey,
  curve: DeviceCurve,
  message: Bytes,
  crypto: Crypto = deviceCrypto()
): Promise<Bytes> {
  const key = await crypto.subtle.importKey(
    "jwk",
    privateKeyJwk,
    importAlgorithm(curve),
    false,
    ["sign"]
  );

  return new Uint8Array(
    await crypto.subtle.sign(signAlgorithm(curve), key, message)
  );
}

/**
 * Verifies a signature against a RAW public key of either curve — the
 * curve-aware verification seam (the client uses it for server-identity
 * checks and tests use it for round-trips; the server verifies device
 * signatures itself). Verification failure or an unsupported algorithm
 * answers false, never throws: callers treat "cannot verify" as refusal.
 */
export async function verifyWithRawPublicKey(
  publicKeyRaw: Bytes,
  curve: DeviceCurve,
  signature: Bytes,
  message: Bytes,
  crypto: Crypto = deviceCrypto()
): Promise<boolean> {
  try {
    const key = await crypto.subtle.importKey(
      "raw",
      publicKeyRaw,
      importAlgorithm(curve),
      true,
      ["verify"]
    );

    return await crypto.subtle.verify(
      signAlgorithm(curve),
      key,
      signature,
      message
    );
  } catch {
    return false;
  }
}

/**
 * Verifies the SERVER identity signature (challenge response). The wire
 * contract pins the server identity key to Ed25519 regardless of the
 * device's curve, so this is verification under the 32-byte raw server
 * key over `nonce || publicKey`. A platform without Ed25519 WebCrypto
 * answers false — the caller refuses (see the module doc).
 */
export async function verifyServerIdentitySignature(
  serverPublicKeyRaw: Bytes,
  signature: Bytes,
  message: Bytes,
  crypto: Crypto = deviceCrypto()
): Promise<boolean> {
  return verifyWithRawPublicKey(
    serverPublicKeyRaw,
    "ed25519",
    signature,
    message,
    crypto
  );
}
