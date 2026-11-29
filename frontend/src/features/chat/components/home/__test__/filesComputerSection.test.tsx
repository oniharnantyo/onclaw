/**
 * FilesComputerSection tests (refine-right-bar-agent-home tasks 5.4, design
 * D2): ComputerSection moved into the home stack, so the buddy-panel cases
 * carry over with ONE adaptation — the peek's active-surface gate is now
 * the home gate. The workspace browser navigates the agent's jailed
 * workspace in place through the client seam's listWorkspace wrapper (root,
 * joined subdirectory, Up), file entries preview through the panel
 * registry's REGISTERED workspace-file view — the same preview-source
 * component the workspace-dir tab opens, text via the jailed
 * `workspaceFile` read and `.pdf` via the binary one — a listing failure
 * isolates to the section's error line while the peek keeps rendering
 * (design D4), the live peek renders the latest computer-use capture by
 * the observation marker's file NAME and polls only while the HOME is the
 * active surface (`activeID === null` — no tab active; the D2-adapted gate,
 * the buddy-kind check dropped), and the take-control door renders only
 * while the transcript carries a live pending takeover, raising the agent's
 * session — the surface the shipped takeover card renders on — through the
 * nav store's openChat (design D3 finding: BeginBrowserTakeover keys on a
 * pending approval's interrupt id, so the door deep-links instead of
 * calling it).
 */
import { act } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/dom";
import {
  beforeEach,
  afterEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";

import {
  Kind,
  ToolStatus,
} from "../../../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";
import type { Event as SessionEvent } from "../../../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";
import type {
  BrowserScreenshotContent,
  Client,
} from "../../../../../lib/client";
import type { Session } from "../../../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type {
  WorkspaceEntry,
  WorkspaceFileBinaryContent,
} from "../../../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";

import { renderUI } from "../../../__test__/test-utils";
// Module init registers every chat kind — the workspace-file view the file
// preview looks up — into the panel registry, exactly as the app graph does.
import "../../panelRenderers";
import { FilesComputerSection } from "../FilesComputerSection";
import { useChatStore } from "../../../store";
import { useNavStore } from "../../../../../stores/nav";
import { usePanelStore } from "../../../../panel/store";
import type { PanelTab } from "../../../../panel/types";

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the Client surface with vi.fn mock members. */
type MockedClient = Client & {
  chat: {
    listWorkspace: MockFn;
    workspaceFile: MockFn;
    workspaceFileBinary: MockFn;
    transcript: MockFn;
    computerScreenshot: MockFn;
  };
};

vi.mock("../../../../../lib/client", () => ({
  client: {
    chat: {
      listWorkspace: vi.fn(async (): Promise<WorkspaceEntry[]> => []),
      workspaceFile: vi.fn(async (): Promise<string> => "file body"),
      workspaceFileBinary: vi.fn(
        async (): Promise<WorkspaceFileBinaryContent> => ({
          mime: "application/pdf",
          sizeBytes: 0,
          data: "",
        })
      ),
      transcript: vi.fn(async (): Promise<SessionEvent[]> => []),
      computerScreenshot: vi.fn(async (): Promise<BrowserScreenshotContent> =>
        screenshot()
      ),
    },
    // The takeover availability store registers its gateway-presence
    // subscription at import time (add-client-takeover task 4.1) whenever
    // this suite pulls in the renderer registry's takeover card.
    events: {
      onClientPresence: vi.fn((): (() => void) => () => undefined),
    },
  },
}));

import { client } from "../../../../../lib/client";

// SAFETY: the client module is mocked with vi.fn members above.
const mockedClient = client as MockedClient;

/** A tiny valid PNG (1×1 pixel, base64). */
const PNG_B64 =
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==";

/** One screenshot content the bound computerScreenshot read returns. */
function screenshot(): BrowserScreenshotContent {
  return {
    name: "1751895600000.png",
    width: 1440,
    height: 900,
    data: PNG_B64,
  };
}

/** One agent session (the store's live-thread row; adopt-single-thread-
 * per-agent keeps at most one per agent). */
function session(): Session {
  return {
    ID: "s1",
    AgentID: "a1",
    Title: "Work",
    Model: "",
    Effort: "",
    CreatedAt: "2026-01-01T00:00:00Z",
    LastActivityAt: "2026-01-01T00:00:00Z",
    ArchivedAt: "",
    Preview: "",
  };
}

function ev(
  kind: SessionEvent["kind"],
  extra: Partial<SessionEvent> = {}
): SessionEvent {
  return { kind, occurred_at: "2026-01-01T00:00:00Z", ...extra };
}

/** One completed computer-use observation whose result carries the
 * screenshot marker (the persisted terminal record the peek scans). */
function computerEvent(): SessionEvent {
  return ev(Kind.KindToolActivity, {
    tool: {
      call_id: "c1",
      name: "mcp__computer-use__observe_desktop",
      status: ToolStatus.ToolStatusCompleted,
      result:
        "Observed the desktop [screenshot: sessions/s1/computer/1751895600000.png]",
    },
  });
}

/** One parked takeover request (attention takeover, pending). */
function takeoverRequest(interruptID: string): SessionEvent {
  return ev(Kind.KindInputRequired, {
    input: {
      interrupt_id: interruptID,
      attention_kind: "takeover",
      prompt: "The agent paused to hand you the browser",
    },
  });
}

/** One takeover resolution receipt for the given interrupt id. */
function takeoverResolved(interruptID: string): SessionEvent {
  return ev(Kind.KindInputResolved, {
    input: {
      interrupt_id: interruptID,
      outcome: "completed",
      attention_kind: "takeover",
    },
  });
}

/** Another open tab — activating it makes a tab the active surface,
 * deactivating the home (design D2's adapted gate). */
function otherTab(): PanelTab {
  return {
    id: "panel-2",
    kind: "workspace-dir",
    identity: "workspace-dir:a1:",
    title: "Workspace",
    data: { agentID: "a1", relPath: "" },
    scope: "session",
  };
}

/** Seeds the peek's preconditions under the HOME gate (design D2): the
 * agent's session in the roster store and NO tab active — the home is the
 * active surface when `activeID === null`, which is what keeps the poll
 * running. */
async function seedHomeActive(): Promise<void> {
  await act(async () => {
    useChatStore.setState({ sessions: [session()] });
    usePanelStore.setState({ tabs: [], activeID: null });
  });
}

beforeEach(() => {
  // clearAllMocks resets the call history; implementations come back to the
  // factory defaults. Per-test overrides use mockResolvedValue /
  // mockRejectedValue — never Once variants, so an unconsumed queue entry
  // can never answer a later test's fetch with the previous test's fixture.
  vi.clearAllMocks();

  // jsdom omits the object-URL seam the capture bytes render through.
  Object.defineProperty(URL, "createObjectURL", {
    value: vi.fn((): string => "blob:mock-url"),
    configurable: true,
  });
  Object.defineProperty(URL, "revokeObjectURL", {
    value: vi.fn(),
    configurable: true,
  });

  return act(async () => {
    useChatStore.setState({ sessions: [] });
    usePanelStore.setState({
      tabs: [],
      activeID: null,
      collapsed: false,
      scopeKey: null,
    });
    useNavStore.setState({ menu: "chat", chatTarget: null });
  });
});

afterEach(() => {
  vi.useRealTimers();
});

describe("FilesComputerSection — workspace browser", () => {
  it("renders the root listing and navigates into a subdirectory, Up returning (design D2)", async () => {
    mockedClient.chat.listWorkspace.mockResolvedValue([
      { name: "docs", dir: true, size: 0 },
      { name: "notes.txt", dir: false, size: 12 },
    ]);

    await renderUI(<FilesComputerSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-computer-listing")).toBeTruthy()
    );
    // The root lists as "/" and reads through the jailed listing.
    expect(screen.getByTestId("buddy-computer-path").textContent).toBe("/");
    expect(mockedClient.chat.listWorkspace).toHaveBeenLastCalledWith("a1", "");
    expect(screen.getByTestId("buddy-computer-entry-docs").textContent).toBe(
      "docs"
    );
    expect(screen.getByTestId("buddy-computer-entry-notes.txt")).toBeTruthy();

    // Navigating into a subdirectory lists the joined path.
    await act(async () => {
      fireEvent.click(screen.getByTestId("buddy-computer-entry-docs"));
    });
    await waitFor(() =>
      expect(mockedClient.chat.listWorkspace).toHaveBeenLastCalledWith(
        "a1",
        "docs"
      )
    );
    expect(screen.getByTestId("buddy-computer-path").textContent).toBe("docs");

    // Up returns to the root listing.
    await act(async () => {
      fireEvent.click(screen.getByTestId("buddy-computer-up"));
    });
    await waitFor(() =>
      expect(mockedClient.chat.listWorkspace).toHaveBeenLastCalledWith("a1", "")
    );
  });

  it("previews files through the panel's registered workspace-file preview source (design D2)", async () => {
    mockedClient.chat.listWorkspace.mockResolvedValue([
      { name: "notes.txt", dir: false, size: 12 },
    ]);
    mockedClient.chat.workspaceFile.mockResolvedValue("workspace body");

    await renderUI(<FilesComputerSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-computer-entry-notes.txt")).toBeTruthy()
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("buddy-computer-entry-notes.txt"));
    });

    // The preview is the registered preview-source component's own DOM —
    // the same component the workspace-dir tab opens — fed by the jailed
    // text read with the joined path.
    await waitFor(() =>
      expect(screen.getByTestId("panel-preview-content").textContent).toBe(
        "workspace body"
      )
    );
    expect(screen.getByTestId("panel-workspace-file")).toBeTruthy();
    expect(mockedClient.chat.workspaceFile).toHaveBeenCalledWith(
      "a1",
      "notes.txt"
    );

    // Back returns to the listing.
    await act(async () => {
      fireEvent.click(screen.getByTestId("buddy-computer-preview-back"));
    });
    await waitFor(() =>
      expect(screen.getByTestId("buddy-computer-listing")).toBeTruthy()
    );
  });

  it("previews .pdf names through the jailed binary read (design D2)", async () => {
    mockedClient.chat.listWorkspace.mockResolvedValue([
      { name: "guide.pdf", dir: false, size: 100 },
    ]);
    mockedClient.chat.workspaceFileBinary.mockResolvedValue({
      mime: "application/pdf",
      sizeBytes: 4,
      data: "AAAA",
    });

    await renderUI(<FilesComputerSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-computer-entry-guide.pdf")).toBeTruthy()
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("buddy-computer-entry-guide.pdf"));
    });

    // The extension choice is the preview source's own: the PDF branch
    // rides the binary reader into the document embed, never the text one.
    await waitFor(() =>
      expect(screen.getByTestId("panel-workspace-pdf")).toBeTruthy()
    );
    expect(mockedClient.chat.workspaceFileBinary).toHaveBeenCalledWith(
      "a1",
      "guide.pdf"
    );
    expect(mockedClient.chat.workspaceFile).not.toHaveBeenCalled();
  });

  it("isolates a listing failure to the section's error line while the peek keeps rendering (design D4)", async () => {
    await seedHomeActive();
    mockedClient.chat.listWorkspace.mockRejectedValue(
      new Error("workspace refused")
    );
    mockedClient.chat.transcript.mockResolvedValue([computerEvent()]);

    await renderUI(<FilesComputerSection agentID="a1" />);

    // The failed listing names its own failure…
    await waitFor(() =>
      expect(screen.getByTestId("buddy-computer-error").textContent).toBe(
        "workspace refused"
      )
    );
    // …while the peek half of the SAME section renders its capture.
    await waitFor(() =>
      expect(screen.getByTestId("buddy-computer-peek-image")).toBeTruthy()
    );
    expect(mockedClient.chat.computerScreenshot).toHaveBeenCalledWith(
      "s1",
      "1751895600000.png"
    );
  });
});

describe("FilesComputerSection — live peek", () => {
  it("renders the latest computer capture and stops polling when a tab deactivates the home", async () => {
    await seedHomeActive();
    mockedClient.chat.transcript.mockResolvedValue([computerEvent()]);

    vi.useFakeTimers();

    try {
      const { unmount } = await renderUI(<FilesComputerSection agentID="a1" />);

      // The first tick lands the capture by the observation marker's NAME
      // (the bound read is name-addressed, never path-addressed). The home
      // gate keeps polling: `activeID === null` IS the active surface
      // (design D2's adaptation — no buddy-kind check).
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(screen.getByTestId("buddy-computer-peek-image")).toBeTruthy();
      expect(mockedClient.chat.computerScreenshot).toHaveBeenCalledWith(
        "s1",
        "1751895600000.png"
      );

      // Polling continues while the home is the active surface…
      const polled = mockedClient.chat.transcript.mock.calls.length;
      await act(async () => {
        await vi.advanceTimersByTimeAsync(2000);
      });
      expect(mockedClient.chat.transcript.mock.calls.length).toBeGreaterThan(
        polled
      );

      // …and stops the moment a tab becomes active: activating another tab
      // deactivates the home, and no further fetch of any kind fires.
      const transcriptAt = mockedClient.chat.transcript.mock.calls.length;

      const screenshotAt =
        mockedClient.chat.computerScreenshot.mock.calls.length;

      await act(async () => {
        usePanelStore.setState({
          tabs: [otherTab()],
          activeID: "panel-2",
        });
      });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(2000 * 4);
      });

      expect(mockedClient.chat.transcript.mock.calls.length).toBe(transcriptAt);
      expect(mockedClient.chat.computerScreenshot.mock.calls.length).toBe(
        screenshotAt
      );

      // Unmount inside the fake-timer scope so the section's cleanup runs
      // before the timers restore.
      await act(async () => {
        await unmount();
      });
    } finally {
      vi.useRealTimers();
    }
  });

  it("renders the peek's empty state without fetching when the agent has no session", async () => {
    mockedClient.chat.transcript.mockResolvedValue([]);

    await renderUI(<FilesComputerSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-computer-peek-empty")).toBeTruthy()
    );
    expect(mockedClient.chat.transcript).not.toHaveBeenCalled();
    expect(mockedClient.chat.computerScreenshot).not.toHaveBeenCalled();
  });

  it("renders the peek's empty state when the session carries no computer observations", async () => {
    await seedHomeActive();
    mockedClient.chat.transcript.mockResolvedValue([
      ev(Kind.KindUserMessage, { text: "hello" }),
    ]);

    await renderUI(<FilesComputerSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-computer-peek-empty")).toBeTruthy()
    );
    expect(mockedClient.chat.computerScreenshot).not.toHaveBeenCalled();
  });
});

describe("FilesComputerSection — take control door (design D3)", () => {
  it("offers take control only while a live pending takeover exists, raising the session the shipped card renders on", async () => {
    await seedHomeActive();
    mockedClient.chat.transcript.mockResolvedValue([
      computerEvent(),
      takeoverRequest("i1"),
    ]);

    await renderUI(<FilesComputerSection agentID="a1" />);

    // The parked request is the ONLY entry the shipped flow offers, so the
    // affordance renders only while one is live.
    await waitFor(() =>
      expect(screen.getByTestId("buddy-computer-take-control")).toBeTruthy()
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("buddy-computer-take-control"));
    });

    // The door is the nav store's openChat — the same cross-menu deep-link
    // it has always been — landing on the session whose transcript renders
    // the shipped takeover card. No direct BeginBrowserTakeover.
    expect(useNavStore.getState().chatTarget).toEqual({
      agentID: "a1",
      sessionID: "s1",
    });
    expect(useNavStore.getState().menu).toBe("chat");
  });

  it("renders no take-control affordance without a pending takeover", async () => {
    await seedHomeActive();
    mockedClient.chat.transcript.mockResolvedValue([computerEvent()]);

    await renderUI(<FilesComputerSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-computer-peek-image")).toBeTruthy()
    );
    expect(screen.queryByTestId("buddy-computer-take-control")).toBeNull();
  });

  it("drops the take-control affordance once the request resolves", async () => {
    await seedHomeActive();
    mockedClient.chat.transcript.mockResolvedValue([
      takeoverRequest("i1"),
      takeoverResolved("i1"),
    ]);

    await renderUI(<FilesComputerSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-computer-peek-empty")).toBeTruthy()
    );
    expect(screen.queryByTestId("buddy-computer-take-control")).toBeNull();
  });
});
