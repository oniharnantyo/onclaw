/**
 * DetailsSection (add-buddy-panel task 2.1): the buddy panel's identity and
 * effective-config section — avatar, name, description, and the model +
 * effort a new turn will use, with the path into the agent config editor.
 *
 * The agent rides the client's agents.get (the agentsservice Get binding;
 * transport D1 keeps UI off the generated binding modules). The effective
 * resolution reads the tab agent's OWN session row, never the open
 * session's override fields: a buddy tab can display a non-active agent
 * while another agent's session is open (the roster affordance does not
 * activate the row, and buddy tabs stack per agent), so the active
 * session's modelOverride/effortOverride must never be attributed here.
 * The row is the persisted carrier of what the agent's next turn uses
 * (adopt-single-thread-per-agent: at most one live session per agent
 * exists; a pick persists onto the row through setSessionOverrides, and
 * mintSession seeds a new row from the agent's sticky per-agent default
 * through the same call — the row's Model/Effort are the override, ""
 * inheriting the agent's configuration). No row — the agent has no live
 * thread — falls back to the configured defaults, shown as inherited. The
 * two cases are labeled distinctly so the projection says where each
 * value came from.
 *
 * The config path (design D2: sections read, never write): the section
 * only navigates — the Agents menu hosts the AgentConfigPane editor
 * (features/agents detail column); the nav store has no "open this agent's
 * config" request seam today (chatTarget and settingsPaneRequest are the
 * only cross-menu requests), so the affordance flips the menu and the tab
 * itself never edits agent config.
 *
 * Error isolation (design D4): the fetch is this section's alone; a
 * failure renders this section's error line and never blanks Library or
 * Computer.
 */
import { useCallback, useEffect, useRef, useState } from "react";
import type { ReactElement } from "react";

import type {
  Agent,
  Session,
} from "../../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";

import { AgentAvatar } from "../../../../components";
import { client } from "../../../../lib/client";
import { useNavStore } from "../../../../stores/nav";
import { useChatStore } from "../../store";
import type { ChatStore } from "../../types";

/** One labeled config row: the name, the effective value, and where the
 * value came from — an "override" chip or the inherited-default one. */
function ConfigRow({
  label,
  value,
  source,
  testid,
  sourceTestid,
}: {
  label: string;
  value: string;
  source: string | null;
  testid: string;
  sourceTestid: string;
}): ReactElement {
  return (
    <div className="flex items-baseline gap-2">
      <dt className="w-16 shrink-0 font-mono text-[10px] uppercase tracking-[0.14em] text-muted">
        {label}
      </dt>
      <dd className="flex min-w-0 flex-1 items-baseline gap-2">
        <span
          className="truncate font-mono text-xs text-fg2"
          data-testid={testid}
          title={value || undefined}
        >
          {value}
        </span>
        {source !== null && (
          <span
            className="shrink-0 rounded border border-line px-1 py-px text-[10px] uppercase tracking-wide text-muted"
            data-testid={sourceTestid}
          >
            {source}
          </span>
        )}
      </dd>
    </div>
  );
}

export function DetailsSection({ agentID }: { agentID: string }): ReactElement {
  // The all-agents session listing (add-grouped-session-rail design D1) —
  // the same rows the session rail groups by AgentID, so the tab agent's
  // own live thread is here even when another agent's session is open.
  const sessions = useChatStore((s: ChatStore) => s.sessions);

  const setMenu = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.setMenu
  );

  const [agent, setAgent] = useState<Agent | null>(null);
  const [notFound, setNotFound] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Handlers outlive render passes; they must not write state after the
  // section unmounted (the tab closed or the panel swapped surfaces). The
  // body re-arms the ref because dev StrictMode's simulated unmount runs
  // the cleanup without a fresh mount initialization — a cleanup-only
  // guard stays false and would swallow every fetch commit (the sections
  // would sit on Loading forever in the dev app).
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
      const row = await client.agents.get(agentID);

      if (!mountedRef.current) return;

      // An absent row (the binding resolved without an agent — the mock
      // seam's shape) is its own state; the backend's absence rejects.
      setNotFound(row == null);
      setAgent(row);
      setError(null);
    } catch (err: unknown) {
      if (!mountedRef.current) return;

      setNotFound(false);
      setAgent(null);
      setError(err instanceof Error ? err.message : "Failed to load the agent");
    }
  }, [agentID]);

  // A re-scoped tab (another agent's row) restarts the section's fetch
  // state while it renders — the adjustment lands before any paint, so a
  // stale row never lingers when the tab re-scopes to another agent.
  const [scope, setScope] = useState(agentID);

  if (scope !== agentID) {
    setScope(agentID);
    setAgent(null);
    setNotFound(false);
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

  // The tab agent's own live-thread row (adopt-single-thread-per-agent:
  // at most one live session per agent exists — schema v25's partial
  // unique index). Its Model/Effort are the persisted override a new turn
  // uses, "" inheriting the agent's configured default.
  const row = sessions.find((r: Session) => r.AgentID === agentID) ?? null;

  const model = row?.Model || agent?.Model || "";
  const effort = row?.Effort || agent?.Effort || "";

  return (
    <section data-testid="buddy-details">
      <h3 className="text-[13px] font-semibold text-fg">Details</h3>

      {error !== null ? (
        <p
          className="text-sm text-dangertext"
          data-testid="buddy-details-error"
        >
          {error}
        </p>
      ) : notFound ? (
        <p className="text-sm text-muted" data-testid="buddy-details-notfound">
          This agent no longer exists.
        </p>
      ) : agent === null ? (
        <p className="text-sm text-muted" data-testid="buddy-details-loading">
          Loading…
        </p>
      ) : (
        <div className="mt-2">
          <div className="flex items-start gap-3">
            <AgentAvatar id={agent.ID} avatar={agent.Avatar} size={44} />
            <div className="min-w-0 flex-1">
              <p
                className="truncate text-[15px] font-semibold text-fg"
                data-testid="buddy-details-name"
              >
                {agent.Name || agent.ID}
              </p>
              <p
                className="mt-0.5 text-[12px] text-fg2"
                data-testid="buddy-details-description"
              >
                {agent.Description || "No description yet."}
              </p>
            </div>
          </div>

          <dl className="mt-3 space-y-1.5">
            <ConfigRow
              label="Model"
              value={model || "No model selected"}
              source={
                model === ""
                  ? null
                  : row?.Model
                    ? "override"
                    : "from agent config"
              }
              testid="buddy-details-model"
              sourceTestid="buddy-details-model-source"
            />
            <ConfigRow
              label="Effort"
              value={effort || "Provider default"}
              source={
                effort === ""
                  ? null
                  : row?.Effort
                    ? "override"
                    : "from agent config"
              }
              testid="buddy-details-effort"
              sourceTestid="buddy-details-effort-source"
            />
          </dl>

          {/* The door into the config editor (design D2): flip to the
              Agents menu, whose detail column hosts the AgentConfigPane.
              The section itself only reads. */}
          <button
            type="button"
            className="mt-3 cursor-pointer rounded-md border border-line px-3 py-1.5 text-[12px] font-medium text-fg2 transition-colors hover:bg-[color-mix(in_oklab,var(--fg)_6%,transparent)] hover:text-fg"
            data-testid="buddy-details-configure"
            aria-label="Open agent configuration"
            onClick={(): void => setMenu("agents")}
          >
            Configure
          </button>
        </div>
      )}
    </section>
  );
}
