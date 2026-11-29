/**
 * The speaking header (refine-main-chat-surface task 1.2, spec chat-view
 * "Speaking header"): the bar above the transcript carries the conversation's
 * identity — the agent's avatar beside the conversation's title (the active
 * session's, with the sessions rail's "Untitled session" convention; the
 * agent's name only before any session exists; the open group's title, or
 * its name when untitled — add-agent-groups design D9) — and a live status
 * word derived from the store's ONE turn-phase derivation (design D1,
 * `activeTurnPhase`): `working…` while a turn is in flight, `waiting for
 * you` while the turn is parked on a pending approval, and NO word when
 * idle. The word maps the same phase the roster's presence words read, so
 * the header and the rail cannot disagree. The running word's pulse (the
 * kit StatusDot's od-live primitive) flattens under reduced motion via
 * useReducedMotion — the warn dot of a parked turn never pulses (the turn
 * is paused on the user, not progressing). No configuration affordances —
 * model and effort live in the composer's pill — and the far right hosts
 * the right sidebar's toggle: the sidebar hides entirely when minimized, so
 * the header is its only affordance. With a group open the header still
 * carries the member roster as a stacked avatar row (GroupAvatarStack,
 * round 8), green-ringing members whose task is currently running. An
 * ARCHIVED session being browsed read-only (refine-roster-session-history
 * design D4) names itself in the header: the session title rides under an
 * Archived chip and the presence word is suppressed — a dead thread has no
 * live phase to announce. The same treatment reaches the group surface
 * (add-group-threads task 4.2): while an archived group chapter is browsed,
 * the header names the thread (its Title, or the quiet untitled placeholder
 * — the agent side's "Untitled session" convention, thread-flavored) with
 * the Archived chip and no status word; live keeps the group header
 * unchanged (group Title-or-Name).
 *
 * Drag carriers: the header is the chat column's slice of the invisible
 * titlebar band (styles.css title-bar drag) — pt-6 keeps the interactive
 * toggle below the native 25px band (main.go), and the title re-opts into
 * dragging via the carrier's `> h1` rule, so the title element must stay a
 * DIRECT child of the carrier (no wrapper between them). The avatar and the
 * status word are plain children and never drag handles. Plain flow layout
 * — nothing overlays the transcript, so the header cannot intercept its
 * clicks. All colors ride the ported tokens, so both themes re-skin without
 * a re-render.
 */
import type { ReactElement } from "react";
import { PanelRightClose, PanelRightOpen } from "lucide-react";

import type {
  Agent,
  AgentGroup,
  AgentGroupMember,
  AgentGroupTask,
  AgentGroupThread,
  Session,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import { AgentAvatar, IconButton } from "../../../components";
import { Chip } from "../../../components/ui/Chip";
import { StatusDot } from "../../../components/ui/StatusDot";
import { usePanelStore, type PanelStoreState } from "../../panel/store";
import { GroupAvatarStack } from "../../groups/GroupAvatarStack";
import {
  activeTurnPhase,
  useChatStore,
  type ExtendedChatStore,
} from "../store";
import type { ChatStore } from "../types";
import { useReducedMotion } from "../tools/useReducedMotion";

/**
 * The zero time as the bindings marshal a Go time.Time — the same grammar
 * the store slice and SessionRail's live/archived joins match on: a live
 * thread row reads it, an archived row's ArchivedAt is stamped.
 */
const LIVE_THREAD_ZERO_TIME = "0001-01-01T00:00:00Z";

export function ChatHeader(): ReactElement {
  const agents = useChatStore((s: ChatStore) => s.agents);
  const sessions = useChatStore((s: ChatStore) => s.sessions);
  const groups = useChatStore((s: ChatStore) => s.groups);
  const groupMembers = useChatStore((s: ChatStore) => s.groupMembers);
  const groupTasks = useChatStore((s: ChatStore) => s.groupTasks);
  const activeAgentID = useChatStore((s: ChatStore) => s.activeAgentID);
  const activeSessionID = useChatStore((s: ChatStore) => s.activeSessionID);
  const activeGroupID = useChatStore((s: ChatStore) => s.activeGroupID);
  // The archived chapter read-only in the open group (add-group-threads
  // task 4.2): the marker names the viewed thread; its row resolves from the
  // per-group listing (the viewed-thread recipe).
  const groupThreads = useChatStore(
    (s: ExtendedChatStore) => s.groupThreads
  );

  const viewedGroupThreadID = useChatStore(
    (s: ExtendedChatStore) => s.viewedGroupThreadID
  );
  // Collapse lives in the panel kit's store now (add-panel-host D5): the
  // toggle stays the bar's only affordance, but the flag is host view
  // state, and the store's open() auto-restores a collapsed bar.
  const collapsed = usePanelStore((s: PanelStoreState) => s.collapsed);
  const setCollapsed = usePanelStore((s: PanelStoreState) => s.setCollapsed);
  // The word's pulse reads the OS motion preference live (useReducedMotion
  // precedent); jsdom and motionless hosts read as motion allowed.
  const reducedMotion = useReducedMotion();

  const agent = agents.find((a: Agent) => a.ID === activeAgentID) ?? null;

  const session =
    sessions.find((s: Session) => s.ID === activeSessionID) ?? null;

  // The archived read-only open (refine-roster-session-history design D4):
  // the viewed row is stamped — the header names it with the chip and drops
  // the presence word (a group open leaves activeSessionID null, so the
  // group surface can never read as archived).
  const archived =
    session !== null && session.ArchivedAt !== LIVE_THREAD_ZERO_TIME;

  const group = groups.find((g: AgentGroup) => g.ID === activeGroupID) ?? null;

  // The group archived chapter's row (add-group-threads task 4.2): the
  // viewed marker resolves against the group's listing — the same recipe
  // the rail's expansion reads. A marker whose row is missing (a listing
  // not yet fetched) keeps the group title; the chip rides the marker
  // itself, so the read-only posture never reads as live.
  const viewedGroupThread =
    group !== null && viewedGroupThreadID !== null
      ? (groupThreads[group.ID]?.find(
          (t: AgentGroupThread): boolean => t.ID === viewedGroupThreadID
        ) ?? null)
      : null;

  // The group archived read-only open (task 4.2): the marker is set —
  // the header names the chapter and drops the status word (a dead
  // chapter has no live phase to announce).
  const groupArchived = group !== null && viewedGroupThreadID !== null;

  // The stack's inputs ride the same live slices the transcript and the
  // right bar's island read: the roster from the member rows, the running
  // set from the in-flight task rows' owners (the store scopes groupTasks
  // to the open group — the GroupActivity convention). A member is
  // "working" only while a dispatch is in flight; queued stays surface.
  const roster = group
    ? groupMembers
        .map(
          (m: AgentGroupMember): Agent | null =>
            agents.find((a: Agent) => a.ID === m.AgentID) ?? null
        )
        .filter((a: Agent | null): a is Agent => a !== null)
    : [];

  const runningIDs = new Set(
    groupTasks.flatMap((t: AgentGroupTask): string[] =>
      t.State === "running" && t.OwnerAgentID !== null ? [t.OwnerAgentID] : []
    )
  );

  // The header leads with the conversation's title — the sessions rail's
  // "Untitled session" convention covers a session that has not been titled
  // yet (the archived chapter's placeholder is the thread-flavored sibling),
  // the group's Title-or-Name convention covers a group (design D9) unless
  // an archived chapter is browsed, which names the chapter (task 4.2) —
  // and only falls back to the agent's name before any session exists.
  const title = group
    ? viewedGroupThread
      ? viewedGroupThread.Title || "Untitled thread"
      : (group.Title || group.Name)
    : session
      ? session.Title || "Untitled session"
      : (agent?.Name ?? "");

  // The speaking word (design D1): the ONE derivation, straight from the
  // store — nothing derived locally. The selector returns a primitive, so
  // streaming churn rewrites the entries and re-derives the same phase
  // without a re-render; only a phase flip repaints the word.
  const phase = useChatStore((s: ExtendedChatStore) => activeTurnPhase(s));

  return (
    <div
      // Title-bar carrier (styles.css title-bar drag): the pt-6 padding
      // holds the chat column's slice of the invisible-titlebar band, and
      // the session title stays a drag target via the > h1 rule — the h1
      // must remain a direct child of this element.
      className="titlebar-drag flex shrink-0 items-center gap-2 border-b border-line bg-surface px-3 py-1.5 lg:pt-6"
      data-testid="chat-header"
    >
      {agent !== null && (
        <span className="flex shrink-0" data-testid="chat-header-avatar">
          <AgentAvatar id={agent.ID} avatar={agent.Avatar} size={20} />
        </span>
      )}
      <h1
        className="min-w-0 truncate font-display text-[13px] font-semibold text-fg"
        data-testid="chat-header-session-title"
      >
        {/* The task's new-convention handle rides the text itself; the legacy
            chat-header-session-title stays on the h1 (the pinned
            ChatHeaderGroups suite queries it, and the h1 keeps its drag
            carrier role) — one text, two handles. */}
        <span data-testid="chat-header-title">{title}</span>
      </h1>
      {(archived || groupArchived) && (
        // The read-only posture's chip (spec chat-view "Archived session
        // browsing"; the group chapter rides the same treatment,
        // add-group-threads task 4.2): the kit's metadata pill right after
        // the title.
        <Chip testId="chat-header-archived-chip">Archived</Chip>
      )}
      {!archived && !groupArchived && phase !== "idle" && (
        <span
          className="flex shrink-0 items-center gap-1.5 text-[11px] text-muted"
          data-testid="chat-header-status"
        >
          {/* Working: the dot pulses while motion is allowed; waiting: the
              warn dot sits still — the turn is paused on the user. */}
          <StatusDot
            status={phase === "working" ? "running" : "warn"}
            live={phase === "working" && !reducedMotion}
          />
          <span>{phase === "working" ? "working…" : "waiting for you"}</span>
        </span>
      )}
      {group !== null && roster.length > 0 && (
        <GroupAvatarStack roster={roster} runningIDs={runningIDs} />
      )}
      <div className="ms-auto flex items-center gap-2">
        <IconButton
          label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
          size="sm"
          testId="btn-toggle-sidebar"
          icon={
            collapsed ? (
              <PanelRightOpen aria-hidden="true" className="size-4" />
            ) : (
              <PanelRightClose aria-hidden="true" className="size-4" />
            )
          }
          onClick={(): void => setCollapsed(!collapsed)}
        />
      </div>
    </div>
  );
}
