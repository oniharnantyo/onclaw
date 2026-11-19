/**
 * ThreadEmptyState (enhance-chat-empty-state, refine-main-chat-surface task
 * 3.4): the fresh transcript's identity greeting — the agent's procedural
 * avatar, the greeting line, and an identity line carrying the agent's name
 * plus the description's first non-empty line, stacked and centered — with
 * 2–3 preset task chips beneath it (design D6), derived locally from the
 * agent's own material (threadChips.ts: description lines plus the
 * tier-ranked skill proxy; no model call, no new backend). Activation fills
 * the runtime composer draft (`aui.composer.setText` — the same seam the
 * composer's own /new and /compact paths use) and never sends; focus then
 * lands in the composer's textarea, whose stable `chat-composer` testid is
 * the only focus seam (the runtime scope exposes no focus, and the composer
 * mounts beside this thread, not inside it) — guarded, so a mount without
 * the composer simply skips it. The vertical centering inside the viewport
 * is ChatThread's job (the log's min-h-full idiom); this block only stacks.
 * An agent that cannot be resolved — a group transcript, or an active id
 * with no row — degrades to the greeting alone: no avatar, no identity line,
 * no chips (a face for nobody would be a lie). The avatar itself falls back
 * to the id-derived face when the stored config is absent (AgentAvatar's
 * contract), so a pre-picker agent keeps its established identity. Colors
 * ride the ported tokens, so both themes re-skin without a re-render; the
 * entrance stagger follows the vendored-element idiom, with every leg
 * carrying motion-reduce:animate-none, and the chips' stagger delays drop
 * under the live reduced-motion read (useReducedMotion) — the CSS opt-out
 * stays as the backstop either way.
 */
import type { ReactElement } from "react";

import { useAui } from "@assistant-ui/react";

import type { Agent } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import { AgentAvatar } from "../../../components";
import { cn } from "../../../lib/cn";
import { useChatStore } from "../store";
import type { ChatStore } from "../types";
import { useReducedMotion } from "../tools/useReducedMotion";
import { deriveThreadChips, type ThreadChip } from "./threadChips";

/** The description's first non-empty line, trimmed — the identity line's
 * optional tail. An empty or whitespace-only description yields nothing,
 * and the identity line then stops at the agent's name. */
function firstDescriptionLine(description: string): string {
  for (const line of description.split("\n")) {
    const trimmed = line.trim();

    if (trimmed.length > 0) return trimmed;
  }

  return "";
}

/** The chips' stagger legs, continuing the greeting's 150ms cadence past
 * the identity line's 300ms. Static literals — Tailwind generates the
 * arbitrary-property classes only for tokens it can see. */
const CHIP_DELAYS = [
  "[animation-delay:450ms]",
  "[animation-delay:600ms]",
  "[animation-delay:750ms]",
] as const;

/**
 * The empty transcript's centered identity greeting (see the file header).
 */
export function ThreadEmptyState({
  agent,
}: {
  agent: Agent | null;
}): ReactElement {
  const aui = useAui();

  const reduced = useReducedMotion();

  const skills = useChatStore((s: ChatStore) => s.skills);

  const line = agent === null ? "" : firstDescriptionLine(agent.Description);

  // A group transcript has no identity block to sit beneath, and the
  // store's skill list is keyed to the active agent — no agent, no chips.
  const chips =
    agent === null ? [] : deriveThreadChips(agent.Description, skills);

  /** Fills the runtime draft (fill, never send — the reader edits before
   * anything leaves) and lands focus in the composer's textarea. */
  const activate = (chip: ThreadChip): void => {
    aui.composer.setText(chip.prompt);
    document
      .querySelector<HTMLTextAreaElement>('[data-testid="chat-composer"]')
      ?.focus();
  };

  return (
    <div
      className="flex flex-col items-center gap-3 py-16 text-center"
      data-testid="thread-empty-state"
    >
      {agent !== null && (
        <div
          className="animate-in fade-in slide-in-from-bottom-1/2 fill-mode-both motion-reduce:animate-none"
          data-testid="thread-empty-state-avatar"
        >
          <AgentAvatar id={agent.ID} avatar={agent.Avatar} size={56} />
        </div>
      )}
      <p
        className="animate-in fade-in slide-in-from-bottom-1/2 fill-mode-both [animation-delay:150ms] motion-reduce:animate-none text-lg font-medium text-fg"
        data-testid="thread-empty-state-greeting"
      >
        How can I help you today?
      </p>
      {agent !== null && (
        <p
          className="animate-in fade-in slide-in-from-bottom-1/2 fill-mode-both [animation-delay:300ms] motion-reduce:animate-none max-w-full truncate text-sm text-muted"
          data-testid="thread-empty-state-identity"
        >
          {`With ${agent.Name}${line === "" ? "" : ` — ${line}`}`}
        </p>
      )}
      {chips.length > 0 && (
        <div
          className="flex max-w-full flex-wrap items-center justify-center gap-2"
          data-testid="thread-empty-chips"
        >
          {chips.map((chip: ThreadChip, index: number): ReactElement => (
            <button
              key={chip.id}
              type="button"
              className={cn(
                "animate-in fade-in slide-in-from-bottom-1/2 fill-mode-both motion-reduce:animate-none max-w-56 truncate rounded-full border border-line bg-surface px-3 py-1.5 text-sm text-muted transition-colors hover:border-accent/50 hover:text-fg",
                !reduced && CHIP_DELAYS[index]
              )}
              data-testid={`thread-empty-chip-${index + 1}`}
              title={chip.label}
              onClick={() => activate(chip)}
            >
              {chip.label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
