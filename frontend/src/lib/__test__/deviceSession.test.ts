/**
 * Device session tests (add-device-pairing tasks 4.1–4.3): the stored
 * record round-trips and a corrupted one reads as absent, enrollment
 * persists the pinned fingerprint and holds the first token while a failed
 * pair persists NOTHING, re-minting verifies the server's identity against
 * the PINNED fingerprint before any credential is sent (mismatch → refusal
 * with the record intact, sessions route never called), and the wire attach
 * wrappers add the Bearer header / WS ?token= strictly to same-origin
 * /wails/* requests while leaving everything else untouched.
 */
import { afterEach, beforeEach, describe, expect, it } from "vite-plus/test";

import { base64ToBytes, sha256Hex } from "../deviceKeys";
import {
  DEVICE_STORAGE_KEY,
  clearDeviceRecord,
  clearSessionToken,
  enroll,
  getSessionToken,
  installSessionAttach,
  loadDeviceRecord,
  onWailsFailure,
  remint,
  setSessionToken,
  type SessionDeps,
  type WailsFailure,
} from "../deviceSession";
import {
  AuthFailedError,
  FingerprintMismatchError,
  PairingFailedError,
} from "../pairingClient";
import {
  createFakeGateway,
  responseOf,
  type FakeGateway,
  type FakeRequest,
} from "./fakeGateway";

const ORIGIN = "http://localhost:3000";

/** A Map-backed Storage double — the seam for the localStorage record. */
function memoryStorage(): Storage {
  const map = new Map<string, string>();

  return {
    get length(): number {
      return map.size;
    },
    clear: (): void => {
      map.clear();
    },
    getItem: (key: string): string | null => map.get(key) ?? null,
    key: (): string | null => null,
    removeItem: (key: string): void => {
      map.delete(key);
    },
    setItem: (key: string, value: string): void => {
      map.set(key, value);
    },
  };
}

function depsWith(gateway: FakeGateway, storage: Storage): SessionDeps {
  return {
    crypto,
    // Indirection: scenarios that swap the fake's behavior after enrollment
    // (revocation) reassign gateway.fetch; deps must follow the swap.
    fetchImpl: (...args: Parameters<typeof fetch>) => gateway.fetch(...args),
    storage,
    origin: ORIGIN,
  };
}

/** Enrolls through the fake gateway and returns the deps for re-minting. */
async function enrolledDeps(
  gateway: FakeGateway,
  storage: Storage
): Promise<SessionDeps> {
  const deps = depsWith(gateway, storage);

  await enroll(deps, { code: "PAIR-CODE-1", name: "Test bench" });

  return deps;
}

describe("deviceSession storage", () => {
  it("round-trips the record under buddies.device.v1", async () => {
    const storage = memoryStorage();
    const gateway = createFakeGateway("PAIR-CODE-1");
    const deps = depsWith(gateway, storage);

    await enroll(deps, { code: "PAIR-CODE-1", name: "Test bench" });

    const record = loadDeviceRecord(storage);

    expect(record).not.toBeNull();
    expect(record?.domain).toBe(ORIGIN);
    expect(record?.name).toBe("Test bench");
    expect(record?.curve).toBe("ed25519");
    expect(record?.pinnedFingerprint).toMatch(/^[0-9a-f]{64}$/);
    expect(record?.privateKeyJwk.kty).toBe("OKP");
    expect(storage.getItem(DEVICE_STORAGE_KEY)).toContain(ORIGIN);
  });

  it("reads a corrupted record as absent, not as a crash", () => {
    const storage = memoryStorage();

    expect(loadDeviceRecord(storage)).toBeNull();

    storage.setItem(DEVICE_STORAGE_KEY, "{not json");
    expect(loadDeviceRecord(storage)).toBeNull();

    storage.setItem(DEVICE_STORAGE_KEY, JSON.stringify({ domain: ORIGIN }));
    expect(loadDeviceRecord(storage)).toBeNull();

    storage.setItem(
      DEVICE_STORAGE_KEY,
      JSON.stringify({
        domain: ORIGIN,
        curve: "rsa2048",
        publicKey: "cA==",
        privateKeyJwk: { kty: "OKP" },
        pinnedFingerprint: "0".repeat(64),
        name: "x",
        pairedAt: "2026-01-01T00:00:00Z",
      })
    );
    expect(loadDeviceRecord(storage)).toBeNull();
  });

  it("clearDeviceRecord drops the stored enrollment", async () => {
    const storage = memoryStorage();
    await enrolledDeps(createFakeGateway("PAIR-CODE-1"), storage);

    clearDeviceRecord(storage);

    expect(loadDeviceRecord(storage)).toBeNull();
  });
});

describe("deviceSession enrollment", () => {
  beforeEach((): void => {
    clearSessionToken();
  });

  it("persists the pin and holds the first session token", async () => {
    const storage = memoryStorage();
    const gateway = createFakeGateway("PAIR-CODE-1");
    const deps = depsWith(gateway, storage);

    const paired = await enroll(deps, {
      code: "PAIR-CODE-1",
      name: "Test bench",
    });

    expect(paired.sessionToken).toBe("sess-1");
    expect(getSessionToken()).toBe("sess-1");

    const record = loadDeviceRecord(storage);
    const pairRequest = gateway.requests[0];

    expect(pairRequest.path).toBe("/v1/pair");
    expect(pairRequest.body).toMatchObject({
      code: "PAIR-CODE-1",
      name: "Test bench",
      curve: "ed25519",
    });

    // The pin is the fingerprint of the server key the response carried.
    const serverRaw = base64ToBytes(
      String(responseOf(pairRequest).serverPublicKey)
    );

    expect(record?.pinnedFingerprint).toBe(await sha256Hex(serverRaw));
    expect(record?.pinnedFingerprint).toBe(paired.fingerprint);
  });

  it("cannot redeem the same code twice (single-use)", async () => {
    const first = memoryStorage();
    const second = memoryStorage();
    const gateway = createFakeGateway("PAIR-CODE-1");

    await enroll(depsWith(gateway, first), {
      code: "PAIR-CODE-1",
      name: "First",
    });
    clearSessionToken();

    await expect(
      enroll(depsWith(gateway, second), {
        code: "PAIR-CODE-1",
        name: "Second",
      })
    ).rejects.toBeInstanceOf(PairingFailedError);

    expect(loadDeviceRecord(second)).toBeNull();
  });

  it("persists NOTHING when the code is wrong", async () => {
    const storage = memoryStorage();
    const gateway = createFakeGateway("PAIR-CODE-1");
    const deps = depsWith(gateway, storage);

    await expect(
      enroll(deps, { code: "WRONG", name: "Test bench" })
    ).rejects.toBeInstanceOf(PairingFailedError);

    expect(loadDeviceRecord(storage)).toBeNull();
    // A failed pair never mints a token; the request log shows only the
    // pair attempt (no sessions call rode along).
    expect(
      gateway.requests.every((r: FakeRequest) => r.path === "/v1/pair")
    ).toBe(true);
  });
});

describe("deviceSession re-mint", () => {
  it("challenge → verify pin → sign → sessions, in that order", async () => {
    const storage = memoryStorage();
    const gateway = createFakeGateway("PAIR-CODE-1");
    const deps = await enrolledDeps(gateway, storage);
    const record = loadDeviceRecord(storage);
    const pinned = record?.pinnedFingerprint ?? "";

    const session = await remint(deps);

    expect(session.sessionToken).toBe("sess-2");
    expect(getSessionToken()).toBe("sess-2");

    const paths = gateway.requests.map((r: FakeRequest) => r.path);

    expect(paths).toEqual(["/v1/pair", "/v1/challenge", "/v1/sessions"]);

    const challengeRequest = gateway.requests[1];
    const sessionsRequest = gateway.requests[2];
    const challengeResponse = responseOf(challengeRequest);

    expect(sessionsRequest.body.publicKey).toBe(record?.publicKey);
    expect(sessionsRequest.body.curve).toBe(record?.curve);
    expect(sessionsRequest.body.nonce).toBe(challengeResponse.nonce);

    // The server key presented by the challenge still hashes to the pin.
    const serverRaw = base64ToBytes(String(challengeResponse.serverPublicKey));

    expect(await sha256Hex(serverRaw)).toBe(pinned);
  });

  it("refuses a rotated server identity BEFORE sending the credential", async () => {
    const storage = memoryStorage();
    const gateway = createFakeGateway("PAIR-CODE-1");
    const deps = await enrolledDeps(gateway, storage);

    // The DNS-hijack/replacement: the same origin now presents a new key.
    await gateway.rotateIdentity();

    await expect(remint(deps)).rejects.toBeInstanceOf(FingerprintMismatchError);

    const paths = gateway.requests.map((r: FakeRequest) => r.path);

    // Challenge happened; /v1/sessions never saw the device credential.
    expect(paths).toEqual(["/v1/pair", "/v1/challenge"]);
    expect(loadDeviceRecord(storage)).not.toBeNull();
    expect(getSessionToken()).toBe("sess-1");
  });

  it("refuses a challenge the server cannot prove possession of", async () => {
    const storage = memoryStorage();
    const gateway = createFakeGateway("PAIR-CODE-1");
    const deps = await enrolledDeps(gateway, storage);

    // The key hashes to the pin, but the signature comes from another key.
    gateway.forgeSignatures = true;

    await expect(remint(deps)).rejects.toBeInstanceOf(FingerprintMismatchError);

    expect(gateway.requests.map((r: FakeRequest) => r.path)).toEqual([
      "/v1/pair",
      "/v1/challenge",
    ]);
  });

  it("propagates the revoked-device 401 as AuthFailedError", async () => {
    const storage = memoryStorage();
    const gateway = createFakeGateway("PAIR-CODE-1");
    const deps = await enrolledDeps(gateway, storage);

    // Simulate revocation: the gateway stops accepting the device proof.
    gateway.forgeSignatures = false;
    const originalFetch = gateway.fetch;
    gateway.fetch = async (
      input: RequestInfo | URL,
      init?: RequestInit
    ): Promise<Response> => {
      const response = await originalFetch(input, init);

      if (
        new URL(String(input), ORIGIN).pathname === "/v1/sessions" &&
        response.ok
      ) {
        return new Response(
          JSON.stringify({ error: "authentication failed" }),
          {
            status: 401,
          }
        );
      }

      return response;
    };

    await expect(remint(deps)).rejects.toBeInstanceOf(AuthFailedError);
    expect(gateway.requests.map((r: FakeRequest) => r.path)).toEqual([
      "/v1/pair",
      "/v1/challenge",
      "/v1/sessions",
    ]);
  });

  it("fails fast with no stored device", async () => {
    const storage = memoryStorage();
    const gateway = createFakeGateway("PAIR-CODE-1");

    await expect(remint(depsWith(gateway, storage))).rejects.toThrow(
      "no paired device"
    );
    expect(gateway.requests).toHaveLength(0);
  });
});

describe("session token holder", () => {
  it("is memory-only and clearable", () => {
    setSessionToken("tok");
    expect(getSessionToken()).toBe("tok");
    clearSessionToken();
    expect(getSessionToken()).toBeNull();
  });
});

describe("wire attach: fetch wrapper", () => {
  const seen: Array<{ url: string; init?: RequestInit }> = [];

  /** The Authorization header the wrapper handed the base, or null. */
  function authorizationOf(entry: { init?: RequestInit }): string | null {
    const headers = entry.init?.headers;

    return headers instanceof Headers ? headers.get("Authorization") : null;
  }

  const base = async (
    url: RequestInfo | URL,
    init?: RequestInit
  ): Promise<Response> => {
    seen.push({ url: String(url), init });

    return new Response("ok", { status: 200 });
  };

  let uninstall: (() => void) | null = null;

  beforeEach((): void => {
    seen.length = 0;
    clearSessionToken();
    uninstall = installSessionAttach({ fetchBase: base });
  });

  afterEach((): void => {
    if (uninstall !== null) {
      uninstall();
      uninstall = null;
    }

    clearSessionToken();
  });

  it("adds the Bearer header to same-origin /wails/* only", async () => {
    setSessionToken("tok-1");

    await window.fetch("/wails/runtime", { method: "POST" });
    await window.fetch("/wails/stream/poll");
    await window.fetch("/v1/pair", { method: "POST" });
    await window.fetch("https://else.example/wails/runtime", {
      method: "POST",
    });
    await window.fetch("v1/other");

    expect(seen).toHaveLength(5);
    expect(authorizationOf(seen[0])).toBe("Bearer tok-1");
    expect(authorizationOf(seen[1])).toBe("Bearer tok-1");
    // Non-/wails and cross-origin targets stay untouched.
    expect(authorizationOf(seen[2])).toBeNull();
    expect(authorizationOf(seen[3])).toBeNull();
    expect(authorizationOf(seen[4])).toBeNull();
  });

  it("passes through untouched when no token is held (desktop path)", async () => {
    await window.fetch("/wails/runtime", { method: "POST" });

    expect(seen).toHaveLength(1);
    expect(seen[0].init?.headers).toBeUndefined();
  });

  it("merges with existing init headers", async () => {
    setSessionToken("tok-2");

    await window.fetch("/wails/runtime", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "x-wails-client-id": "c1",
      },
    });

    const headers = seen[0].init?.headers;

    expect(headers).toBeInstanceOf(Headers);

    // SAFETY: the instanceof check above narrows the wrapper's Headers
    // output; the assertions read the merged result.
    const merged = headers as Headers;

    expect(merged.get("Authorization")).toBe("Bearer tok-2");
    expect(merged.get("Content-Type")).toBe("application/json");
    expect(merged.get("x-wails-client-id")).toBe("c1");
  });

  it("feeds 401s of same-origin /wails/* to onWailsFailure", async () => {
    const failingBase = async (): Promise<Response> =>
      new Response("nope", { status: 401 });

    const restore = installSessionAttach({ fetchBase: failingBase });
    const failures: Array<{ status: number; path: string }> = [];

    const off = onWailsFailure((failure: WailsFailure): void => {
      failures.push(failure);
    });

    try {
      await window.fetch("/wails/runtime", { method: "POST" });
      await window.fetch("/wails/stream/send", { method: "POST" });
      await window.fetch("/v1/pair", { method: "POST" });
      await window.fetch("https://else.example/wails/runtime");
    } finally {
      off();
      restore();
    }

    expect(failures).toEqual([
      { status: 401, path: "/wails/runtime" },
      { status: 401, path: "/wails/stream/send" },
    ]);
  });
});

describe("wire attach: WebSocket token parameter", () => {
  /** Captures the URL each constructed socket received. */
  class FakeSocket {
    url: string;

    constructor(url: string) {
      this.url = url;
    }
  }

  let uninstall: (() => void) | null = null;
  let sockets: WebSocket[] = [];

  /** The URL the most recently constructed fake socket received. */
  interface FakeProbe {
    lastURL(): string | null;
  }

  function readLastURL(): FakeProbe {
    return {
      lastURL: (): string | null => {
        const last = sockets.at(-1);

        if (last === undefined) {
          return null;
        }

        // SAFETY: every socket in the log came from the fake constructor.
        const fake = last as FakeSocket;

        return fake.url;
      },
    };
  }

  afterEach((): void => {
    if (uninstall !== null) {
      uninstall();
      uninstall = null;
    }

    sockets = [];
    clearSessionToken();
  });

  /** Installs the wrapper over the URL-recording fake. */
  function installFake(): FakeProbe {
    // SAFETY: the fake only records the constructor's URL; the wrapper's
    // constructor overload never touches the instance beyond passing it
    // through, and the test reads the recorded url only.
    const stub: unknown = FakeSocket;

    // SAFETY: the wrapper's constructor overload never touches the fake
    // beyond passing the URL argument through; the test reads the recorded
    // url only.
    uninstall = installSessionAttach({
      webSocketBase: stub as typeof WebSocket,
    });

    return readLastURL();
  }

  function open(url: string): void {
    sockets.push(new window.WebSocket(url));
  }

  it("appends ?token= to same-origin /wails/* WS URLs only", () => {
    setSessionToken("tok-ws");
    const fake = installFake();

    open("ws://localhost:3000/wails/events");
    expect(fake.lastURL()).toBe(
      "ws://localhost:3000/wails/events?token=tok-ws"
    );

    // A wss:// URL is a different origin from this http:// page — the
    // same rule the fetch wrapper applies; never a credential leak.
    open("wss://localhost:3000/wails/stream/ws");
    expect(fake.lastURL()).toBe("wss://localhost:3000/wails/stream/ws");

    open("ws://else.example/wails/events");
    expect(fake.lastURL()).toBe("ws://else.example/wails/events");

    open("ws://localhost:3000/other/ws");
    expect(fake.lastURL()).toBe("ws://localhost:3000/other/ws");
  });

  it("leaves a URL that already carries a token untouched", () => {
    setSessionToken("tok-ws");
    const fake = installFake();

    open("ws://localhost:3000/wails/events?token=from-server");

    expect(fake.lastURL()).toBe(
      "ws://localhost:3000/wails/events?token=from-server"
    );
  });

  it("injects nothing when no token is held", () => {
    const fake = installFake();

    open("ws://localhost:3000/wails/events");

    expect(fake.lastURL()).toBe("ws://localhost:3000/wails/events");
  });

  it("uninstall restores the previous constructor", () => {
    const real = window.WebSocket;
    installFake();

    expect(window.WebSocket).not.toBe(real);

    uninstall?.();
    uninstall = null;

    expect(window.WebSocket).toBe(real);
  });
});
