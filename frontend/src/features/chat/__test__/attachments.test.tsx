/**
 * Attachment store tests (task 5.4, design D5): the lane caps reject with
 * the reason before any round trip, uploads land as capability keys, and a
 * failed upload retries. The transport switch (add-remote-file-transfer
 * task 2.4): the chunked route drives the same chip state with per-chunk
 * percent progress and never touches the binding, the binding keeps the
 * indeterminate chip and never reaches the routes, and both paths land the
 * identical downstream shape (status ready + capability key).
 *
 * The composer-side scenarios (the send gate, the capability warning) and
 * the transcript-side ones (the image thumbnail, the document chip, the
 * unavailable state) moved to the new layer:
 * `features/chat/composer/__test__/attachments.test.tsx` and
 * `features/chat/thread/__test__/attachments.test.tsx`.
 */
import { mockedSurface } from "./mockedSurface";
import { waitFor } from "@testing-library/dom";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";

import type {
  AttachmentContent,
  ModelCapability,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import type {
  Agent,
  Session,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import { setCapabilitySnapshot } from "../../../lib/capabilities";
import type { Client } from "../../../lib/client";
import { resetFileTransportForTests } from "../../../lib/files";
import {
  laneRejection,
  MAX_FILE_BYTES,
  MAX_MESSAGE_FILES,
  MAX_OFFICE_BYTES,
  MAX_VIDEO_BYTES,
  useAttachmentStore,
  type AttachmentChip,
} from "../attachments";
import { useChatStore } from "../store";

const agent: Agent = {
  ID: "a1",
  Name: "Scout",
  ProviderID: "prov",
  Model: "vision-model",
  Effort: "",
  Slug: "scout",
  Description: "",
  Brief: "",
  Avatar: null,
  SubagentsEnabled: true,
  PromptsStatus: "ready",
  PromptsError: "",
  ContextWindow: 0,
  Temperature: 0.7,
  MaxTokens: 0,
  Tools: null,
  Skills: null,
  MCPServers: null,
  CreatedAt: "2026-01-01T00:00:00Z",
  UpdatedAt: "2026-01-01T00:00:00Z",
};

const session: Session = {
  ID: "s1",
  AgentID: "a1",
  Title: "",
  Model: "",
  Effort: "",
  CreatedAt: "2026-01-01T00:00:00Z",
  LastActivityAt: "2026-01-01T00:00:00Z",
  ArchivedAt: "0001-01-01T00:00:00Z",
  Preview: "",
};

const capabilities: ModelCapability[] = [
  {
    ID: "vision-model",
    ContextWindow: 200000,
    Efforts: [],
    ImageInput: true,
    PDFInput: true,
    VideoInput: true,
    PDFParts: true,
    VideoParts: true,
  },
];

/** The .docx mime — the office lane's member the tests exercise. */
const docxMime =
  "application/vnd.openxmlformats-officedocument.wordprocessingml.document";

type MockFn = ReturnType<typeof vi.fn>;

/** The SaveAttachment payload shape the deferred-upload mocks resolve. */
type Stored = {
  key: string;
  name: string;
  mime: string;
  size: number;
};

/** The mocked client shape: the members this suite drives. */
type MockedClient = Client & {
  chat: {
    saveAttachment: MockFn;
    send: MockFn;
    attachmentContent: MockFn;
  };
};

function makeClient(): MockedClient {
  // SAFETY: the literal covers the surfaces this suite drives; the
  // Client-typed intersection defeats the structural check, so the
  // conversion funnels through the shared mockedSurface bridge.
  return mockedSurface<MockedClient, object>({
    chat: {
      saveAttachment: vi.fn(
        async (): Promise<{
          key: string;
          name: string;
          mime: string;
          size: number;
        }> => ({
          key: "cap-key-1",
          name: "shot",
          mime: "image/png",
          size: 4,
        })
      ),
      send: vi.fn(async (): Promise<string> => "turn-1"),
      attachmentContent: vi.fn(async (): Promise<AttachmentContent> => ({
        key: "cap-key-1",
        name: "shot.png",
        mime: "image/png",
        size: 4,
        // base64 of "data"
        data: "ZGF0YQ==",
      })),
    },
  });
}

vi.mock("../../../lib/client", () => ({ client: makeClient() }));

import { client } from "../../../lib/client";

// SAFETY: the client module is mocked with makeClient(), so its runtime
// shape is exactly this mock object.
const mockedClient = client as MockedClient;

/** jsdom lacks the blob URL factory; the suites stub it. */
const createObjectURL = vi.fn<(obj: Blob | MediaSource) => string>(
  (): string => "blob:mock-url"
);

const revokeObjectURL = vi.fn<(fileURL: string) => void>((): void => undefined);

/** The global fetch stub the chunked-transport scenarios route through
 * (the lib/files suite's pattern); the binding scenarios never reach it. */
const fetchMock =
  vi.fn<(input: RequestInfo | URL, init?: RequestInit) => Promise<Response>>();

/** A JSON 2xx response (the routes' success shapes). */
function jsonResponse(payload: unknown): Response {
  return new Response(JSON.stringify(payload), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}

beforeEach(() => {
  vi.clearAllMocks();
  window.URL.createObjectURL = createObjectURL;
  window.URL.revokeObjectURL = revokeObjectURL;
  // The per-session transport decision resets per scenario; the null
  // snapshot selects the binding default the legacy scenarios expect.
  setCapabilitySnapshot(null);
  resetFileTransportForTests();
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
  useAttachmentStore.setState({ chips: [] });
  useChatStore.setState({
    agents: [agent],
    activeAgentID: "a1",
    activeSessionID: "s1",
    sessions: [session],
    models: capabilities,
    modelOverride: "",
    entries: [],
    loadingSession: false,
    busy: false,
    error: null,
  });
});

afterEach((): void => {
  vi.unstubAllGlobals();
  setCapabilitySnapshot(null);
  resetFileTransportForTests();
});

describe("lane caps (task 5.4)", () => {
  it("accepts each lane within its cap", () => {
    expect(laneRejection("a.png", "image/png", 5 << 20)).toBeNull();
    expect(laneRejection("a.pdf", "application/pdf", 20 << 20)).toBeNull();
    expect(laneRejection("clip.mp4", "video/mp4", 1 << 20)).toBeNull();
    expect(laneRejection("clip.mp4", "video/mp4", MAX_VIDEO_BYTES)).toBeNull();
    expect(laneRejection("a.txt", "text/plain", 1 << 20)).toBeNull();
  });

  it("rejects over-cap files with the lane's limit in the reason", () => {
    expect(laneRejection("a.png", "image/png", (5 << 20) + 1)).toContain(
      "5 MB"
    );
    expect(laneRejection("a.pdf", "application/pdf", (20 << 20) + 1)).toContain(
      "20 MB"
    );
    const video = laneRejection("clip.mp4", "video/mp4", MAX_VIDEO_BYTES + 1);

    expect(video).toContain("20 MB");
    expect(video).toContain("video");
    expect(laneRejection("a.txt", "text/plain", (1 << 20) + 1)).toContain(
      "1 MB"
    );
  });

  it("accepts office documents within their cap and rejects over it", () => {
    expect(laneRejection("r.docx", docxMime, MAX_OFFICE_BYTES)).toBeNull();
    const over = laneRejection("r.docx", docxMime, MAX_OFFICE_BYTES + 1);

    expect(over).toContain("20 MB");
    expect(over).toContain("office document");
  });

  it("routes a mime in no lane through the catch-all file lane", () => {
    expect(laneRejection("a.bin", "application/octet-stream", 10)).toBeNull();

    const file = laneRejection(
      "a.bin",
      "application/octet-stream",
      MAX_FILE_BYTES + 1
    );

    expect(file).toContain("20 MB");
    expect(file).toContain("file");
    // WebKit reports an empty mime for some files; the file lane covers it.
    expect(laneRejection("blob", "", 10)).toBeNull();
  });
});

describe("the chip store (task 5.4)", () => {
  it("uploads an accepted file to ready with its capability key", async () => {
    const file = new File(["data"], "shot.png", { type: "image/png" });

    await useAttachmentStore.getState().addFiles([file]);

    await waitFor(() =>
      expect(mockedClient.chat.saveAttachment).toHaveBeenCalledWith(
        "s1",
        "shot.png",
        "image/png",
        "ZGF0YQ=="
      )
    );
    await waitFor(() =>
      expect(
        useAttachmentStore.getState().chips.map((c: AttachmentChip) => c.status)
      ).toEqual(["ready"])
    );
    expect(useAttachmentStore.getState().chips[0]?.key).toBe("cap-key-1");
  });

  it("a video file uploads to ready like any other lane (design D6)", async () => {
    await useAttachmentStore
      .getState()
      .addFiles([new File(["data"], "clip.mp4", { type: "video/mp4" })]);

    await waitFor(() =>
      expect(mockedClient.chat.saveAttachment).toHaveBeenCalledWith(
        "s1",
        "clip.mp4",
        "video/mp4",
        "ZGF0YQ=="
      )
    );
    await waitFor(() =>
      expect(
        useAttachmentStore.getState().chips.map((c: AttachmentChip) => c.status)
      ).toEqual(["ready"])
    );
    expect(useAttachmentStore.getState().chips[0]?.key).toBe("cap-key-1");
  });

  it("a zip file uploads to ready through the file lane", async () => {
    await useAttachmentStore
      .getState()
      .addFiles([new File(["data"], "arc.zip", { type: "application/zip" })]);

    await waitFor(() =>
      expect(mockedClient.chat.saveAttachment).toHaveBeenCalledWith(
        "s1",
        "arc.zip",
        "application/zip",
        "ZGF0YQ=="
      )
    );
    await waitFor(() =>
      expect(
        useAttachmentStore.getState().chips.map((c: AttachmentChip) => c.status)
      ).toEqual(["ready"])
    );
    expect(useAttachmentStore.getState().chips[0]?.key).toBe("cap-key-1");
  });

  it("a file with no reported mime uploads to ready like any other lane", async () => {
    await useAttachmentStore.getState().addFiles([new File(["data"], "blob")]);

    await waitFor(() =>
      expect(mockedClient.chat.saveAttachment).toHaveBeenCalledWith(
        "s1",
        "blob",
        "",
        "ZGF0YQ=="
      )
    );
    await waitFor(() =>
      expect(
        useAttachmentStore.getState().chips.map((c: AttachmentChip) => c.status)
      ).toEqual(["ready"])
    );
    expect(useAttachmentStore.getState().chips[0]?.key).toBe("cap-key-1");
  });

  it("an office document uploads to ready within its cap", async () => {
    await useAttachmentStore
      .getState()
      .addFiles([new File(["data"], "r.docx", { type: docxMime })]);

    await waitFor(() =>
      expect(mockedClient.chat.saveAttachment).toHaveBeenCalledWith(
        "s1",
        "r.docx",
        docxMime,
        "ZGF0YQ=="
      )
    );
    await waitFor(() =>
      expect(
        useAttachmentStore.getState().chips.map((c: AttachmentChip) => c.status)
      ).toEqual(["ready"])
    );
    expect(useAttachmentStore.getState().chips[0]?.key).toBe("cap-key-1");
  });

  it("rejects an over-cap file with the reason and never uploads", async () => {
    const big = new File([new Uint8Array(10).fill(0)], "big.png", {
      type: "image/png",
    });

    // SAFETY: jsdom derives size from content; pin the size the lane check
    // sees to the over-cap case directly.
    Object.defineProperty(big, "size", { value: (5 << 20) + 1 });

    await useAttachmentStore.getState().addFiles([big]);

    const chips = useAttachmentStore.getState().chips;

    expect(chips).toHaveLength(1);
    expect(chips[0]).toMatchObject({ status: "rejected" });
    expect(chips[0]?.reason).toContain("5 MB");
    expect(mockedClient.chat.saveAttachment).not.toHaveBeenCalled();
  });

  it("rejects a file outside known lanes over the file cap without uploading", async () => {
    const big = new File([new Uint8Array(10).fill(0)], "big.bin", {
      type: "application/octet-stream",
    });

    // SAFETY: jsdom derives size from content; pin the size the lane check
    // sees to the over-cap case directly.
    Object.defineProperty(big, "size", { value: MAX_FILE_BYTES + 1 });

    await useAttachmentStore.getState().addFiles([big]);

    const chips = useAttachmentStore.getState().chips;

    expect(chips).toHaveLength(1);
    expect(chips[0]).toMatchObject({ status: "rejected" });
    expect(chips[0]?.reason).toContain("20 MB");
    expect(chips[0]?.reason).toContain("file");
    expect(mockedClient.chat.saveAttachment).not.toHaveBeenCalled();
  });

  it("caps the tray at four live files per message", async () => {
    for (let i = 0; i < MAX_MESSAGE_FILES + 1; i += 1) {
      await useAttachmentStore
        .getState()
        .addFiles([new File(["x"], `f${i}.txt`, { type: "text/plain" })]);
    }

    await waitFor(() =>
      expect(mockedClient.chat.saveAttachment).toHaveBeenCalledTimes(
        MAX_MESSAGE_FILES
      )
    );
    const chips = useAttachmentStore.getState().chips;

    expect(chips).toHaveLength(MAX_MESSAGE_FILES + 1);
    expect(
      chips
        .filter((c: AttachmentChip) => c.status === "rejected")
        .map((c: AttachmentChip) => c.reason)
    ).toEqual(["At most 4 files per message"]);
  });

  it("a failed upload is retryable and retry succeeds", async () => {
    mockedClient.chat.saveAttachment.mockRejectedValueOnce(
      new Error("disk full")
    );
    await useAttachmentStore
      .getState()
      .addFiles([new File(["data"], "shot.png", { type: "image/png" })]);

    await waitFor(() =>
      expect(useAttachmentStore.getState().chips[0]?.status).toBe("rejected")
    );
    expect(useAttachmentStore.getState().chips[0]?.retryable).toBe(true);
    expect(useAttachmentStore.getState().chips[0]?.reason).toBe("disk full");

    await useAttachmentStore
      .getState()
      .retry(useAttachmentStore.getState().chips[0]?.id ?? "");

    await waitFor(() =>
      expect(useAttachmentStore.getState().chips[0]?.status).toBe("ready")
    );
    expect(mockedClient.chat.saveAttachment).toHaveBeenCalledTimes(2);
  });

  it("removing a chip mid-upload drops it without writing the result back", async () => {
    let release:
      | ((value: {
          key: string;
          name: string;
          mime: string;
          size: number;
        }) => void)
      | null = null;

    // The resolve handle is assigned inside the mock's executor, so the
    // invocation goes through a closure — there TS reads `release`'s
    // declared type instead of narrowing it to the `null` initializer.
    const unblock = (value: {
      key: string;
      name: string;
      mime: string;
      size: number;
    }): void => {
      release?.(value);
    };

    mockedClient.chat.saveAttachment.mockImplementationOnce(
      () =>
        new Promise((resolve: (value: Stored) => void) => {
          release = resolve;
        })
    );
    await useAttachmentStore
      .getState()
      .addFiles([new File(["data"], "shot.png", { type: "image/png" })]);
    // The upload must have reached the binding before the cancel lands —
    // and the pending once-mock must be consumed, or it leaks into the
    // next test (clearAllMocks does not drop queued once-implementations).
    await waitFor(() =>
      expect(mockedClient.chat.saveAttachment).toHaveBeenCalled()
    );

    const chipID = useAttachmentStore.getState().chips[0]?.id ?? "";
    useAttachmentStore.getState().remove(chipID);
    unblock({ key: "late", name: "shot", mime: "image/png", size: 4 });
    await Promise.resolve();

    expect(useAttachmentStore.getState().chips).toHaveLength(0);
  });
});

describe("the transport switch (add-remote-file-transfer task 2.4)", () => {
  /** Drives the chunked route for one 4-byte attachment: init, one chunk
   * PUT, then a commit the scenario releases (so progress is observable
   * while the upload is still in flight). Returns the commit releaser; it
   * answers the commit fetch with the given stored shape as a Response. */
  function routeChunkedUpload(): (stored: {
    key: string;
    name: string;
    mime: string;
    size: number;
  }) => void {
    let releaseCommit: ((value: Response) => void) | null = null;

    const unblock = (stored: {
      key: string;
      name: string;
      mime: string;
      size: number;
    }): void => {
      releaseCommit?.(jsonResponse(stored));
    };

    fetchMock.mockImplementation(
      async (
        input: RequestInfo | URL,
        init?: RequestInit
      ): Promise<Response> => {
        const url = String(input);

        if (url === "/v1/files/uploads" && init?.method === "POST") {
          // The upload declares the file and its session placement — the
          // same layout the binding call folders by.
          expect(JSON.parse(String(init.body))).toEqual({
            name: "shot.png",
            mime: "image/png",
            size: 4,
            target: "attachment",
            sessionID: "s1",
          });

          return jsonResponse({ uploadId: "up-1" });
        }

        if (url === "/v1/files/uploads/up-1/chunks/0") {
          return jsonResponse({ received: 4 });
        }

        if (url === "/v1/files/uploads/up-1/commit") {
          return new Promise((resolve: (value: Response) => void) => {
            releaseCommit = resolve;
          }) as unknown as Promise<Response>;
        }

        throw new Error(`unexpected fetch: ${init?.method ?? "GET"} ${url}`);
      }
    );

    return unblock;
  }

  it("the chunked route feeds the same chip state with percent progress, never the binding", async () => {
    setCapabilitySnapshot(["files-v1"]);
    const unblock = routeChunkedUpload();

    await useAttachmentStore
      .getState()
      .addFiles([new File(["data"], "shot.png", { type: "image/png" })]);

    // Per-chunk progress landed on the chip as a percent while the upload
    // is still in flight (spec: "progress surfaced on the same attachment
    // chips") — the commit stays held below.
    await waitFor(() =>
      expect(useAttachmentStore.getState().chips[0]?.progress).toBe(100)
    );
    expect(useAttachmentStore.getState().chips[0]?.status).toBe("uploading");

    // The wire saw the init and the chunk PUT, in order (the third call,
    // when polled late, is the held commit itself).
    expect(fetchMock.mock.calls[0]?.[0]).toBe("/v1/files/uploads");
    expect(fetchMock.mock.calls[1]?.[0]).toBe(
      "/v1/files/uploads/up-1/chunks/0"
    );

    // The binding lane was never reached.
    expect(mockedClient.chat.saveAttachment).not.toHaveBeenCalled();

    unblock({
      key: "cap-key-route",
      name: "shot.png",
      mime: "image/png",
      size: 4,
    });

    await waitFor(() =>
      expect(useAttachmentStore.getState().chips[0]?.status).toBe("ready")
    );

    // Fallback equality (design D4): the downstream shape the chips store
    // is byte-identical to the binding path's — status ready + capability
    // key, nothing else added.
    expect(useAttachmentStore.getState().chips[0]).toMatchObject({
      status: "ready",
      key: "cap-key-route",
      name: "shot.png",
      mime: "image/png",
      size: 4,
    });
  });

  it("the binding path keeps the indeterminate chip and never reaches the routes", async () => {
    let release: ((value: Stored) => void) | null = null;

    const unblock = (value: Stored): void => {
      release?.(value);
    };

    mockedClient.chat.saveAttachment.mockImplementationOnce(
      () =>
        new Promise((resolve: (value: Stored) => void) => {
          release = resolve;
        })
    );

    await useAttachmentStore
      .getState()
      .addFiles([new File(["data"], "shot.png", { type: "image/png" })]);

    await waitFor(() =>
      expect(mockedClient.chat.saveAttachment).toHaveBeenCalled()
    );

    // No percent: the binding cannot report chunk progress, so the chip
    // stays indeterminate (no progress field at all).
    expect(useAttachmentStore.getState().chips[0]?.status).toBe("uploading");
    expect(useAttachmentStore.getState().chips[0]?.progress).toBeUndefined();

    // Selection drove the switch: binding selected → binding call, NO fetch
    // (spec "Desktop host keeps the binding path").
    expect(fetchMock).not.toHaveBeenCalled();

    unblock({ key: "cap-key-1", name: "shot", mime: "image/png", size: 4 });

    await waitFor(() =>
      expect(useAttachmentStore.getState().chips[0]?.status).toBe("ready")
    );
    expect(useAttachmentStore.getState().chips[0]?.key).toBe("cap-key-1");
    expect(useAttachmentStore.getState().chips[0]?.progress).toBeUndefined();
  });

  it("a chunked refusal lands as a retryable rejected chip with the fixed body", async () => {
    setCapabilitySnapshot(["files-v1"]);

    fetchMock.mockImplementation(
      async (): Promise<Response> =>
        new Response("upload lanes busy", { status: 429 })
    );

    await useAttachmentStore
      .getState()
      .addFiles([new File(["data"], "shot.png", { type: "image/png" })]);

    await waitFor(() =>
      expect(useAttachmentStore.getState().chips[0]?.status).toBe("rejected")
    );
    expect(useAttachmentStore.getState().chips[0]?.retryable).toBe(true);
    expect(useAttachmentStore.getState().chips[0]?.reason).toBe(
      "upload lanes busy"
    );
    expect(mockedClient.chat.saveAttachment).not.toHaveBeenCalled();
  });
});
