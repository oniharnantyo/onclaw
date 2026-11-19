/**
 * Paused-step pairing tests (task 3.3, spec chat-tool-cards "Paused step
 * pairing with its approval card"): a tool call parking the turn on a
 * pending approval renders its part as ONE region — the paused step (the
 * frame's paused glyph, task 3.2) with the approval gate indented beneath it
 * on the shared guide line. The binding keys on the approval's existing
 * interrupt identity (`approval.id`, minted by mapping.ts's approvalPart
 * from the persisted approval_required event), so a re-folded transcript
 * re-derives the same region after a remount — no in-memory maps. On
 * resolution the gate retires to its receipt alone and the region unbinds —
 * no stray indent or guide line remains — while the resumed call's own card
 * carries the advanced glyph. Entries are built through the real reducer and
 * mounted through the runtime so the parts arrive exactly as the transcript
 * renders them.
 */
import { act } from "react";
import { fireEvent, screen } from "@testing-library/dom";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

import {
  Kind,
  ToolStatus,
  type Event as SessionEvent,
} from "../../../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";
import { mockedSurface } from "../../../__test__/mockedSurface";
import { applyEvent, asApproval, type Entry } from "../../../entries";
import { useChatStore } from "../../../store";
import { renderWithEntries } from "./harness";

import type { Client } from "../../../../../lib/client";

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: only resolveApproval is reachable here. */
type MockedClient = Client & {
  chat: { resolveApproval: MockFn };
};

function makeClient(): MockedClient {
  // SAFETY: the literal covers the surface this suite drives; the
  // Client-typed intersection defeats the structural check, so the
  // conversion funnels through the shared mockedSurface bridge.
  return mockedSurface<MockedClient, object>({
    settings: { tools: vi.fn(async (): Promise<never[]> => []) },
    chat: { resolveApproval: vi.fn(async (): Promise<void> => undefined) },
    // The takeover availability store registers its gateway-presence
    // subscription at import time (add-client-takeover task 4.1) whenever
    // this suite pulls in the tool registry's takeover card.
    events: {
      onClientPresence: vi.fn((): (() => void) => () => undefined),
    },
  });
}

vi.mock("../../../../../lib/client", () => ({ client: makeClient() }));

import { client } from "../../../../../lib/client";

// SAFETY: the client module is mocked with makeClient(), so its runtime
// shape is exactly this mock object.
const mockedResolve = (client as MockedClient).chat.resolveApproval;

function ev(
  kind: SessionEvent["kind"],
  extra: Partial<SessionEvent> = {}
): SessionEvent {
  return { kind, occurred_at: "2026-01-01T00:00:00Z", ...extra };
}

const REQUIRED: SessionEvent = ev(Kind.KindApprovalRequired, {
  turn_id: "t1",
  approval: {
    interrupt_id: "int-1",
    command: "rm -rf /tmp/build",
    checkpoint_id: "adk_t1",
  },
});

const RESOLVED: SessionEvent = ev(Kind.KindApprovalResolved, {
  turn_id: "t1",
  approval: { interrupt_id: "int-1", outcome: "approved" },
});

// The resumed run's terminal record for the interrupted call (durable — the
// running announcement was live-only): the persisted evidence the paused
// step's glyph advances against after resolution.
const RESUMED_CALL: SessionEvent = ev(Kind.KindToolActivity, {
  turn_id: "t1",
  tool: {
    call_id: "c1",
    name: "execute",
    arguments: '{"command":"rm -rf /tmp/build"}',
    status: ToolStatus.ToolStatusCompleted,
    result: "removed",
  },
});

function fold(...events: SessionEvent[]): Entry[] {
  return events.reduce<Entry[]>(
    (entries: Entry[], e: SessionEvent) => applyEvent(entries, e),
    []
  );
}

beforeEach(async () => {
  vi.clearAllMocks();

  await act(async () => {
    useChatStore.setState({
      activeAgentID: "a1",
      activeSessionID: "s1",
      entries: [],
      busy: true,
    });
  });
});

/** The transcript entry id a mapped tool-call part renders under (the
 * mapping's part ids are the entry ids). */
function entryIDOf(entries: Entry[], kind: "tool" | "approval"): string {
  const entry = entries.find((en: Entry): boolean => {
    // SAFETY: only applyEvent mints kind "approval" (the ApprovalEntry rides
    // the Entry seam, entries.ts); the string read keeps the comparison
    // legal, the same widened read hasPendingApproval uses.
    const entryKind: string = en.kind;

    return entryKind === kind;
  });

  expect(entry).toBeTruthy();

  return entry!.id;
}

describe("the bound region (spec: Paused step and card read as one)", () => {
  it("a pending approval renders its paused step with the gate indented beneath it on the shared guide line", async () => {
    const entries = fold(REQUIRED);

    await renderWithEntries(entries, true);

    // The region keys on the approval's existing interrupt identity.
    const region = screen.getByTestId("approval-pairing-int-1");

    expect(region.getAttribute("data-interrupt-id")).toBe("int-1");

    // The paused step: the part's own card, paused glyph up, inside the
    // region.
    const stepID = entryIDOf(entries, "approval");
    const glyph = screen.getByTestId(`tool-glyph-${stepID}`);

    expect(glyph.getAttribute("data-glyph-state")).toBe("paused");
    expect(region.contains(glyph)).toBe(true);

    // The shared guide line: the gate hangs beneath the step under the left
    // hairline rail (the kit grammar the card body and the fold's trace rows
    // open under).
    const guide = screen.getByTestId("approval-pairing-card-int-1");

    expect(guide.className).toContain("border-s");
    expect(region.contains(guide)).toBe(true);

    // The gate itself renders unchanged inside the region — the card's own
    // behavior (controls, wording) is exactly the gate's.
    const gate = guide.querySelector('[data-testid="entry-approval"]');

    expect(gate).toBeTruthy();
    expect(gate!.textContent).toContain("rm -rf /tmp/build");

    // SAFETY: the gate's allow-once control renders a button element by
    // contract (the ApprovalGate's data-slot markup).
    const allow = document.querySelector(
      '[data-slot="approval-card-allow-once"]'
    ) as HTMLButtonElement;

    expect(allow.disabled).toBe(false);

    await act(async () => {
      fireEvent.click(allow);
    });

    await act(async () => {});

    expect(mockedResolve).toHaveBeenCalledWith("s1", "int-1", true);
  });

  it("a call parked live renders its own card beside the bound region — the region holds only the paused step and its gate", async () => {
    // The live flow: the interrupted call's running announcement folds
    // (live-only) before the approval_required event; on reload only the
    // approval entry persists — the region must not depend on it.
    const entries = fold(
      ev(Kind.KindUserMessage, { text: "go", turn_id: "t1" }),
      ev(Kind.KindToolActivity, {
        turn_id: "t1",
        tool: {
          call_id: "c1",
          name: "execute",
          arguments: '{"command":"rm -rf /tmp/build"}',
          status: ToolStatus.ToolStatusRunning,
        },
      }),
      REQUIRED
    );

    await renderWithEntries(entries, true);

    // The call in flight keeps its own card — a sibling row, not the
    // region's step (its glyph rides the mapping's part status, outside this
    // pairing's scope).
    const callID = entryIDOf(entries, "tool");
    const callCard = screen.getByTestId(`entry-tool-${callID}`);
    const region = screen.getByTestId("approval-pairing-int-1");

    expect(region.contains(callCard)).toBe(false);

    // The parked step and its gate read as one region.
    const stepID = entryIDOf(entries, "approval");

    expect(
      screen
        .getByTestId(`tool-glyph-${stepID}`)
        .getAttribute("data-glyph-state")
    ).toBe("paused");
    expect(region.querySelector('[data-testid="entry-approval"]')).toBeTruthy();
    expect(
      region.contains(
        document.querySelector('[data-testid="approval-pairing-card-int-1"]')
      )
    ).toBe(true);
  });
});

describe("reload stability (spec: Pairing survives reload)", () => {
  it("a remounted transcript re-derives the same bound region from the persisted events alone", async () => {
    const first = fold(REQUIRED);

    const mounted = await renderWithEntries(first, true);

    const region = screen.getByTestId("approval-pairing-int-1");
    const firstStepID = entryIDOf(first, "approval");

    expect(
      screen
        .getByTestId(`tool-glyph-${firstStepID}`)
        .getAttribute("data-glyph-state")
    ).toBe("paused");
    expect(region.querySelector('[data-testid="entry-approval"]')).toBeTruthy();

    // The transcript goes away — the reload.
    await mounted.unmount();

    // The replay: the same persisted events re-fold from scratch — fresh
    // entry ids minted, nothing carried over in memory.
    const replayed = fold(REQUIRED);

    expect(entryIDOf(replayed, "approval")).not.toBe(firstStepID);

    await renderWithEntries(replayed, true);

    // The region re-renders under the SAME interrupt-id key — the pairing
    // keys on the approval's persisted identity, not the re-minted entry
    // ids — and binds the replayed step and gate as one region again.
    const rebound = screen.getByTestId("approval-pairing-int-1");
    const replayedStepID = entryIDOf(replayed, "approval");

    expect(
      screen
        .getByTestId(`tool-glyph-${replayedStepID}`)
        .getAttribute("data-glyph-state")
    ).toBe("paused");
    expect(
      rebound.contains(screen.getByTestId(`tool-glyph-${replayedStepID}`))
    ).toBe(true);
    expect(
      rebound.querySelector('[data-testid="approval-pairing-card-int-1"]')
    ).toBeTruthy();
    expect(
      rebound.querySelector('[data-testid="entry-approval"]')
    ).toBeTruthy();
    expect(asApproval(replayed[0]).interruptID).toBe("int-1");
  });
});

describe("resolution unbinds (spec: Resolution unbinds the region)", () => {
  it("a resolved approval retires to its receipt alone with no stray region, and the resumed call's glyph advances", async () => {
    const entries = fold(REQUIRED, RESOLVED, RESUMED_CALL);

    expect(asApproval(entries[0]).outcome).toBe("approved");

    await renderWithEntries(entries, false);

    // No bound region remains: no pairing wrapper, no guide line.
    expect(screen.queryByTestId("approval-pairing-int-1")).toBeNull();
    expect(screen.queryByTestId("approval-pairing-card-int-1")).toBeNull();

    // The card retires per its own rules: the receipt wording, no actions.
    const gate = screen.getByTestId("entry-approval");

    expect(gate.textContent).toContain("Approved");
    expect(
      document.querySelector('[data-slot="approval-card-allow-once"]')
    ).toBeNull();
    expect(mockedResolve).not.toHaveBeenCalled();

    // The resumed call's own card carries the advanced glyph (task 3.2's
    // derivation — the terminal record the resumed run persisted).
    const callID = entryIDOf(entries, "tool");

    expect(
      screen
        .getByTestId(`tool-glyph-${callID}`)
        .getAttribute("data-glyph-state")
    ).toBe("done");
  });
});
