/**
 * KnowledgeSection (refine-right-bar-agent-home tasks 4.1–4.2, design D5):
 * the agent home's knowledge listing — the agent-scoped documents with
 * name and description, each row activating the existing preview tab
 * through the panel store's `open` with the knowledgeDocTab factory (the
 * SAME activation the knowledge panel and the Knowledge menu make; the
 * identity pins the catalog id, so re-activating raises the open tab).
 *
 * The list rides this section's own fetch (client.knowledge.list —
 * transport D1 keeps UI off the generated binding modules), filtered on
 * the document's agent scoping — the EXACT branch the KnowledgePanel
 * filters with (KnowledgePanel.tsx: `d.scope === "agent" && d.agentId ===
 * agentID`); the global corpus and other agents' documents stay out of
 * this listing (design D5 — the browse affordance reaches the full corpus).
 *
 * The header carries the browse affordance (the `knowledge-opener` testid
 * survives the buddy-panel retirement — task 7.3): activating it swaps the
 * existing KnowledgePanel in place via bar-local `browsingKnowledge` state
 * INSIDE the section (the RightBar home's swap, relocated), so upload and
 * description editing survive without redesign. The existing rule is
 * preserved exactly (the RightBar precedent): the browsing state resets
 * when the home loses the active surface — the store's `activeID === null`
 * is home/pinned active — so returning from a doc preview never restores
 * the browsing state (it does not persist across that boundary).
 *
 * Error isolation (design D4): the fetch is this section's alone; a
 * failure renders the section's error line and never blanks the sibling
 * sections the home stacks.
 */
import { useCallback, useEffect, useRef, useState } from "react";
import type { ReactElement } from "react";
import { File as FileIcon } from "lucide-react";

import type { KnowledgeDocument } from "../../../../lib/client";
import { client } from "../../../../lib/client";
import { usePanelStore, type PanelStoreState } from "../../../panel/store";
import { knowledgeDocTab } from "../../types";
import { KnowledgePanel } from "../KnowledgePanel";

export function KnowledgeSection({
  agentID,
}: {
  agentID: string;
}): ReactElement {
  const [docs, setDocs] = useState<KnowledgeDocument[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  // The knowledge browsing state (add-knowledge-corpus; relocated here by
  // design D5): local view state of this section only — the panel swaps in
  // in place of the section body, the section header's opener hides while
  // it stands (the panel owns its back affordance).
  const [browsingKnowledge, setBrowsingKnowledge] = useState(false);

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
      const list = await client.knowledge.list();

      if (!mountedRef.current) return;

      // The agent-scoping filter, the KnowledgePanel's exact branch
      // (design D5): only this agent's scoped documents list here — the
      // global corpus and other agents' documents live behind Browse.
      setDocs(
        (list ?? []).filter(
          (d: KnowledgeDocument): boolean =>
            d.scope === "agent" && d.agentId === agentID
        )
      );
      setError(null);
    } catch (err: unknown) {
      if (!mountedRef.current) return;

      setDocs(null);
      setError(err instanceof Error ? err.message : "Failed to load documents");
    }
  }, [agentID]);

  // A re-scoped home (another agent's row) restarts the section's fetch
  // state while it renders — the adjustment lands before any paint, so a
  // stale list never lingers when the home re-scopes to another agent.
  // The browsing state rides along: it is view state of the agent's
  // listing, and the swapped-in panel refetches per agentID.
  const [scope, setScope] = useState(agentID);

  if (scope !== agentID) {
    setScope(agentID);
    setDocs(null);
    setError(null);
    setBrowsingKnowledge(false);
  }

  // Mount-time fetch, re-run per agent — the async body marks the work as
  // a synchronization task, so the fetch's own post-await commits are the
  // only state writes it makes.
  useEffect((): void => {
    void (async (): Promise<void> => {
      await refetch();
    })();
  }, [refetch]);

  // The panel kit's store: the active-surface flag (the browsing reset's
  // trigger — `activeID === null` is home/pinned active, the RightBar
  // precedent) and the open action (the doc activations).
  const homeActive = usePanelStore((s: PanelStoreState) => s.activeID === null);
  const openTab = usePanelStore((s: PanelStoreState) => s.open);

  // The existing rule, preserved exactly (RightBar.tsx): any preview
  // taking the active surface — a document activation here or a file link
  // elsewhere — yields the bar to the tabs view, and returning to the home
  // surface (pinned entry or last close) never restores the browsing state
  // (it does not persist across that boundary).
  useEffect((): void => {
    if (!homeActive) setBrowsingKnowledge(false);
  }, [homeActive]);

  // The browse swap (design D5): the panel replaces the section body in
  // place — its own back affordance restores the listing. All hooks ran
  // above, so the early return cannot reorder them.
  if (browsingKnowledge) {
    return (
      <section data-agent={agentID} data-testid="home-knowledge">
        <KnowledgePanel
          agentID={agentID}
          onOpenDoc={(doc: KnowledgeDocument): void =>
            openTab(knowledgeDocTab(doc))
          }
          onBack={(): void => setBrowsingKnowledge(false)}
        />
      </section>
    );
  }

  return (
    <section data-agent={agentID} data-testid="home-knowledge">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-[13px] font-semibold text-fg">Knowledge</h3>
        <button
          type="button"
          className="shrink-0 cursor-pointer rounded-md border border-line px-1.5 py-0.5 text-[11px] text-muted hover:text-fg"
          data-testid="knowledge-opener"
          onClick={(): void => setBrowsingKnowledge(true)}
        >
          Browse
        </button>
      </div>

      {error !== null ? (
        <p
          className="text-sm text-dangertext"
          data-testid="home-knowledge-error"
        >
          {error}
        </p>
      ) : docs === null ? (
        <p className="text-sm text-muted" data-testid="home-knowledge-loading">
          Loading…
        </p>
      ) : docs.length === 0 ? (
        <p className="text-sm text-muted" data-testid="home-knowledge-empty">
          No documents for this agent yet — add one through Browse.
        </p>
      ) : (
        <ul className="mt-2 space-y-0.5" data-testid="home-knowledge-list">
          {docs.map((doc: KnowledgeDocument): ReactElement => (
            <li key={doc.id} className="px-1 py-0.5">
              <button
                type="button"
                className="flex w-full cursor-pointer items-center gap-1.5 rounded-md px-1.5 py-1 text-left hover:bg-[color-mix(in_oklab,var(--fg)_5%,transparent)]"
                data-testid={`home-knowledge-doc-${doc.id}`}
                title={doc.filename}
                onClick={(): void => openTab(knowledgeDocTab(doc))}
              >
                <FileIcon
                  aria-hidden="true"
                  className="size-3.5 shrink-0 text-muted"
                />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[13px] text-fg">
                    {doc.filename}
                  </span>
                  {doc.description !== "" ? (
                    <span className="block truncate text-[11px] leading-4 text-muted">
                      {doc.description}
                    </span>
                  ) : null}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
