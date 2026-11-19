/**
 * One agent's buddy panel (add-buddy-panel): the tab content the roster
 * row's details affordance opens, scoped to the agent the row carries.
 * Task 1.1 landed the tab grammar; task 1.2/2.1 land the three-section
 * scaffold — Details / Library / Computer stacked as sections of one
 * surface (design D1: not three tabs, they share one subject). Each
 * section is an independent component that owns its own fetch and its own
 * loading/empty/error state (design D4): a failed section renders its
 * error line and never blanks the others, cheap insurance for a
 * three-section surface over different services. Details reads the agent
 * (task 2.1); Library and Computer are section stubs the later tasks
 * flesh out. The tab's payload type and factory live here too, so the
 * rail's affordance opens the tab without pulling the renderer registry's
 * tool-card graph into the sessions column; the kind's renderer case is
 * registered in panelRenderers.tsx.
 */
import type { ReactElement } from "react";

import type { PanelTabInput } from "../../../panel/types";

import { ComputerSection } from "./ComputerSection";
import { DetailsSection } from "./DetailsSection";
import { LibrarySection } from "./LibrarySection";

/** Data carried by a buddy panel tab (add-buddy-panel): the agent the
 * roster row's details affordance scoped the tab to. */
export interface BuddyTabData {
  agentID: string;
}

/** Builds one agent's buddy panel tab (add-buddy-panel, task 1.1): the
 * roster row's details affordance opens it through this; the identity pins
 * the agent id, so re-activating the same agent's affordance raises the
 * open tab instead of duplicating it while another agent's stacks its own —
 * the store's per-subject grammar (the knowledge-doc precedent). */
export function buddyTab(agentID: string, name: string): PanelTabInput {
  return {
    kind: "buddy",
    identity: `buddy:${agentID}`,
    title: name,
    data: { agentID },
  };
}

/** The three sections of one agent's surface, stacked (design D1). Each
 * section fetches and fails on its own — the scaffold only stacks them
 * and carries the panel root testid. */
export function BuddyPanel({ agentID }: { agentID: string }): ReactElement {
  return (
    <div className="flex flex-col gap-4" data-testid="panel-buddy">
      <DetailsSection agentID={agentID} />
      <LibrarySection agentID={agentID} />
      <ComputerSection agentID={agentID} />
    </div>
  );
}
