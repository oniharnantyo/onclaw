/**
 * Device key tests (add-device-pairing task 4.1): the curve-aware keygen
 * picks Ed25519 where the platform ships it (the Node test env does) and
 * falls back to ECDSA P-256 when forced or when the probe fails, both
 * curves round-trip sign/verify with raw public keys, the stored private
 * JWK re-imports and keeps signing verifiably, the raw public encodings are
 * exactly the wire shapes (32B Ed25519, 65B uncompressed P-256 point), and
 * the codec helpers agree with the contract's base64/fingerprint encodings.
 */
import { describe, expect, it } from "vite-plus/test";

import {
  base64ToBytes,
  bytesToBase64,
  concatBytes,
  deviceCrypto,
  ed25519Supported,
  generateDeviceKey,
  sha256Hex,
  signDeviceBytes,
  verifyServerIdentitySignature,
  verifyWithRawPublicKey,
  type Bytes,
} from "../deviceKeys";

const MESSAGE: Bytes = new TextEncoder().encode("challenge nonce");

describe("deviceKeys codec helpers", () => {
  it("round-trips base64 std (RFC 4648, padded)", () => {
    const bytes = new Uint8Array([0, 1, 250, 251, 255]);
    const encoded = bytesToBase64(bytes);

    // The RFC 4648 encoding of 00 01 FA FB FF, padding included.
    expect(encoded).toBe("AAH6+/8=");
    expect([...base64ToBytes(encoded)]).toEqual([...bytes]);
  });

  it("tolerates whitespace when decoding", () => {
    expect([...base64ToBytes("AAH6 +/8=\n")]).toEqual([0, 1, 250, 251, 255]);
  });

  it("concatenates byte parts for the nonce || publicKey message", () => {
    const joined = concatBytes(new Uint8Array([1, 2]), new Uint8Array([3]));

    expect([...joined]).toEqual([1, 2, 3]);
  });

  it("hashes the fingerprint encoding (lowercase hex SHA-256)", async () => {
    // The well-known SHA-256 vector for the empty input.
    expect(await sha256Hex(new Uint8Array(0))).toBe(
      "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
    );
  });
});

describe("deviceKeys Ed25519", () => {
  it("generates the raw 32-byte public key shape", async () => {
    const key = await generateDeviceKey();

    expect(key.curve).toBe("ed25519");
    expect(key.publicKeyRaw.length).toBe(32);
    expect(key.publicKey).toBe(bytesToBase64(key.publicKeyRaw));
  });

  it("signs and verifies over the raw public key", async () => {
    const key = await generateDeviceKey();

    const signature = await signDeviceBytes(
      key.privateKeyJwk,
      key.curve,
      MESSAGE
    );

    expect(signature.length).toBe(64);
    expect(
      await verifyWithRawPublicKey(
        key.publicKeyRaw,
        "ed25519",
        signature,
        MESSAGE
      )
    ).toBe(true);
    expect(
      await verifyWithRawPublicKey(
        key.publicKeyRaw,
        "ed25519",
        signature,
        new TextEncoder().encode("other nonce")
      )
    ).toBe(false);
  });

  it("keeps signing verifiably after a JWK re-import", async () => {
    const key = await generateDeviceKey();

    // A fresh sign from the SAME stored JWK must verify under the raw
    // public key — the storage round trip the re-mint path relies on.
    const signature = await signDeviceBytes(
      key.privateKeyJwk,
      key.curve,
      MESSAGE
    );

    expect(
      await verifyWithRawPublicKey(
        key.publicKeyRaw,
        "ed25519",
        signature,
        MESSAGE
      )
    ).toBe(true);
  });
});

describe("deviceKeys ECDSA P-256 fallback", () => {
  it("generates the 65-byte uncompressed point", async () => {
    const key = await generateDeviceKey({ prefer: "p256" });

    expect(key.curve).toBe("p256");
    expect(key.publicKeyRaw.length).toBe(65);
    expect(key.publicKeyRaw[0]).toBe(0x04);
    expect(key.publicKey).toBe(bytesToBase64(key.publicKeyRaw));
  });

  it("signs P-256 + SHA-256 (P1363 r||s) and verifies", async () => {
    const key = await generateDeviceKey({ prefer: "p256" });

    const signature = await signDeviceBytes(
      key.privateKeyJwk,
      key.curve,
      MESSAGE
    );

    // WebCrypto ECDSA emits the 64-byte r||s pair, never DER.
    expect(signature.length).toBe(64);
    expect(
      await verifyWithRawPublicKey(key.publicKeyRaw, "p256", signature, MESSAGE)
    ).toBe(true);
    expect(
      await verifyWithRawPublicKey(
        key.publicKeyRaw,
        "p256",
        signature,
        new TextEncoder().encode("tampered")
      )
    ).toBe(false);
  });

  it("keeps P-256 signing verifiable after a JWK re-import", async () => {
    const key = await generateDeviceKey({ prefer: "p256" });

    const signature = await signDeviceBytes(
      key.privateKeyJwk,
      key.curve,
      MESSAGE
    );

    expect(
      await verifyWithRawPublicKey(key.publicKeyRaw, "p256", signature, MESSAGE)
    ).toBe(true);
  });
});

describe("deviceKeys server identity verification", () => {
  it("verifies the Ed25519 server signature regardless of device curve", async () => {
    const server = await generateDeviceKey({ prefer: "ed25519" });
    const device = await generateDeviceKey({ prefer: "p256" });
    const nonce: Bytes = new TextEncoder().encode("nonce");
    const message = concatBytes(nonce, device.publicKeyRaw);

    const signature = await signDeviceBytes(
      server.privateKeyJwk,
      "ed25519",
      message
    );

    expect(
      await verifyServerIdentitySignature(
        server.publicKeyRaw,
        signature,
        message
      )
    ).toBe(true);
  });

  it("answers false for a wrong key, wrong message, or bogus signature", async () => {
    const server = await generateDeviceKey({ prefer: "ed25519" });
    const other = await generateDeviceKey({ prefer: "ed25519" });
    const message: Bytes = new TextEncoder().encode("nonce");

    const signature = await signDeviceBytes(
      server.privateKeyJwk,
      "ed25519",
      message
    );

    expect(
      await verifyServerIdentitySignature(
        other.publicKeyRaw,
        signature,
        message
      )
    ).toBe(false);
    expect(
      await verifyServerIdentitySignature(
        server.publicKeyRaw,
        signature,
        MESSAGE
      )
    ).toBe(false);
    expect(
      await verifyServerIdentitySignature(
        server.publicKeyRaw,
        new Uint8Array(64),
        message
      )
    ).toBe(false);
    expect(
      await verifyServerIdentitySignature(
        server.publicKeyRaw,
        new Uint8Array(0),
        message
      )
    ).toBe(false);
  });
});

describe("deviceKeys curve selection", () => {
  it("probes Ed25519 support with real WebCrypto", async () => {
    expect(await ed25519Supported()).toBe(true);
  });

  it("falls back to P-256 when the platform rejects Ed25519", async () => {
    const real = deviceCrypto();
    // A stand-in subtle whose Ed25519 generateKey always fails — the shape
    // of a WebCrypto build without the algorithm (older Chromium, older
    // Safari). Every other member delegates to the real subtle, bound so
    // the engine's internal `this` brand still matches.
    const generateKey = real.subtle.generateKey.bind(real.subtle);

    // SAFETY: the stub binds every SubtleCrypto member to the real backend
    // and diverges only in generateKey (Ed25519 → reject) — the exact
    // scenario under test.
    const limitedSubtle = Object.assign(Object.create(null), {
      digest: real.subtle.digest.bind(real.subtle),
      deriveBits: real.subtle.deriveBits.bind(real.subtle),
      deriveKey: real.subtle.deriveKey.bind(real.subtle),
      generateKey: (
        algorithm: AlgorithmIdentifier | EcKeyGenParams,
        extractable: boolean,
        keyUsages: KeyUsage[]
      ): Promise<CryptoKeyPair | CryptoKey> =>
        algorithm === "Ed25519"
          ? Promise.reject(new Error("unrecognized algorithm"))
          : generateKey(algorithm, extractable, keyUsages),
      importKey: real.subtle.importKey.bind(real.subtle),
      exportKey: real.subtle.exportKey.bind(real.subtle),
      wrapKey: real.subtle.wrapKey.bind(real.subtle),
      unwrapKey: real.subtle.unwrapKey.bind(real.subtle),
      sign: real.subtle.sign.bind(real.subtle),
      verify: real.subtle.verify.bind(real.subtle),
      encrypt: real.subtle.encrypt.bind(real.subtle),
      decrypt: real.subtle.decrypt.bind(real.subtle),
    }) as SubtleCrypto;

    // SAFETY: the Crypto shell pairs the stubbed subtle with the real RNG;
    // the keygen touches nothing else on the Crypto surface.
    const limited = {
      subtle: limitedSubtle,
      getRandomValues: real.getRandomValues.bind(real),
      randomUUID: real.randomUUID.bind(real),
    } as Crypto;

    expect(await ed25519Supported(limited)).toBe(false);

    const key = await generateDeviceKey({}, limited);

    expect(key.curve).toBe("p256");
    expect(key.publicKeyRaw.length).toBe(65);
  });
});
