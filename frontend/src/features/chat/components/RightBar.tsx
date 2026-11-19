/**
 * Right bar (add-panel-host, designs D5–D7): the chat feature's wrapper
 * around the panel kit's host. The kit (`features/panel`) owns the shell —
 * the collapsible aside, the tab strip with the pinned home entry, the
 * resize handle, the width preference — and the tab state (design D3: the
 * panel store replaced the chat store's `panelTabs` slice and its six reset
 * sites). Chat owns the HOME content and supplies it as one element that
 * renders in BOTH places it appears (design D5's shared-element rule, from
 * merge-right-bar-previews D3 / add-pinned-identity-tab D3): the zero-tab
 * island and, while tabs are open, the pinned home entry's view inside the
 * shell — one element, so the two surfaces cannot drift.
 *
 * The home content (merge-right-bar-previews D1, add-knowledge-corpus): the
 * session identity — the active agent's avatar + name and the session's
 * EFFECTIVE model (the session's override when set, else the agent's
 * configured model, effort appended, provider display name resolved from
 * settings) plus the Knowledge opener. The opener swaps the home element for
 * the knowledge browsing panel in place (bar-local `browsingKnowledge`
 * state, unchanged by this change); activating a document opens its preview
 * tab through the panel store's `open`, which takes the active surface from
 * home — and the browsing state, which never persists across that boundary.
 * The identity avatar is also the session's live face
 * (add-live-agent-avatar design D8): the useLiveAvatar hook runs above the
 * early returns so its outcome seen-ref outlives the avatar instance across
 * identity ↔ preview swaps, and the identity content forwards its props as
 * `live`.
 *
 * Group sessions (round 6, design D5): the open group's island — title-or-
 * name, the roster at a glance, and the settings entry the header no longer
 * hosts — becomes the home element with `tabsEnabled={false}`, reproducing
 * today's behavior where a group session suppresses the tab surface
 * entirely; the pane is bar-local view state (the GroupSettingsPane pattern:
 * the pane hosts its own ModalShell, the island keeps only open-state).
 *
 * The scope key (design D3): ONE effect derives
 * `${agentID}:${sessionID}:${groupID}` and hands it to the panel store's
 * `setScopeKey` — a change sweeps the session-scoped tabs (every chat kind)
 * and falls back to home, replacing the chat store's six per-reset-site
 * `panelTabs: []` writes. A null id formats as the empty segment, so
 * "no session yet" and "session left" derive the same key consistently.
 *
 * Tab ids and the pinned entry's grammar are the kit's (`panel-tab-*`,
 * `panel-identity-tab`, `panel-tabs`, `panel-content`, `panel-surface`,
 * `sidebar-resize`, `chat-right-bar` — preserved verbatim, design D7); the
 * home content keeps its own testids (`sidebar-agent-name`, `sidebar-model`,
 * `knowledge-opener`, `sidebar-group-name`, `sidebar-group-members`,
 * `group-settings-opener`).
 */
import { useEffect, useState } from "react";
import type { ReactElement } from "react";
import { Users } from "lucide-react";

import type {
  Agent,
  AgentGroup,
  AgentGroupMember,
  Session,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type { ProviderView } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import { AgentAvatar } from "../../../components";
import type { KnowledgeDocument } from "../../../lib/client";
import { PanelHost } from "../../panel/PanelHost";
import { usePanelStore, type PanelStoreState } from "../../panel/store";
import { GroupSettingsPane } from "../../groups/GroupSettingsPane";
import { shortModelName } from "../format";
import { useLiveAvatar } from "../run/useLiveAvatar";
import { useChatStore } from "../store";
import type { ChatStore } from "../types";
import { knowledgeDocTab } from "../types";
import { KnowledgePanel } from "./KnowledgePanel";

export function RightBar(): ReactElement | null {
  const agents = useChatStore((s: ChatStore) => s.agents);
  const providers = useChatStore((s: ChatStore) => s.providers);
  const sessions = useChatStore((s: ChatStore) => s.sessions);
  const activeAgentID = useChatStore((s: ChatStore) => s.activeAgentID);
  const activeSessionID = useChatStore((s: ChatStore) => s.activeSessionID);
  const activeGroupID = useChatStore((s: ChatStore) => s.activeGroupID);
  const groups = useChatStore((s: ChatStore) => s.groups);
  const groupMembers = useChatStore((s: ChatStore) => s.groupMembers);

  // The panel kit's store (design D3): the bar needs only the active-surface
  // flag (the home element's browsing reset), the open action (the knowledge
  // doc activations), and the scope-key setter. PanelHost subscribes to the
  // rest of the shell state itself.
  const homeActive = usePanelStore((s: PanelStoreState) => s.activeID === null);
  const openTab = usePanelStore((s: PanelStoreState) => s.open);
  const setScopeKey = usePanelStore((s: PanelStoreState) => s.setScopeKey);

  // The ONE scope key (design D3): replaces the chat store's six
  // `panelTabs: []` reset sites (session switch, fresh chat, agent-with-no-
  // sessions clear, group open, post-delete clear). Sweeping runs through
  // the store, so a changed key returns the bar to home; re-deriving the
  // same key is a no-op there.
  useEffect((): void => {
    setScopeKey(
      `${activeAgentID ?? ""}:${activeSessionID ?? ""}:${activeGroupID ?? ""}`
    );
  }, [setScopeKey, activeAgentID, activeSessionID, activeGroupID]);

  // The open group (round 6): the bar's second identity — a group island
  // with the roster at a glance and the settings entry the header no longer
  // hosts. Null with no group open; the agent branches below then run.
  const group =
    activeGroupID === null
      ? null
      : (groups.find((g: AgentGroup) => g.ID === activeGroupID) ?? null);

  // The group pane is bar-local view state (the GroupSettingsPane pattern:
  // the pane hosts its own ModalShell; the island keeps only open-state).
  const [groupSettingsOpen, setGroupSettingsOpen] = useState(false);

  // The identity face's live props (add-live-agent-avatar design D8): it
  // sits above the home-swap branches — the bar stays mounted across
  // identity ↔ preview swaps (PanelHost never unmounts between them), so
  // the hook's seen-ref persists while only the avatar instance comes and
  // goes.
  const live = useLiveAvatar();

  // The active agent.
  const agent = agents.find((a: Agent) => a.ID === activeAgentID) ?? null;

  // The knowledge browsing state (add-knowledge-corpus): local view state of
  // the home element only. Any preview taking the active surface — a
  // document activation here or a file link elsewhere — yields the bar to
  // the tabs view, and returning to the home surface (pinned entry or last
  // close) never restores the browsing state (it does not persist across
  // that boundary).
  const [browsingKnowledge, setBrowsingKnowledge] = useState(false);

  useEffect((): void => {
    if (!homeActive) setBrowsingKnowledge(false);
  }, [homeActive]);

  const session =
    sessions.find((s: Session) => s.ID === activeSessionID) ?? null;

  // Effective config (merge-right-bar-previews design D1): the session's
  // override when set, else the agent's configured default. The line shows
  // the provider display name + model family — the last `/`-delimited
  // segment (refine-chat-surface-identity D4); the full id lives in the
  // hover title below.
  const model = session?.Model || agent?.Model || "";
  const effort = session?.Effort || agent?.Effort || "";

  const provider = agent
    ? providers.find((p: ProviderView) => p.ID === agent.ProviderID)
    : undefined;

  const modelLine = agent
    ? `${provider ? provider.Name : agent.ProviderID}${model ? `/${shortModelName(model)}` : ""}${effort ? ` · ${effort}` : ""}`
    : "";

  // The identity content shared by every surface the home element appears on
  // (add-pinned-identity-tab D3): the bar's ONE live face (the pinned tab's
  // label is the kit's static text — the strip must never hold a second
  // live face), the name + effective-model lines, the Knowledge opener.
  const identityContent = (agent: Agent): ReactElement => (
    <>
      <AgentAvatar id={agent.ID} avatar={agent.Avatar} size={64} live={live} />
      {/* max-w-full lets the island's shrink-wrapped block truncate instead
          of overflowing the bar (refine-chat-surface-identity D4). */}
      <div className="max-w-full text-center">
        <p
          className="font-display text-base font-semibold"
          data-testid="sidebar-agent-name"
        >
          {agent.Name}
        </p>
        <p
          className="mt-0.5 truncate font-mono text-xs text-muted"
          data-testid="sidebar-model"
          title={model || undefined}
        >
          {modelLine || "No model selected"}
        </p>
      </div>
      <button
        type="button"
        className="mt-1 cursor-pointer rounded-md border border-line px-3 py-1.5 text-[12px] font-medium text-fg2 hover:bg-[color-mix(in_oklab,var(--fg)_6%,transparent)] hover:text-fg"
        data-testid="knowledge-opener"
        onClick={(): void => setBrowsingKnowledge(true)}
      >
        Knowledge
      </button>
    </>
  );

  // The group island's roster (round 6): the member rows resolved to agent
  // rows. Computed beside the home element — the island reads it for the
  // member count and the avatar glance.
  const roster =
    group === null
      ? []
      : groupMembers
          .map(
            (m: AgentGroupMember): Agent | null =>
              agents.find((a: Agent) => a.ID === m.AgentID) ?? null
          )
          .filter((a: Agent | null): a is Agent => a !== null);

  // The home element (design D5): ONE element for both appearances (island
  // and pinned-entry view). Agent sessions swap it between the identity and
  // the knowledge browser in place; group sessions render the group island
  // with the tab surface suppressed (tabsEnabled=false below — today's
  // swallow). No agent and no group: null (the host renders nothing at zero
  // tabs, and the tab shell — reachable only with a stale store — runs
  // without a pinned entry, as before).
  const home: ReactElement | null =
    group !== null ? (
      <div className="flex flex-col items-center gap-3">
        {groupSettingsOpen ? (
          <GroupSettingsPane
            group={group}
            variant="panel"
            onClosed={(): void => setGroupSettingsOpen(false)}
          />
        ) : (
          <>
            <div className="flex size-14 items-center justify-center rounded-full border border-line text-muted">
              <Users aria-hidden="true" className="size-6" />
            </div>
            <div className="max-w-full text-center">
              <p
                className="font-display text-base font-semibold"
                data-testid="sidebar-group-name"
              >
                {group.Title || group.Name}
              </p>
              <p
                className="mt-0.5 font-mono text-xs text-muted"
                data-testid="sidebar-group-members"
              >
                {roster.length} {roster.length === 1 ? "member" : "members"}
              </p>
            </div>
            {roster.length > 0 && (
              <div className="flex max-w-full flex-wrap justify-center gap-1">
                {roster.map((a: Agent) => (
                  <AgentAvatar
                    key={a.ID}
                    id={a.ID}
                    avatar={a.Avatar}
                    size={24}
                  />
                ))}
              </div>
            )}
            <button
              type="button"
              className="mt-1 cursor-pointer rounded-md border border-line px-3 py-1.5 text-[12px] font-medium text-fg2 hover:bg-[color-mix(in_oklab,var(--fg)_6%,transparent)] hover:text-fg"
              data-testid="group-settings-opener"
              onClick={(): void => setGroupSettingsOpen(true)}
            >
              Group settings
            </button>
          </>
        )}
      </div>
    ) : agent !== null ? (
      <div className="flex flex-col items-center gap-3">
        {browsingKnowledge ? (
          <KnowledgePanel
            agentID={agent.ID}
            onOpenDoc={(doc: KnowledgeDocument): void =>
              openTab(knowledgeDocTab(doc))
            }
            onBack={(): void => setBrowsingKnowledge(false)}
          />
        ) : (
          identityContent(agent)
        )}
      </div>
    ) : null;

  // The pinned entry's static label (design D5): the agent's name for agent
  // sessions, the group's title-or-name for group sessions (the entry never
  // shows while the tab surface is suppressed, but the host requires the
  // prop). No agent and no group: an empty label — the host renders no
  // pinned entry without a home.
  const homeTab =
    group !== null
      ? {
          label: group.Title || group.Name,
          ariaLabel: group.Title || group.Name,
        }
      : { label: agent?.Name ?? "", ariaLabel: agent?.Name ?? "" };

  // The kit's host (design D5/D6): every shell state — island, strip +
  // renderer, collapse fold, resize handle, the default width preference
  // (`buddies.chatSidebarWidth`) — mounts from here.
  return (
    <PanelHost home={home} homeTab={homeTab} tabsEnabled={group === null} />
  );
}
