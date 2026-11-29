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
 * The home content (refine-right-bar-agent-home design D1): the agent's ONE
 * surface — an identity header (the live 64px avatar, the name, the
 * description line, and the session's EFFECTIVE model: the session's
 * override when set, else the agent's configured model, effort appended,
 * provider display name resolved from settings) followed by the four
 * self-fetching sections (Schedules, Skills, Knowledge, Files/Computer) and
 * the Configure door, stacked in one scrollable column. Each section fetches
 * and fails on its own (design D4's isolation, built into the sections): a
 * failed listing renders that section's error line and never blanks the
 * stack. The knowledge browse affordance lives in the Knowledge section's
 * header (design D5 — the `knowledge-opener` testid survives there); the
 * browsing swap and its reset are the section's own view state now.
 *
 * The effective-config carrier (design D1, inherited from add-buddy-panel):
 * the header's model · effort line reads the session's override fields when
 * set, else the agent's configured defaults — while the home is scoped to
 * the agent, the store's active session row IS the agent's own thread, so
 * the plain active-session read is the agent-carrier read (never the
 * composer's override state).
 *
 * The identity avatar is also the session's live face (add-live-agent-avatar
 * design D8): the useLiveAvatar hook runs above the early returns so its
 * outcome seen-ref outlives the avatar instance across surface swaps, and
 * the identity avatar remains the transcript's ONLY live avatar instance.
 *
 * The Configure door (refine-right-bar-agent-home design D4): a quiet entry
 * after the section stack; activating it renders AgentConfigPane IN PLACE
 * (no modal) via bar-local `configuring` state — the group pane's precedent.
 * The pane's Done (its `onClose`, now provided) restores the home; its save
 * bubbles through the chat store's `updateAgent` so the header re-derives
 * (task 6.4); its delete flows through the existing sweep — `init()` re-runs
 * the fresh all-agents list whose generalized workspace-file sweep closes
 * the dead agent's tabs — and the home renders null until another roster
 * row is picked. Any scope move (agent or group) drops the pane: its drafts
 * hydrate from the `agent` prop once at mount, so a re-scoped home must not
 * carry them across (the browsing state's old never-persist-across-boundary
 * rule).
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
 * "no session yet" and "session left" derive the same key consistently. The
 * same scope move re-scopes the sections (design D8): each restarts its
 * fetch from the new `agentID` prop.
 *
 * Tab ids and the pinned entry's grammar are the kit's (`panel-tab-*`,
 * `panel-identity-tab`, `panel-tabs`, `panel-content`, `panel-surface`,
 * `sidebar-resize`, `chat-right-bar` — preserved verbatim, design D7); the
 * home content keeps its own testids (`sidebar-agent-name`,
 * `sidebar-agent-description`, `sidebar-model`, `agent-home-configure`,
 * `sidebar-group-name`, `sidebar-group-members`, `group-settings-opener`).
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
import { AgentConfigPane } from "../../agents/components/AgentConfigPane";
import { PanelHost } from "../../panel/PanelHost";
import { usePanelStore, type PanelStoreState } from "../../panel/store";
import { GroupSettingsPane } from "../../groups/GroupSettingsPane";
import { shortModelName } from "../format";
import { useLiveAvatar } from "../run/useLiveAvatar";
import { useChatStore } from "../store";
import type { ChatStore } from "../types";
import { FilesComputerSection } from "./home/FilesComputerSection";
import { KnowledgeSection } from "./home/KnowledgeSection";
import { SchedulesSection } from "./home/SchedulesSection";
import { SkillsSection } from "./home/SkillsSection";

export function RightBar(): ReactElement | null {
  const agents = useChatStore((s: ChatStore) => s.agents);
  const providers = useChatStore((s: ChatStore) => s.providers);
  const sessions = useChatStore((s: ChatStore) => s.sessions);
  const activeAgentID = useChatStore((s: ChatStore) => s.activeAgentID);
  const activeSessionID = useChatStore((s: ChatStore) => s.activeSessionID);
  const activeGroupID = useChatStore((s: ChatStore) => s.activeGroupID);
  const groups = useChatStore((s: ChatStore) => s.groups);
  const groupMembers = useChatStore((s: ChatStore) => s.groupMembers);
  // The config pane's save seam (refine-right-bar-agent-home task 6.4): the
  // store's stable action, so a saved row re-derives the header in place.
  const updateAgent = useChatStore((s: ChatStore) => s.updateAgent);

  // The panel kit's store (design D3): the bar needs only the scope-key
  // setter. PanelHost subscribes to the rest of the shell state itself —
  // the home's browsing swap moved into KnowledgeSection (design D5), so
  // the active-surface flag and the open action live there now.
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

  // The Configure door's state (refine-right-bar-agent-home design D4):
  // bar-local view state, the group pane's precedent. Any scope move drops
  // it — the pane's drafts hydrate from the `agent` prop once at mount, so
  // a re-scoped home must not carry them across agents (the browsing
  // state's old never-persist-across-a-scope-boundary rule).
  const [configuring, setConfiguring] = useState(false);

  useEffect((): void => {
    setConfiguring(false);
  }, [activeAgentID, activeGroupID]);

  // The identity face's live props (add-live-agent-avatar design D8): it
  // sits above the home-swap branches — the bar stays mounted across
  // identity ↔ preview swaps (PanelHost never unmounts between them), so
  // the hook's seen-ref persists while only the avatar instance comes and
  // goes.
  const live = useLiveAvatar();

  // The active agent.
  const agent = agents.find((a: Agent) => a.ID === activeAgentID) ?? null;

  const session =
    sessions.find((s: Session) => s.ID === activeSessionID) ?? null;

  // Effective config (merge-right-bar-previews design D1): the session's
  // override when set, else the agent's configured default — the agent's
  // OWN session row while the home is scoped to that agent (the carrier
  // rule task 1.2 keeps). The line shows the provider display name + model
  // family — the last `/`-delimited segment (refine-chat-surface-identity
  // D4); the full id lives in the hover title below.
  const model = session?.Model || agent?.Model || "";
  const effort = session?.Effort || agent?.Effort || "";

  const provider = agent
    ? providers.find((p: ProviderView) => p.ID === agent.ProviderID)
    : undefined;

  const modelLine = agent
    ? `${provider ? provider.Name : agent.ProviderID}${model ? `/${shortModelName(model)}` : ""}${effort ? ` · ${effort}` : ""}`
    : "";

  // The identity header shared by every surface the home element appears on
  // (add-pinned-identity-tab D3): the bar's ONE live face (the pinned tab's
  // label is the kit's static text — the strip must never hold a second
  // live face), the name, the description line (design D2 — the one
  // retired details section's description field the header never showed), and
  // the effective-model
  // line. The Knowledge opener died with it: the browse affordance lives in
  // KnowledgeSection's header now (design D5).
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
        {agent.Description !== "" && (
          // The description is a one-or-two line summary (the config pane's
          // own field caption), so it clamps instead of truncating to one
          // line; the hover title carries the full text.
          <p
            className="mt-0.5 line-clamp-2 max-w-full text-xs break-words text-muted"
            data-testid="sidebar-agent-description"
            title={agent.Description}
          >
            {agent.Description}
          </p>
        )}
        <p
          className="mt-0.5 truncate font-mono text-xs text-muted"
          data-testid="sidebar-model"
          title={model || undefined}
        >
          {modelLine || "No model selected"}
        </p>
      </div>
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
  // and pinned-entry view). Agent sessions render the scrollable stack —
  // the Configure pane replaces it in place while `configuring` stands
  // (design D4); group sessions render the group island with the tab
  // surface suppressed (tabsEnabled=false below — today's swallow). No
  // agent and no group: null (the host renders nothing at zero tabs, and
  // the tab shell — reachable only with a stale store — runs without a
  // pinned entry, as before). The deleted agent's gap (design D4): the
  // sweep's fresh list drops the row, this branch renders null, and the
  // `configuring` flag rides the scope effect's reset instead of holding a
  // pane for a row that no longer exists.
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
      configuring ? (
        // The Configure door's pane, in place (design D4): the home element
        // IS the pane — no modal, one host. Done restores the home; save
        // bubbles through updateAgent (task 6.4); delete flows through the
        // existing sweep (design D4 — init's fresh list is still the only
        // seam a deletion reaches, and its generalized workspace-file sweep
        // closes the dead agent's tabs).
        <AgentConfigPane
          agent={agent}
          onClose={(): void => setConfiguring(false)}
          onSaved={updateAgent}
          onDeleted={(): void => {
            void useChatStore.getState().init();
          }}
        />
      ) : (
        // The one scrollable stack (design D1): identity header, the four
        // error-isolated sections, then the Configure door. flex-1 + min-h-0
        // let the stack own the island's height and scroll internally (the
        // pinned entry's shell scrolls it from outside); w-full gives the
        // sections their row width in the island's items-center column.
        <div className="od-scroll flex min-h-0 w-full flex-1 flex-col items-center gap-3 overflow-y-auto">
          {identityContent(agent)}
          <SchedulesSection agentID={agent.ID} />
          <SkillsSection agentID={agent.ID} />
          <KnowledgeSection agentID={agent.ID} />
          <FilesComputerSection agentID={agent.ID} />
          <button
            type="button"
            className="mt-1 shrink-0 cursor-pointer rounded-md border border-line px-3 py-1.5 text-[12px] font-medium text-fg2 hover:bg-[color-mix(in_oklab,var(--fg)_6%,transparent)] hover:text-fg"
            data-testid="agent-home-configure"
            onClick={(): void => setConfiguring(true)}
          >
            Configure
          </button>
        </div>
      )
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
