/**
 * Session rail groups section tests (add-agent-groups task 5.1, design D9):
 * the groups section renders beside the agent roster rows under its own
 * Groups header with the same row grammar — the group's title-or-name as
 * visible row text, a busy dot on the row while a member turn is in flight,
 * and the active row highlighted — and a row click swaps the conversation
 * surface through the store's openGroup. With no groups the rows stay
 * hidden (the bare label remains — its old "+" moved to the Sessions
 * header's create choice, refine-roster-space-search design D4). The
 * unified needle filters these rows too (refine-roster-space-search design
 * D3): the same search input narrows the group rows by title-or-name, a
 * matching row keeps its busy dot, zero matches collapse the section to
 * its header, and clearing restores the full section.
 *
 * The group rows join the rail's disclosure grammar (add-group-threads
 * task 4.1, design D7 — the same shared branch component the agent rows
 * render, prefixed per kind): the busy dot rides the trailing corner
 * beside the chevron, the chevron toggles in place with ONE expand-time
 * listing fetch and no conversation move, the branch lists the live
 * chapter pinned first (accent dot pulsing on the group's busy machinery,
 * `now` marker, untitled placeholder) and the archived chapters
 * most-recent-first with their CreatedAt chapter times, the window is
 * four with load-more batches of eight retiring at exhaustion, the hover
 * delete guards through the app's confirm dialog (a live-thread refusal
 * toasts danger and keeps the row), archived children open read-only
 * through openGroupThread while the live child and the row body land the
 * live thread through openGroup, exactly one branch is expanded at a time
 * ACROSS the rail (an agent branch collapses when a group expands, and
 * the anchor follows a context move into a group conversation), and the
 * motion contract reads static under reduced motion. The row body stays
 * single-line — the agents' preview grammar does not apply.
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

import type {
  Agent,
  AgentGroup,
  AgentGroupThread,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type { Client } from "../../../lib/client";
import { dismissToast, getToasts, type Toast } from "../../../lib/toasts";
import { mockedSurface } from "./mockedSurface";
import { SessionRail } from "../components/SessionRail";
import { useChatStore } from "../store";
import { renderUI } from "./test-utils";

const scout: Agent = {
  ID: "a1",
  Name: "Scout",
  ProviderID: "prov",
  Model: "m",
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

function groupRow(overrides: Partial<AgentGroup> = {}): AgentGroup {
  return {
    ID: "g1",
    Name: "research",
    Title: "Research",
    Instructions: "",
    LeadAgentID: null,
    Archived: false,
    Revision: 1,
    CreatedAt: "2026-01-01T00:00:00Z",
    UpdatedAt: "2026-01-01T00:00:00Z",
    ...overrides,
  };
}

/** The openGroup spy the rows' click contract is asserted against. */
const openGroup = vi.fn(async (_groupID: string): Promise<void> => undefined);

/** The per-group thread listings `client.groups.threads` answers with. */
let threadsListing: AgentGroupThread[];

type MockFn = ReturnType<typeof vi.fn>;

type MockedClient = Client & {
  groups: {
    // The expand-time listing fetch and the archived chapter's delete
    // binding: the only client members the branch suite's REAL store
    // actions drive (the store's keep-going catches an absent binding,
    // but the assertions read the calls).
    threads: MockFn;
    deleteGroupThread: MockFn;
  };
};

function makeClient(): MockedClient {
  const c = {
    groups: {
      threads: vi.fn(
        async (): Promise<AgentGroupThread[]> => threadsListing
      ),
      // The backend seam: a resolved delete REMOVES the chapter, so the
      // store's post-delete listing refetch answers the pruned list (the
      // refusal test's one-shot rejection overrides this per call).
      deleteGroupThread: vi.fn(
        async (threadID: string): Promise<void> => {
          threadsListing = threadsListing.filter(
            (t: AgentGroupThread): boolean => t.ID !== threadID
          );
        }
      ),
    },
  };

  // SAFETY: the rail renders from the store; the client surface is called
  // only by the actions under test, so the partial stub rides the shared
  // bridge under the named Client contract.
  return mockedSurface<MockedClient, object>(c);
}

vi.mock("../../../lib/client", () => ({ client: makeClient() }));

import { client } from "../../../lib/client";

// SAFETY: the client module is mocked with makeClient(), so its runtime
// shape is exactly this mock object.
const mockedClient = client as MockedClient;

/**
 * A thread fixture (add-group-threads tasks 3.1): the zero ArchivedAt
 * reads a live chapter; a stamped one reads archived. CreatedAt is the
 * chapter time the branch's relative labels read.
 */
function threadRow(
  id: string,
  overrides: Partial<AgentGroupThread> = {}
): AgentGroupThread {
  return {
    ID: id,
    GroupID: "g1",
    Title: "",
    CreatedAt: minutesAgo(2),
    ArchivedAt: "0001-01-01T00:00:00Z",
    ...overrides,
  };
}

/** An archived fixture row: the same shape with a stamped ArchivedAt. */
function archivedThreadRow(
  id: string,
  title: string,
  recency: number
): AgentGroupThread {
  return threadRow(id, {
    Title: title,
    CreatedAt: minutesAgo(recency),
    ArchivedAt: minutesAgo(recency),
  });
}

function minutesAgo(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

// jsdom has no matchMedia; the reduced-motion stub follows the pattern
// from SessionRail's suite (restored after each test that stubs it).
const savedMatchMedia = window.matchMedia;

/** The piece of MediaQueryList the rail reads. */
interface MediaMatches {
  matches: boolean;
}

function stubMatchMedia(matches: boolean): void {
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: (query: string): MediaMatches => ({
      matches: matches && query === "(prefers-reduced-motion: reduce)",
    }),
  });
}

afterEach(() => {
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: savedMatchMedia,
  });
});

// The store is module-level, so the action spies some tests install must
// not leak into the next: the pristine actions are captured once and
// restored before every test.
const realListGroupThreads = useChatStore.getState().listGroupThreads;
const realOpenGroupThread = useChatStore.getState().openGroupThread;
const realDeleteGroupThread = useChatStore.getState().deleteGroupThread;

async function renderRail(): Promise<void> {
  await renderUI(<SessionRail />);
}

beforeEach(() => {
  vi.clearAllMocks();
  // Leftover toasts would leak into the delete-refusal assertions (the
  // 3.2s auto-dismiss rides real timers).
  getToasts().forEach((t: Toast): void => dismissToast(t.id));
  // SAFETY: the seed writes exactly the surface the rail reads; the cast
  // relabels the partial record for setState's Partial parameter.
  useChatStore.setState({
    agents: [scout],
    sessions: [],
    activeAgentID: "a1",
    activeSessionID: null,
    groups: [groupRow()],
    activeGroupID: null,
    busyGroups: new Set<string>(),
    // The group branch's slices (add-group-threads tasks 3.1): no
    // listings fetched yet, the live thread every group's view.
    groupThreads: {},
    viewedGroupThreadID: null,
    // The rail's contract is what's under test: the open action is a spy,
    // and the real branch actions are restored for the suites that drive
    // them through the mocked client.
    openGroup,
    listGroupThreads: realListGroupThreads,
    openGroupThread: realOpenGroupThread,
    deleteGroupThread: realDeleteGroupThread,
  } as Partial<ReturnType<typeof useChatStore.getState>>);
  threadsListing = [];
});

describe("the rail's groups section (add-agent-groups design D9)", () => {
  it("lists the groups as named rows with the title-or-name voice as row text", async () => {
    await renderRail();

    expect(screen.getByTestId("group-list")).not.toBeNull();
    expect(screen.getByText("Groups")).not.toBeNull();

    // SAFETY: the group renders one SideRow with the od-id seam by
    // contract; the named row carries the title-or-name as its label.
    const row = document.querySelector<HTMLElement>(
      '[data-od-id="chat-group-g1"]'
    );

    expect(row).not.toBeNull();
    // The section's rows read the group's Title, falling back to Name.
    expect(row!.textContent).toContain("Research");
  });

  it("clicking a group row opens that group's conversation", async () => {
    await renderRail();

    // The rows ride the data-od-id seam (the rail suites' handle
    // convention).
    // SAFETY: querySelector returns the closest element node or null; the
    // null assertion above establishes the row before the click.
    const row = document.querySelector<HTMLElement>(
      '[data-od-id="chat-group-g1"]'
    );

    expect(row).not.toBeNull();

    await act(async () => {
      // SAFETY: the null assertion above establishes the row, so the click
      // target is the element node the selector matched.
      fireEvent.click(row as HTMLElement);
    });

    expect(openGroup).toHaveBeenCalledWith("g1");
  });

  it("shows the busy dot only for a group with a member turn in flight", async () => {
    await act(async () => {
      useChatStore.setState({
        busyGroups: new Set<string>(["g1"]),
      });
    });

    await renderRail();

    expect(screen.getByTestId("group-busy-g1")).not.toBeNull();

    await act(async () => {
      useChatStore.setState({ busyGroups: new Set<string>() });
    });

    await renderRail();

    expect(screen.queryByTestId("group-busy-g1")).toBeNull();
  });

  it("falls back to the name as row text when the group carries no title", async () => {
    useChatStore.setState({
      groups: [groupRow({ Title: "" })],
    });

    await renderRail();

    // SAFETY: the group renders one SideRow with the od-id seam by
    // contract.
    const row = document.querySelector<HTMLElement>(
      '[data-od-id="chat-group-g1"]'
    );

    expect(row).not.toBeNull();
    expect(row!.textContent).toContain("research");
  });

  it("hides the group rows when no groups exist", async () => {
    useChatStore.setState({ groups: [] });

    await renderRail();

    expect(screen.queryByTestId("group-list")).toBeNull();
  });
});

describe("the groups section under the unified roster search (refine-roster-space-search design D3)", () => {
  it("filters the group rows by title-or-name, hiding the non-matching ones", async () => {
    useChatStore.setState({
      groups: [groupRow(), groupRow({ ID: "g2", Name: "ops", Title: "Ops" })],
      busyGroups: new Set<string>(["g2"]),
    });

    await renderRail();

    // SAFETY: the rail renders one search input carrying the testid by
    // contract.
    const input = screen.getByTestId("session-search") as HTMLInputElement;

    // "ops" matches only the second group's title-or-name voice: its row
    // renders — with its busy dot riding as before — and the non-matching
    // row hides (pure client-side narrowing, no store writes).
    await act(async () => {
      fireEvent.change(input, { target: { value: "ops" } });
    });

    expect(screen.getByTestId("group-list")).not.toBeNull();
    expect(
      document.querySelector('[data-od-id="chat-group-g2"]')
    ).not.toBeNull();
    expect(screen.getByTestId("group-busy-g2")).not.toBeNull();
    expect(document.querySelector('[data-od-id="chat-group-g1"]')).toBeNull();

    // Clearing restores the full section.
    await act(async () => {
      fireEvent.change(input, { target: { value: "" } });
    });

    expect(
      document.querySelector('[data-od-id="chat-group-g1"]')
    ).not.toBeNull();
    expect(
      document.querySelector('[data-od-id="chat-group-g2"]')
    ).not.toBeNull();
  });

  it("matches a group row and an agent row with the same needle", async () => {
    await renderRail();

    // SAFETY: the rail renders one search input carrying the testid by
    // contract.
    const input = screen.getByTestId("session-search") as HTMLInputElement;

    // "s" is a substring of both the agent's name (Scout) and the group's
    // title-or-name (Research): one needle, mixed agent+group results.
    await act(async () => {
      fireEvent.change(input, { target: { value: "s" } });
    });

    expect(
      document.querySelector('[data-od-id="chat-agent-a1"]')
    ).not.toBeNull();
    expect(
      document.querySelector('[data-od-id="chat-group-g1"]')
    ).not.toBeNull();
    expect(screen.getByTestId("group-list")).not.toBeNull();
  });

  it("collapses the section to its bare header when no group matches the needle", async () => {
    await renderRail();

    // SAFETY: the rail renders one search input carrying the testid by
    // contract.
    const input = screen.getByTestId("session-search") as HTMLInputElement;

    // "zzz" matches neither the agent nor the group: every row hides, the
    // no-match line reads the unified voice, and the Groups header STAYS
    // (the section collapses to its header — refine-roster-space-search
    // design D3).
    await act(async () => {
      fireEvent.change(input, { target: { value: "zzz" } });
    });

    expect(screen.queryByTestId("group-list")).toBeNull();
    expect(screen.getByText("Groups")).not.toBeNull();
    expect(screen.getByText("No matching agents or groups")).not.toBeNull();
  });
});

describe("the group branch grammar (add-group-threads task 4.1, design D7)", () => {
  /**
   * Seeds the group's thread listing directly (the store slice the rail
   * reads) — the fetch contract is covered by the listing-spy test, these
   * fixtures stand in for its result.
   */
  function seedThreads(listing: AgentGroupThread[]): void {
    threadsListing = listing;
    useChatStore.setState({ groupThreads: { g1: listing } });
  }

  it("the chevron toggles in place without moving the conversation (task 4.1)", async () => {
    await renderRail();

    // Collapsed by default: no group conversation is open, and the anchor
    // seeds the AGENT side (activeAgentID "a1").
    expect(
      screen.getByTestId("group-chevron-g1").getAttribute("aria-expanded")
    ).toBe("false");
    expect(
      screen.getByTestId("agent-chevron-a1").getAttribute("aria-expanded")
    ).toBe("true");

    // Expanding moves nothing: no openGroup call, the conversation context
    // exactly where it was — the chevron is view state only.
    await act(async () => {
      fireEvent.click(screen.getByTestId("group-chevron-g1"));
    });
    expect(
      screen.getByTestId("group-chevron-g1").getAttribute("aria-expanded")
    ).toBe("true");
    expect(openGroup).not.toHaveBeenCalled();
    expect(useChatStore.getState().activeGroupID).toBeNull();
    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(useChatStore.getState().activeSessionID).toBeNull();

    // The expanded branch's own chevron collapses it (toggle-off).
    await act(async () => {
      fireEvent.click(screen.getByTestId("group-chevron-g1"));
    });
    expect(
      screen.getByTestId("group-chevron-g1").getAttribute("aria-expanded")
    ).toBe("false");
    expect(openGroup).not.toHaveBeenCalled();
  });

  it("expanding fetches the listing; collapsing does not re-fetch (task 4.1)", async () => {
    // The rail's own contract under test: the expand-time listing call
    // carries the row's group id.
    const listGroupThreads = vi.fn(
      async (_groupID: string): Promise<void> => undefined
    );

    useChatStore.setState({
      listGroupThreads,
    } as Partial<ReturnType<typeof useChatStore.getState>>);
    await renderRail();

    await act(async () => {
      fireEvent.click(screen.getByTestId("group-chevron-g1"));
    });
    expect(listGroupThreads).toHaveBeenCalledTimes(1);
    expect(listGroupThreads).toHaveBeenCalledWith("g1");

    // The fetch is EXPAND-time: toggling back off writes nothing.
    await act(async () => {
      fireEvent.click(screen.getByTestId("group-chevron-g1"));
    });
    expect(listGroupThreads).toHaveBeenCalledTimes(1);
  });

  it("pins the live chapter first with its markers; archived follow most-recent-first with their chapter times (task 4.1)", async () => {
    // The live chapter is deliberately the OLDEST of the branch's rows:
    // its first position can only be the pin, never a recency accident
    // (the agent branch's precedent). The listing order is the store's
    // own (most recent first, live at the front).
    seedThreads([
      threadRow("t-live", { CreatedAt: minutesAgo(300) }),
      archivedThreadRow("t-r", "Yesterday", 30),
      archivedThreadRow("t-m", "Last night", 90),
      archivedThreadRow("t-o", "Last week", 60 * 24 * 6),
    ]);
    await renderRail();

    await act(async () => {
      fireEvent.click(screen.getByTestId("group-chevron-g1"));
    });

    const ids = (): string[] =>
      Array.from(
        screen
          .getByTestId("group-sessions-g1")
          .querySelectorAll("[data-testid^='group-child-']")
      ).map((el: Element): string => el.getAttribute("data-testid") ?? "");

    // Live pinned FIRST, then the archived chapters in the listing's
    // most-recent-first order.
    expect(ids()).toEqual([
      "group-child-t-live",
      "group-child-t-r",
      "group-child-t-m",
      "group-child-t-o",
    ]);

    // The live child's markers: the `now` meta and the accent dot; no
    // delete affordance (its archive path is the composer's `/new`).
    expect(screen.getByTestId("group-meta-t-live").textContent).toBe("now");
    expect(
      screen.getByTestId("group-live-t-live").querySelector(".bg-accent")
    ).toBeTruthy();
    expect(screen.queryByTestId("group-delete-t-live")).toBeNull();

    // The untitled chapter renders the quiet placeholder in the rail's
    // voice (the live row mints untitled until its first user message).
    expect(
      document.querySelector('[data-od-id="chat-group-thread-t-live"]')
        ?.textContent
    ).toContain("Untitled chapter");

    // The archived children read relative CHAPTER times (CreatedAt) and
    // carry the delete affordance naming the chapter.
    expect(screen.getByTestId("group-meta-t-r").textContent).toBe("30m");
    expect(screen.getByTestId("group-meta-t-m").textContent).toBe("1h");
    expect(screen.getByTestId("group-meta-t-o").textContent).toBe("6d");
    const del = screen.getByTestId("group-delete-t-r") as HTMLButtonElement;

    expect(del.getAttribute("aria-label")).toBe("Delete Yesterday");
    expect(del.title).toBe("Delete thread");
  });

  it("opens the four most recent archived and load-more appends batches of eight until exhausted (task 4.1)", async () => {
    seedThreads([
      threadRow("t-live", { CreatedAt: minutesAgo(2) }),
      ...Array.from({ length: 13 }, (_, i: number): AgentGroupThread =>
        archivedThreadRow(`t-h${i + 1}`, `Chapter ${i + 1}`, 10 + i)
      ),
    ]);
    await renderRail();

    await act(async () => {
      fireEvent.click(screen.getByTestId("group-chevron-g1"));
    });

    const ids = (): string[] =>
      Array.from(
        screen
          .getByTestId("group-sessions-g1")
          .querySelectorAll("[data-testid^='group-child-']")
      ).map((el: Element): string => el.getAttribute("data-testid") ?? "");

    // Initial window: the pinned live chapter + the FOUR most recent
    // archived, behind the load-more control in the branch's own voice.
    expect(ids()).toEqual([
      "group-child-t-live",
      "group-child-t-h1",
      "group-child-t-h2",
      "group-child-t-h3",
      "group-child-t-h4",
    ]);
    expect(screen.getByTestId("group-load-more-g1")).toBeTruthy();
    expect(screen.getByText("Load more threads")).toBeTruthy();

    // First activation appends the next batch of eight; twelve of the
    // thirteen archived chapters are in, so the control stays.
    await act(async () => {
      fireEvent.click(screen.getByTestId("group-load-more-g1"));
    });
    expect(ids()).toHaveLength(13); // live + 12 archived
    expect(ids()).toContain("group-child-t-h12");
    expect(ids()).not.toContain("group-child-t-h13");
    expect(screen.getByTestId("group-load-more-g1")).toBeTruthy();

    // Second activation exhausts the archive — the control retires.
    await act(async () => {
      fireEvent.click(screen.getByTestId("group-load-more-g1"));
    });
    expect(ids()).toHaveLength(14); // live + all 13 archived
    expect(ids()).toContain("group-child-t-h13");
    expect(screen.queryByTestId("group-load-more-g1")).toBeNull();
    expect(screen.queryByText("Load more threads")).toBeNull();
  });

  it("routes the clicks: an archived child opens read-only, the live child lands the live thread (task 4.1)", async () => {
    // The archived open's contract is what's under test: the rail passes
    // the row's group id and the chapter's thread id.
    const openGroupThread = vi.fn(
      async (_groupID: string, _threadID: string): Promise<void> => undefined
    );

    useChatStore.setState({
      openGroupThread,
    } as Partial<ReturnType<typeof useChatStore.getState>>);
    seedThreads([
      threadRow("t-live"),
      archivedThreadRow("t-arch", "Last sprint", 90),
    ]);
    await renderRail();

    await act(async () => {
      fireEvent.click(screen.getByTestId("group-chevron-g1"));
    });

    // The archived child: openGroupThread with the explicit ids — the
    // read-only browse (the surface owns the banner; the rail owns the
    // click).
    await act(async () => {
      // SAFETY: the branch renders one child SideRow with this od-id.
      fireEvent.click(
        document.querySelector(
          '[data-od-id="chat-group-thread-t-arch"]'
        ) as HTMLButtonElement
      );
    });
    expect(openGroupThread).toHaveBeenCalledTimes(1);
    expect(openGroupThread).toHaveBeenCalledWith("g1", "t-arch");
    expect(openGroup).not.toHaveBeenCalled();

    // The live child: back to the live thread through the group's open
    // path — the landing that clears the read-only marker.
    await act(async () => {
      // SAFETY: the branch renders one child SideRow with this od-id.
      fireEvent.click(
        document.querySelector(
          '[data-od-id="chat-group-thread-t-live"]'
        ) as HTMLButtonElement
      );
    });
    expect(openGroup).toHaveBeenCalledTimes(1);
    expect(openGroup).toHaveBeenCalledWith("g1");
    expect(openGroupThread).toHaveBeenCalledTimes(1);
  });

  it("the delete affordance confirms before removing, and cancel leaves everything (task 4.1)", async () => {
    seedThreads([
      threadRow("t-live"),
      archivedThreadRow("t-arch", "Last sprint", 90),
    ]);
    await renderRail();

    await act(async () => {
      fireEvent.click(screen.getByTestId("group-chevron-g1"));
    });

    // Activation opens the app's confirmation dialog in the branch's own
    // voice — nothing deleted yet.
    await act(async () => {
      fireEvent.click(screen.getByTestId("group-delete-t-arch"));
    });
    expect(screen.getByTestId("confirm-delete-thread")).toBeTruthy();
    expect(mockedClient.groups.deleteGroupThread).not.toHaveBeenCalled();

    // Cancel: the dialog closes, the chapter survives untouched.
    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-cancel-delete-thread"));
    });
    expect(screen.queryByTestId("confirm-delete-thread")).toBeNull();
    expect(mockedClient.groups.deleteGroupThread).not.toHaveBeenCalled();
    expect(
      useChatStore
        .getState()
        .groupThreads["g1"]?.some((t: AgentGroupThread): boolean => t.ID === "t-arch")
    ).toBe(true);
    expect(screen.getByTestId("group-child-t-arch")).toBeTruthy();

    // Confirm: the store's deleteGroupThread removes the chapter (the
    // refetched listing drops it), and no toast fires on success.
    await act(async () => {
      fireEvent.click(screen.getByTestId("group-delete-t-arch"));
    });
    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-confirm-delete-thread"));
    });
    await waitFor(() =>
      expect(mockedClient.groups.deleteGroupThread).toHaveBeenCalledWith(
        "t-arch"
      )
    );
    await waitFor(() =>
      expect(screen.queryByTestId("group-child-t-arch")).toBeNull()
    );
    expect(getToasts()).toHaveLength(0);
  });

  it("a live-thread delete refusal keeps the row and announces a danger toast (task 4.1)", async () => {
    // The backend refuses the group's LIVE thread; the verbatim reason
    // rides the store's error slot into the danger toast, and the branch
    // stays exactly as it was.
    mockedClient.groups.deleteGroupThread.mockRejectedValueOnce(
      new Error("live thread")
    );
    seedThreads([threadRow("t-live"), archivedThreadRow("t-arch", "Old", 90)]);
    await renderRail();

    await act(async () => {
      fireEvent.click(screen.getByTestId("group-chevron-g1"));
    });
    await act(async () => {
      fireEvent.click(screen.getByTestId("group-delete-t-arch"));
    });
    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-confirm-delete-thread"));
    });

    await waitFor(() =>
      expect(useChatStore.getState().error).toBe("live thread")
    );
    await waitFor(() =>
      expect(
        getToasts().some((t: Toast): boolean => t.kind === "danger")
      ).toBe(true)
    );
    expect(
      getToasts().find((t: Toast): boolean => t.kind === "danger")?.text
    ).toBe("live thread");
    expect(
      useChatStore
        .getState()
        .groupThreads["g1"]?.some((t: AgentGroupThread): boolean => t.ID === "t-arch")
    ).toBe(true);
    expect(screen.getByTestId("group-child-t-arch")).toBeTruthy();
  });

  it("expands one branch at a time ACROSS the rail, and the anchor follows a context move into the group (task 4.1)", async () => {
    await renderRail();

    // At mount the agent side is anchored open (activeAgentID "a1").
    // Expanding the group's branch collapses the agent branch — one
    // branch across the whole rail.
    await act(async () => {
      fireEvent.click(screen.getByTestId("group-chevron-g1"));
    });
    expect(
      screen.getByTestId("group-chevron-g1").getAttribute("aria-expanded")
    ).toBe("true");
    expect(
      screen.getByTestId("agent-chevron-a1").getAttribute("aria-expanded")
    ).toBe("false");

    // The anchor extends to context moves that open a group conversation:
    // the store's move (what a real openGroup lands) re-anchors the
    // branch on the moved-to group — no row click involved.
    await act(async () => {
      useChatStore.setState({ activeGroupID: "g1", activeAgentID: null });
    });
    expect(
      screen.getByTestId("group-chevron-g1").getAttribute("aria-expanded")
    ).toBe("true");
    expect(openGroup).not.toHaveBeenCalled();

    // And the mirror: a context move back to an agent re-anchors there,
    // collapsing the group branch.
    await act(async () => {
      useChatStore.setState({ activeGroupID: null, activeAgentID: "a1" });
    });
    expect(
      screen.getByTestId("agent-chevron-a1").getAttribute("aria-expanded")
    ).toBe("true");
    expect(
      screen.getByTestId("group-chevron-g1").getAttribute("aria-expanded")
    ).toBe("false");
  });

  it("keeps the branch static under reduced motion (the shared motion contract)", async () => {
    stubMatchMedia(true);
    useChatStore.setState({ busyGroups: new Set<string>(["g1"]) });
    seedThreads([threadRow("t-live")]);
    await renderRail();

    await act(async () => {
      fireEvent.click(screen.getByTestId("group-chevron-g1"));
    });

    // The busy dot sits still on the row (motion allowed it would pulse)…
    expect(
      screen.getByTestId("group-busy-g1").querySelector(".od-live")
    ).toBeNull();
    // …and the pinned live child's accent dot reads static too, still
    // carrying the accent.
    expect(
      screen.getByTestId("group-live-t-live").querySelector(".od-live")
    ).toBeNull();
    expect(
      screen.getByTestId("group-live-t-live").querySelector(".bg-accent")
    ).toBeTruthy();
  });

  it("keeps the group row single-line — no preview grammar (the roster spec)", async () => {
    await renderRail();

    // SAFETY: the group renders one SideRow with the od-id seam by
    // contract. SideRow's single-line grammar carries the fixed 30px row;
    // the two-line preview variant grows to min-h-[38px] — the group row
    // must never opt in (the roster spec: group rows stay single-line).
    const row = document.querySelector<HTMLElement>(
      '[data-od-id="chat-group-g1"]'
    );

    expect(row).not.toBeNull();
    expect(row!.className).toContain("h-[30px]");
    expect(row!.className).not.toContain("min-h-[38px]");
    expect(row!.className).not.toContain("py-1");
  });
});
