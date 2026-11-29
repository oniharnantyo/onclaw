/**
 * Chat menu (tasks 9.1–9.5): transcript, queued-message stack, composer, the
 * floating run card, and the single collapsible right bar (design D1). The
 * bar's empty state is the session identity (agent + effective model);
 * opening a preview swaps the same column in place to the tabbed preview
 * surface — never two columns. Layout is pure composition — all state
 * (sessions, entries, turn lifecycle, queue, usage) lives in the feature
 * store, so unmounting any part (e.g. collapsing the bar) can never
 * interrupt an in-flight turn. The session layer left the chat surface
 * (redesign-shell-layout) and now mounts INSIDE the content island as its
 * left column (the shell composes rail + this view); the right bar hides
 * entirely when minimized — its toggle lives in the chat header. The column
 * itself is the drag-and-drop attachment surface: the assistant-ui dropzone
 * wraps it (add-chat-drag-drop-attachments D1) and dropped files ride the
 * same adapter lanes as the picker.
 *
 * Below md the Sessions island is hidden and a compact header (agent +
 * session select + new) takes over its job, so no fixed rail can push the
 * transcript off-screen (design.md responsive grammar).
 */
import { useEffect } from "react";
import type { ChangeEvent, ReactElement } from "react";
import { Plus } from "lucide-react";

import { ComposerPrimitive } from "@assistant-ui/react";

import type {
  Agent,
  Session,
} from "../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import { EmptyState, IconButton } from "../../components";
import { client } from "../../lib/client";
import type { SchedulesChangedEvent } from "../../lib/events";
import { useNavStore } from "../../stores/nav";
import type { ChatStore } from "./types";
import {
  connectGroups,
  connectRunningSessions,
  useChatStore,
  type ExtendedChatStore,
} from "./store";
import { ChatRuntimeProvider } from "./runtime/ChatRuntimeProvider";
import { useFocusReport } from "./useFocusReport";
import { ChatHeader } from "./components/ChatHeader";
import { RightBar } from "./components/RightBar";
import { ArchivedGroupThreadBanner } from "./composer/ArchivedGroupThreadBanner";
import { ArchivedSessionBanner } from "./composer/ArchivedSessionBanner";
import { ChatComposer } from "./composer/ChatComposer";
import { ChatThread } from "./thread/ChatThread";

/**
 * The zero time as the bindings marshal a Go time.Time — the same zero-check
 * grammar the store slice and SessionRail's live/archived joins match on.
 */
const LIVE_THREAD_ZERO_TIME = "0001-01-01T00:00:00Z";

/** Mobile stand-in for the session rail (below md). */
function MobileSessionBar(): ReactElement {
  const agents = useChatStore((s: ChatStore) => s.agents);
  const sessions = useChatStore((s: ChatStore) => s.sessions);
  const activeAgentID = useChatStore((s: ChatStore) => s.activeAgentID);
  const activeSessionID = useChatStore((s: ChatStore) => s.activeSessionID);
  const selectSession = useChatStore((s: ChatStore) => s.selectSession);
  const newChat = useChatStore((s: ChatStore) => s.newChat);

  return (
    <div
      className="glass-panel mx-3 mt-3 flex items-center gap-2 rounded-lg border border-line bg-surface px-3 py-2 md:hidden"
      data-testid="chat-mobile-bar"
    >
      {agents.find((a: Agent) => a.ID === activeAgentID)?.Name && (
        <span className="font-display text-sm font-semibold">
          {agents.find((a: Agent) => a.ID === activeAgentID)?.Name}
        </span>
      )}
      <select
        className="h-8 min-w-0 flex-1 rounded-md border border-line bg-surface px-2 text-[13px] text-fg2 focus:border-accent"
        aria-label="Session"
        value={activeSessionID ?? ""}
        onChange={(e: ChangeEvent<HTMLSelectElement>) =>
          void selectSession(e.target.value)
        }
      >
        {sessions.length === 0 && <option value="">No sessions yet</option>}
        {sessions.map((session: Session) => (
          <option key={session.ID} value={session.ID}>
            {session.Title || "Untitled session"}
          </option>
        ))}
      </select>
      <IconButton
        label="New chat"
        size="sm"
        icon={<Plus aria-hidden="true" className="size-4" />}
        disabled={!activeAgentID}
        onClick={() => void newChat()}
      />
    </div>
  );
}

export default function ChatView(): ReactElement {
  const init = useChatStore((s: ChatStore) => s.init);
  const agents = useChatStore((s: ChatStore) => s.agents);

  // The archived fence (refine-roster-session-history design D4, tasks
  // 5.1/5.2): when the viewed session row is stamped the composer area is
  // REPLACED by the archived banner — no input element at all, so a send can
  // never target the archived thread from the surface. A group open leaves
  // activeSessionID null, so the group surface never reads as archived.
  const sessions = useChatStore((s: ChatStore) => s.sessions);
  const activeSessionID = useChatStore((s: ChatStore) => s.activeSessionID);

  const viewedArchived =
    activeSessionID !== null &&
    (sessions.find((s: Session) => s.ID === activeSessionID)
      ?.ArchivedAt ?? LIVE_THREAD_ZERO_TIME) !== LIVE_THREAD_ZERO_TIME;

  // The group archived fence (add-group-threads task 4.2): while an archived
  // group chapter is browsed read-only, the composer area is REPLACED by the
  // group banner — same structural fence as the agent side above; a group
  // open leaves activeSessionID null, so the two fences cannot co-occur.
  const viewedGroupThreadID = useChatStore(
    (s: ExtendedChatStore) => s.viewedGroupThreadID
  );

  const chatTarget = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.chatTarget
  );

  // Mount consumes a target set from another menu; a target set while the
  // view is already open (the composer's agent picker, task 2.3) re-runs
  // init, which consumes it and switches the conversation context. With no
  // target init() is idempotent, so the extra run is a no-op.
  useEffect(() => {
    void init();
  }, [init, chatTarget]);

  // A background schedule fire creates a session for its agent (add-scheduler
  // design D10); the event refetches the all-agents list through the store
  // (add-grouped-session-rail design D1: the argument only labels the fire —
  // every group's count updates) so the session appears in the rail without
  // a reload. The subscription rides the chat feature's root component — the
  // store itself is module-level, and the view is the feature's mounting
  // surface.
  useEffect(
    (): (() => void) =>
      client.events.onSchedulesChanged((event: SchedulesChangedEvent): void => {
        void useChatStore.getState().refreshSessions(event.agentId);
      }),
    []
  );

  // The rail's running dots fold the backend's turns:changed channel and a
  // window-focus re-query (add-grouped-session-rail design D2/D3, risk
  // table "dots self-heal"). Like the schedules subscription above, this
  // wiring rides the feature root: the store module stays free of
  // import-time side effects.
  useEffect((): (() => void) => connectRunningSessions(), []);

  // The groups surfaces ride their own wiring (add-agent-groups design D9):
  // groups:changed refetches the list, and each group's event channel feeds
  // the rail's busy dots plus the open group's transcript and task rows.
  useEffect((): (() => void) => connectGroups(), []);

  // The notifications engine's focus mirror (add-desktop-notifications D3,
  // task 6.2): the feature root reports the active session/group context on
  // mount and every selection change, so foreground suppression tracks what
  // is actually on screen. Observes only — no send/render logic here.
  useFocusReport();

  if (agents.length === 0) {
    return (
      <div
        className="flex h-full min-w-0 flex-1 items-center justify-center p-6"
        data-testid="chat-view"
      >
        <EmptyState
          title="No agents yet"
          description="Create an agent in the Agents menu to start chatting."
        />
      </div>
    );
  }

  return (
    <div
      className="relative flex h-full min-w-0 flex-1"
      data-testid="chat-view"
    >
      <ChatRuntimeProvider>
        {/* The column wrapped in the library's dropzone (design D1/D3): the
            primitive owns the dragenter/leave latch and maps dropped files
            onto the same aui.composer.addAttachment entry the paperclip and
            paste use — no bespoke handlers, and never Wails' native drag-drop
            layer (its overlay swallows the HTML5 events; HTML5
            dataTransfer.files is the carrier). The latch surfaces as
            data-dragging on this element, which drives the hint pill below
            and the composer's ring (ChatComposer) through the group class. */}
        <ComposerPrimitive.AttachmentDropzone asChild>
          <div
            className="group relative flex min-w-0 flex-1 flex-col bg-bg"
            data-testid="chat-dropzone"
          >
            <MobileSessionBar />
            <ChatHeader />
            <ChatThread />
            {/* The composer area's archived fences: viewing an archived
                session (refine-roster-session-history design D4) or an
                archived group chapter (add-group-threads task 4.2) REPLACES
                the composer with its banner — the input element does not
                exist in the tree, it is not disabled. */}
            {viewedArchived ? (
              <ArchivedSessionBanner />
            ) : viewedGroupThreadID !== null ? (
              <ArchivedGroupThreadBanner />
            ) : (
              <ChatComposer />
            )}
            {/* Drag-over affordance: pointer-events-none in both states, so
                it can never swallow the drop it announces; opacity-only
                transition keeps the reduced-motion toggle a no-op. */}
            <div
              aria-hidden="true"
              className="pointer-events-none absolute inset-0 z-20 flex items-center justify-center"
              data-testid="drop-hint"
            >
              <span className="rounded-full border border-line bg-surface px-4 py-2 text-sm text-fg2 shadow-lg opacity-0 transition-opacity group-data-[dragging=true]:opacity-100">
                Drop files to attach
              </span>
            </div>
          </div>
        </ComposerPrimitive.AttachmentDropzone>
        <RightBar />
      </ChatRuntimeProvider>
    </div>
  );
}
