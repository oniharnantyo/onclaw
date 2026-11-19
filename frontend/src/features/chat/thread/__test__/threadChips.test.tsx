/**
 * Empty-state task chips (refine-main-chat-surface task 3.4, spec chat-view
 * "Preset task chips on the empty state"): the derivation's pins (the
 * description's lines as verbatim starter drafts, the tier-ordered skill
 * proxy as `$name ` tokens — the grammar the send backend preprocesses into
 * skill invocations), the activation that fills the runtime draft and lands
 * focus in the composer without sending, the no-material degradation, and
 * the reduced-motion flatten of the stagger.
 *
 * The mount carries its own draft probe (a subscribed `useAuiState` read)
 * rather than the shared harness's capture: the runtime rebuilds scopes on
 * store changes, and an unsubscribed one-shot capture reads a stale
 * composer — the draft's live state is the same one ChatComposer renders.
 */
import { act } from "react";
import type { ReactElement } from "react";
import { fireEvent, screen } from "@testing-library/dom";
import { afterEach, describe, expect, it, vi } from "vite-plus/test";

import { useAuiState, type AssistantState } from "@assistant-ui/react";

import { mockedSurface } from "../../__test__/mockedSurface";
// The client import stays BELOW the mockedSurface import: its hoisted mock
// factory needs mockedSurface already evaluated (the attachments suite's
// ordering note).
import { client, type Client } from "../../../../lib/client";
import { renderUI } from "../../__test__/test-utils";
import { ChatRuntimeProvider } from "../../runtime/ChatRuntimeProvider";
import { useChatStore } from "../../store";
import type { Event as SessionEvent } from "../../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";
import type { Agent } from "../../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type { PickerSkill } from "../../types";
import { deriveThreadChips, type ThreadChip } from "../threadChips";
import { ChatThread } from "../ChatThread";
// The environment stubs (ResizeObserver, the scroll prototype, the inert
// client registration) install at the harness's module scope; this suite
// mounts its own tree below, so it imports the harness for those effects.
import "./harness";

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: only the members the harness's runtime drives. */
type MockedClient = Client & {
  chat: {
    send: MockFn;
    cancel: MockFn;
    regenerate: MockFn;
    transcriptPage: MockFn;
    resolveApproval: MockFn;
    subscribe: MockFn;
  };
};

function makeClient(): MockedClient {
  const c = {
    chat: {
      send: vi.fn(async (): Promise<string> => "turn-mock"),
      cancel: vi.fn(async (): Promise<void> => undefined),
      regenerate: vi.fn(async (): Promise<string> => "turn-mock"),
      transcriptPage: vi.fn(async (): Promise<SessionEvent[]> => []),
      resolveApproval: vi.fn(async (): Promise<void> => undefined),
      subscribe: vi.fn(async (): Promise<() => void> => (): void => undefined),
    },
    // The takeover availability store registers its gateway-presence
    // subscription at import time (add-client-takeover task 4.1) whenever
    // this suite pulls in the tool registry's takeover card.
    events: {
      onClientPresence: vi.fn((): (() => void) => () => undefined),
    },
  };

  // SAFETY: the literal covers exactly the surface this suite drives; the
  // Client-typed intersection defeats the structural check, so the
  // conversion funnels through the shared mockedSurface bridge.
  return mockedSurface<MockedClient, object>(c);
}

vi.mock("../../../../lib/client", () => ({ client: makeClient() }));

// SAFETY: the client module is mocked with makeClient(), so its runtime shape
// is exactly this mock object.
const mockedClient = client as MockedClient;

/** The live draft text the runtime's composer holds (read off the probe's
 * rendered text — the same state ChatComposer renders). */
function composerText(): string | null {
  return screen.getByTestId("composer-text-probe").textContent;
}

/** The draft probe: a subscribed composer-text read mounted beside the
 * thread, inside the runtime provider, rendered into the probe span so the
 * live draft stays readable as it changes. */
function ComposerTextProbe(): ReactElement {
  const text = useAuiState((s: AssistantState) => s.composer.text);

  return <span data-testid="composer-text-probe">{text}</span>;
}

/** The thread mount: the chat view's wiring (provider around the thread)
 * with the draft probe alongside. */
async function renderChips(): Promise<{ unmount: () => Promise<void> }> {
  await act(async () => {
    useChatStore.setState({ entries: [] });
  });

  const { unmount } = await renderUI(
    <ChatRuntimeProvider>
      <ComposerTextProbe />
      <ChatThread />
    </ChatRuntimeProvider>
  );

  return { unmount };
}

/** The session agent fixture (the chatThread suite's shape), empty by
 * default so each scenario layers its own material on. */
const agent: Agent = {
  ID: "a1",
  Name: "Scout",
  ProviderID: "prov",
  Model: "gpt-test",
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

/** Two eligible skills: the agent's own workspace tier first, then a global
 * registry row — the store's merged picker list. */
const SKILLS: PickerSkill[] = [
  {
    Name: "web-fact-check",
    Description: "Checks claims online",
    Tier: "global",
  },
  {
    Name: "search-notes",
    Description: "Searches the workspace notes",
    Tier: "agent",
  },
];

/** The material the greeting scenarios select: two description lines plus
 * the two skills — four derivable prompts, capped at three chips. */
function selectMaterial(): void {
  useChatStore.setState({
    agents: [
      {
        ...agent,
        Description: "Finds signals in noisy data\nDrafts weekly reports",
      },
    ],
    activeAgentID: "a1",
    skills: SKILLS,
  });
}

/** A stand-in composer textarea: jsdom has no layout and this suite mounts
 * only the thread, so the focus seam's target is planted by hand — the same
 * `chat-composer` testid the real ComposerPrimitive.Input carries. */
function stubComposerTextarea(): HTMLTextAreaElement {
  const el = document.createElement("textarea");

  el.setAttribute("data-testid", "chat-composer");
  document.body.appendChild(el);

  return el;
}

// jsdom has no matchMedia; the reduced-motion stub follows the legacy
// suites' idiom (restored after each test that stubs it).
const savedMatchMedia = window.matchMedia;

/** The piece of MediaQueryList the reduced-motion hook reads. */
interface MediaMatches {
  matches: boolean;
  addEventListener: (type: string, listener: () => void) => void;
  removeEventListener: (type: string, listener: () => void) => void;
}

function stubMatchMedia(matches: boolean): void {
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: (query: string): MediaMatches => ({
      matches: matches && query === "(prefers-reduced-motion: reduce)",
      addEventListener: (): void => undefined,
      removeEventListener: (): void => undefined,
    }),
  });
}

afterEach(() => {
  document
    .querySelectorAll('[data-testid="chat-composer"]')
    .forEach((el: Element): void => el.remove());
  // SAFETY: the only element this suite can focus is the stub textarea (an
  // HTMLElement); there is none when nothing was focused.
  (document.activeElement as HTMLElement | null)?.blur?.();
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: savedMatchMedia,
  });
  useChatStore.setState({
    agents: [],
    activeAgentID: null,
    skills: [],
    entries: [],
  });
});

describe("deriveThreadChips (task 3.4)", () => {
  it("turns description lines into verbatim starter drafts", () => {
    expect(
      deriveThreadChips("Drafts launch emails\nAlso triages bugs", [])
    ).toEqual([
      {
        id: "desc-1",
        label: "Drafts launch emails",
        prompt: "Drafts launch emails",
      },
      { id: "desc-2", label: "Also triages bugs", prompt: "Also triages bugs" },
    ]);
  });

  it("skips blank lines and caps the description at two lines", () => {
    const chips = deriveThreadChips("  \nFirst line\n\nSecond line\nThird", []);

    expect(chips.map((chip: ThreadChip) => chip.label)).toEqual([
      "First line",
      "Second line",
    ]);
  });

  it("ranks the agent's own skills first and emits the $ token", () => {
    const chips = deriveThreadChips("", SKILLS);

    // The tier proxy: the agent tier (workspace skills) leads the global
    // rows, listed order within a tier.
    expect(chips.map((chip: ThreadChip) => chip.id)).toEqual([
      "skill-search-notes",
      "skill-web-fact-check",
    ]);
    expect(chips[0]!.prompt).toBe("$search-notes ");
  });

  it("drops skill names outside the backend's mention charset", () => {
    const chips = deriveThreadChips("", [
      { Name: "Bad Name", Description: "", Tier: "agent" },
      { Name: "$HOME", Description: "", Tier: "agent" },
      { Name: "good-name", Description: "", Tier: "agent" },
      { Name: "another-ok", Description: "", Tier: "global" },
    ]);

    expect(chips.map((chip: ThreadChip) => chip.id)).toEqual([
      "skill-good-name",
      "skill-another-ok",
    ]);
  });

  it("caps at three chips, description lines leading", () => {
    const chips = deriveThreadChips("One\nTwo", SKILLS);

    expect(chips.map((chip: ThreadChip) => chip.id)).toEqual([
      "desc-1",
      "desc-2",
      "skill-search-notes",
    ]);
  });

  it("yields no chips when the material is empty or too thin", () => {
    expect(deriveThreadChips("", [])).toEqual([]);
    expect(deriveThreadChips("   \n  ", [])).toEqual([]);
    // One description line and no skills is one derivable prompt — below
    // the contract's 2–3 range, so no chips rather than a lonely remnant.
    expect(deriveThreadChips("Only one line", [])).toEqual([]);
    expect(deriveThreadChips("", [SKILLS[1]!])).toEqual([]);
  });
});

describe("the empty-state chips (task 3.4)", () => {
  it("renders up to three chips beneath the identity block", async () => {
    selectMaterial();

    const h = await renderChips();

    const chips = screen.getAllByTestId(/^thread-empty-chip-\d$/);

    expect(chips).toHaveLength(3);
    expect(screen.getByTestId("thread-empty-chip-1").textContent).toBe(
      "Finds signals in noisy data"
    );
    expect(screen.getByTestId("thread-empty-chip-2").textContent).toBe(
      "Drafts weekly reports"
    );
    // The skill proxy's first row: the agent's own workspace skill.
    expect(screen.getByTestId("thread-empty-chip-3").textContent).toBe(
      "search-notes"
    );

    // The chips row rides beneath the identity line in DOM order.
    const identity = screen.getByTestId("thread-empty-state-identity");

    expect(
      identity.compareDocumentPosition(
        screen.getByTestId("thread-empty-chips")
      ) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();

    await h.unmount();
  });

  it("activating a chip fills the composer draft, lands focus, never sends", async () => {
    selectMaterial();

    const focusTarget = stubComposerTextarea();

    const h = await renderChips();

    await act(async () => {
      fireEvent.click(screen.getByTestId("thread-empty-chip-1"));
    });

    // The fill: the runtime draft (the same one ChatComposer renders) now
    // holds the chip's prompt.
    expect(composerText()).toBe("Finds signals in noisy data");

    // Focus lands in the composer's textarea.
    expect(document.activeElement).toBe(focusTarget);

    // And nothing was sent.
    expect(mockedClient.chat.send).not.toHaveBeenCalled();

    // A skill chip fills the composer's own skill-token grammar.
    await act(async () => {
      fireEvent.click(screen.getByTestId("thread-empty-chip-3"));
    });

    expect(composerText()).toBe("$search-notes ");
    expect(mockedClient.chat.send).not.toHaveBeenCalled();

    await h.unmount();
  });

  it("renders no chips when the agent has no usable material", async () => {
    // An empty description and no eligible skills: no placeholders.
    useChatStore.setState({ agents: [agent], activeAgentID: "a1", skills: [] });

    const h = await renderChips();

    expect(screen.getByTestId("thread-empty-state-identity")).toBeTruthy();
    expect(screen.queryByTestId("thread-empty-chips")).toBeNull();

    await h.unmount();
  });

  it("renders no chips on a group transcript (no identity block)", async () => {
    // Skills alone are keyed to an active agent; with none resolved the
    // greeting degrades to the bare line.
    useChatStore.setState({ agents: [], activeAgentID: null, skills: SKILLS });

    const h = await renderChips();

    expect(screen.queryByTestId("thread-empty-chips")).toBeNull();
    expect(screen.queryByTestId("thread-empty-state-identity")).toBeNull();

    await h.unmount();
  });

  it("the stagger flattens under reduced motion", async () => {
    stubMatchMedia(true);
    selectMaterial();

    const h = await renderChips();

    for (const chip of screen.getAllByTestId(/^thread-empty-chip-\d$/)) {
      // No stagger leg under the live reduced-motion read…
      expect(chip.className).not.toContain("animation-delay");
      // …and the CSS opt-out stays as the backstop either way.
      expect(chip.className).toContain("motion-reduce:animate-none");
    }

    await h.unmount();
  });

  it("the chips stagger after the greeting's legs", async () => {
    selectMaterial();

    const h = await renderChips();

    // jsdom reads as no-preference: each chip carries its continuing
    // 150ms-cadence leg.
    expect(screen.getByTestId("thread-empty-chip-1").className).toContain(
      "[animation-delay:450ms]"
    );
    expect(screen.getByTestId("thread-empty-chip-2").className).toContain(
      "[animation-delay:600ms]"
    );
    expect(screen.getByTestId("thread-empty-chip-3").className).toContain(
      "[animation-delay:750ms]"
    );

    await h.unmount();
  });
});
