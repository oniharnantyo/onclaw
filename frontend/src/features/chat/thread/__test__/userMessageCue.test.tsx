/**
 * The user message's authoring cue (refine-main-chat-surface task 3.1,
 * design D3): the prompt rides the transcript's shared column measure — the
 * same left edge and width discipline as the assistant's flat surface, no
 * bordered or filled bubble of its own — and opens with the compact author
 * cue ("You · time") that makes authorship unambiguous when scanning a
 * mixed thread.
 */
import { screen } from "@testing-library/dom";
import { beforeEach, describe, expect, it } from "vite-plus/test";

import { Kind } from "../../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";
import { useChatStore } from "../../store";
import { ev, fold, renderThread } from "./harness";

beforeEach(() => {
  useChatStore.setState({ busy: false, activeSessionID: "s1", entries: [] });
});

/** The cue's time face: the same formatter grammar the component formats
 * the message time with, so the expected string tracks the runner's locale
 * and zone instead of pinning one. */
const CUE_TIME_FORMAT = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
});

describe("the user message's shared measure (refine-main-chat-surface task 3.1)", () => {
  it("aligns to the shared column edge without a bubble container", async () => {
    const h = await renderThread(
      fold(
        ev(Kind.KindUserMessage, { text: "hello there", turn_id: "t1" }),
        ev(Kind.KindAssistantMessage, { text: "hi", turn_id: "t1" })
      )
    );

    const prompt = screen.getByTestId("entry-user");

    // The shared measure's classes on the row root: the assistant root's
    // text measure, plus the min-w-0 that keeps an unbreakable run inside it.
    expect(prompt.className).toContain("text-sm");
    expect(prompt.className).toContain("leading-relaxed");
    expect(prompt.className).toContain("text-fg");
    expect(prompt.className).toContain("min-w-0");

    // No bubble of its own: no width cap off the shared edge, no right
    // alignment, no filled, rounded, or bordered container.
    expect(prompt.className).not.toContain("max-w-");
    expect(prompt.className).not.toContain("justify-end");
    expect(prompt.className).not.toContain("bg-");
    expect(prompt.className).not.toContain("rounded");
    expect(prompt.className).not.toContain("border");

    const text = screen.getByTestId("user-text");

    expect(text.className).not.toContain("bg-");
    expect(text.className).not.toContain("rounded");
    expect(text.className).not.toContain("border");
    expect(text.textContent).toContain("hello there");

    await h.unmount();
  });

  it("opens with the author cue naming You and the message time", async () => {
    const at = "2026-01-01T12:00:00Z";

    const h = await renderThread(
      fold(
        ev(Kind.KindUserMessage, {
          occurred_at: at,
          text: "the prompt itself",
        })
      )
    );

    const cue = screen.getByTestId("chat-user-message-cue");

    expect(cue.textContent).toContain("You");
    expect(cue.textContent).toContain("·");
    // The message's own timestamp — the entry's persisted `at`, formatted
    // the way the revealed message times are (the expected string is minted
    // with the same formatter, so any runner zone agrees).
    expect(cue.textContent).toContain(CUE_TIME_FORMAT.format(new Date(at)));

    await h.unmount();
  });

  it("a mixed slice renders assistant and user rows on the same measure", async () => {
    const h = await renderThread(
      fold(
        ev(Kind.KindUserMessage, { text: "first ask", turn_id: "t1" }),
        ev(Kind.KindAssistantMessage, { text: "first answer", turn_id: "t1" }),
        ev(Kind.KindUserMessage, { text: "second ask", turn_id: "t2" }),
        ev(Kind.KindAssistantMessage, { text: "second answer", turn_id: "t2" })
      )
    );

    // Scanning sanity: every row root — author either way — carries the
    // shared text measure and none carries a bubble container.
    for (const id of ["entry-user", "entry-assistant"]) {
      for (const row of screen.getAllByTestId(id)) {
        expect(row.className).toContain("text-sm");
        expect(row.className).toContain("text-fg");
        expect(row.className).not.toContain("max-w-");
        expect(row.className).not.toContain("justify-end");
        expect(row.className).not.toContain("bg-");
      }
    }

    // Every user row opens with the cue: authorship survives the scan.
    const cues = screen.getAllByTestId("chat-user-message-cue");

    expect(cues).toHaveLength(2);

    for (const cue of cues) {
      expect(cue.textContent).toContain("You");
    }

    await h.unmount();
  });
});
