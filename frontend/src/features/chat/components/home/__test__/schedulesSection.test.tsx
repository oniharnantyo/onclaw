/**
 * SchedulesSection tests (refine-right-bar-agent-home tasks 2.3, design
 * D3): the section lists ONLY the agent's schedules (the client-side
 * agentId filter — other agents' rows never render), each row carrying the
 * stored human recurrence description and the compact next fire when set,
 * the toggle rides the SAME setEnabled wrapper and re-renders from the
 * FRESH read (never optimistic — the flip lands only when the refreshed
 * list says so), a refusal announces as a danger toast (the roster
 * new-chat precedent) while the row keeps its prior state, the toggling
 * row's toggle is inert while its call is in flight (the skills actions'
 * grammar), and the loading, error, and empty states render as their own
 * quiet lines.
 */
import { act } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/dom";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

import type { ScheduleView } from "../../../../../lib/client";
import type { Client } from "../../../../../lib/client";
import { dismissToast, getToasts, type Toast } from "../../../../../lib/toasts";

import { SchedulesSection } from "../SchedulesSection";
import { renderUI } from "../../../__test__/test-utils";

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the Client surface with vi.fn mock members. */
type MockedClient = Client & {
  schedules: {
    list: MockFn;
    setEnabled: MockFn;
  };
};

vi.mock("../../../../../lib/client", () => ({
  client: {
    schedules: {
      list: vi.fn(async (): Promise<ScheduleView[]> => []),
      setEnabled: vi.fn(
        async (id: string, enabled: boolean): Promise<ScheduleView> =>
          schedule(id, { enabled })
      ),
    },
  },
}));

import { client } from "../../../../../lib/client";

// SAFETY: the client module is mocked with vi.fn members above.
const mockedClient = client as MockedClient;

/** One schedule row (the read shape's full surface; the schedule belongs
 * to agent a1 unless overridden). */
function schedule(
  id: string,
  overrides: Partial<ScheduleView> = {}
): ScheduleView {
  return {
    id,
    name: `Schedule ${id}`,
    agentId: "a1",
    prompt: "Do the thing",
    cron: "0 9 * * *",
    description: "At 9:00 AM, every day",
    enabled: true,
    nextFireAt: null,
    lastRunAt: null,
    lastRunStatus: "",
    lastRunError: "",
    lastRunSessionId: "",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
    ...overrides,
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  // Leftover toasts would leak into the announcement assertions (the
  // 3.2s auto-dismiss rides real timers).
  getToasts().forEach((t: Toast): void => dismissToast(t.id));
});

describe("SchedulesSection listing", () => {
  it("lists only the agent's schedules, with name and recurrence description (client-side filter)", async () => {
    mockedClient.schedules.list.mockResolvedValue([
      schedule("s1", { name: "Morning brief" }),
      schedule("s2", { name: "Another agent's row", agentId: "a2" }),
    ]);

    await renderUI(<SchedulesSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-schedule-s1")).toBeTruthy()
    );
    expect(screen.getByTestId("home-schedule-s1").textContent).toContain(
      "Morning brief"
    );
    expect(screen.getByTestId("home-schedule-s1").textContent).toContain(
      "At 9:00 AM, every day"
    );
    // Another agent's schedule is filtered out client-side — the row never
    // renders and no second fetch is invented.
    expect(screen.queryByTestId("home-schedule-s2")).toBeNull();
    expect(mockedClient.schedules.list).toHaveBeenCalledTimes(1);
  });

  it("renders the compact next fire when the schedule is enabled and a slot is set", async () => {
    // Two hours plus a minute out: the floor keeps the label "in 2h" for
    // the whole run of the suite (the scheduler view's own offset).
    mockedClient.schedules.list.mockResolvedValue([
      schedule("s1", {
        nextFireAt: new Date(Date.now() + 2 * 3600_000 + 60_000).toISOString(),
      }),
    ]);

    await renderUI(<SchedulesSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-schedule-next-s1")).toBeTruthy()
    );
    expect(screen.getByTestId("home-schedule-next-s1").textContent).toBe(
      "Next: in 2h"
    );
  });

  it("renders no next fire for a disabled schedule or a missing slot", async () => {
    mockedClient.schedules.list.mockResolvedValue([
      schedule("s1", { enabled: false, nextFireAt: new Date().toISOString() }),
      schedule("s2", { enabled: true, nextFireAt: null }),
    ]);

    await renderUI(<SchedulesSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-schedule-s1")).toBeTruthy()
    );
    expect(screen.queryByTestId("home-schedule-next-s1")).toBeNull();
    expect(screen.queryByTestId("home-schedule-next-s2")).toBeNull();
  });

  it("renders the loading state while the list is in flight", async () => {
    // A list that never resolves pins the section in its loading state.
    mockedClient.schedules.list.mockImplementation(
      (): Promise<ScheduleView[]> => new Promise(() => {})
    );

    await renderUI(<SchedulesSection agentID="a1" />);

    expect(screen.getByTestId("home-schedules-loading").textContent).toBe(
      "Loading…"
    );
  });

  it("renders the error state when the listing rejects", async () => {
    mockedClient.schedules.list.mockRejectedValue(
      new Error("the scheduler is unreachable")
    );

    await renderUI(<SchedulesSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-schedules-error").textContent).toBe(
        "the scheduler is unreachable"
      )
    );
  });

  it("renders the empty line when the agent has no schedules of its own", async () => {
    // Another agent's row does not make this agent's section non-empty:
    // the filter empties the list and the quiet line stands (design D1).
    mockedClient.schedules.list.mockResolvedValue([
      schedule("s2", { agentId: "a2" }),
    ]);

    const { container } = await renderUI(<SchedulesSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-schedules-empty")).toBeTruthy()
    );
    expect(screen.getByTestId("home-schedules-empty").textContent).toContain(
      "No schedules"
    );
    expect(container.querySelector("ul")).toBeNull();
  });
});

describe("SchedulesSection toggle", () => {
  it("calls setEnabled(id, next) and re-renders from the fresh read — the flip lands only when the refreshed list says so", async () => {
    // First read: the schedule enabled; the fresh read after the toggle:
    // disabled. The row's state comes from the SECOND read, never an
    // optimistic flip (design D3).
    mockedClient.schedules.list
      .mockResolvedValueOnce([schedule("s1")])
      .mockResolvedValue([schedule("s1", { enabled: false })]);

    await renderUI(<SchedulesSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-schedule-toggle-s1")).toBeTruthy()
    );
    expect(
      screen.getByTestId("home-schedule-toggle-s1").getAttribute("aria-checked")
    ).toBe("true");

    await act(async () => {
      fireEvent.click(screen.getByTestId("home-schedule-toggle-s1"));
    });

    expect(mockedClient.schedules.setEnabled).toHaveBeenCalledTimes(1);
    expect(mockedClient.schedules.setEnabled).toHaveBeenCalledWith("s1", false);
    // The refreshed list carries the flip; the refetch is observable.
    await waitFor(() =>
      expect(
        screen
          .getByTestId("home-schedule-toggle-s1")
          .getAttribute("aria-checked")
      ).toBe("false")
    );
    expect(mockedClient.schedules.list).toHaveBeenCalledTimes(2);
    // No announcement on success — the fresh read is the feedback.
    expect(getToasts()).toEqual([]);
  });

  it("announces a refusal as a danger toast and keeps the row's prior state, re-rendering from the fresh read", async () => {
    mockedClient.schedules.list.mockResolvedValue([schedule("s1")]);
    mockedClient.schedules.setEnabled.mockRejectedValue(
      new Error("the scheduler refused")
    );

    await renderUI(<SchedulesSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-schedule-toggle-s1")).toBeTruthy()
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("home-schedule-toggle-s1"));
    });

    // The refusal announces (the roster new-chat precedent)…
    await waitFor(() =>
      expect(
        getToasts().some(
          (t: Toast): boolean =>
            t.kind === "danger" && t.text === "the scheduler refused"
        )
      ).toBe(true)
    );
    // …the fresh read still runs…
    await waitFor(() =>
      expect(mockedClient.schedules.list).toHaveBeenCalledTimes(2)
    );
    // …and the row carries its prior (still-enabled) state — never an
    // optimistic flip.
    expect(
      screen.getByTestId("home-schedule-toggle-s1").getAttribute("aria-checked")
    ).toBe("true");
  });

  it("leaves the toggling row's toggle inert while its setEnabled call is in flight", async () => {
    mockedClient.schedules.list.mockResolvedValue([schedule("s1")]);

    let resolveToggle!: (view: ScheduleView) => void;

    mockedClient.schedules.setEnabled.mockImplementation(
      (): Promise<ScheduleView> =>
        new Promise((resolve: (view: ScheduleView) => void) => {
          resolveToggle = resolve;
        })
    );

    await renderUI(<SchedulesSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("home-schedule-toggle-s1")).toBeTruthy()
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("home-schedule-toggle-s1"));
    });

    // In flight: the row's toggle is inert.
    expect(
      screen.getByTestId("home-schedule-toggle-s1").hasAttribute("disabled")
    ).toBe(true);

    await act(async () => {
      resolveToggle(schedule("s1"));
    });

    // Settled: the toggle comes back (the fresh read's flip rides the
    // unchanged fixture).
    await waitFor(() =>
      expect(
        screen.getByTestId("home-schedule-toggle-s1").hasAttribute("disabled")
      ).toBe(false)
    );
    expect(mockedClient.schedules.list).toHaveBeenCalledTimes(2);
  });
});
