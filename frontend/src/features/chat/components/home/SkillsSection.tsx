/**
 * SkillsSection (refine-right-bar-agent-home tasks 3.1, design D2 — move,
 * not rewrite): LibrarySection from the retired buddy panel moved into the
 * agent home's section stack verbatim — the SAME seams (the client seam's
 * agents wrappers listWorkspaceSkills / promoteWorkspaceSkill /
 * deleteWorkspaceSkill with the SAME (agentID, name) shape the agent config
 * pane's skills surface makes; design D2 keeps agent-skills' rules the
 * single source of truth, so a promote colliding with an existing global
 * skill rejects with the backend's message naming the collision and nothing
 * changes), the SAME inline action-error slot, and the SAME
 * inert-while-in-flight row actions.
 *
 * The affordances copy that surface's presentation — ghost Promote button,
 * trash IconButton, delete removes immediately (the existing surface
 * confirms nothing) — with the same inert-while-in-flight row actions. The
 * difference is the feedback channel: at home density the section surfaces
 * action rejections inline (the KnowledgePanel's action-error slot) rather
 * than toasts, and success is the refreshed list itself.
 *
 * The list rides this section's own fetch (the agentsservice
 * ListWorkspaceSkills binding through client.agents.listWorkspaceSkills —
 * transport D1 keeps UI off the generated binding modules). Error isolation
 * (design D4): the fetch and the actions are this section's alone; a failure
 * renders the section's error line and never blanks the siblings. The
 * `buddy-library-*` testids ride along verbatim — they are the pinned
 * contract this move preserves.
 */
import { useCallback, useEffect, useRef, useState } from "react";
import type { ReactElement } from "react";
import { Trash2 } from "lucide-react";

import type { WorkspaceSkill } from "../../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";

import { IconButton } from "../../../../components";
import { Button } from "../../../../components/ui/Button";
import { client } from "../../../../lib/client";

export function SkillsSection({ agentID }: { agentID: string }): ReactElement {
  const [skills, setSkills] = useState<WorkspaceSkill[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  // The in-flight action's skill name, so a slow promote/delete leaves every
  // row's actions inert for the duration (the config pane's grammar).
  const [promotingSkill, setPromotingSkill] = useState<string | null>(null);
  const [removingSkill, setRemovingSkill] = useState<string | null>(null);

  // The latest promote/delete rejection, surfaced inline — a promote
  // colliding with an existing global skill names that collision here, never
  // a silent failure.
  const [actionError, setActionError] = useState<string | null>(null);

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
      const list = await client.agents.listWorkspaceSkills(agentID);

      if (!mountedRef.current) return;

      setSkills(list ?? []);
      setError(null);
    } catch (err: unknown) {
      if (!mountedRef.current) return;

      setSkills(null);
      setError(err instanceof Error ? err.message : "Failed to load skills");
    }
  }, [agentID]);

  // A re-scoped home (another agent's row) restarts the section's fetch
  // state while it renders — the adjustment lands before any paint, so a
  // stale list never lingers when the home re-scopes to another agent.
  const [scope, setScope] = useState(agentID);

  if (scope !== agentID) {
    setScope(agentID);
    setSkills(null);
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

  /** Copies one workspace skill into the global library (the config pane's
   * promote flow, design D2): the workspace copy stays and keeps shadowing
   * the promoted one. A collision rejects with the backend's message and
   * lands in the inline action-error slot. */
  const promote = (name: string): void => {
    setPromotingSkill(name);
    setActionError(null);
    client.agents
      .promoteWorkspaceSkill(agentID, name)
      .then((): Promise<void> => refetch())
      .catch((err: Error): void => {
        if (!mountedRef.current) return;

        setActionError(
          err instanceof Error ? err.message : "Failed to promote the skill"
        );
      })
      .finally((): void => {
        if (mountedRef.current) setPromotingSkill(null);
      });
  };

  /** Removes the workspace skill directory only (the config pane's delete
   * flow, design D2); the global library is untouched. A rejection lands in
   * the inline action-error slot. */
  const remove = (name: string): void => {
    setRemovingSkill(name);
    setActionError(null);
    client.agents
      .deleteWorkspaceSkill(agentID, name)
      .then((): Promise<void> => refetch())
      .catch((err: Error): void => {
        if (!mountedRef.current) return;

        setActionError(
          err instanceof Error ? err.message : "Failed to delete the skill"
        );
      })
      .finally((): void => {
        if (mountedRef.current) setRemovingSkill(null);
      });
  };

  const actionsInert = promotingSkill !== null || removingSkill !== null;

  return (
    <section data-agent={agentID} data-testid="buddy-library">
      <h3 className="text-[13px] font-semibold text-fg">Skills</h3>

      {actionError !== null ? (
        <p
          className="mt-1 text-xs text-dangertext"
          data-testid="buddy-library-action-error"
        >
          {actionError}
        </p>
      ) : null}

      {error !== null ? (
        <p
          className="text-sm text-dangertext"
          data-testid="buddy-library-error"
        >
          {error}
        </p>
      ) : skills === null ? (
        <p className="text-sm text-muted" data-testid="buddy-library-loading">
          Loading…
        </p>
      ) : skills.length === 0 ? (
        <p className="text-sm text-muted" data-testid="buddy-library-empty">
          No skills saved yet. This agent can save the workflows it builds as
          skills while it works.
        </p>
      ) : (
        <ul className="mt-2 divide-y divide-linesoft rounded-md border border-line">
          {skills.map((skill: WorkspaceSkill): ReactElement => (
            <li
              key={skill.Name}
              className="flex items-center gap-2 px-3 py-2"
              data-testid={`buddy-library-skill-${skill.Name}`}
            >
              <div className="min-w-0 flex-1">
                <p className="truncate font-mono text-[13px] text-fg">
                  {skill.Name}
                </p>
                {skill.Description && (
                  <p className="truncate text-[11px] leading-4 text-muted">
                    {skill.Description}
                  </p>
                )}
              </div>
              <Button
                variant="ghost"
                size="sm"
                data-testid={`buddy-library-promote-${skill.Name}`}
                disabled={actionsInert}
                onClick={() => promote(skill.Name)}
              >
                Promote
              </Button>
              <IconButton
                size="sm"
                label={`Delete ${skill.Name}`}
                testId={`buddy-library-delete-${skill.Name}`}
                disabled={actionsInert}
                icon={<Trash2 aria-hidden="true" className="size-4" />}
                onClick={() => remove(skill.Name)}
              />
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
