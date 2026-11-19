/**
 * Empty-state task chips (refine-main-chat-surface task 3.4, design D6): the
 * pure, deterministic derivation that turns the agent's own material into
 * preset starter prompts — data the view already holds, no model call, no
 * new backend. Description lines become starter drafts: the agent's own
 * sentence, verbatim, for the reader to edit (a pure-string derivation
 * cannot safely conjugate a capability sentence into an imperative, so the
 * line itself IS the draft). Skills become the composer's own skill-token
 * grammar — `$name ` with the trailing space, the exact literal the
 * $-picker inserts (composerTriggers' literal formatter), which the send
 * backend preprocesses into a blocking skill invocation.
 *
 * "Most-used skills" has no metric anywhere in the backend or the store, so
 * the proxy is deterministic tier order: the agent's own workspace skills
 * (the agent tier — its closest material) before the allowlisted registry
 * rows (the global tier), listed order within a tier. Never invented usage.
 *
 * The contract admits 0 or 2–3 chips (spec "an agent with no usable
 * material SHALL render no chips rather than placeholders"): fewer than two
 * derivable prompts is treated as not enough material — a lonely single
 * chip would read as the placeholder the spec forbids.
 */
import type { PickerSkill } from "../types";

/** One preset chip beneath the greeting's identity block. */
export interface ThreadChip {
  /** Stable DOM key and the chip-testid slug. */
  id: string;
  /** The button's face; display-length trimming is the view's CSS job. */
  label: string;
  /** The draft the composer fills with on activation (fill, never send). */
  prompt: string;
}

/** The spec's ceiling: 2–3 chips. */
const MAX_CHIPS = 3;

/** Below this the material is too thin to render (see the file header). */
const MIN_CHIPS = 2;

/** Description lines that become chips (the identity line's source, shared
 * with the greeting — both speak from the description). */
const MAX_DESCRIPTION_CHIPS = 2;

/** The two most-used skills (the tier-order proxy above). */
const MAX_SKILL_CHIPS = 2;

/** The skill-mention charset the send backend preprocesses (`$name` tokens,
 * DNS-label shaped — internal/agents/skills.go's skillMentionPattern). A
 * name outside it would land as inert text, not an invocation, so it is not
 * chip material. */
const SKILL_NAME_PATTERN = /^[a-z0-9][a-z0-9-]*$/;

/** The description's first non-empty trimmed lines, in order. */
function descriptionLines(description: string): string[] {
  const lines: string[] = [];

  for (const line of description.split("\n")) {
    const trimmed = line.trim();

    if (trimmed.length > 0) lines.push(trimmed);

    if (lines.length === MAX_DESCRIPTION_CHIPS) break;
  }

  return lines;
}

/**
 * Derives the empty state's preset chips from the agent's own material: up
 * to two description-line drafts, then up to two skill-token drafts (the
 * agent's own workspace tier first), capped at three — none when fewer than
 * two prompts can be drawn.
 */
export function deriveThreadChips(
  description: string,
  skills: readonly PickerSkill[]
): ThreadChip[] {
  const chips: ThreadChip[] = descriptionLines(description).map(
    (line: string, index: number): ThreadChip => ({
      id: `desc-${index + 1}`,
      label: line,
      prompt: line,
    })
  );

  // The tier-order proxy: the agent's own skills (agent tier) are its
  // closest material and lead; stable sort keeps each tier's listed order.
  const ranked = [...skills]
    .filter((skill: PickerSkill): boolean =>
      SKILL_NAME_PATTERN.test(skill.Name)
    )
    .sort(
      (a: PickerSkill, b: PickerSkill): number =>
        (a.Tier === "agent" ? 0 : 1) - (b.Tier === "agent" ? 0 : 1)
    )
    .slice(0, MAX_SKILL_CHIPS);

  for (const skill of ranked) {
    chips.push({
      id: `skill-${skill.Name}`,
      label: skill.Name,
      // The trailing space mirrors the $-picker's insertion: the token is
      // separated from what the reader types next.
      prompt: `$${skill.Name} `,
    });
  }

  if (chips.length < MIN_CHIPS) return [];

  return chips.slice(0, MAX_CHIPS);
}
