/**
 * files.ts tests (add-remote-file-transfer design D4, spec remote-file-
 * transfer "Client fallback by capability"): the transport decision is read
 * once per session on the files-v1 capability and survives re-evaluation
 * until the test seam resets it, the chunked path issues ordered 4 MB raw
 * PUTs with cumulative progress and maps the commit per target, any chunked
 * failure discards the sequence best-effort and surfaces the fixed body as
 * the error, the binding fallback hits the exact existing client methods
 * with base64 content and identical downstream shapes, fetchFileBytes
 * attaches the Bearer header only while a token is held, and the download
 * helpers deliver bytes through an anchor click on an object URL.
 *
 * The client module is mocked wholesale (the transcript attachment suite's
 * pattern); the capability snapshot is driven directly (capabilities.test's
 * pattern); fetch is stubbed on globalThis and answered with real Response
 * objects (the deviceSession suite's pattern).
 */
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";

import { client, type Client } from "../client";
import { setCapabilitySnapshot } from "../capabilities";
import { getSessionToken } from "../deviceSession";
import {
  downloadAttachment,
  downloadArtifact,
  fetchFileBytes,
  fileTransport,
  resetFileTransportForTests,
  uploadFile,
  type UploadProgress,
} from "../files";

/** A mocked client member's fn type (the attachment suite's alias). */
type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the two binding lanes lib/files drives. */
interface MockedClient {
  chat: { saveAttachment: MockFn };
  knowledge: { upload: MockFn };
}

/** Builds the mock client the vi.mock factory installs. Function declara-
 * tion on purpose: vitest's transform hoists it above the awaited imports,
 * so the factory can call it while the module graph is still resolving. */
function makeClient(): Client {
  // SAFETY: the literal covers exactly the surface lib/files drives; the
  // Client relabel is this suite's one documented seam.
  const partial: MockedClient = {
    chat: { saveAttachment: vi.fn() },
    knowledge: { upload: vi.fn() },
  };

  return partial as unknown as Client;
}

vi.mock("../client", () => ({ client: makeClient() }));

vi.mock("../deviceSession", () => ({
  getSessionToken: vi.fn((): string | null => null),
}));

// SAFETY: the client module is mocked with makeClient(), so its runtime
// shape is exactly this mock's two lanes.
const mockedClient = client as unknown as MockedClient;

const mockedGetToken = vi.mocked(getSessionToken);

/** The global fetch stub every scenario routes through. */
const fetchMock =
  vi.fn<(input: RequestInfo | URL, init?: RequestInit) => Promise<Response>>();

/** jsdom lacks the blob URL factories; the suite stubs them (the
 * transcript attachment suite's pattern). */
const createObjectURL = vi.fn<(obj: Blob | MediaSource) => string>(
  (): string => "blob:mock-url"
);

const revokeObjectURL = vi.fn<(fileURL: string) => void>((): void => undefined);

/** A JSON 2xx response (the routes' success shapes). */
function jsonResponse(payload: unknown, status = 200): Response {
  return new Response(JSON.stringify(payload), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

/** A fixed-body refusal response — the body text is the error message. */
function fixedResponse(text: string, status: number): Response {
  return new Response(text, { status });
}

/** The Authorization header a recorded fetch init carried, or null. */
function authOf(init?: RequestInit): string | null {
  return new Headers(init?.headers).get("Authorization");
}

beforeEach((): void => {
  // Module state every scenario reads through; the null snapshot and the
  // cleared memo are the contract each test starts from.
  setCapabilitySnapshot(null);
  resetFileTransportForTests();

  vi.clearAllMocks();
  fetchMock.mockReset();
  mockedGetToken.mockReturnValue(null);

  vi.stubGlobal("fetch", fetchMock);
  window.URL.createObjectURL = createObjectURL;
  window.URL.revokeObjectURL = revokeObjectURL;
});

afterEach((): void => {
  vi.unstubAllGlobals();
  setCapabilitySnapshot(null);
  resetFileTransportForTests();
});

describe("transport selection (design D4, spec: decided once per session)", () => {
  it("selects chunked when files-v1 is advertised and never re-evaluates", () => {
    setCapabilitySnapshot(["files-v1"]);

    expect(fileTransport()).toBe("chunked");

    // The decision is frozen for the session: a changed snapshot must not
    // re-open it (spec: MUST NOT be re-evaluated mid-session).
    setCapabilitySnapshot([]);
    expect(fileTransport()).toBe("chunked");
    setCapabilitySnapshot(["clipboard", "save-dialog"]);
    expect(fileTransport()).toBe("chunked");
  });

  it("selects binding when files-v1 is absent — including before any provider syncs", () => {
    // The not-read-yet default answers false: the safe default (D4).
    expect(fileTransport()).toBe("binding");

    // Repeated calls agree, and a synced set without files-v1 keeps the
    // fallback frozen the same way.
    expect(fileTransport()).toBe("binding");
    setCapabilitySnapshot(["clipboard", "notifications"]);
    expect(fileTransport()).toBe("binding");
  });

  it("resetFileTransportForTests re-opens the decision for a fresh session", () => {
    setCapabilitySnapshot([]);
    expect(fileTransport()).toBe("binding");

    resetFileTransportForTests();
    setCapabilitySnapshot(["files-v1"]);
    expect(fileTransport()).toBe("chunked");
  });
});

describe("the chunked path (spec: Chunked upload route)", () => {
  it("uploads ordered 4 MB raw PUTs with progress and maps the attachment commit", async () => {
    setCapabilitySnapshot(["files-v1"]);
    mockedGetToken.mockReturnValue("tok-1");

    const MB = 1024 * 1024;
    const data = new Uint8Array(9 * MB);

    // A pattern, so the spot checks prove real content moved.
    for (let i = 0; i < data.length; i += 1) {
      data[i] = i % 251;
    }

    const puts: {
      url: string;
      body: Uint8Array | undefined;
      auth: string | null;
    }[] = [];

    fetchMock.mockImplementation(
      async (
        input: RequestInfo | URL,
        init?: RequestInit
      ): Promise<Response> => {
        const url = String(input);

        if (url === "/v1/files/uploads" && init?.method === "POST") {
          // The init declares the file and its attachment placement.
          expect(JSON.parse(String(init.body))).toEqual({
            name: "report.pdf",
            mime: "application/pdf",
            size: 9 * MB,
            target: "attachment",
            sessionID: "s-9",
          });
          expect(authOf(init)).toBe("Bearer tok-1");

          return jsonResponse({ uploadId: "up-1" });
        }

        if (url.startsWith("/v1/files/uploads/up-1/chunks/")) {
          const body = init?.body as Uint8Array | undefined;

          puts.push({ url, body, auth: authOf(init) });

          return jsonResponse({ received: body?.byteLength ?? 0 });
        }

        if (url === "/v1/files/uploads/up-1/commit") {
          return jsonResponse({
            key: "cap-key-1",
            name: "report.pdf",
            mime: "application/pdf",
            size: 9 * MB,
          });
        }

        throw new Error(`unexpected fetch: ${init?.method ?? "GET"} ${url}`);
      }
    );

    const progress: UploadProgress[] = [];

    const result = await uploadFile(
      {
        name: "report.pdf",
        mime: "application/pdf",
        size: 9 * MB,
        sessionID: "s-9",
      },
      data,
      (p: UploadProgress): void => {
        progress.push(p);
      }
    );

    expect(result).toEqual({
      kind: "attachment",
      key: "cap-key-1",
      name: "report.pdf",
      mime: "application/pdf",
      size: 9 * MB,
    });

    // Ordered PUTs: ascending indices and the 4/4/1 MB split against the
    // server's max chunk, every one carrying the session token.
    expect(puts.map((p): string => p.url)).toEqual([
      "/v1/files/uploads/up-1/chunks/0",
      "/v1/files/uploads/up-1/chunks/1",
      "/v1/files/uploads/up-1/chunks/2",
    ]);
    expect(puts.map((p): number => p.body?.byteLength ?? 0)).toEqual([
      4 * MB,
      4 * MB,
      1 * MB,
    ]);
    expect(puts.every((p): boolean => p.auth === "Bearer tok-1")).toBe(true);

    // Raw bytes on the PUT wire, in order: spot-check the seam bytes of
    // each chunk against the source.
    expect(puts[0]?.body?.[0]).toBe(data[0]);
    expect(puts[0]?.body?.[4 * MB - 1]).toBe(data[4 * MB - 1]);
    expect(puts[1]?.body?.[0]).toBe(data[4 * MB]);
    expect(puts[2]?.body?.[0]).toBe(data[8 * MB]);
    expect(puts[2]?.body?.[MB - 1]).toBe(data[9 * MB - 1]);

    // Cumulative sent bytes against the declared size, one callback per
    // resolved PUT.
    expect(progress).toEqual([
      { loaded: 4 * MB, total: 9 * MB },
      { loaded: 8 * MB, total: 9 * MB },
      { loaded: 9 * MB, total: 9 * MB },
    ]);
  });

  it("sends the knowledge init block and maps the knowledge commit", async () => {
    setCapabilitySnapshot(["files-v1"]);
    mockedGetToken.mockReturnValue(null);

    const data = new TextEncoder().encode("knowledge bytes");

    let initBody: Record<string, unknown> = {};

    fetchMock.mockImplementation(
      async (
        input: RequestInfo | URL,
        init?: RequestInit
      ): Promise<Response> => {
        const url = String(input);

        if (url === "/v1/files/uploads") {
          initBody = JSON.parse(String(init?.body));

          return jsonResponse({ uploadId: "up-2" });
        }

        if (url === "/v1/files/uploads/up-2/chunks/0") {
          return jsonResponse({ received: data.byteLength });
        }

        if (url === "/v1/files/uploads/up-2/commit") {
          // The route-owned commit shape {id, name, mime} — the route maps
          // services.KnowledgeDocument (which names the file `filename`)
          // onto exactly this and never writes the raw document; a BE tag
          // drift must fail the mapper assertion below.
          return jsonResponse({
            id: "doc-7",
            name: "notes.md",
            mime: "text/markdown",
          });
        }

        throw new Error(`unexpected fetch: ${init?.method ?? "GET"} ${url}`);
      }
    );

    const result = await uploadFile(
      {
        name: "notes.md",
        mime: "text/markdown",
        size: data.byteLength,
        scope: "agent",
        agentID: "agent-1",
        description: "meeting notes",
      },
      data
    );

    // The init carries the target plus the knowledge placement; the
    // description rides INSIDE the knowledge block — the backend's
    // nested-object-wins precedence would overwrite a flat field with ""
    // (design D2 parity with the binding path).
    expect(initBody).toEqual({
      name: "notes.md",
      mime: "text/markdown",
      size: data.byteLength,
      target: "knowledge",
      knowledge: {
        scope: "agent",
        agentID: "agent-1",
        description: "meeting notes",
      },
    });
    // The route's {id, name, mime} mapped end-to-end: a BE tag drift
    // (`filename`) would leave `name` undefined and fail here.
    expect(result).toEqual({
      kind: "knowledge",
      id: "doc-7",
      name: "notes.md",
      mime: "text/markdown",
    });

    // A missing description is absent from the knowledge block, not null.
    await uploadFile(
      {
        name: "notes.md",
        mime: "text/markdown",
        size: data.byteLength,
        scope: "agent",
        agentID: "agent-1",
      },
      data
    );

    expect(initBody).toEqual({
      name: "notes.md",
      mime: "text/markdown",
      size: data.byteLength,
      target: "knowledge",
      knowledge: { scope: "agent", agentID: "agent-1" },
    });

    // No token held: no Authorization header anywhere (the desktop rule).
    expect(
      fetchMock.mock.calls.every((call): boolean => authOf(call[1]) === null)
    ).toBe(true);
  });

  it("discards the sequence best-effort and surfaces the fixed body when a chunk PUT refuses", async () => {
    setCapabilitySnapshot(["files-v1"]);
    mockedGetToken.mockReturnValue("tok-2");

    const MB = 1024 * 1024;
    const data = new Uint8Array(5 * MB);
    const deletes: string[] = [];

    fetchMock.mockImplementation(
      async (
        input: RequestInfo | URL,
        init?: RequestInit
      ): Promise<Response> => {
        const url = String(input);

        if (url === "/v1/files/uploads" && init?.method === "POST") {
          return jsonResponse({ uploadId: "up-3" });
        }

        if (url === "/v1/files/uploads/up-3/chunks/0") {
          return jsonResponse({ received: 4 * MB });
        }

        // Out-of-order refusal on the second chunk (the route's 409).
        if (url === "/v1/files/uploads/up-3/chunks/1") {
          return fixedResponse("upload chunk out of order", 409);
        }

        if (url === "/v1/files/uploads/up-3" && init?.method === "DELETE") {
          deletes.push(authOf(init) ?? "missing");

          return new Response(null, { status: 200 });
        }

        throw new Error(`unexpected fetch: ${init?.method ?? "GET"} ${url}`);
      }
    );

    await expect(
      uploadFile(
        {
          name: "big.bin",
          mime: "application/octet-stream",
          size: data.byteLength,
        },
        data
      )
    ).rejects.toThrow("upload chunk out of order");

    // The aborted sequence was discarded, with the auth header attached —
    // and the discard never masked the real error.
    expect(deletes).toEqual(["Bearer tok-2"]);
  });

  it("surfaces an init refusal without issuing chunks or a discard", async () => {
    setCapabilitySnapshot(["files-v1"]);

    fetchMock.mockImplementation(async (): Promise<Response> =>
      fixedResponse("upload lanes busy", 429)
    );

    await expect(
      uploadFile(
        { name: "x.bin", mime: "application/octet-stream", size: 10 },
        new Uint8Array(10)
      )
    ).rejects.toThrow("upload lanes busy");

    // Only the init was sent: no sequence exists to discard.
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});

describe("the binding fallback (D4 fallback-first, identical downstream state)", () => {
  it("routes through chat.saveAttachment with base64 content and sane progress", async () => {
    // No provider synced: the safe default is the binding path.
    setCapabilitySnapshot(null);

    mockedClient.chat.saveAttachment.mockResolvedValue({
      key: "att-1",
      name: "shot.png",
      mime: "image/png",
      size: 2,
    });

    const progress: UploadProgress[] = [];

    const result = await uploadFile(
      { name: "shot.png", mime: "image/png", size: 2 },
      new TextEncoder().encode("hi"),
      (p: UploadProgress): void => {
        progress.push(p);
      }
    );

    // The fresh-chat flow: empty session id keeps the flat layout, data
    // rides base64 (btoa("hi")).
    expect(mockedClient.chat.saveAttachment).toHaveBeenCalledTimes(1);
    expect(mockedClient.chat.saveAttachment).toHaveBeenCalledWith(
      "",
      "shot.png",
      "image/png",
      "aGk="
    );
    expect(result).toEqual({
      kind: "attachment",
      key: "att-1",
      name: "shot.png",
      mime: "image/png",
      size: 2,
    });

    // The binding cannot report chunk progress: a start and an end callback.
    expect(progress).toEqual([
      { loaded: 0, total: 2 },
      { loaded: 2, total: 2 },
    ]);

    // The fallback never reaches the chunked routes.
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("routes a session-scoped attachment through saveAttachment with the session id", async () => {
    setCapabilitySnapshot([]);

    mockedClient.chat.saveAttachment.mockResolvedValue({
      key: "att-2",
      name: "doc.pdf",
      mime: "application/pdf",
      size: 3,
    });

    const result = await uploadFile(
      {
        name: "doc.pdf",
        mime: "application/pdf",
        size: 3,
        sessionID: "s-1",
      },
      new TextEncoder().encode("abc")
    );

    expect(mockedClient.chat.saveAttachment).toHaveBeenCalledWith(
      "s-1",
      "doc.pdf",
      "application/pdf",
      "YWJj"
    );
    expect(result).toEqual({
      kind: "attachment",
      key: "att-2",
      name: "doc.pdf",
      mime: "application/pdf",
      size: 3,
    });
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("routes knowledge uploads through knowledge.upload and maps the document view", async () => {
    setCapabilitySnapshot([]);

    mockedClient.knowledge.upload.mockResolvedValue({
      id: "doc-3",
      filename: "spec.txt",
      mime: "text/plain",
      size: 5,
      scope: "agent",
      agentId: "a-1",
      agentSlug: "a",
      description: "",
      source: "",
      createdAt: "",
    });

    const result = await uploadFile(
      {
        name: "spec.txt",
        mime: "text/plain",
        size: 5,
        scope: "agent",
        agentID: "a-1",
        description: "the spec",
      },
      new TextEncoder().encode("hello")
    );

    // The binding signature, argument for argument; the document view's
    // `filename` maps onto the result's `name`.
    expect(mockedClient.knowledge.upload).toHaveBeenCalledWith(
      "spec.txt",
      "text/plain",
      "aGVsbG8=",
      "agent",
      "a-1",
      "the spec"
    );
    expect(result).toEqual({
      kind: "knowledge",
      id: "doc-3",
      name: "spec.txt",
      mime: "text/plain",
    });
    expect(fetchMock).not.toHaveBeenCalled();

    // A missing description degrades to the binding's empty string.
    await uploadFile(
      {
        name: "n.txt",
        mime: "text/plain",
        size: 1,
        scope: "global",
        agentID: "g",
      },
      new Uint8Array(1)
    );

    expect(mockedClient.knowledge.upload).toHaveBeenLastCalledWith(
      "n.txt",
      "text/plain",
      "AA==",
      "global",
      "g",
      ""
    );
  });
});

describe("fetchFileBytes (auth + fixed-body refusals)", () => {
  it("attaches the Bearer header while a token is held and returns the Blob", async () => {
    mockedGetToken.mockReturnValue("tok-9");
    fetchMock.mockResolvedValue(new Response("bytes", { status: 200 }));

    const blob = await fetchFileBytes("/v1/files/attachments/k-1");

    expect(blob).toBeInstanceOf(Blob);
    expect(fetchMock).toHaveBeenCalledWith("/v1/files/attachments/k-1", {
      headers: { Authorization: "Bearer tok-9" },
    });
  });

  it("attaches no Authorization header without a token (the desktop rule)", async () => {
    mockedGetToken.mockReturnValue(null);
    fetchMock.mockResolvedValue(new Response("bytes", { status: 200 }));

    await fetchFileBytes("/v1/files/knowledge/doc-1");

    expect(fetchMock).toHaveBeenCalledWith("/v1/files/knowledge/doc-1", {
      headers: {},
    });
  });

  it("throws the fixed refusal body as the error message", async () => {
    mockedGetToken.mockReturnValue(null);
    fetchMock.mockResolvedValue(fixedResponse("no such file", 404));

    await expect(
      fetchFileBytes("/v1/files/workspace?agentID=a&path=x")
    ).rejects.toThrow("no such file");
  });
});

describe("downloads degrade to the device (design D5)", () => {
  it("downloadArtifact fetches the artifact route and clicks an anchor on the object URL", async () => {
    mockedGetToken.mockReturnValue("tok-3");
    fetchMock.mockResolvedValue(
      new Response(new Uint8Array([1, 2, 3]), {
        status: 200,
        headers: { "Content-Type": "application/pdf" },
      })
    );

    const click = vi
      .spyOn(HTMLElement.prototype, "click")
      .mockImplementation((): void => undefined);

    try {
      await downloadArtifact("agent-1", "s-1", "report.pdf");

      // The route resolves the same order saveGeneratedDocumentAs uses.
      expect(fetchMock).toHaveBeenCalledWith(
        "/v1/files/artifact?agentID=agent-1&sessionID=s-1&name=report.pdf",
        { headers: { Authorization: "Bearer tok-3" } }
      );

      // The synthesized anchor carries the object URL and the file name —
      // the device saves it without a native dialog.
      expect(click).toHaveBeenCalledTimes(1);
      const anchor = click.mock.instances[0] as HTMLAnchorElement;
      expect(anchor.download).toBe("report.pdf");
      expect(anchor.href).toBe("blob:mock-url");
      expect(createObjectURL).toHaveBeenCalledTimes(1);
    } finally {
      click.mockRestore();
    }
  });

  it("downloadAttachment fetches the capability key route and names the download", async () => {
    mockedGetToken.mockReturnValue(null);
    fetchMock.mockResolvedValue(new Response("img", { status: 200 }));

    const click = vi
      .spyOn(HTMLElement.prototype, "click")
      .mockImplementation((): void => undefined);

    try {
      await downloadAttachment("cap/key 1", "shot.png");

      // Opaque keys ride the URL path encoded.
      expect(fetchMock).toHaveBeenCalledWith(
        "/v1/files/attachments/cap%2Fkey%201",
        { headers: {} }
      );

      expect(click).toHaveBeenCalledTimes(1);
      const anchor = click.mock.instances[0] as HTMLAnchorElement;
      expect(anchor.download).toBe("shot.png");
    } finally {
      click.mockRestore();
    }
  });
});
