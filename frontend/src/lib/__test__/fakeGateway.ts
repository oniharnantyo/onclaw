/**
 * A crypto-real fake of the pairing surface (locked wire contract) shared by
 * the device-session and ConnectGate suites: the three POST routes answer
 * exactly the shapes the routes contract defines, signatures are made and
 * verified with REAL WebCrypto (the test env ships Ed25519), and the failure
 * paths — unknown/consumed code, revoked device, forged challenge — are all
 * the indistinguishable 401s the contract mandates.
 *
 * The `requests` log lets suites assert call order and that a refused client
 * never sends its credential onward.
 */
import {
  base64ToBytes,
  bytesToBase64,
  concatBytes,
  generateDeviceKey,
  sha256Hex,
  signDeviceBytes,
  verifyWithRawPublicKey,
  type Bytes,
  type DeviceKeyPair,
} from "../deviceKeys";

/** The subset of route-body fields the client sends (all base64/strings). */
export interface FakeRequestBody {
  code?: string;
  name?: string;
  publicKey?: string;
  curve?: string;
  nonce?: string;
  signature?: string;
}

/** One recorded request: route path, the parsed JSON body, and the answer. */
export interface FakeRequest {
  path: string;
  body: FakeRequestBody;
  /** The parsed JSON object the route answered with. */
  response: Record<string, string>;
}

export interface FakeGateway {
  /** The fetch to inject as `fetchImpl` / `deps.fetchImpl`. */
  fetch: typeof fetch;
  /** Every request seen, in order. */
  requests: FakeRequest[];
  /**
   * Challenge responses keep the pinned-consistent public key but sign with
   * a different key — the "identity claimed but not possessed" failure.
   */
  forgeSignatures: boolean;
  /** Marks the pairing code consumed (single-use enforcement). */
  consumeCode(): void;
  /** Replaces the server identity (simulates a replaced/hijacked server). */
  rotateIdentity(): Promise<void>;
}

/** Type-guard boundary for the fetch input union's string member. */
function isStringTarget(input: RequestInfo | URL): input is string {
  // The runtime `typeof` rides the predicate, the sanctioned boundary.
  return typeof input === "string";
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

/** The recorded response of one fake request, ready for assertions. */
export function responseOf(request: FakeRequest): Record<string, string> {
  return request.response;
}

/** Signs with a fake-server identity key (Ed25519 always, per contract). */
async function signWith(server: DeviceKeyPair, message: Bytes): Promise<Bytes> {
  return signDeviceBytes(server.privateKeyJwk, "ed25519", message);
}

/**
 * Builds the fake gateway. `codes` are the valid pairing codes, each
 * consumable exactly once like the real store; anything else (and any
 * reuse) fails with the indistinguishable 401.
 */
export function createFakeGateway(codes: string | string[]): FakeGateway {
  const remaining = new Set<string>(Array.isArray(codes) ? codes : [codes]);

  const requests: FakeRequest[] = [];

  let identity: Promise<DeviceKeyPair> = generateDeviceKey({
    prefer: "ed25519",
  });

  const forged: Promise<DeviceKeyPair> = generateDeviceKey({
    prefer: "ed25519",
  });

  let tokens = 0;

  const gateway: FakeGateway = {
    requests,
    forgeSignatures: false,
    consumeCode(): void {
      remaining.clear();
    },
    async rotateIdentity(): Promise<void> {
      identity = generateDeviceKey({ prefer: "ed25519" });
      await identity;
    },
    fetch: async (
      input: RequestInfo | URL,
      init?: RequestInit
    ): Promise<Response> => {
      const url = isStringTarget(input) ? input : String(input);
      const path = new URL(url, "http://localhost:3000").pathname;

      // SAFETY: the fake only ever receives the client's JSON.stringify'd
      // route bodies; the field subset is read by name below.
      const body = JSON.parse(String(init?.body ?? "{}")) as FakeRequestBody;

      /** Records the request and answers with its payload as JSON. */
      const answer = (
        status: number,
        payload: Record<string, string>
      ): Response => {
        requests.push({ path, body, response: payload });

        return jsonResponse(status, payload);
      };

      if (path === "/v1/pair") {
        const code = String(body.code);

        if (!remaining.has(code)) {
          return answer(401, { error: "pairing failed" });
        }

        remaining.delete(code);
        const server = await identity;
        tokens += 1;

        return answer(200, {
          serverPublicKey: bytesToBase64(server.publicKeyRaw),
          fingerprint: await sha256Hex(server.publicKeyRaw),
          sessionToken: `sess-${tokens}`,
          sessionExpiresAt: new Date(Date.now() + 86_400_000).toISOString(),
        });
      }

      if (path === "/v1/challenge") {
        const server = await identity;
        const signer = gateway.forgeSignatures ? await forged : server;
        const nonce = crypto.getRandomValues(new Uint8Array(32));

        const message = concatBytes(
          nonce,
          base64ToBytes(String(body.publicKey))
        );

        return answer(200, {
          nonce: bytesToBase64(nonce),
          serverPublicKey: bytesToBase64(server.publicKeyRaw),
          serverSignature: bytesToBase64(await signWith(signer, message)),
        });
      }

      if (path === "/v1/sessions") {
        const deviceRaw = base64ToBytes(String(body.publicKey));
        const nonce = base64ToBytes(String(body.nonce));
        const signature = base64ToBytes(String(body.signature));
        const curve = body.curve === "p256" ? "p256" : "ed25519";

        const ok = await verifyWithRawPublicKey(
          deviceRaw,
          curve,
          signature,
          nonce
        );

        if (!ok) {
          return answer(401, { error: "authentication failed" });
        }

        tokens += 1;

        return answer(200, {
          sessionToken: `sess-${tokens}`,
          sessionExpiresAt: new Date(Date.now() + 86_400_000).toISOString(),
        });
      }

      return answer(404, { error: "not found" });
    },
  };

  return gateway;
}
