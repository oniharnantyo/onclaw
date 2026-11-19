/**
 * Sessions rail (the flat buddy roster, adopt-single-thread-per-agent tasks
 * 5.1–5.3, design D7): one row per agent INSIDE the content island — the
 * island's own hairline border (border-e) separates it from the
 * conversation; the shell mounts it as the conversation column's left
 * neighbor. With one live thread per agent there are no session entries to
 * organize: the accordion groups, per-agent session lists, load-more
 * expander, and per-entry delete are retired — archived threads have no
 * chat-column path. Each roster row is the two-line preview grammar
 * (chat-session-previews design D1): the agent's avatar and name, and —
 * when the agent's live thread row (joined from the store's all-session
 * listing) carries a derived last-message Preview — that snippet as the
 * muted truncated second line. Presence rides the same line slot and
 * outranks it: the store's turn-phase data (the app-wide running and
 * approval-parked sets, joined with the live thread row) replaces the
 * snippet with a "working…" word while a turn is in flight and a
 * "waiting…" word while parked on a pending approval — ANY agent's, the
 * roster reading who is working and who is waiting at a glance without
 * opening anyone — and the presence dot leaves the line for the row's
 * trailing corner (SideRow's right slot). Quiet rows — no live thread, or
 * one whose last message carries no text — render the name alone.
 * Activating a row moves the whole
 * conversation context to that agent's live thread through `selectAgent`
 * (the row keeps the accent tint while active); there is no session
 * switching and nothing expands. Every row carries a new-chat control (the
 * archive flow, design D4/D5) that works whether or not the agent is active:
 * it calls store.newChat(agentID), which archives the agent's live thread
 * and lands on its session-less empty state — the store surfaces a refusal
 * (turn in flight, or parked on a pending approval) or a skipped tidy-flush
 * note through its error slot, and the control announces it as a danger
 * toast while the view state stays untouched. Every row also carries a
 * details affordance (add-buddy-panel, task 1.1): a row-button sibling that
 * opens the agent's buddy tab in the right panel through the panel store's
 * `open`, scoped to that row's agent — re-activating raises the open tab,
 * another agent's stacks its own (the store's per-subject grammar). The
 * column search now filters
 * the ROSTER ROWS by agent name as the user types; clearing restores the
 * full roster with the active agent's row highlighted — a pure client-side
 * filter that never moves the active thread or reloads history. Group rows
 * keep their EXISTING grammar untouched (add-agent-groups design D9) under
 * their own header, beside the agent rows: the same quiet SideRow with the
 * group's title-or-name and a member's-turn-in-flight busy dot, opening
 * through openGroup. Hidden below md — the mobile chat header takes over
 * session switching. At lg+ the column clears the native invisible-titlebar
 * band (the window's first 25px drag; pt-2 plus the label's own mt-4 puts
 * the first row at the same height as the chat header's). When the nav rail
 * is hidden (compact-nav-rail: the icons rail folds away under
 * `buddies.railHidden`), this column also hosts the rail's expand control
 * in a row above the label — the rail's own 80px shell is reserved for the
 * traffic lights. The column is drag-resizable by its right edge (the same
 * pattern as the right preview panel): the width persists under
 * `buddies.sessionRailWidth` and clamps to sane bounds, so a stray drag can
 * never squeeze the column away or swallow the conversation. Structural
 * motion follows the shared grammar: the column's inline width animates on
 * `--motion-base` + `--ease-standard` with the transition dropped while a
 * drag is live so it tracks the pointer 1:1, and the running dot pulses on
 * the od-live primitive — static under prefers-reduced-motion.
 */
import { useRef, useState } from "react";
import type {
  ChangeEvent,
  CSSProperties,
  KeyboardEvent as ReactKeyboardEvent,
  PointerEvent as ReactPointerEvent,
  ReactElement,
} from "react";
import { Info, PanelLeftOpen, Plus, Search, Users } from "lucide-react";

import type {
  Agent,
  AgentGroup,
  Session,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import { useNavStore } from "../../../stores/nav";

import { AgentAvatar, IconButton } from "../../../components";
import { GroupSettingsPane } from "../../groups/GroupSettingsPane";
import { cn } from "../../../lib/cn";
import { SectionLabel } from "../../../components/ui/SectionLabel";
import { SideRow } from "../../../components/ui/SideRow";
import { StatusDot } from "../../../components/ui/StatusDot";
import { toast } from "../../../lib/toasts";
import { useLocalNumberPreference } from "../../../lib/useLocalPreference";
import {
  turnPhaseOf,
  useChatStore,
  type ExtendedChatStore,
  type TurnPhase,
} from "../store";
import type { ChatStore } from "../types";
import { usePanelStore, type PanelStoreState } from "../../panel/store";
import { buddyTab } from "./buddy/BuddyPanel";

const RAIL_WIDTH_KEY = "buddies.sessionRailWidth";

const DEFAULT_RAIL_WIDTH = 224;

const MIN_RAIL_WIDTH = 176;

const MAX_RAIL_WIDTH = 400;

/**
 * The zero time as the bindings marshal a Go time.Time — an archived row's
 * ArchivedAt is stamped, a live thread row reads this (adopt-single-thread-
 * per-agent design D1: at most one live session per agent exists). The
 * preview join matches on it so an archived thread's snippet cannot linger.
 */
const LIVE_THREAD_ZERO_TIME = "0001-01-01T00:00:00Z";

/**
 * One roster row's presence (design D7): quiet, a turn in flight, or a turn
 * parked on a pending approval. The rendered vocabulary mapped from the
 * store's single turn-phase selector (`turnPhaseOf`, refine-main-chat-
 * surface design D1) — the same derivation the speaking header's status
 * word consumes, so the roster and the header cannot disagree — never from
 * rail-local state.
 */
type RosterPresence = "idle" | "working" | "waiting";

/**
 * Reads the OS reduce-motion setting. Environments without the API (jsdom,
 * very old webviews) count as motion allowed — the running pulse is the
 * default experience and the query is only ever an enhancement.
 */
function prefersReducedMotion(): boolean {
  try {
    return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  } catch {
    // No matchMedia in this environment.
    return false;
  }
}

export function SessionRail(): ReactElement {
  const activeAgentID = useChatStore((s: ChatStore) => s.activeAgentID);
  const agents = useChatStore((s: ChatStore) => s.agents);
  // The live-thread join's source (chat-session-previews design D2): the
  // store holds every agent's live session row, and each row's derived
  // Preview is the snippet the two-line roster renders. The listing
  // refreshes at boot and on the app-wide running-set flips (design D3) —
  // identity changes only, so a streaming delta never re-renders the
  // roster.
  const sessions = useChatStore((s: ChatStore) => s.sessions);

  // The roster's phases in ONE subscription (refine-main-chat-surface design
  // D1): every row's word comes from the store's single turn-phase selector —
  // `turnPhaseOf`, the same derivation the speaking header's status word
  // consumes — folded into a signature string keyed by agent id. A primitive
  // is identity-stable unless some row's phase flips: a streaming delta
  // rewrites the entries and re-derives the same phases, so the roster does
  // not re-render; only the flips do (design D7's delta-churn decision, kept
  // by construction instead of a hand-picked slice). The live-thread join,
  // the app-wide running and approval-parked sets, and the viewed thread's
  // transit-gap refinement (the pending approval the open entries hold) all
  // live inside the selector.
  // SAFETY: agent ids never carry "=" or "|", so the fold parses losslessly.
  const phaseSignature = useChatStore((s: ExtendedChatStore): string =>
    agents
      .map((a: Agent): string => `${a.ID}=${turnPhaseOf(s, a.ID)}`)
      .join("|")
  );

  // The signature's per-row read (parsed once per render): a row whose agent
  // was added after the fold reads idle until the next store change recomputes
  // the signature — the same store change that re-renders this list.
  const phases = new Map<string, TurnPhase>();

  for (const part of phaseSignature.split("|")) {
    const [id, phase] = part.split("=");

    if (
      phase === "idle" ||
      phase === "working" ||
      phase === "waiting-approval"
    ) {
      phases.set(id, phase);
    }
  }

  // The groups section (add-agent-groups design D9): the store's group list,
  // the open group's id (the active row), and the groups with a member turn
  // in flight (the busy dots).
  const railHidden = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.railHidden
  );

  const toggleRail = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.toggleRail
  );

  const chatGroups = useChatStore((s: ExtendedChatStore) => s.groups);
  const activeGroupID = useChatStore((s: ExtendedChatStore) => s.activeGroupID);
  const busyGroups = useChatStore((s: ExtendedChatStore) => s.busyGroups);
  const openGroup = useChatStore((s: ExtendedChatStore) => s.openGroup);

  const selectAgent = useChatStore((s: ChatStore) => s.selectAgent);
  const newChat = useChatStore((s: ChatStore) => s.newChat);
  // The details affordance's open action (add-buddy-panel, task 1.1): the
  // panel kit's store — the rail only opens tabs, the host owns the shell.
  const openTab = usePanelStore((s: PanelStoreState) => s.open);
  const [query, setQuery] = useState("");
  // The create-group dialog's open flag (spec "Create a group with
  // members"): the Groups header's "+" hosts the pane's create mode; the
  // dialog closes on success (the store opens the created conversation) and
  // cancel/dismiss leaves nothing behind.
  const [creatingGroup, setCreatingGroup] = useState(false);

  // Read once at mount: the OS setting does not change mid-session, and a
  // static dot must not start pulsing late.
  const [reducedMotion] = useState<boolean>(prefersReducedMotion);

  const asideRef = useRef<HTMLElement | null>(null);

  // Live only between a resize handle's pointerdown and its release (design
  // D8): the width transition drops while it is up so the drag tracks the
  // pointer 1:1, and re-arms on release.
  const [dragging, setDragging] = useState(false);

  const [width, setWidth] = useLocalNumberPreference(
    RAIL_WIDTH_KEY,
    DEFAULT_RAIL_WIDTH
  );

  const needle = query.trim().toLowerCase();
  const searching = needle.length > 0;

  const onResizeStart = (e: ReactPointerEvent<HTMLDivElement>): void => {
    e.preventDefault();
    const aside = asideRef.current;

    if (!aside) return;

    // Design D8: a live drag must track the pointer 1:1 — the width
    // transition drops for the drag's duration (the aside's className) and
    // re-arms when the pointer lets go (or the drag is cancelled).
    setDragging(true);

    // The handle rides the rail's right edge, so widening follows the
    // pointer rightward: width = pointer − left edge, clamped.
    const move = (ev: PointerEvent): void => {
      setWidth(
        Math.min(
          MAX_RAIL_WIDTH,
          Math.max(
            MIN_RAIL_WIDTH,
            Math.round(ev.clientX - aside.getBoundingClientRect().left)
          )
        )
      );
    };

    const stop = (): void => {
      setDragging(false);
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", stop);
      window.removeEventListener("pointercancel", stop);
    };

    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", stop);
    window.addEventListener("pointercancel", stop);
  };

  // Keyboard resize (fix-ui-audit-findings 3.3, design D7c): the handle is
  // focusable and reports the rail's width; the handle rides the rail's right
  // edge, so widening follows the edge rightward — ArrowRight grows the rail,
  // ArrowLeft shrinks it — by the same 4px step the drag's pointer moves use,
  // Home/End jump to the clamps. setWidth is the same persist-on-set path a
  // drag release takes, so the width lands in the preference too.
  const onResizeKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>): void => {
    const target =
      e.key === "ArrowRight"
        ? width + 4
        : e.key === "ArrowLeft"
          ? width - 4
          : e.key === "Home"
            ? MIN_RAIL_WIDTH
            : e.key === "End"
              ? MAX_RAIL_WIDTH
              : null;

    if (target === null) return;
    e.preventDefault();
    setWidth(Math.min(MAX_RAIL_WIDTH, Math.max(MIN_RAIL_WIDTH, target)));
  };

  // Presence (design D7 through the store's turn-phase selector, refine-
  // main-chat-surface design D1): the word IS the selector's phase, mapped
  // onto the roster's vocabulary — working → working…, waiting-approval →
  // waiting…, idle → quiet (no chip) — so the roster and the speaking header
  // read one derivation and cannot disagree.
  const presenceOf = (agentID: string): RosterPresence => {
    const phase = phases.get(agentID) ?? "idle";

    if (phase === "waiting-approval") return "waiting";

    if (phase === "working") return "working";

    return "idle";
  };

  // Client-side filter only: narrowing the roster must never move the
  // active thread or touch the store (spec: Roster search). Substring match
  // on the agent's name — the same looseness the old session filter had.
  const roster = searching
    ? agents.filter((agent: Agent): boolean =>
        (agent.Name || agent.ID).toLowerCase().includes(needle)
      )
    : agents;

  // The new-chat control (the archive flow, design D4/D5): works from any
  // row, active or not. The store lands the archive (or refuses it, touching
  // nothing) and surfaces the outcome through its error slot — a refusal's
  // reason or a skipped tidy-flush note — which the control announces; a
  // clean archive needs no toast, the empty composer IS the fresh start.
  const requestNewChat = (agentID: string): void => {
    void newChat(agentID).then((): void => {
      const err = useChatStore.getState().error;

      if (err) toast(err, "danger");
    });
  };

  // The details affordance (add-buddy-panel, task 1.1): opens the row
  // agent's buddy tab in the right panel, scoped to that agent — the
  // identity pins the agent id, so re-activating raises the open tab and
  // another agent's stacks its own. The store stamps the session scope at
  // open, so a context move sweeps it like every chat kind.
  const openBuddyTab = (agent: Agent): void => {
    openTab(buddyTab(agent.ID, agent.Name || agent.ID));
  };

  return (
    <aside
      ref={asideRef}
      className={cn(
        // Title-bar carrier (styles.css title-bar drag): the band strip is
        // this column's own padding; rows opt out through the > * rule.
        "titlebar-drag relative hidden w-[var(--rail-width)] shrink-0 flex-col border-e border-line md:flex lg:pt-2",
        // Design D8: the column's inline width animates on the shared
        // motion grammar — but a live drag must track the pointer 1:1, so
        // the transition drops while dragging and re-arms on release.
        // Reduced motion needs no branch: the global contract collapses
        // every transition to opacity-only, which snaps this move.
        dragging
          ? "transition-none"
          : "transition-[width] duration-[var(--motion-base)] ease-[var(--ease-standard)]"
      )}
      style={
        // SAFETY: the rail reads its width through the CSS custom property
        // in the width class; React's style typing does not model custom
        // properties, so the record is asserted once here.
        { "--rail-width": `${width}px` } as CSSProperties
      }
      data-testid="chat-session-rail"
    >
      {/* Chat hosts the rail expand control in its own column (the shell's
          island-corner button would collide with this label — the sessions
          column starts higher than the other views' cleared bands): a row
          above the SESSIONS label, when the nav rail is hidden
          (compact-nav-rail design D3 — the shell's island-corner button
          defers to this host on chat while the roster is visible, so
          exactly one control renders). lg-only: below lg the nav rail is
          hidden, so there is nothing to expand. */}
      {railHidden && (
        <div className="titlebar-drag hidden items-center px-3 lg:flex lg:pt-4">
          <IconButton
            label="Expand navigation"
            size="sm"
            testId="btn-toggle-rail"
            icon={<PanelLeftOpen aria-hidden="true" className="size-4" />}
            onClick={toggleRail}
          />
        </div>
      )}
      {/* The header carries no action of its own: the per-row new-chat
          control replaces the flat list's single new-session button. */}
      <SectionLabel>Sessions</SectionLabel>
      <div className="px-3 pb-2">
        <label className="relative block">
          <Search
            aria-hidden="true"
            className="pointer-events-none absolute start-2.5 top-1/2 size-4 -translate-y-1/2 text-muted"
          />
          <input
            type="text"
            className="h-8 w-full rounded-md border border-line bg-surface ps-8 pe-2.5 text-[13px] text-fg2 placeholder:text-muted focus:border-accent"
            placeholder="Search agents"
            aria-label="Search agents"
            data-testid="session-search"
            value={query}
            onChange={(e: ChangeEvent<HTMLInputElement>) =>
              setQuery(e.target.value)
            }
          />
        </label>
      </div>
      {/* The column is a flex stack: the flat roster rows, then the groups
          section under its own header — the whole column scrolls as one. */}
      <div
        className="od-scroll flex min-h-0 flex-1 flex-col overflow-y-auto px-1.5 pb-2"
        data-testid="session-list"
      >
        {roster.map((agent: Agent) => {
          const presence = presenceOf(agent.ID);

          // The live-thread join (chat-session-previews design D2): the
          // store's listing holds every agent's live session row; its
          // derived Preview is the snippet (latest user/assistant message,
          // whitespace-collapsed, 200 runes, "" when none). Only LIVE rows
          // join — between new-chat's archive and the next send the agent
          // has no live thread, and the archived row's snippet must not
          // linger (spec: rows without messages stay quiet). Presence
          // outranks the snippet — the word replaces it while a turn is in
          // flight or parked — and a quiet agent renders no second line.
          const preview =
            presence === "idle"
              ? (sessions.find(
                  (row: Session): boolean =>
                    row.AgentID === agent.ID &&
                    row.ArchivedAt === LIVE_THREAD_ZERO_TIME
                )?.Preview ?? "")
              : "";

          return (
            // One row per agent (design D7): avatar, name, and the two-line
            // preview grammar (chat-session-previews design D1) — the
            // snippet (or the presence word in its place) as the muted
            // second line, and the presence dot on the row's trailing
            // corner (SideRow's right slot). The row reserves its trailing
            // corner for the always-visible details and new-chat controls
            // (siblings of the row button, so no nested-button HTML — no
            // hover gating on either action). Activating the row moves the
            // whole conversation context to the agent's live thread; the
            // active row keeps the tint.
            <div
              key={agent.ID}
              className="group relative [&>button:first-child]:pe-16"
              data-testid={`agent-row-${agent.ID}`}
            >
              <SideRow
                odId={`chat-agent-${agent.ID}`}
                active={agent.ID === activeAgentID}
                label={agent.Name || agent.ID}
                // The variant keeps its own tooltip text-agnostic: the
                // preview row composes the label-plus-snippet tooltip here.
                title={
                  presence === "idle" && preview !== ""
                    ? `${agent.Name || agent.ID} ${preview}`
                    : undefined
                }
                icon={
                  <AgentAvatar id={agent.ID} avatar={agent.Avatar} size={24} />
                }
                description={
                  presence !== "idle" ? (
                    // The presence word in the snippet's place: the same
                    // muted secondary line, so the row keeps one voice.
                    <span
                      className="text-[12px] text-muted"
                      data-testid={`agent-presence-${agent.ID}`}
                    >
                      {presence === "working" ? "working…" : "waiting…"}
                    </span>
                  ) : preview !== "" ? (
                    // The derived snippet string — SideRow's variant
                    // supplies the line's styling.
                    preview
                  ) : undefined
                }
                right={
                  presence !== "idle" ? (
                    // Working: the running dot pulses while motion is
                    // allowed; waiting: the warn dot sits still — the turn
                    // is paused on the user, not progressing. The trailing
                    // corner (the right slot) keeps the dot out of the
                    // snippet line and clear of the hover controls'
                    // reserved padding.
                    <StatusDot
                      status={presence === "working" ? "running" : "warn"}
                      live={presence === "working" && !reducedMotion}
                    />
                  ) : undefined
                }
                onClick={() => void selectAgent(agent.ID)}
              />
              <button
                type="button"
                aria-label={`New chat with ${agent.Name || agent.ID}`}
                title="New chat"
                data-testid={`agent-new-chat-${agent.ID}`}
                onClick={() => requestNewChat(agent.ID)}
                className="absolute end-1 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded text-muted transition-colors hover:bg-[color-mix(in_oklab,var(--fg)_8%,transparent)] hover:text-fg"
              >
                <Plus aria-hidden="true" className="size-4" />
              </button>
              <button
                type="button"
                aria-label={`Details for ${agent.Name || agent.ID}`}
                title="Details"
                data-testid={`roster-details-${agent.ID}`}
                onClick={() => openBuddyTab(agent)}
                className="absolute end-8 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded text-muted transition-colors hover:bg-[color-mix(in_oklab,var(--fg)_8%,transparent)] hover:text-fg"
              >
                <Info aria-hidden="true" className="size-4" />
              </button>
            </div>
          );
        })}
        {searching && roster.length === 0 && (
          <p className="px-2.5 py-1.5 text-[12px] text-muted">
            No matching agents
          </p>
        )}
        {!searching && agents.length === 0 && (
          <p className="px-2.5 py-1.5 text-[12px] text-muted">No agents yet</p>
        )}
        {/* Groups (add-agent-groups design D9, task 5.1): the group
            conversations beside the agent roster rows — the same row
            grammar (SideRow, title-or-name, busy dot), untouched by the
            roster rebuild. Opening one swaps the whole conversation surface
            through openGroup. The section header stays visible with zero
            groups — the "+" (riding the kit SectionLabel's action slot,
            always visible with no hover gating) must be reachable before
            any group exists — while the rows render only when the list has
            them. With no agents there is nothing to roster, so the whole
            section hides. */}
        {agents.length > 0 && (
          <>
            <SectionLabel
              action={
                <button
                  type="button"
                  aria-label="New group"
                  title="New group"
                  data-testid="btn-new-group"
                  onClick={() => setCreatingGroup(true)}
                  className="flex h-6 w-6 items-center justify-center rounded text-muted transition-colors hover:bg-[color-mix(in_oklab,var(--fg)_8%,transparent)] hover:text-fg"
                >
                  <Plus aria-hidden="true" className="size-4" />
                </button>
              }
            >
              Groups
            </SectionLabel>
            {chatGroups.length > 0 && (
              <div className="pb-1" data-testid="group-list">
                {chatGroups.map((group: AgentGroup): ReactElement => {
                  const busy = busyGroups.has(group.ID);

                  return (
                    <div className="group relative" key={group.ID}>
                      <SideRow
                        odId={`chat-group-${group.ID}`}
                        active={group.ID === activeGroupID}
                        label={group.Title || group.Name}
                        icon={
                          <span className="flex size-[18px] items-center justify-center rounded-md bg-[color-mix(in_oklab,var(--fg)_8%,transparent)] text-muted">
                            <Users aria-hidden="true" className="size-3" />
                          </span>
                        }
                        sub={
                          busy ? (
                            <span
                              className="flex shrink-0"
                              data-testid={`group-busy-${group.ID}`}
                            >
                              <StatusDot
                                status="running"
                                live={!reducedMotion}
                              />
                            </span>
                          ) : undefined
                        }
                        onClick={() => void openGroup(group.ID)}
                      />
                    </div>
                  );
                })}
              </div>
            )}
          </>
        )}
      </div>
      {creatingGroup && (
        // The create-group dialog (spec "Create a group with members"): the
        // pane hosts the app's dialog shell itself. On success the store has
        // already opened the created conversation, so onClosed just drops
        // the dialog; cancel/dismiss leaves nothing behind.
        <GroupSettingsPane create onClosed={() => setCreatingGroup(false)} />
      )}
      <div
        role="separator"
        aria-orientation="vertical"
        aria-label="Resize sessions list"
        tabIndex={0}
        aria-valuemin={MIN_RAIL_WIDTH}
        aria-valuemax={MAX_RAIL_WIDTH}
        aria-valuenow={width}
        onPointerDown={onResizeStart}
        onKeyDown={onResizeKeyDown}
        className="absolute inset-y-0 right-0 z-10 hidden w-1.5 cursor-col-resize hover:bg-[color-mix(in_oklab,var(--fg)_8%,transparent)] md:block"
        data-testid="session-rail-resize"
      />
    </aside>
  );
}
