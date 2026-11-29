/**
 * Sessions rail (the flat buddy roster, adopt-single-thread-per-agent tasks
 * 5.1–5.3, design D7): one row per agent INSIDE the content island — the
 * island's own hairline border (border-e) separates it from the
 * conversation; the shell mounts it as the conversation column's left
 * neighbor. Each roster row is the two-line preview grammar
 * (chat-session-previews design D1): the agent's avatar (28px,
 * refine-roster-space-search design D2) and name, and —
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
 * (the row keeps the accent tint while active).
 * The per-agent session branch is back (refine-roster-session-history,
 * tasks 4.1–4.4, design D1/D2/D3/D7), rendered — with the group rows' —
 * through the SHARED RosterBranch component (add-group-threads task 4.1,
 * design D7): one implementation of the disclosure grammar so the two row
 * kinds cannot drift. The rail owns the expansion state: a trailing
 * disclosure chevron rides the row's corner BESIDE the trailing dot (dot
 * inboard, chevron outboard — D1), rotating right-collapsed ↔
 * down-expanded on the same motion tokens as the reveal it fronts,
 * `aria-expanded` reporting the state. Exactly one branch is expanded at
 * a time ACROSS THE WHOLE RAIL (D2, and add-group-threads task 4.1 — an
 * agent branch and a group branch are mutually exclusive): rail-local
 * useState, toggled in place by the chevron WITHOUT any conversation
 * write, and overwritten by an effect anchored on `activeAgentID` and
 * `activeGroupID` — every conversation-context move expands the moved-to
 * row's branch and collapses the others (opening a group conversation
 * expands that group's branch, like the agent anchor); the search needle
 * never touches it (D2 — expansion survives a search round-trip). The
 * reveal is the old rail's `grid-template-rows` 0fr↔1fr height
 * transition on the shared tokens, static under reduced motion; rows
 * stay mounted through both states so the close keeps its animation,
 * inert while collapsed.
 * The expanded branch lists the row's children from the store's slices
 * (D3 — no new selectors): the agent's sessions from the `sessions`
 * slice with no listing call, the group's threads from the `groupThreads`
 * record with ONE expand-time `listGroupThreads` fetch (keep-going).
 * Either way the live thread is pinned FIRST with an accent dot (the
 * running pulse rides the row's own busy machinery — the agent's store
 * phase, the group's busy set) and a `now` last-activity marker, then
 * the archived rows most-recent-first in the store's own order — each a
 * compact indented row, truncated title plus a right-aligned relative
 * time (the shared relativeTime helper; the agents read LastActivityAt,
 * the chapters their CreatedAt). The initial window is the four most
 * recent archived rows and a load-more control appends batches of eight
 * until exhausted, then retires; the window counter is component-local
 * (namespaced per row kind). Each archived child carries a hover delete
 * affordance (D7 — the old rail's cross-fade trading places with the
 * relative time) guarded by the app's ConfirmDialog; the backend's
 * refusal surfaces as a danger toast. Clicking the live child returns
 * the conversation to the live thread and clicking an archived child
 * opens it read-only — `selectAgent(agentID, sessionID)` for the agents
 * (explicit, since the listing includes archived rows and the plain
 * agent call resolves the newest row), `openGroupThread` for the group
 * chapters; the group's live child and its row body land the live
 * thread through `openGroup`.
 * The rows carry NO new-chat control any
 * more (refine-roster-space-search design D5): the composer's `/new`
 * command is the fresh-thread path (store.newChat still backs it, its
 * guards living in the conversations slice), and the details affordance
 * retired with the buddy tab kind (refine-right-bar-agent-home design
 * D6: per-agent detail reading moved into the agent home the bar
 * renders), leaving each row exactly two buttons — its activation and
 * the disclosure chevron (the spec's "exactly one inline control": the
 * chevron). The
 * SESSIONS header carries the section's one create control (refine-roster-
 * space-search design D4): a "+" opening a New agent / New group choice —
 * the agents menu's create wizard (a created agent's chat lands through
 * the nav store's openChat, whose target re-runs the chat init and pulls
 * the new row into the roster) and the group pane's create mode; the
 * Groups header renders bare. The column search is a UNIFIED filter
 * (refine-roster-space-search design D3): the same needle narrows the
 * ROSTER ROWS by agent name AND the GROUP ROWS by title-or-name — the
 * Groups header stays up while searching even when nothing matches (the
 * section collapses to its header), and the no-match line reads "No
 * matching agents or groups". Clearing restores the
 * full roster with the active agent's row highlighted — a pure client-side
 * filter that never moves the active thread or reloads history. Group rows
 * keep their add-agent-groups design D9 body — the quiet single-line
 * SideRow with the group's title-or-name and a member's-turn-in-flight
 * busy dot, opening through openGroup — now under their own disclosure
 * chevron (add-group-threads task 4.1: the busy dot rides the trailing
 * corner beside it, dot inboard, chevron outboard, matching the agent
 * rows) and the SAME branch grammar the agent rows render, one shared
 * implementation: expanding lists the live chapter pinned first and the
 * archived chapters most-recent-first with their chapter times and the
 * hover delete; the group row stays single-line — the agents' preview
 * grammar does not apply to it. Hidden below md — the mobile chat header takes over
 * session switching. At lg+ the column clears the native invisible-titlebar
 * band (the window's first 25px drag; pt-2 plus the label's own mt-4 puts
 * the first row at the same height as the chat header's). When the nav rail
 * is hidden (compact-nav-rail: the icons rail folds away under
 * `buddies.railHidden`), this column also hosts the rail's expand control
 * in a row above the label — the rail's own 80px shell is reserved for the
 * traffic lights. The column is drag-resizable by its right edge (the same
 * pattern as the right preview panel): the width defaults to 280px
 * (refine-roster-space-search design D1), persists under
 * `buddies.sessionRailWidth`, and clamps to sane bounds, so a stray drag can
 * never squeeze the column away or swallow the conversation. Structural
 * motion follows the shared grammar: the column's inline width animates on
 * `--motion-base` + `--ease-standard` with the transition dropped while a
 * drag is live so it tracks the pointer 1:1, and the running dot pulses on
 * the od-live primitive — static under prefers-reduced-motion.
 */
import { useEffect, useRef, useState } from "react";
import type {
  ChangeEvent,
  CSSProperties,
  KeyboardEvent as ReactKeyboardEvent,
  PointerEvent as ReactPointerEvent,
  ReactElement,
} from "react";
import {
  PanelLeftOpen,
  Plus,
  Search,
  Users,
} from "lucide-react";

import type {
  Agent,
  AgentGroup,
  AgentGroupThread,
  Session,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import { useNavStore } from "../../../stores/nav";

import { AgentAvatar, ConfirmDialog, IconButton } from "../../../components";
import { GroupSettingsPane } from "../../groups/GroupSettingsPane";
import { CreateAgentModal } from "../../agents/components/CreateAgentModal";
import { cn } from "../../../lib/cn";
import { toast } from "../../../lib/toasts";
import { SectionLabel } from "../../../components/ui/SectionLabel";
import { SideRow } from "../../../components/ui/SideRow";
import { StatusDot } from "../../../components/ui/StatusDot";
import {
  INITIAL_WINDOW,
  LOAD_MORE_BATCH,
  RosterBranch,
  type RosterBranchChild,
} from "./RosterBranch";
import { useLocalNumberPreference } from "../../../lib/useLocalPreference";
import {
  turnPhaseOf,
  useChatStore,
  type ExtendedChatStore,
  type TurnPhase,
} from "../store";
import type { ChatStore } from "../types";

const RAIL_WIDTH_KEY = "buddies.sessionRailWidth";

/**
 * The default column width (refine-roster-space-search design D1): 280px
 * gives the two-line preview rows their reading room. A persisted width
 * under the preference key keeps winning over this default.
 */
const DEFAULT_RAIL_WIDTH = 280;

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
 * The rail's ONE expanded branch (design D2, extended by add-group-threads
 * task 4.1): either an agent's session branch or a group's thread branch —
 * never both, so expanding a group collapses an agent branch and vice
 * versa across the whole rail.
 */
type ExpandedBranch =
  | { kind: "agent"; id: string }
  | { kind: "group"; id: string }
  | null;

/**
 * The archived child whose delete confirmation is open (one at a time,
 * design D7) — either row kind's (add-group-threads task 4.1): the agent
 * session delete and the group chapter delete share the dialog grammar,
 * each with its own store action and refusal surfacing.
 */
type Deleting =
  | { kind: "agent"; session: Session }
  | { kind: "group"; groupID: string; thread: AgentGroupThread };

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

  // The per-session running join (refine-roster-session-history section 7,
  // the 2026-11-21 multi-live revision): an agent may hold several live
  // children, each with its own pulse — the app-wide running set keyed by
  // session id is the per-child pulse source the shared branch consumes.
  const runningSessions = useChatStore(
    (s: ExtendedChatStore) => s.runningSessions
  );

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

  // The New agent landing (refine-roster-space-search design D4): the nav
  // store's openChat targets the created agent's chat — the chat view's
  // init re-run consumes the target, refetches the all-agents list (the
  // created row lands in this roster), and selects the agent.
  const openChat = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.openChat
  );

  const chatGroups = useChatStore((s: ExtendedChatStore) => s.groups);
  const activeGroupID = useChatStore((s: ExtendedChatStore) => s.activeGroupID);
  const busyGroups = useChatStore((s: ExtendedChatStore) => s.busyGroups);
  const openGroup = useChatStore((s: ExtendedChatStore) => s.openGroup);
  // The group branch's children (add-group-threads tasks 3.1/4.1): the
  // per-group listings keyed by group id — live chapter at the front, the
  // archived ones most-recent-first — fetched by the expand-time call
  // below and by the store's group-open path. The browsed chapter's id
  // marks the read-only view (the archived child's viewed tint).
  const groupThreads = useChatStore((s: ExtendedChatStore) => s.groupThreads);
  const viewedGroupThreadID = useChatStore(
    (s: ExtendedChatStore) => s.viewedGroupThreadID
  );
  const listGroupThreads = useChatStore(
    (s: ExtendedChatStore) => s.listGroupThreads
  );
  const openGroupThread = useChatStore(
    (s: ExtendedChatStore) => s.openGroupThread
  );
  const deleteGroupThread = useChatStore(
    (s: ExtendedChatStore) => s.deleteGroupThread
  );

  const selectAgent = useChatStore((s: ChatStore) => s.selectAgent);
  // The viewed session (the archived child's open-transcript tint rides it
  // too — SideRow's active state is view state, not live-only state).
  const activeSessionID = useChatStore((s: ChatStore) => s.activeSessionID);
  // The archived child's delete (design D7): the same store action the old
  // rail drove; refusals surface through the store's error slot and the
  // rail toasts them.
  const deleteSession = useChatStore(
    (s: ExtendedChatStore) => s.deleteSession
  );
  const [query, setQuery] = useState("");
  // The branch expansion (design D2, extended by add-group-threads task
  // 4.1): rail-local view state — exactly one branch expanded at a time
  // ACROSS the whole rail (an agent branch and a group branch are mutually
  // exclusive), seeded with the active conversation's row (the old rail's
  // anchor). A chevron click toggles it in place WITHOUT conversation
  // writes; the effect below re-anchors it on every context move.
  const [expandedBranch, setExpandedBranch] = useState<ExpandedBranch>(
    activeAgentID !== null
      ? { kind: "agent", id: activeAgentID }
      : activeGroupID !== null
        ? { kind: "group", id: activeGroupID }
        : null
  );
  // The agent chevron's in-place toggle (design D2): no store writes — the
  // children are the store's own `sessions` slice, so expansion needs no
  // fetch (refine-roster-session-history design D3).
  const toggleAgentBranch = (agentID: string): void => {
    setExpandedBranch(
      (prev: ExpandedBranch): ExpandedBranch =>
        prev?.kind === "agent" && prev.id === agentID
          ? null
          : { kind: "agent", id: agentID }
    );
  };
  // The group chevron's in-place toggle (add-group-threads task 4.1): the
  // expand carries exactly ONE store write — the expand-time listing fetch
  // (keep-going; the store keeps the last known listing on failure). The
  // conversation itself never moves.
  const toggleGroupBranch = (groupID: string): void => {
    const isOpen =
      expandedBranch?.kind === "group" && expandedBranch.id === groupID;

    setExpandedBranch(isOpen ? null : { kind: "group", id: groupID });

    if (!isOpen) void listGroupThreads(groupID);
  };
  // The archived windows (design D3): component-local counters keyed by
  // ROW KIND and id — absent means the initial window, a bump appends the
  // shared batch. Survives expand/collapse and search round-trips;
  // nothing resets it (search never touches expansion). The kind prefix
  // keeps an agent id and a group id from ever colliding on the counter.
  const [visibleCounts, setVisibleCounts] = useState<Record<string, number>>(
    {}
  );

  const bumpWindow = (key: string): void => {
    setVisibleCounts(
      (prev: Record<string, number>): Record<string, number> => ({
        ...prev,
        [key]: (prev[key] ?? INITIAL_WINDOW) + LOAD_MORE_BATCH,
      })
    );
  };
  // The archived child whose delete confirmation is open (one at a time,
  // design D7) — either row kind's.
  const [deleting, setDeleting] = useState<Deleting | null>(null);

  // The anchor effect (design D2, the old rail's — extended by add-group-
  // threads to the group rows): a conversation-context move (an
  // activeAgentID or activeGroupID change — a row click, a nav target, the
  // boot restore, a group open) expands the moved-to row's branch and
  // collapses the other kind with the rest. Deliberately keyed on the two
  // context ids ONLY: the search needle never toggles expansion (design D2
  // — expansion survives a search round-trip). The store edit arrives from
  // outside the component, so an effect is the only seam (no local event
  // owns it).
  useEffect((): void => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setExpandedBranch(
      activeAgentID !== null
        ? { kind: "agent", id: activeAgentID }
        : activeGroupID !== null
          ? { kind: "group", id: activeGroupID }
          : null
    );
  }, [activeAgentID, activeGroupID]);
  // The header create control's state (refine-roster-space-search design
  // D4): the choice popover's open flag, the agents menu's create wizard
  // mount, and the create-group dialog's open flag (spec "Create a group
  // with members"). Each closes on success (the store lands the created
  // conversation) and cancel/dismiss leaves nothing behind.
  const [createMenuOpen, setCreateMenuOpen] = useState(false);
  const [creatingAgent, setCreatingAgent] = useState(false);
  const [creatingGroup, setCreatingGroup] = useState(false);
  // The create popover's anchor: the trigger and the choice card live
  // inside it, so the outside-press listener can tell its own press from a
  // dismissal press.
  const createMenuRef = useRef<HTMLDivElement | null>(null);

  // The choice popover's dismissal (refine-roster-space-search design D4):
  // a press outside the anchor or Escape closes it; a choice closes it
  // inline. The document listeners ride the open flag, so the closed rail
  // installs none.
  useEffect((): (() => void) => {
    if (!createMenuOpen) return (): void => undefined;

    const onPointerDown = (e: PointerEvent): void => {
      // SAFETY: the listener rides document, so a dispatched target is
      // always a DOM Node; containment needs the typed form.
      if (createMenuRef.current?.contains(e.target as Node)) return;

      setCreateMenuOpen(false);
    };

    const onKeyDown = (e: KeyboardEvent): void => {
      if (e.key === "Escape") setCreateMenuOpen(false);
    };

    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);

    return (): void => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [createMenuOpen]);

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

  // The delete confirmation's confirm path (task 4.3, design D7 — the old
  // rail's grammar, extended to the group chapters by add-group-threads):
  // the dialog closes first, then the store's delete runs. Success simply
  // removes the row (the store slice re-renders the rail); a refusal (the
  // backend rejects the delete — the group's LIVE thread refuses this way)
  // leaves the row in place — detect it by the row's survival in the
  // store and announce the store's error slot as a danger toast.
  const confirmDelete = (): void => {
    const pending = deleting;

    if (!pending) return;

    setDeleting(null);

    if (pending.kind === "agent") {
      void deleteSession(pending.session.ID).then((): void => {
        const gone = !useChatStore
          .getState()
          .sessions.some((s: Session): boolean => s.ID === pending.session.ID);

        if (!gone) {
          toast(
            useChatStore.getState().error ?? "Failed to delete session",
            "danger"
          );
        }
      });

      return;
    }

    void deleteGroupThread(pending.groupID, pending.thread.ID).then(
      (): void => {
        const gone = !(
          useChatStore.getState().groupThreads[pending.groupID] ?? []
        ).some((t: AgentGroupThread): boolean => t.ID === pending.thread.ID);

        if (!gone) {
          toast(
            useChatStore.getState().error ?? "Failed to delete thread",
            "danger"
          );
        }
      }
    );
  };

  // Client-side filter only: narrowing the roster must never move the
  // active thread or touch the store (spec: Roster search). Substring match
  // on the agent's name — the same looseness the old session filter had.
  const roster = searching
    ? agents.filter((agent: Agent): boolean =>
        (agent.Name || agent.ID).toLowerCase().includes(needle)
      )
    : agents;

  // The unified needle's other half (refine-roster-space-search design D3):
  // the same substring filters the GROUP ROWS on their title-or-name voice —
  // a matching group's busy dot rides as before, a non-matching row hides,
  // and clearing restores the whole section. Pure client-side like the
  // agent filter: no store writes, the open group's state untouched.
  const visibleGroups = searching
    ? chatGroups.filter((group: AgentGroup): boolean =>
        (group.Title || group.Name).toLowerCase().includes(needle)
      )
    : chatGroups;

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
      {/* The header carries the section's ONE create control (refine-
          roster-space-search design D4): a "+" opening a New agent /
          New group choice popover — no kit menu primitive exists, so this
          is a minimal bar-local card (selection, outside-press, or Escape
          closes it). New group mounts the group pane's create mode; New
          agent mounts the agents menu's create wizard. */}
      <SectionLabel
        action={
          <div className="relative" ref={createMenuRef}>
            <button
              type="button"
              aria-label="Create agent or group"
              aria-haspopup="menu"
              aria-expanded={createMenuOpen}
              title="Create agent or group"
              data-testid="roster-create"
              onClick={() => setCreateMenuOpen((open: boolean) => !open)}
              className="flex h-6 w-6 items-center justify-center rounded text-muted transition-colors hover:bg-[color-mix(in_oklab,var(--fg)_8%,transparent)] hover:text-fg"
            >
              <Plus aria-hidden="true" className="size-4" />
            </button>
            {createMenuOpen && (
              <div
                role="menu"
                aria-label="Create"
                data-testid="roster-create-menu"
                className="absolute end-0 top-full z-20 mt-1 w-36 rounded-md border border-line bg-surface py-1 shadow-lg"
              >
                <button
                  type="button"
                  role="menuitem"
                  data-testid="roster-create-agent"
                  onClick={(): void => {
                    setCreateMenuOpen(false);
                    setCreatingAgent(true);
                  }}
                  className="flex w-full items-center px-2.5 py-1.5 text-left text-[13px] text-fg2 transition-colors hover:bg-[color-mix(in_oklab,var(--fg)_8%,transparent)] hover:text-fg"
                >
                  New agent
                </button>
                <button
                  type="button"
                  role="menuitem"
                  data-testid="roster-create-group"
                  onClick={(): void => {
                    setCreateMenuOpen(false);
                    setCreatingGroup(true);
                  }}
                  className="flex w-full items-center px-2.5 py-1.5 text-left text-[13px] text-fg2 transition-colors hover:bg-[color-mix(in_oklab,var(--fg)_8%,transparent)] hover:text-fg"
                >
                  New group
                </button>
              </div>
            )}
          </div>
        }
      >
        Sessions
      </SectionLabel>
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

          // The agent's session branch (refine-roster-session-history
          // design D3; the 2026-11-21 multi-live revision): derived from
          // the store's existing `sessions` slice — no new selectors, no
          // new listing calls. The live children are every row with the
          // zero ArchivedAt — several may coexist (design D9) — and the
          // archived rows follow in the slice's own order (the store's
          // sortSessions — most recent activity first), so filtering
          // preserves that order and nothing re-sorts here.
          const agentSessions = sessions.filter(
            (row: Session): boolean => row.AgentID === agent.ID
          );
          const liveChildren = agentSessions.filter(
            (row: Session): boolean =>
              row.ArchivedAt === LIVE_THREAD_ZERO_TIME
          );
          const archived = agentSessions.filter(
            (row: Session): boolean =>
              row.ArchivedAt !== LIVE_THREAD_ZERO_TIME
          );

          const expanded =
            expandedBranch?.kind === "agent" && expandedBranch.id === agent.ID;

          // The archived window (design D3): initial 4, batches of 8 via
          // the load-more control — component-local, keyed by kind and id,
          // surviving expand/collapse and search round-trips untouched.
          const windowKey = `agent:${agent.ID}`;
          const windowCount = visibleCounts[windowKey] ?? INITIAL_WINDOW;

          const toChild = (session: Session): RosterBranchChild<Session> => ({
            id: session.ID,
            title: session.Title,
            time: session.LastActivityAt,
            live: session.ArchivedAt === LIVE_THREAD_ZERO_TIME,
            busy: runningSessions.has(session.ID),
            active: session.ID === activeSessionID,
            source: session,
          });

          return (
            // One branch per agent (refine-roster-session-history tasks
            // 4.1–4.4), rendered through the SHARED branch component
            // (add-group-threads task 4.1, design D7): the two-line roster
            // row (avatar, name, preview / presence word, presence dot)
            // with its disclosure chevron beside the dot (D1 — dot
            // inboard, chevron outboard), and the session branch revealing
            // beneath it — the same grammar the group rows render.
            <RosterBranch<Session>
              key={agent.ID}
              testPrefix="agent"
              metaPrefix="session"
              childOdPrefix="chat-session"
              id={agent.ID}
              displayName={agent.Name || agent.ID}
              noun="sessions"
              row={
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
                    // The avatar reads at 28px (refine-roster-space-search
                    // design D2) to hold the taller two-line row.
                    <AgentAvatar
                      id={agent.ID}
                      avatar={agent.Avatar}
                      size={28}
                    />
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
                      // corner keeps the dot INBOARD (D1): the chevron sits
                      // outboard of it as the row's absolute sibling in the
                      // shared branch.
                      <StatusDot
                        status={presence === "working" ? "running" : "warn"}
                        live={presence === "working" && !reducedMotion}
                      />
                    ) : undefined
                  }
                  onClick={() => void selectAgent(agent.ID)}
                />
              }
              live={liveChildren.map(toChild)}
              archived={archived.map(toChild)}
              allowLiveDelete
              reducedMotion={reducedMotion}
              untitledLabel="Untitled session"
              deleteTitle="Delete session"
              loadMoreLabel="Load more sessions"
              windowCount={windowCount}
              onLoadMore={(): void => bumpWindow(windowKey)}
              expanded={expanded}
              onToggle={(): void => toggleAgentBranch(agent.ID)}
              onChildClick={(child: RosterBranchChild<Session>): void => {
                // Explicit landing (design D4): the session id rides the
                // call — the live child returns the conversation to the
                // live thread, an archived child opens it read-only —
                // because the listing includes archived rows and the bare
                // agent call would resolve the newest row instead.
                void selectAgent(agent.ID, child.id);
              }}
              onChildDelete={(child: RosterBranchChild<Session>): void => {
                setDeleting({ kind: "agent", session: child.source });
              }}
            />
          );
        })}
        {searching && roster.length === 0 && visibleGroups.length === 0 && (
          <p className="px-2.5 py-1.5 text-[12px] text-muted">
            No matching agents or groups
          </p>
        )}
        {!searching && agents.length === 0 && (
          <p className="px-2.5 py-1.5 text-[12px] text-muted">No agents yet</p>
        )}
        {/* Groups (add-agent-groups design D9, task 5.1): the group
            conversations beside the agent roster rows — the same row body
            (SideRow, title-or-name) under the SAME branch grammar the
            agent rows render, one shared implementation (add-group-threads
            task 4.1, design D7): the busy dot rides the trailing corner
            beside the disclosure chevron (dot inboard, chevron outboard,
            matching the agent rows), and expanding lists the group's
            threads — the live chapter pinned first with its accent dot
            (pulsing on the group's EXISTING busy machinery while a group
            turn runs) and a `now` marker, then the archived chapters
            most-recent-first with their chapter times and the hover
            delete. The row stays SINGLE-LINE — the agents' preview grammar
            does not apply to it. Clicks land explicitly: the row body and
            the live child open the group conversation on its live thread
            through openGroup; an archived child opens that chapter
            read-only through openGroupThread. Opening one swaps the whole
            conversation surface. The header renders bare: its old "+"
            moved to the Sessions header's create choice (refine-roster-
            space-search design D4), so group creation is reachable before
            any group exists from there. The section gate (refine-roster-
            space-search design D3): not searching keeps today's gate
            exactly — zero agents hide the whole section; while searching
            the header renders regardless of it, so a section whose rows
            all fail the filter collapses to its header, and the rows
            render only when the filtered list has them. */}
        {(searching || agents.length > 0) && (
          <>
            <SectionLabel>Groups</SectionLabel>
            {visibleGroups.length > 0 && (
              <div className="pb-1" data-testid="group-list">
                {visibleGroups.map((group: AgentGroup): ReactElement => {
                  const busy = busyGroups.has(group.ID);

                  // The group's thread branch (add-group-threads tasks
                  // 3.1/4.1, design D7): derived from the store's
                  // `groupThreads` listing the same way the agent branch
                  // derives from `sessions` — the live chapter found by
                  // its zero ArchivedAt, the archived ones in the
                  // listing's own most-recent-first order, nothing
                  // re-sorted here. An unlisted group renders an empty
                  // branch until the expand-time fetch lands.
                  const threads = groupThreads[group.ID] ?? [];
                  const liveThread =
                    threads.find(
                      (t: AgentGroupThread): boolean =>
                        t.ArchivedAt === LIVE_THREAD_ZERO_TIME
                    ) ?? null;
                  const archivedThreads = threads.filter(
                    (t: AgentGroupThread): boolean =>
                      t.ArchivedAt !== LIVE_THREAD_ZERO_TIME
                  );

                  const expanded =
                    expandedBranch?.kind === "group" &&
                    expandedBranch.id === group.ID;

                  const windowKey = `group:${group.ID}`;
                  const windowCount = visibleCounts[windowKey] ?? INITIAL_WINDOW;

                  const toChild = (
                    thread: AgentGroupThread
                  ): RosterBranchChild<AgentGroupThread> => ({
                    id: thread.ID,
                    title: thread.Title,
                    time: thread.CreatedAt,
                    live: thread.ArchivedAt === LIVE_THREAD_ZERO_TIME,
                    busy,
                    active:
                      thread.ArchivedAt === LIVE_THREAD_ZERO_TIME
                        ? // The live chapter is the viewed one while the
                          // group conversation is open on its live view —
                          // an archived browse (the marker below) tints
                          // that chapter instead.
                          viewedGroupThreadID === null &&
                          activeGroupID === group.ID
                        : viewedGroupThreadID === thread.ID,
                    source: thread,
                  });

                  return (
                    <RosterBranch<AgentGroupThread>
                      key={group.ID}
                      testPrefix="group"
                      metaPrefix="group"
                      childOdPrefix="chat-group-thread"
                      id={group.ID}
                      displayName={group.Title || group.Name}
                      noun="threads"
                      row={
                        <SideRow
                          odId={`chat-group-${group.ID}`}
                          active={group.ID === activeGroupID}
                          label={group.Title || group.Name}
                          icon={
                            <span className="flex size-[18px] items-center justify-center rounded-md bg-[color-mix(in_oklab,var(--fg)_8%,transparent)] text-muted">
                              <Users aria-hidden="true" className="size-3" />
                            </span>
                          }
                          right={
                            busy ? (
                              // The busy dot rides the trailing corner
                              // beside the chevron (the roster spec): the
                              // same running dot the row always carried,
                              // in SideRow's trailing slot like the agent
                              // rows' presence dot — inboard of the
                              // outboard chevron the shared branch adds.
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
                          // The row body opens the group conversation on
                          // its LIVE thread (the expansion spec) — the
                          // same landing the live child takes.
                          onClick={() => void openGroup(group.ID)}
                        />
                      }
                      live={liveThread ? [toChild(liveThread)] : []}
                      archived={archivedThreads.map(toChild)}
                      reducedMotion={reducedMotion}
                      untitledLabel="Untitled chapter"
                      deleteTitle="Delete thread"
                      loadMoreLabel="Load more threads"
                      windowCount={windowCount}
                      onLoadMore={(): void => bumpWindow(windowKey)}
                      expanded={expanded}
                      onToggle={(): void => toggleGroupBranch(group.ID)}
                      onChildClick={(
                        child: RosterBranchChild<AgentGroupThread>
                      ): void => {
                        // Explicit landing (the expansion spec): the live
                        // child returns the conversation to the live
                        // thread; an archived child opens that chapter's
                        // transcript read-only.
                        if (child.live) void openGroup(group.ID);
                        else void openGroupThread(group.ID, child.id);
                      }}
                      onChildDelete={(
                        child: RosterBranchChild<AgentGroupThread>
                      ): void => {
                        setDeleting({
                          kind: "group",
                          groupID: group.ID,
                          thread: child.source,
                        });
                      }}
                    />
                  );
                })}
              </div>
            )}
          </>
        )}
      </div>
      {deleting && (
        // The delete confirmation (task 4.3, design D7): the app's shared
        // dialog guards every archived child's delete — the agent
        // sessions' and, since add-group-threads, the group chapters'
        // alike (each kind keeps its own dialog voice and testids). Confirm
        // drives the store's delete (the row simply disappears on
        // success); a backend refusal — the group's live thread refuses —
        // leaves the row in place and is announced as a danger toast.
        // Cancel/dismiss leaves everything unchanged.
        <ConfirmDialog
          title={deleting.kind === "agent" ? "Delete session?" : "Delete thread?"}
          testId={
            deleting.kind === "agent"
              ? "confirm-delete-session"
              : "confirm-delete-thread"
          }
          confirmTestId={
            deleting.kind === "agent"
              ? "btn-confirm-delete-session"
              : "btn-confirm-delete-thread"
          }
          cancelTestId={
            deleting.kind === "agent"
              ? "btn-cancel-delete-session"
              : "btn-cancel-delete-thread"
          }
          onConfirm={confirmDelete}
          onClose={() => setDeleting(null)}
        >
          <p className="text-[13px] text-muted">
            “{
              deleting.kind === "agent"
                ? deleting.session.Title || "Untitled session"
                : deleting.thread.Title || "Untitled chapter"
            }” and its transcript will be removed. This cannot be undone.
          </p>
        </ConfirmDialog>
      )}
      {creatingGroup && (
        // The create-group dialog (spec "Create a group with members"): the
        // pane hosts the app's dialog shell itself. On success the store has
        // already opened the created conversation, so onClosed just drops
        // the dialog; cancel/dismiss leaves nothing behind.
        <GroupSettingsPane create onClosed={() => setCreatingGroup(false)} />
      )}
      {creatingAgent && (
        // The New agent choice (refine-roster-space-search design D4): the
        // agents menu's create wizard, mounted directly — the app's default
        // chunking already bundles the agents feature (App.tsx imports the
        // view statically), so the import drags nothing new into the chat
        // surface. On success the wizard hands over the created row (or the
        // failed-generation row) and the nav store's openChat lands its
        // chat; cancel/dismiss leaves nothing behind.
        <CreateAgentModal
          agents={agents}
          onClose={() => setCreatingAgent(false)}
          onCreated={(agent: Agent): void => openChat(agent.ID)}
        />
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
