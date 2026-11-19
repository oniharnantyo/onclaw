import { useEffect, useState } from "react";
import type { ReactElement } from "react";

import { ConfirmDialog } from "../../../components";
import { Checkbox } from "../../../components/ui/Checkbox";
import { Input } from "../../../components/ui/Input";
import { client, type KnowledgeDocument } from "../../../lib/client";
import type { DeleteAgentModalProps } from "../types";

/**
 * Delete confirmation (task 10.4), type-the-name style (design.md): deletion
 * is irreversible, so the confirm button stays disabled until the agent's
 * name is typed exactly. The call fires only on explicit confirm. The red
 * confirm lives in ConfirmDialog alone — the body stays neutral until the
 * dialog itself commits to the destructive tone (tasks.md 4.7). When the
 * agent has knowledge documents in its scope (add-knowledge-corpus D9), the
 * copy names that consequence — confirming removes them with the agent.
 * The agent's machine is NOT deleted with the agent by default
 * (add-machine-sandbox task 2.3): its disk keeps the agent's logins and
 * files, so destroying it is a separate opt-in — ticked here it runs BEFORE
 * the agent delete, and a machine-deletion failure keeps the dialog open
 * with the error (the agent still exists; nothing else was removed).
 */
export function DeleteAgentModal({
  agent,
  onClose,
  onDeleted,
}: DeleteAgentModalProps): ReactElement {
  const [typed, setTyped] = useState("");
  const [deleting, setDeleting] = useState(false);
  // The machine option is opt-in (default off): deleting the agent keeps the
  // machine's disk — logins and files survive — unless the user asks for it.
  const [withMachine, setWithMachine] = useState(false);
  // The failure surfaced when a confirmed machine deletion (or the delete
  // itself) rejected: the dialog stays open, the agent still exists.
  const [error, setError] = useState<string | null>(null);
  // The agent-scoped document count, fetched once on open; null while the
  // lookup is in flight or failed — the line is informational (the backend
  // cascades regardless), so a failed lookup degrades to no line.
  const [scopedDocs, setScopedDocs] = useState<number | null>(null);

  const agentID = agent.ID;

  useEffect((): (() => void) => {
    let live = true;

    client.knowledge
      .list()
      .then((docs: KnowledgeDocument[]): void => {
        if (!live) return;
        setScopedDocs(
          docs.filter(
            (d: KnowledgeDocument): boolean =>
              d.scope === "agent" && d.agentId === agentID
          ).length
        );
      })
      .catch((): void => undefined);

    return (): void => {
      live = false;
    };
  }, [agentID]);

  const matches = typed.trim() === agent.Name;

  const handleDelete = async (): Promise<void> => {
    if (!matches) return;
    setDeleting(true);
    setError(null);

    try {
      // The machine deletion is the confirmed step and runs FIRST
      // (add-machine-sandbox task 2.3): a failure aborts the flow before
      // anything else is removed, and the error surfaces here.
      if (withMachine) {
        await client.agents.deleteMachine(agent.ID);
      }

      await client.agents.delete(agent.ID);
      onDeleted(agent.ID);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setDeleting(false);
    }
  };

  return (
    <ConfirmDialog
      title="Delete agent"
      testId="delete-agent-modal"
      confirmLabel={deleting ? "Deleting…" : "Delete"}
      confirmTestId="btn-confirm-delete"
      cancelTestId="btn-cancel-delete"
      confirmDisabled={!matches || deleting}
      onConfirm={() => void handleDelete()}
      onClose={onClose}
    >
      <p className="mt-3 text-[13px] text-fg2">
        Delete <span className="font-semibold text-fg">{agent.Name}</span>? Past
        sessions are kept. This cannot be undone.
      </p>
      {scopedDocs !== null && scopedDocs > 0 && (
        <p
          className="mt-2 text-[13px] text-fg2"
          data-testid="delete-agent-knowledge-note"
        >
          {scopedDocs === 1
            ? "1 knowledge document"
            : `${scopedDocs} knowledge documents`}{" "}
          saved to this agent will be deleted.
        </p>
      )}
      <div className="mt-3 flex flex-col gap-1">
        <Checkbox
          checked={withMachine}
          onChange={setWithMachine}
          label="Also delete machine data"
          disabled={deleting}
          testId="delete-agent-machine-option"
          id="delete-agent-machine-option"
        />
        <p className="text-[12px] text-fg2">
          The agent's machine keeps its logins and files unless deleted.
        </p>
      </div>
      {error !== null && (
        <p
          className="mt-2 text-xs text-dangertext"
          role="alert"
          data-testid="delete-agent-error"
        >
          {error}
        </p>
      )}
      <div className="mt-4 flex flex-col gap-1.5">
        <label
          className="text-[12px] font-medium text-fg2"
          htmlFor="delete-agent-confirm"
        >
          Type <span className="font-mono text-xs">{agent.Name}</span> to
          confirm
        </label>
        <Input
          id="delete-agent-confirm"
          data-testid="delete-agent-name-input"
          value={typed}
          onChange={(e: React.ChangeEvent<HTMLInputElement>) =>
            setTyped(e.target.value)
          }
          autoComplete="off"
          autoFocus
        />
      </div>
    </ConfirmDialog>
  );
}
