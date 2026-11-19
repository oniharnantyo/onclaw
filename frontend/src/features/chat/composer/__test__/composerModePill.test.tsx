/**
 * Composer mode pill suite (refine-main-chat-surface tasks 2.1/2.2, spec
 * chat-view "Composer controls"): ONE pill reads `family · effort` from the
 * store's effective resolution — the override when set, else the agent's
 * configured default — and carries the default marker only while BOTH
 * overrides are unset. Its popover opens with a MODEL section (the session
 * provider's models), an EFFORT section offering only the selected model's
 * supported levels (hidden when the model supports none), and a reset row
 * clearing both overrides through the same store actions (and the same
 * setSessionOverrides shapes) the old per-picker default rows used. The
 * composer hosts NO agent picker — switching agents happens on the roster.
 * Squeeze ellipsizes the model segment first (pinned by the class contract;
 * jsdom cannot measure layout). The pill drops entirely on the group
 * surface, where no single session exists to override.
 */
import { act } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/dom";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

// The client mock factory is imported FIRST on purpose: the hoisted
// `vi.mock` below runs the moment the chat store pulls the client module in,
// so the factory's module must already be evaluated by then.
import { makeClient, type MockedClient } from "./clientMock";
import type { Session } from "../../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import { useChatStore } from "../../store";
import { useNavStore } from "../../../../stores/nav";
import { renderComposer, seedStore, capabilities } from "./harness";

vi.mock("../../../../lib/client", () => ({ client: makeClient() }));

import { client } from "../../../../lib/client";

// SAFETY: the client module is mocked with makeClient(), so its runtime shape
// is exactly that mock object.
const mockedClient = client as MockedClient;

/** Opens the pill's popover by clicking the pill trigger. */
async function openPill(): Promise<void> {
  await act(async () => {
    fireEvent.click(screen.getByTestId("composer-mode-pill"));
  });
}

/** Clicks a popover row and lets the async store action settle. */
async function pickRow(testId: string): Promise<void> {
  await act(async () => {
    fireEvent.mouseDown(screen.getByTestId(testId));
    await Promise.resolve();
  });
}

/** The pill's squeeze wrapper (the popover anchor around the trigger). */
function pillWrapper(): HTMLElement {
  const pill = screen.getByTestId("composer-mode-pill");

  // SAFETY: the pill trigger renders inside its anchor container.
  return pill.parentElement as HTMLElement;
}

beforeEach(() => {
  vi.clearAllMocks();
  window.localStorage.clear();
  useNavStore.setState({ menu: "chat", chatTarget: null });
  seedStore();
});

describe("the composer mode pill (task 2.1)", () => {
  it("shows the effective family and effort, marked default while both are inherited", async () => {
    await renderComposer();

    expect(screen.getByTestId("composer-pill-model").textContent).toBe("m-pro");
    expect(screen.getByTestId("composer-pill-effort").textContent).toBe("high");
    expect(screen.queryByTestId("composer-pill-default")).toBeTruthy();
  });

  it("the default marker hides once either override is set", async () => {
    // A model override alone kills the marker — the effort still reads the
    // agent's configured value, but the pill is no longer pure inheritance.
    useChatStore.setState({ modelOverride: "m-base" });
    const first = await renderComposer();

    expect(screen.getByTestId("composer-pill-model").textContent).toBe(
      "m-base"
    );
    expect(screen.getByTestId("composer-pill-effort").textContent).toBe("high");
    expect(screen.queryByTestId("composer-pill-default")).toBeNull();
    await first.unmount();

    // An effort override alone kills it too.
    useChatStore.setState({ modelOverride: "", effortOverride: "low" });
    await renderComposer();

    expect(screen.getByTestId("composer-pill-model").textContent).toBe("m-pro");
    expect(screen.getByTestId("composer-pill-effort").textContent).toBe("low");
    expect(screen.queryByTestId("composer-pill-default")).toBeNull();
  });

  it("the pill shows the family segment and keeps the full values in its tooltip", async () => {
    useChatStore.setState({
      models: [
        ...capabilities,
        {
          ID: "anthropic/claude-sonnet-4-5",
          ContextWindow: 200000,
          Efforts: [],
          ImageInput: true,
          PDFInput: false,
          VideoInput: false,
          PDFParts: true,
          VideoParts: false,
        },
      ],
      modelOverride: "anthropic/claude-sonnet-4-5",
    });
    await renderComposer();

    // The family name is the final `/`-delimited segment; the full model id
    // (and the effective effort) live in the tooltip.
    expect(screen.getByTestId("composer-pill-model").textContent).toBe(
      "claude-sonnet-4-5"
    );

    const pill = screen.getByTestId("composer-mode-pill");

    expect(pill.getAttribute("title")).toContain("anthropic/claude-sonnet-4-5");
    expect(pill.getAttribute("title")).toContain("· high");

    // The popover keeps the full ids.
    await openPill();

    expect(
      screen.getByTestId("composer-pill-model-section").textContent
    ).toContain("anthropic/claude-sonnet-4-5");
  });

  it("opens one popover with MODEL and EFFORT sections", async () => {
    await renderComposer();
    await openPill();

    const popover = screen.getByTestId("composer-pill-popover");
    const modelSection = screen.getByTestId("composer-pill-model-section");

    expect(popover.contains(modelSection)).toBe(true);
    expect(modelSection.textContent).toContain("m-pro");
    expect(modelSection.textContent).toContain("m-base");

    // Only the selected model's supported levels, at face value.
    const effortSection = screen.getByTestId("composer-pill-effort-section");

    expect(effortSection.textContent).toContain("low");
    expect(effortSection.textContent).toContain("medium");
    expect(effortSection.textContent).toContain("high");
  });

  it("hides the EFFORT section when the model supports none", async () => {
    useChatStore.setState({ modelOverride: "m-base" });
    await renderComposer();
    await openPill();

    expect(screen.getByTestId("composer-pill-model-section")).toBeTruthy();
    expect(screen.queryByTestId("composer-pill-effort-section")).toBeNull();
  });

  it("persists a model pick through the same store call shape and drops the marker", async () => {
    await renderComposer();
    await openPill();

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: /m-base/ }));
    });

    await waitFor(() =>
      expect(mockedClient.chat.setSessionOverrides).toHaveBeenCalledWith(
        "s1",
        "m-base",
        ""
      )
    );
    expect(useChatStore.getState().modelOverride).toBe("m-base");
    // The pick landed on the session row too (design D1).
    expect(
      useChatStore
        .getState()
        .sessions.find((s: Session): boolean => s.ID === "s1")?.Model
    ).toBe("m-base");

    // The marker is gone (an override exists) and the label follows the pick.
    await waitFor(() =>
      expect(screen.getByTestId("composer-pill-model").textContent).toBe(
        "m-base"
      )
    );
    expect(screen.queryByTestId("composer-pill-default")).toBeNull();
  });

  it("persists an effort pick alongside the current model override", async () => {
    await renderComposer();
    await openPill();

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "low" }));
    });

    await waitFor(() =>
      expect(mockedClient.chat.setSessionOverrides).toHaveBeenCalledWith(
        "s1",
        "",
        "low"
      )
    );
    expect(useChatStore.getState().effortOverride).toBe("low");
    expect(
      useChatStore
        .getState()
        .sessions.find((s: Session): boolean => s.ID === "s1")?.Effort
    ).toBe("low");
    await waitFor(() =>
      expect(screen.getByTestId("composer-pill-effort").textContent).toBe("low")
    );
    expect(screen.queryByTestId("composer-pill-default")).toBeNull();
  });

  it("the reset row clears both overrides through the same store actions and the marker returns", async () => {
    useChatStore.setState({ modelOverride: "m-pro", effortOverride: "low" });
    await renderComposer();

    expect(screen.queryByTestId("composer-pill-default")).toBeNull();

    await openPill();
    await pickRow("composer-pill-reset");

    // The reset runs both store actions in order; the final persistence call
    // is the same cleared pair the old per-picker default rows produced.
    await waitFor(() =>
      expect(mockedClient.chat.setSessionOverrides).toHaveBeenLastCalledWith(
        "s1",
        "",
        ""
      )
    );
    expect(useChatStore.getState().modelOverride).toBe("");
    expect(useChatStore.getState().effortOverride).toBe("");
    expect(
      useChatStore
        .getState()
        .sessions.find((s: Session): boolean => s.ID === "s1")?.Model
    ).toBe("");
    expect(
      useChatStore
        .getState()
        .sessions.find((s: Session): boolean => s.ID === "s1")?.Effort
    ).toBe("");

    // The label reverts to the agent's configured defaults, marked inherited.
    await waitFor(() =>
      expect(screen.queryByTestId("composer-pill-default")).toBeTruthy()
    );
    expect(screen.getByTestId("composer-pill-model").textContent).toBe("m-pro");
    expect(screen.getByTestId("composer-pill-effort").textContent).toBe("high");
  });

  it("presents no agent picker — switching agents happens on the roster (task 2.2)", async () => {
    await renderComposer();

    expect(screen.queryByTestId("composer-agent-picker")).toBeNull();
    expect(screen.queryByLabelText("Switch agent")).toBeNull();
    expect(screen.queryByText("Agents")).toBeNull();

    // The pill itself is the composer's only session control.
    expect(screen.getByTestId("composer-mode-pill")).toBeTruthy();
    expect(useNavStore.getState().chatTarget).toBeNull();
  });

  it("squeeze ellipsizes the model segment first (class contract; jsdom cannot measure layout)", async () => {
    await renderComposer();

    // The squeeze chain must reach the model span: min-w-0 lets it shrink
    // below its content and truncate (= overflow-hidden + text-ellipsis +
    // whitespace-nowrap) ellipsizes it — the pill's designed first yield.
    const modelSpan = screen.getByTestId("composer-pill-model");

    expect(modelSpan.classList.contains("min-w-0")).toBe(true);
    expect(modelSpan.classList.contains("truncate")).toBe(true);

    // The effort segment and the marker never truncate: shrink-0 pins their
    // width so the model segment always ellipsizes first.
    const effortSpan = screen.getByTestId("composer-pill-effort");

    expect(effortSpan.classList.contains("shrink-0")).toBe(true);
    expect(effortSpan.classList.contains("truncate")).toBe(false);
    expect(
      screen.getByTestId("composer-pill-default").classList.contains("shrink-0")
    ).toBe(true);

    // The chain runs toolbar → wrapper → button → label row: min-w-0 on each
    // keeps it unbroken so the label never overflows the pill.
    expect(pillWrapper().classList.contains("min-w-0")).toBe(true);

    const pill = screen.getByTestId("composer-mode-pill");
    // SAFETY: the pill's first element child is the rendered label row (an
    // HTMLElement by the component's markup).
    const labelRow = pill.firstElementChild as HTMLElement;

    expect(pill.classList.contains("min-w-0")).toBe(true);
    expect(labelRow.classList.contains("min-w-0")).toBe(true);
    expect(modelSpan.parentElement).toBe(labelRow);
  });

  it("drops the pill while a group conversation is open (add-agent-groups D9)", async () => {
    seedStore({
      activeGroupID: "g1",
      activeAgentID: null,
      activeSessionID: null,
    });
    await renderComposer();

    // A group send targets the group; model/effort are session-surface
    // controls with nothing to resolve against — the pill drops.
    expect(screen.queryByTestId("composer-mode-pill")).toBeNull();
    expect(screen.queryByTestId("composer-pill-popover")).toBeNull();

    // The composer itself still renders for the group send.
    expect(screen.getByTestId("chat-composer")).toBeTruthy();
  });
});
