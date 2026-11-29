/**
 * KnowledgeSection tests (refine-right-bar-agent-home tasks 4.3, design
 * D5): the section lists ONLY the agent-scoped documents (the
 * KnowledgePanel's exact filter branch — global documents and other
 * agents' documents never render here; the browse affordance reaches the
 * full corpus), each row activating the knowledgeDocTab preview through
 * the panel store's open (identity pins the catalog id), the browse
 * affordance (the kept `knowledge-opener` testid, task 7.3) swaps the
 * existing KnowledgePanel in place and its back restores the listing, and
 * the existing rule holds — once a doc preview takes the surface, the
 * browsing state resets, so returning to the home surface restores the
 * LISTING, never the browse panel. Loading, error, and empty render as
 * their own quiet lines.
 */
import { act } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/dom";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

import type { KnowledgeDocument } from "../../../../../lib/client";
import type { Client } from "../../../../../lib/client";

import { KnowledgeSection } from "../KnowledgeSection";
import { renderUI } from "../../../__test__/test-utils";
import { usePanelStore } from "../../../../panel/store";

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the Client surface with vi.fn mock members. */
type MockedClient = Client & {
  knowledge: {
    list: MockFn;
  };
  events: {
    onKnowledgeChanged: MockFn;
  };
};

vi.mock("../../../../../lib/client", () => ({
  client: {
    knowledge: {
      list: vi.fn(async (): Promise<KnowledgeDocument[]> => []),
    },
    // The browsing panel's mount-time corpus subscription (the section
    // itself never subscribes); the mock hands back the unsubscribe.
    events: {
      onKnowledgeChanged: vi.fn((): (() => void) => () => undefined),
    },
  },
}));

import { client } from "../../../../../lib/client";

// SAFETY: the client module is mocked with vi.fn members above.
const mockedClient = client as MockedClient;

/** One knowledge document (the catalog row; agent-scoped to a1 unless
 * overridden). */
function doc(
  id: string,
  overrides: Partial<KnowledgeDocument> = {}
): KnowledgeDocument {
  return {
    id,
    filename: `${id}.md`,
    mime: "text/markdown",
    size: 128,
    scope: "agent",
    agentId: "a1",
    agentSlug: "",
    description: "Notes from the run",
    source: "",
    createdAt: "2026-01-01T00:00:00Z",
    ...overrides,
  };
}

beforeEach(() => {
  vi.clearAllMocks();

  return act(async () => {
    usePanelStore.setState({
      tabs: [],
      activeID: null,
      collapsed: false,
      scopeKey: null,
    });
  });
});

describe("KnowledgeSection listing", () => {
  it("lists only the agent-scoped documents, with name and description", async () => {
    mockedClient.knowledge.list.mockResolvedValue([
      doc("d1"),
      doc("d2", { agentId: "a2", filename: "other.md" }),
      doc("d3", { scope: "global", filename: "global.md" }),
    ]);

    await renderUI(<KnowledgeSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-knowledge-doc-d1")).toBeTruthy()
    );
    expect(screen.getByTestId("home-knowledge-doc-d1").textContent).toContain(
      "d1.md"
    );
    expect(screen.getByTestId("home-knowledge-doc-d1").textContent).toContain(
      "Notes from the run"
    );
    // The KnowledgePanel's exact filter branch (design D5): other agents'
    // documents and the global corpus stay out of this listing.
    expect(screen.queryByTestId("home-knowledge-doc-d2")).toBeNull();
    expect(screen.queryByTestId("home-knowledge-doc-d3")).toBeNull();
    expect(mockedClient.knowledge.list).toHaveBeenCalledTimes(1);
  });

  it("renders the loading state while the list is in flight", async () => {
    // A list that never resolves pins the section in its loading state.
    mockedClient.knowledge.list.mockImplementation(
      (): Promise<KnowledgeDocument[]> => new Promise(() => {})
    );

    await renderUI(<KnowledgeSection agentID="a1" />);

    expect(screen.getByTestId("home-knowledge-loading").textContent).toBe(
      "Loading…"
    );
  });

  it("renders the error state when the listing rejects", async () => {
    mockedClient.knowledge.list.mockRejectedValue(
      new Error("the corpus is unreachable")
    );

    await renderUI(<KnowledgeSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-knowledge-error").textContent).toBe(
        "the corpus is unreachable"
      )
    );
  });

  it("renders the empty line when the agent has no scoped documents", async () => {
    mockedClient.knowledge.list.mockResolvedValue([]);

    const { container } = await renderUI(<KnowledgeSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-knowledge-empty")).toBeTruthy()
    );
    expect(screen.getByTestId("home-knowledge-empty").textContent).toContain(
      "No documents"
    );
    expect(container.querySelector("ul")).toBeNull();
  });
});

describe("KnowledgeSection doc activation", () => {
  it("opens the document's preview tab through the panel store's knowledgeDocTab factory", async () => {
    mockedClient.knowledge.list.mockResolvedValue([doc("d1")]);

    await renderUI(<KnowledgeSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-knowledge-doc-d1")).toBeTruthy()
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("home-knowledge-doc-d1"));
    });

    // The knowledgeDocTab shape: the identity pins the catalog id (a
    // re-activation raises, never duplicates), the title is the filename.
    const state = usePanelStore.getState();

    expect(state.tabs).toHaveLength(1);
    expect(state.tabs[0]?.identity).toBe("knowledge-doc:d1");
    expect(state.tabs[0]?.title).toBe("d1.md");
    expect(state.activeID).toBe(state.tabs[0]?.id);
  });
});

describe("KnowledgeSection browse affordance", () => {
  it("swaps the KnowledgePanel in place and its back restores the listing", async () => {
    mockedClient.knowledge.list.mockResolvedValue([doc("d1")]);

    await renderUI(<KnowledgeSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-knowledge-doc-d1")).toBeTruthy()
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("knowledge-opener"));
    });

    // The panel stands in the section's place (the kept knowledge-opener
    // testid's swap, design D5); the listing and the opener hide while it
    // does — the panel owns the back affordance.
    expect(screen.getByTestId("knowledge-panel")).toBeTruthy();
    expect(screen.queryByTestId("home-knowledge-list")).toBeNull();
    expect(screen.queryByTestId("knowledge-opener")).toBeNull();

    await act(async () => {
      fireEvent.click(screen.getByTestId("knowledge-back"));
    });

    await waitFor(() =>
      expect(screen.getByTestId("home-knowledge-list")).toBeTruthy()
    );
    expect(screen.queryByTestId("knowledge-panel")).toBeNull();
    expect(screen.getByTestId("knowledge-opener")).toBeTruthy();
  });

  it("never restores the browse panel when returning from a doc preview (the existing reset rule)", async () => {
    mockedClient.knowledge.list.mockResolvedValue([doc("d1")]);

    await renderUI(<KnowledgeSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-knowledge-doc-d1")).toBeTruthy()
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("knowledge-opener"));
    });

    expect(screen.getByTestId("knowledge-panel")).toBeTruthy();

    // Activate a document through the BROWSING PANEL's own row (its
    // knowledge-doc-* testid) — the preview tab takes the surface…
    await act(async () => {
      fireEvent.click(screen.getByTestId("knowledge-doc-d1"));
    });

    expect(usePanelStore.getState().activeID).not.toBeNull();

    // …and returning to the home surface (pinned entry or last close)
    // shows the SECTION LISTING, never the browse panel — the browsing
    // state did not persist across that boundary (the RightBar rule).
    await act(async () => {
      usePanelStore.setState({ activeID: null });
    });

    await waitFor(() =>
      expect(screen.getByTestId("home-knowledge-list")).toBeTruthy()
    );
    expect(screen.queryByTestId("knowledge-panel")).toBeNull();
    expect(screen.getByTestId("knowledge-opener")).toBeTruthy();
  });
});
