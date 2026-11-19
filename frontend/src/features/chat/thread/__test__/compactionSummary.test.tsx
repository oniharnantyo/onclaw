/**
 * Compaction marker summary tests (add-manual-compaction task 3.1; spec
 * chat-view "Compaction marker summary affordance", design D2): the divider's
 * toggle reveals the checkpoint's summary in place — read from the marker
 * event's own payload, no checkpoint fetch — toggling hides it again, a
 * payload without summary text renders exactly the bare divider with no
 * control, and the tokens guard still renders null even when a summary is
 * present. The reveal is client-local view state: the transcript entries and
 * the session state are untouched by it, and nothing is persisted.
 *
 * Mounted through the shared harness, so the marker renders through the real
 * mapping → data-compaction part → CompactionLine path (the same mount the
 * divider test in chatThread.test.tsx uses).
 */
import { act } from "react";
import { fireEvent, screen } from "@testing-library/dom";
import { beforeEach, describe, expect, it } from "vite-plus/test";

import {
  Kind,
  type Event as SessionEvent,
} from "../../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";
import { useChatStore } from "../../store";
import { ev, fold, renderThread, type ThreadHarness } from "./harness";

const SUMMARY = "The session wired the gateway config and verified the ports.";

/** A compaction marker between two turns, the divider's home turf. */
function compactionTurns(
  compaction: SessionEvent["compaction"]
): ReturnType<typeof fold> {
  return fold(
    ev(Kind.KindUserMessage, { text: "before", turn_id: "t1" }),
    ev(Kind.KindCompaction, { compaction }),
    ev(Kind.KindUserMessage, { text: "after", turn_id: "t2" })
  );
}

beforeEach(() => {
  useChatStore.setState({ activeSessionID: "s1", busy: false, entries: [] });
});

describe("the compaction marker's summary reveal (add-manual-compaction)", () => {
  it("reveals the checkpoint summary in place below the divider", async () => {
    const h: ThreadHarness = await renderThread(
      compactionTurns({
        checkpoint_id: "cp1",
        summary: SUMMARY,
        tokens_before: 154000,
        tokens_after: 9200,
      })
    );

    const divider = screen.getByTestId("entry-compaction");

    expect(divider.textContent).toContain("Context compacted");
    expect(divider.textContent).toContain("154k → 9.2k tokens");

    // Collapsed by default: the summary is on no page until the reader
    // opens the disclosure.
    expect(screen.queryByTestId("compaction-summary-text")).toBeNull();
    expect(divider.textContent).not.toContain(SUMMARY);

    const toggle = screen.getByTestId("compaction-summary-toggle");

    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    expect(toggle.textContent).toBe("View summary");

    await act(async () => {
      fireEvent.click(toggle);
    });

    expect(screen.getByTestId("compaction-summary-text").textContent).toBe(
      SUMMARY
    );
    expect(
      screen
        .getByTestId("compaction-summary-toggle")
        .getAttribute("aria-expanded")
    ).toBe("true");
    expect(screen.getByTestId("compaction-summary-toggle").textContent).toBe(
      "Hide summary"
    );

    // The reveal is client-local view state (design D2): the transcript
    // entries are untouched — the same array the fold produced — so the
    // thread and the session state never move.
    const entries = useChatStore.getState().entries;

    await act(async () => {
      fireEvent.click(screen.getByTestId("compaction-summary-toggle"));
    });

    expect(useChatStore.getState().entries).toBe(entries);

    await h.unmount();
  });

  it("hides the summary again on the second activation", async () => {
    const h: ThreadHarness = await renderThread(
      compactionTurns({
        checkpoint_id: "cp1",
        summary: SUMMARY,
        tokens_before: 154000,
        tokens_after: 9200,
      })
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("compaction-summary-toggle"));
    });

    expect(screen.getByTestId("compaction-summary-text")).not.toBeNull();

    await act(async () => {
      fireEvent.click(screen.getByTestId("compaction-summary-toggle"));
    });

    expect(screen.queryByTestId("compaction-summary-text")).toBeNull();
    expect(
      screen
        .getByTestId("compaction-summary-toggle")
        .getAttribute("aria-expanded")
    ).toBe("false");
    expect(screen.getByTestId("compaction-summary-toggle").textContent).toBe(
      "View summary"
    );

    await h.unmount();
  });

  it("a payload without summary renders the bare divider, no control", async () => {
    // The degraded/older wire shape: tokens only, no summary field.
    const h: ThreadHarness = await renderThread(
      compactionTurns({
        checkpoint_id: "cp1",
        tokens_before: 154000,
        tokens_after: 9200,
      })
    );

    // Exactly today's anatomy: the token divider, no toggle, no text.
    const divider = screen.getByTestId("entry-compaction");

    expect(divider.textContent).toContain("Context compacted");
    expect(divider.textContent).toContain("154k → 9.2k tokens");
    expect(screen.queryByTestId("compaction-summary-toggle")).toBeNull();
    expect(screen.queryByTestId("compaction-summary-text")).toBeNull();

    await h.unmount();
  });

  it("a payload without tokens renders nothing even with a summary", async () => {
    // The tokens guard wins: the early return stands before the reveal —
    // a summary alone never mints a marker.
    // SAFETY: the degraded wire shape the tokens guard exists for — the
    // generated binding types the counters required, an older stored event
    // can omit them.
    const h: ThreadHarness = await renderThread(
      compactionTurns({
        checkpoint_id: "cp1",
        summary: SUMMARY,
      } as SessionEvent["compaction"])
    );

    expect(screen.queryByTestId("entry-compaction")).toBeNull();
    expect(screen.queryByTestId("compaction-summary-toggle")).toBeNull();
    expect(screen.queryByTestId("compaction-summary-text")).toBeNull();

    await h.unmount();
  });
});
