/**
 * SchedulesSection (refine-right-bar-agent-home tasks 2.1–2.2, design D3 —
 * reads and toggles ONLY): the agent home's schedule listing — the agent's
 * schedules with name and recurrence, each row carrying the enabled toggle
 * through the client seam's schedules wrappers. Every schedule's mutation
 * beyond the toggle (create, edit, delete, run-now) stays in the Schedules
 * menu — no new seam is invented here.
 *
 * The list rides this section's own fetch (the scheduler binding's List
 * through client.schedules.list — transport D1 keeps UI off the generated
 * binding modules), filtered CLIENT-side on the schedule's agentId (design
 * D3 — single-user scale, the read shape is the whole store). The toggle
 * calls client.schedules.setEnabled(id, next), then refetches the list and
 * re-renders from the FRESH read — never optimistic (design D3): a refusal
 * announces as a danger toast (the roster new-chat precedent) and the row
 * re-renders from the fresh read; while a toggle is in flight that row's
 * toggle is inert (the skills actions' grammar).
 *
 * The row's recurrence text is the ScheduleView description — the
 * human-readable recurrence computed from the stored cron on every read,
 * so it can never disagree with the expression (one describer, add-
 * scheduler design D11). The next fire renders compactly when set (and the
 * schedule is enabled — ScheduleRow's gate): a module-local mirror of that
 * row's future-facing "in 2h" grammar, which is unexported — no new
 * formatting library.
 *
 * Error isolation (design D4): the fetch and the toggle are this section's
 * alone; a failure renders the section's error line and never blanks the
 * sibling sections the home stacks.
 */
import { useCallback, useEffect, useRef, useState } from "react";
import type { ReactElement } from "react";
import { Clock } from "lucide-react";

import { Toggle } from "../../../../components/ui/Toggle";
import { client } from "../../../../lib/client";
import type { ScheduleView } from "../../../../lib/client";
import { toast } from "../../../../lib/toasts";

const MINUTE_MS = 60_000;

const HOUR_MS = 60 * MINUTE_MS;

const DAY_MS = 24 * HOUR_MS;

/** Cutoff where "in Nd" stops being useful and a calendar date takes over. */
const WEEK_MS = 7 * DAY_MS;

const shortDate = new Intl.DateTimeFormat(undefined, {
  day: "numeric",
  month: "short",
});

/** The row's future-facing counter for the next fire ("in 2h", a short
 * date past a week) — ScheduleRow's unexported grammar mirrored locally
 * (no new formatting library). A missing or unparseable stamp reads as a
 * dash. */
function formatNextFire(iso: string, now: Date = new Date()): string {
  const at = new Date(iso).getTime();

  if (Number.isNaN(at)) return "—";

  const delta = at - now.getTime();

  if (delta <= 0) return "due now";

  if (delta < MINUTE_MS) return "in <1m";

  if (delta < HOUR_MS) return `in ${Math.floor(delta / MINUTE_MS)}m`;

  if (delta < DAY_MS) return `in ${Math.floor(delta / HOUR_MS)}h`;

  if (delta < WEEK_MS) return `in ${Math.floor(delta / DAY_MS)}d`;

  return shortDate.format(at);
}

export function SchedulesSection({
  agentID,
}: {
  agentID: string;
}): ReactElement {
  const [schedules, setSchedules] = useState<ScheduleView[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  // The in-flight toggle's schedule id, so a slow setEnabled leaves that
  // row's toggle inert for the duration (the skills actions' grammar).
  const [togglingID, setTogglingID] = useState<string | null>(null);

  // Handlers outlive render passes; they must not write state after the
  // section unmounted (the home swapped surfaces). The body re-arms the
  // ref because dev StrictMode's simulated unmount runs the cleanup
  // without a fresh mount initialization — a cleanup-only guard stays
  // false and would swallow every fetch commit (the sections would sit on
  // Loading forever in the dev app).
  const mountedRef = useRef(true);

  useEffect((): (() => void) => {
    mountedRef.current = true;

    return (): void => {
      mountedRef.current = false;
    };
  }, []);

  // async body so even a synchronous failure (the seam unavailable) lands
  // in the same catch — the section degrades to its error line, never a
  // blank panel (design D4).
  const refetch = useCallback(async (): Promise<void> => {
    try {
      const list = await client.schedules.list();

      if (!mountedRef.current) return;

      // The client-side agent filter (design D3): the read shape is the
      // whole store, the section lists this agent's rows only.
      setSchedules(
        (list ?? []).filter((s: ScheduleView): boolean => s.agentId === agentID)
      );
      setError(null);
    } catch (err: unknown) {
      if (!mountedRef.current) return;

      setSchedules(null);
      setError(err instanceof Error ? err.message : "Failed to load schedules");
    }
  }, [agentID]);

  // A re-scoped home (another agent's row) restarts the section's fetch
  // state while it renders — the adjustment lands before any paint, so a
  // stale list never lingers when the home re-scopes to another agent.
  const [scope, setScope] = useState(agentID);

  if (scope !== agentID) {
    setScope(agentID);
    setSchedules(null);
    setError(null);
  }

  // Mount-time fetch, re-run per agent — the async body marks the work as
  // a synchronization task, so the fetch's own post-await commits are the
  // only state writes it makes.
  useEffect((): void => {
    void (async (): Promise<void> => {
      await refetch();
    })();
  }, [refetch]);

  /** Sets one schedule's enabled flag through the seam, then re-renders
   * from the fresh read (design D3 — never optimistic): the toggle flips
   * only when the refreshed list says so. A refusal announces as a danger
   * toast (the roster new-chat precedent) and still refetches, so the row
   * carries the backend's truth either way. */
  const toggle = (schedule: ScheduleView, next: boolean): void => {
    setTogglingID(schedule.id);
    client.schedules
      .setEnabled(schedule.id, next)
      .then((): Promise<void> => refetch())
      .catch((err: Error): void => {
        if (!mountedRef.current) return;

        toast(
          err instanceof Error ? err.message : "Failed to update the schedule",
          "danger"
        );
        void refetch();
      })
      .finally((): void => {
        if (mountedRef.current) setTogglingID(null);
      });
  };

  return (
    <section data-agent={agentID} data-testid="home-schedules">
      <h3 className="text-[13px] font-semibold text-fg">Schedules</h3>

      {error !== null ? (
        <p
          className="text-sm text-dangertext"
          data-testid="home-schedules-error"
        >
          {error}
        </p>
      ) : schedules === null ? (
        <p className="text-sm text-muted" data-testid="home-schedules-loading">
          Loading…
        </p>
      ) : schedules.length === 0 ? (
        <p className="text-sm text-muted" data-testid="home-schedules-empty">
          No schedules for this agent yet — create one from the Schedules menu.
        </p>
      ) : (
        <ul className="mt-2 divide-y divide-linesoft rounded-md border border-line">
          {schedules.map((schedule: ScheduleView): ReactElement => {
            // ScheduleRow's gate: a disabled schedule (or one without a
            // computed slot) renders no next-fire line.
            const nextLabel =
              schedule.enabled && schedule.nextFireAt !== null
                ? `Next: ${formatNextFire(schedule.nextFireAt)}`
                : null;

            return (
              <li
                key={schedule.id}
                className="flex items-center gap-2 px-3 py-2"
                data-testid={`home-schedule-${schedule.id}`}
              >
                <Clock
                  aria-hidden="true"
                  className="size-3.5 shrink-0 text-muted"
                />
                <div className="min-w-0 flex-1">
                  <p className="truncate text-[13px] text-fg">
                    {schedule.name}
                  </p>
                  <p className="truncate text-[11px] leading-4 text-muted">
                    {schedule.description}
                  </p>
                  {nextLabel !== null ? (
                    <p
                      className="truncate text-[11px] leading-4 text-muted"
                      data-testid={`home-schedule-next-${schedule.id}`}
                    >
                      {nextLabel}
                    </p>
                  ) : null}
                </div>
                <Toggle
                  on={schedule.enabled}
                  label={
                    schedule.enabled
                      ? "Disable this schedule"
                      : "Enable this schedule"
                  }
                  disabled={togglingID === schedule.id}
                  testId={`home-schedule-toggle-${schedule.id}`}
                  onChange={(next: boolean): void => toggle(schedule, next)}
                />
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
