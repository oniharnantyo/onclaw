/**
 * KnowledgePanel tests (add-knowledge-corpus, spec chat-panels "Knowledge
 * panel"): the list shows the session agent's scoped documents and the
 * global ones with scope markers while other agents' documents stay out,
 * activation hands the document to the bar's opener, upload defaults to the
 * agent's scope (global as the explicit choice) and passes base64 + agentID
 * through the binding, the corpus pre-gates reject unsupported and oversize
 * files before any round trip, backend upload rejections surface inline with
 * their reason, promote moves an agent document to global and re-lists it as
 * global, and knowledge:changed refetches coalesced while the panel is open.
 * The transport switch (add-remote-file-transfer task 2.4): on a files-v1
 * host the upload rides the chunked route with the knowledge block and never
 * touches the binding; the binding host never reaches the routes.
 */
import { act } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/dom";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";

import { setCapabilitySnapshot } from "../../../../lib/capabilities";
import type { Client, KnowledgeDocument } from "../../../../lib/client";
import { resetFileTransportForTests } from "../../../../lib/files";
import { KnowledgePanel, knowledgeRejection } from "../KnowledgePanel";
import { renderUI } from "../../__test__/test-utils";

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the Client surface with vi.fn mock members. */
type MockedClient = Client & {
  knowledge: {
    list: MockFn;
    upload: MockFn;
    setScope: MockFn;
  };
  events: {
    onKnowledgeChanged: MockFn;
  };
};

/** The subscribed knowledge:changed handler, captured by the mock so tests
 * drive the event exactly as the transport would deliver it. */
let knowledgeChangedHandler: ((event: Record<string, never>) => void) | null =
  null;

vi.mock("../../../../lib/client", () => ({
  client: {
    knowledge: {
      list: vi.fn(async (): Promise<never[]> => []),
      upload: vi.fn(async (): Promise<KnowledgeDocument> => ({
        id: "d-new",
        filename: "uploaded.txt",
        mime: "text/plain",
        size: 5,
        scope: "agent",
        agentId: "a1",
        agentSlug: "scout",
        description: "",
        source: "upload",
        createdAt: "2026-01-01T00:00:00Z",
      })),
      setScope: vi.fn(async (): Promise<KnowledgeDocument> => ({
        id: "d1",
        filename: "runbook.md",
        mime: "text/markdown",
        size: 12,
        scope: "global",
        agentId: "",
        agentSlug: "",
        description: "How to run things",
        source: "upload",
        createdAt: "2026-01-01T00:00:00Z",
      })),
    },
    events: {
      onKnowledgeChanged: vi.fn((handler: () => void): (() => void) => {
        knowledgeChangedHandler = handler;

        return (): void => {
          knowledgeChangedHandler = null;
        };
      }),
    },
  },
}));

import { client } from "../../../../lib/client";

// SAFETY: the client module is mocked with vi.fn members above.
const mockedClient = client as MockedClient;

/** One catalog row; `scope`/`agentId` shape which panel lists it. */
function doc(overrides: Partial<KnowledgeDocument> = {}): KnowledgeDocument {
  return {
    id: "d1",
    filename: "runbook.md",
    mime: "text/markdown",
    size: 12,
    scope: "agent",
    agentId: "a1",
    agentSlug: "scout",
    description: "How to run things",
    source: "upload",
    createdAt: "2026-01-01T00:00:00Z",
    ...overrides,
  };
}

/** The global fetch stub the chunked scenarios route through; the binding
 * scenarios never reach it. */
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
  knowledgeChangedHandler = null;
  // The per-session transport decision resets per scenario; the null
  // snapshot selects the binding default the legacy scenarios expect.
  setCapabilitySnapshot(null);
  resetFileTransportForTests();
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
});

afterEach((): void => {
  vi.unstubAllGlobals();
  setCapabilitySnapshot(null);
  resetFileTransportForTests();
});

describe("KnowledgePanel — listing", () => {
  it("lists the agent's and global documents with scope markers, excluding other agents' docs", async () => {
    mockedClient.knowledge.list.mockImplementation(async () => [
      doc(),
      doc({ id: "d2", scope: "global", agentId: "", agentSlug: "" }),
      doc({ id: "d3", scope: "agent", agentId: "a2", agentSlug: "other" }),
    ]);

    const onOpenDoc = vi.fn();

    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={onOpenDoc} onBack={vi.fn()} />
    );

    await waitFor(() => screen.getByTestId("knowledge-doc-d1"));

    expect(screen.getByTestId("knowledge-doc-d2")).toBeTruthy();
    // Another agent's scoped document is not this panel's business.
    expect(screen.queryByTestId("knowledge-doc-d3")).toBeNull();

    expect(screen.getByTestId("knowledge-scope-d1").textContent).toBe("agent");
    expect(screen.getByTestId("knowledge-scope-d2").textContent).toBe("global");

    // Name and description ride the row.
    const row = screen.getByTestId("knowledge-doc-d1");

    expect(row.textContent).toContain("runbook.md");
    expect(row.textContent).toContain("How to run things");

    await unmount();
  });

  it("shows the empty state when the visible scopes hold no documents", async () => {
    mockedClient.knowledge.list.mockImplementation(async () => [
      doc({ id: "d3", scope: "agent", agentId: "a2", agentSlug: "other" }),
    ]);

    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() => screen.getByTestId("knowledge-empty"));

    expect(screen.queryByTestId("knowledge-list")).toBeNull();

    await unmount();
  });

  it("surfaces a failed list load as an error", async () => {
    mockedClient.knowledge.list.mockImplementation(async () => {
      throw new Error("store closed");
    });

    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() =>
      expect(screen.getByTestId("knowledge-error").textContent).toBe(
        "store closed"
      )
    );

    await unmount();
  });
});

describe("KnowledgePanel — activation", () => {
  it("hands the activated document to the bar's opener", async () => {
    const d = doc();

    mockedClient.knowledge.list.mockImplementation(async () => [d]);

    const onOpenDoc = vi.fn();

    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={onOpenDoc} onBack={vi.fn()} />
    );

    await waitFor(() => screen.getByTestId("knowledge-doc-d1"));

    await act(async () => {
      fireEvent.click(screen.getByTestId("knowledge-doc-d1"));
    });

    expect(onOpenDoc).toHaveBeenCalledWith(d);

    await unmount();
  });
});

describe("KnowledgePanel — upload", () => {
  it("defaults to the agent's scope and passes base64 + agentID", async () => {
    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() => screen.getByTestId("knowledge-upload-input"));

    const file = new File(["hello"], "notes.txt", { type: "text/plain" });

    await act(async () => {
      fireEvent.change(screen.getByTestId("knowledge-upload-input"), {
        target: { files: [file] },
      });
    });

    await waitFor(() =>
      expect(mockedClient.knowledge.upload).toHaveBeenCalledWith(
        "notes.txt",
        "text/plain",
        btoa("hello"),
        "agent",
        "a1",
        ""
      )
    );

    await unmount();
  });

  it("passes the typed description and the explicit Global choice", async () => {
    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() => screen.getByTestId("knowledge-upload-input"));

    // The description input is labeled, and the name survives typing.
    const description = screen.getByLabelText(
      "Document description"
    ) as HTMLInputElement;

    expect(description.getAttribute("data-testid")).toBe(
      "knowledge-upload-description"
    );

    await act(async () => {
      fireEvent.change(description, { target: { value: "incident notes" } });
    });
    expect(
      (screen.getByLabelText("Document description") as HTMLInputElement).value
    ).toBe("incident notes");

    await act(async () => {
      fireEvent.change(screen.getByTestId("knowledge-upload-description"), {
        target: { value: "incident notes" },
      });
      fireEvent.change(screen.getByTestId("knowledge-upload-scope"), {
        target: { value: "global" },
      });
    });

    const file = new File(["body"], "notes.txt", { type: "text/plain" });

    await act(async () => {
      fireEvent.change(screen.getByTestId("knowledge-upload-input"), {
        target: { files: [file] },
      });
    });

    await waitFor(() =>
      expect(mockedClient.knowledge.upload).toHaveBeenCalledWith(
        "notes.txt",
        "text/plain",
        btoa("body"),
        "global",
        "",
        "incident notes"
      )
    );

    await unmount();
  });

  it("rejects an unsupported file client-side with the reason", async () => {
    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() => screen.getByTestId("knowledge-upload-input"));

    const file = new File(["x"], "archive.zip", {
      type: "application/zip",
    });

    await act(async () => {
      fireEvent.change(screen.getByTestId("knowledge-upload-input"), {
        target: { files: [file] },
      });
    });

    await waitFor(() =>
      expect(
        screen.getByTestId("knowledge-action-error").textContent
      ).toContain("Unsupported file type")
    );
    expect(mockedClient.knowledge.upload).not.toHaveBeenCalled();

    await unmount();
  });

  it("uploads a .docx office document past the pre-gate", async () => {
    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() => screen.getByTestId("knowledge-upload-input"));

    const file = new File(["x"], "report.docx", {
      type: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    });

    await act(async () => {
      fireEvent.change(screen.getByTestId("knowledge-upload-input"), {
        target: { files: [file] },
      });
    });

    await waitFor(() =>
      expect(mockedClient.knowledge.upload).toHaveBeenCalledTimes(1)
    );
    expect(mockedClient.knowledge.upload).toHaveBeenCalledWith(
      "report.docx",
      "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
      expect.any(String),
      "agent",
      "a1",
      ""
    );

    await unmount();
  });

  it("rejects an oversize text file client-side before the round trip", async () => {
    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() => screen.getByTestId("knowledge-upload-input"));

    const file = new File([new Uint8Array((1 << 20) + 1)], "big.txt", {
      type: "text/plain",
    });

    await act(async () => {
      fireEvent.change(screen.getByTestId("knowledge-upload-input"), {
        target: { files: [file] },
      });
    });

    await waitFor(() =>
      expect(screen.getByTestId("knowledge-action-error").textContent).toBe(
        "Exceeds the 1 MB text-file limit"
      )
    );
    expect(mockedClient.knowledge.upload).not.toHaveBeenCalled();

    await unmount();
  });

  it("surfaces a backend upload rejection inline with its reason", async () => {
    mockedClient.knowledge.upload.mockImplementation(
      async (): Promise<KnowledgeDocument> => {
        throw new Error('duplicate filename "notes.txt" in this scope');
      }
    );

    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() => screen.getByTestId("knowledge-upload-input"));

    const file = new File(["hello"], "notes.txt", { type: "text/plain" });

    await act(async () => {
      fireEvent.change(screen.getByTestId("knowledge-upload-input"), {
        target: { files: [file] },
      });
    });

    await waitFor(() =>
      expect(
        screen.getByTestId("knowledge-action-error").textContent
      ).toContain('duplicate filename "notes.txt" in this scope')
    );

    await unmount();
  });
});

describe("KnowledgePanel — promote", () => {
  it("calls setScope to global and re-lists the document as global", async () => {
    let listing = [doc()];

    mockedClient.knowledge.list.mockImplementation(
      async (): Promise<KnowledgeDocument[]> => listing
    );

    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() => screen.getByTestId("knowledge-doc-d1"));
    expect(screen.getByTestId("knowledge-promote-d1")).toBeTruthy();

    listing = [doc({ scope: "global", agentId: "", agentSlug: "" })];

    await act(async () => {
      fireEvent.click(screen.getByTestId("knowledge-promote-d1"));
    });

    await waitFor(() =>
      expect(mockedClient.knowledge.setScope).toHaveBeenCalledWith(
        "d1",
        "global",
        ""
      )
    );

    // The refetched list shows the global marker and drops the promote
    // action (spec "Promote from the panel").
    await waitFor(() =>
      expect(screen.getByTestId("knowledge-scope-d1").textContent).toBe(
        "global"
      )
    );
    expect(screen.queryByTestId("knowledge-promote-d1")).toBeNull();

    await unmount();
  });

  it("surfaces a promote rejection inline with its reason", async () => {
    mockedClient.knowledge.list.mockImplementation(
      async (): Promise<KnowledgeDocument[]> => [doc()]
    );
    mockedClient.knowledge.setScope.mockImplementation(
      async (): Promise<KnowledgeDocument> => {
        throw new Error('name "runbook.md" already exists in global');
      }
    );

    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() => screen.getByTestId("knowledge-promote-d1"));

    await act(async () => {
      fireEvent.click(screen.getByTestId("knowledge-promote-d1"));
    });

    await waitFor(() =>
      expect(
        screen.getByTestId("knowledge-action-error").textContent
      ).toContain('name "runbook.md" already exists in global')
    );

    await unmount();
  });
});

describe("KnowledgePanel — live updates", () => {
  it("refetches when knowledge:changed fires while open", async () => {
    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() => expect(knowledgeChangedHandler).not.toBeNull());

    const callsBefore = mockedClient.knowledge.list.mock.calls.length;

    await act(async () => {
      knowledgeChangedHandler!({});
    });

    await waitFor(() =>
      expect(mockedClient.knowledge.list.mock.calls.length).toBe(
        callsBefore + 1
      )
    );

    await unmount();
  });

  it("coalesces a burst of knowledge:changed events into one refetch", async () => {
    const { unmount } = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() => expect(knowledgeChangedHandler).not.toBeNull());

    const callsBefore = mockedClient.knowledge.list.mock.calls.length;

    await act(async () => {
      knowledgeChangedHandler!({});
      knowledgeChangedHandler!({});
      knowledgeChangedHandler!({});
    });

    await waitFor(() =>
      expect(mockedClient.knowledge.list.mock.calls.length).toBe(
        callsBefore + 1
      )
    );

    await unmount();
  });
});

describe("knowledgeRejection — the corpus pre-gate", () => {
  it("admits text under 1 MiB, PDFs and OOXML office documents under 20 MiB", () => {
    expect(knowledgeRejection("text/plain", 512)).toBeNull();
    expect(knowledgeRejection("text/markdown", 1 << 20)).toBeNull();
    expect(knowledgeRejection("application/pdf", 19 << 20)).toBeNull();
    expect(
      knowledgeRejection(
        "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
        19 << 20
      )
    ).toBeNull();
    expect(
      knowledgeRejection(
        "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
        19 << 20
      )
    ).toBeNull();
    expect(
      knowledgeRejection(
        "application/vnd.openxmlformats-officedocument.presentationml.presentation",
        19 << 20
      )
    ).toBeNull();
  });

  it("rejects oversize files with the size reason and other kinds with the named kinds", () => {
    expect(knowledgeRejection("text/plain", (1 << 20) + 1)).toBe(
      "Exceeds the 1 MB text-file limit"
    );
    expect(knowledgeRejection("application/pdf", (20 << 20) + 1)).toBe(
      "Exceeds the 20 MB PDF limit"
    );
    expect(
      knowledgeRejection(
        "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
        (20 << 20) + 1
      )
    ).toBe("Exceeds the 20 MB OOXML limit");
    expect(knowledgeRejection("application/zip", 10)).toContain(
      "Unsupported file type"
    );
    // The refusal names text, PDF, and OOXML as the supported kinds.
    expect(knowledgeRejection("video/mp4", 10)).toContain(
      "text, PDF, and OOXML documents are accepted"
    );
  });
});

describe("the transport switch (add-remote-file-transfer task 2.4)", () => {
  /** Mounts the panel ready for an upload through its file input. */
  async function mountedPanel(): Promise<{
    unmount: () => Promise<void>;
    upload: (file: File) => Promise<void>;
  }> {
    const view = await renderUI(
      <KnowledgePanel agentID="a1" onOpenDoc={vi.fn()} onBack={vi.fn()} />
    );

    await waitFor(() => screen.getByTestId("knowledge-upload-input"));

    return {
      unmount: view.unmount,
      upload: async (file: File): Promise<void> => {
        await act(async () => {
          fireEvent.change(screen.getByTestId("knowledge-upload-input"), {
            target: { files: [file] },
          });
        });
      },
    };
  }

  it("the chunked route carries the knowledge block and never touches the binding", async () => {
    setCapabilitySnapshot(["files-v1"]);

    const deletes: string[] = [];

    fetchMock.mockImplementation(
      async (
        input: RequestInfo | URL,
        init?: RequestInit
      ): Promise<Response> => {
        const url = String(input);

        if (url === "/v1/files/uploads" && init?.method === "POST") {
          // The init declares the document and its placement: the agent
          // scope with this panel's agent, plus the (empty) description
          // riding inside the knowledge block.
          expect(JSON.parse(String(init.body))).toEqual({
            name: "notes.txt",
            mime: "text/plain",
            size: 5,
            target: "knowledge",
            knowledge: { scope: "agent", agentID: "a1", description: "" },
          });

          return jsonResponse({ uploadId: "up-k" });
        }

        if (url === "/v1/files/uploads/up-k/chunks/0") {
          return jsonResponse({ received: 5 });
        }

        if (url === "/v1/files/uploads/up-k/commit") {
          return jsonResponse({
            id: "doc-route",
            name: "notes.txt",
            mime: "text/plain",
          });
        }

        if (url === "/v1/files/uploads/up-k" && init?.method === "DELETE") {
          deletes.push(url);

          return new Response(null, { status: 200 });
        }

        throw new Error(`unexpected fetch: ${init?.method ?? "GET"} ${url}`);
      }
    );

    const panel = await mountedPanel();

    await panel.upload(
      new File(["hello"], "notes.txt", { type: "text/plain" })
    );

    // The chunked upload resolved: the corpus refetch ran and no error
    // surfaced — identical downstream state to the binding path.
    await waitFor(() => expect(mockedClient.knowledge.list).toHaveBeenCalled());
    expect(screen.queryByTestId("knowledge-action-error")).toBeNull();
    expect(deletes).toEqual([]);

    // Selection drove the switch: chunked → route fetch, NO binding call.
    expect(mockedClient.knowledge.upload).not.toHaveBeenCalled();

    await panel.unmount();
  });

  it("a chunked refusal surfaces the fixed body inline", async () => {
    setCapabilitySnapshot(["files-v1"]);

    fetchMock.mockImplementation(
      async (): Promise<Response> =>
        new Response('duplicate filename "notes.txt" in this scope', {
          status: 409,
        })
    );

    const panel = await mountedPanel();

    await panel.upload(
      new File(["hello"], "notes.txt", { type: "text/plain" })
    );

    await waitFor(() =>
      expect(
        screen.getByTestId("knowledge-action-error").textContent
      ).toContain('duplicate filename "notes.txt" in this scope')
    );
    expect(mockedClient.knowledge.upload).not.toHaveBeenCalled();

    await panel.unmount();
  });

  it("the binding path keeps the binding upload and never fetches the routes", async () => {
    const panel = await mountedPanel();

    await panel.upload(
      new File(["hello"], "notes.txt", { type: "text/plain" })
    );

    await waitFor(() =>
      expect(mockedClient.knowledge.upload).toHaveBeenCalledWith(
        "notes.txt",
        "text/plain",
        btoa("hello"),
        "agent",
        "a1",
        ""
      )
    );

    // Selection drove the switch: binding → binding call, NO fetch.
    expect(fetchMock).not.toHaveBeenCalled();

    await panel.unmount();
  });
});
