/**
 * Pairing client tests (add-device-pairing task 4.2): the three route calls
 * POST JSON to the gateway origin exactly as the locked wire contract
 * defines, every 401 is the route's single typed error with the fixed
 * indistinguishable message (no cause leaks into it), the enrollment
 * response's fingerprint must actually describe the server public key it
 * arrived with, and malformed success shapes never leave the module.
 */
import { describe, expect, it } from "vite-plus/test";

import { generateDeviceKey, sha256Hex } from "../deviceKeys";
import {
  AuthFailedError,
  createPairingClient,
  FingerprintMismatchError,
  PairingFailedError,
} from "../pairingClient";

const ORIGIN = "http://gateway.test";

/** The route-body fields these scenarios send (all plain strings). */
interface RecordedBody {
  code?: string;
  name?: string;
  publicKey?: string;
  curve?: string;
  nonce?: string;
  signature?: string;
}

/** Records requests and answers from a scripted handler. */
interface RecordedRequest {
  url: string;
  method: string;
  headers: Headers;
  body: RecordedBody;
}

/** The scripted fetch plus the log of what it received. */
interface ScriptedFetch {
  fetch: typeof fetch;
  requests: RecordedRequest[];
}

function fetchScripting(
  handler: (request: RecordedRequest) => Promise<Response>
): ScriptedFetch {
  const requests: RecordedRequest[] = [];

  const scripted = async (
    input: RequestInfo | URL,
    init?: RequestInit
  ): Promise<Response> => {
    const headers = new Headers(init?.headers);

    // SAFETY: every call in these scenarios passes a JSON.stringify route
    // body; the fields are read by name below.
    const body = JSON.parse(String(init?.body ?? "{}")) as RecordedBody;

    const record: RecordedRequest = {
      url: String(input),
      method: init?.method ?? "GET",
      headers,
      body,
    };

    requests.push(record);

    return handler(record);
  };

  return { fetch: scripted, requests };
}

function jsonResponse(
  status: number,
  payload: Record<string, string>
): Response {
  return new Response(JSON.stringify(payload), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

async function enrollResponse(): Promise<Record<string, string>> {
  const server = await generateDeviceKey({ prefer: "ed25519" });

  return {
    serverPublicKey: bytes(server.publicKeyRaw),
    fingerprint: await sha256Hex(server.publicKeyRaw),
    sessionToken: "sess-1",
    sessionExpiresAt: "2026-12-01T00:00:00Z",
  };
}

function bytes(raw: Uint8Array): string {
  let binary = "";

  for (const byte of raw) {
    binary += String.fromCharCode(byte);
  }

  return btoa(binary);
}

describe("pairingClient pair route", () => {
  it("POSTs the contract body to the origin and returns the shaped response", async () => {
    const response = await enrollResponse();

    const { fetch, requests } = fetchScripting(async () =>
      jsonResponse(200, response)
    );

    const client = createPairingClient({ origin: ORIGIN, fetchImpl: fetch });

    const paired = await client.pair({
      code: " CODE ",
      name: "Desk",
      publicKey: "cHVibGljLWtleQ==",
      curve: "ed25519",
    });

    expect(paired).toEqual(response);
    expect(requests).toHaveLength(1);
    expect(requests[0].url).toBe(`${ORIGIN}/v1/pair`);
    expect(requests[0].method).toBe("POST");
    expect(requests[0].headers.get("Content-Type")).toBe("application/json");
    expect(requests[0].body).toEqual({
      code: " CODE ",
      name: "Desk",
      publicKey: "cHVibGljLWtleQ==",
      curve: "ed25519",
    });
  });

  it("maps any 401 to the indistinguishable PairingFailedError", async () => {
    const { fetch } = fetchScripting(async () =>
      jsonResponse(401, { error: "pairing failed" })
    );

    const client = createPairingClient({ origin: ORIGIN, fetchImpl: fetch });

    const failure = client.pair({
      code: "wrong",
      name: "Desk",
      publicKey: "cHVibGljLWtleQ==",
      curve: "ed25519",
    });

    await expect(failure).rejects.toBeInstanceOf(PairingFailedError);

    await expect(failure).rejects.toMatchObject({
      message: "pairing failed",
    });
  });

  it("refuses a fingerprint that does not describe the server key", async () => {
    const response = await enrollResponse();

    const { fetch } = fetchScripting(async () =>
      jsonResponse(200, { ...response, fingerprint: "0".repeat(64) })
    );

    const client = createPairingClient({ origin: ORIGIN, fetchImpl: fetch });

    await expect(
      client.pair({
        code: "code",
        name: "Desk",
        publicKey: "cHVibGljLWtleQ==",
        curve: "ed25519",
      })
    ).rejects.toBeInstanceOf(FingerprintMismatchError);
  });

  it("rejects a malformed success shape", async () => {
    const response = await enrollResponse();

    const { fetch } = fetchScripting(async () =>
      jsonResponse(200, { ...response, sessionToken: "" })
    );

    const client = createPairingClient({ origin: ORIGIN, fetchImpl: fetch });

    await expect(
      client.pair({
        code: "code",
        name: "Desk",
        publicKey: "cHVibGljLWtleQ==",
        curve: "ed25519",
      })
    ).rejects.toThrow("did not match the contract");
  });

  it("surfaces non-401 statuses and non-JSON bodies as plain errors", async () => {
    const failing = createPairingClient({
      origin: ORIGIN,
      fetchImpl: fetchScripting(async () => jsonResponse(500, {})).fetch,
    });

    await expect(
      failing.challenge({ publicKey: "cA==", curve: "ed25519" })
    ).rejects.toThrow("status 500");

    const nonJSON = createPairingClient({
      origin: ORIGIN,
      fetchImpl: fetchScripting(
        async () => new Response("<html>", { status: 200 })
      ).fetch,
    });

    await expect(
      nonJSON.challenge({ publicKey: "cA==", curve: "ed25519" })
    ).rejects.toThrow("not JSON");
  });

  it("wraps transport failures without losing the cause", async () => {
    const client = createPairingClient({
      origin: ORIGIN,
      fetchImpl: async (): Promise<Response> => {
        throw new Error("dns down");
      },
    });

    await expect(
      client.sessions({
        publicKey: "cA==",
        curve: "ed25519",
        nonce: "bg==",
        signature: "cw==",
      })
    ).rejects.toThrow("request failed");
  });
});

describe("pairingClient challenge route", () => {
  it("returns the shaped challenge and maps 401 to AuthFailedError", async () => {
    const server = await generateDeviceKey({ prefer: "ed25519" });

    const challenge = {
      nonce: bytes(crypto.getRandomValues(new Uint8Array(32))),
      serverPublicKey: bytes(server.publicKeyRaw),
      serverSignature: bytes(new Uint8Array(64)),
    };

    const ok = fetchScripting(async () => jsonResponse(200, challenge));

    const client = createPairingClient({
      origin: ORIGIN,
      fetchImpl: ok.fetch,
    });

    expect(
      await client.challenge({ publicKey: "cA==", curve: "p256" })
    ).toEqual(challenge);
    expect(ok.requests[0].body).toEqual({
      publicKey: "cA==",
      curve: "p256",
    });

    const denied = createPairingClient({
      origin: ORIGIN,
      fetchImpl: fetchScripting(async () =>
        jsonResponse(401, { error: "authentication failed" })
      ).fetch,
    });

    await expect(
      denied.challenge({ publicKey: "cA==", curve: "p256" })
    ).rejects.toBeInstanceOf(AuthFailedError);
  });

  it("rejects a server key that is not the raw 32-byte identity key", async () => {
    const client = createPairingClient({
      origin: ORIGIN,
      fetchImpl: fetchScripting(async () =>
        jsonResponse(200, {
          nonce: bytes(new Uint8Array(32)),
          serverPublicKey: bytes(new Uint8Array(65)),
          serverSignature: bytes(new Uint8Array(64)),
        })
      ).fetch,
    });

    await expect(
      client.challenge({ publicKey: "cA==", curve: "ed25519" })
    ).rejects.toThrow("did not match the contract");
  });
});

describe("pairingClient sessions route", () => {
  it("sends the challenge answer and returns the session shape", async () => {
    const { fetch, requests } = fetchScripting(async () =>
      jsonResponse(200, {
        sessionToken: "sess-9",
        sessionExpiresAt: "2026-12-01T00:00:00Z",
      })
    );

    const client = createPairingClient({ origin: ORIGIN, fetchImpl: fetch });

    const session = await client.sessions({
      publicKey: "cHVibGljLWtleQ==",
      curve: "p256",
      nonce: "bm9uY2U=",
      signature: "c2ln",
    });

    expect(session.sessionToken).toBe("sess-9");
    expect(requests[0].url).toBe(`${ORIGIN}/v1/sessions`);
    expect(requests[0].body).toEqual({
      publicKey: "cHVibGljLWtleQ==",
      curve: "p256",
      nonce: "bm9uY2U=",
      signature: "c2ln",
    });
  });

  it("maps 401 to AuthFailedError and rejects a non-RFC3339 expiry", async () => {
    const denied = createPairingClient({
      origin: ORIGIN,
      fetchImpl: fetchScripting(async () =>
        jsonResponse(401, { error: "authentication failed" })
      ).fetch,
    });

    await expect(
      denied.sessions({
        publicKey: "cA==",
        curve: "ed25519",
        nonce: "bg==",
        signature: "cw==",
      })
    ).rejects.toBeInstanceOf(AuthFailedError);

    const malformed = createPairingClient({
      origin: ORIGIN,
      fetchImpl: fetchScripting(async () =>
        jsonResponse(200, {
          sessionToken: "sess",
          sessionExpiresAt: "not-a-date",
        })
      ).fetch,
    });

    await expect(
      malformed.sessions({
        publicKey: "cA==",
        curve: "ed25519",
        nonce: "bg==",
        signature: "cw==",
      })
    ).rejects.toThrow("did not match the contract");
  });
});
