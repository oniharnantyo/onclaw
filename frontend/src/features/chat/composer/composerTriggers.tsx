/**
 * Composer trigger menus (task 5.2): "/" slash commands, "@" agent mentions,
 * and "$" skills as three ComposerTriggerPopover instances on the vendored
 * trigger surface. Detection mirrors the legacy composer's `detectMenu`
 * exactly — slash only at the very start of the text, mentions/skills from
 * the nearest trigger character with no whitespace before the caret, and the
 * nearest trigger character wins (so `$foo` never opens the mention menu) —
 * while filtering keeps the legacy prefix rule rather than the primitive's
 * substring search. Selection inserts the token literally (`/new `, `@Scout `,
 * `$search `) through the directive behaviour, so the textarea keeps the raw
 * text the store sends.
 */
import { useMemo } from "react";
import type { ReactElement } from "react";
import { Sparkles, Terminal, UserRound, type LucideIcon } from "lucide-react";

import type {
  DirectiveFormatter,
  DirectiveSegment,
  TriggerAdapter,
  TriggerCategory,
  TriggerItem,
  TriggerMatch,
} from "@assistant-ui/react";

import { ComposerTriggerPopover } from "@/components/assistant-ui/elements/composer-trigger-popover.aui";

import type { Agent } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import {
  groupMentionItems,
  isEveryoneMention,
} from "../../groups/MentionPicker";
import { useChatStore, type ExtendedChatStore } from "../store";
import type { ChatStore, PickerSkill } from "../types";

/** The three trigger characters the composer owns. */
type TriggerChar = "/" | "@" | "$";

/** Base slash commands; `/new` and `/compact` are intercepted locally before
 * any send. */
const BASE_COMMANDS: readonly { cmd: string; desc: string }[] = [
  { cmd: "/new", desc: "Start a fresh thread — the current one stays live" },
  { cmd: "/compact", desc: "Compact this chat's context now" },
];

/** Icons keyed by each item's `metadata.icon` (read by the vendored popover). */
const TRIGGER_ICONS = {
  command: Terminal,
  agent: UserRound,
  skill: Sparkles,
} satisfies Record<string, LucideIcon>;

/** Literal directive formatter: the text the popover inserts is the token
 * itself, and parsing leaves the composer text as a single text segment (the
 * composer never renders directive chips). The inserted token carries a
 * trailing space — the legacy composer's grammar — so the pick separates the
 * token from what the user types next AND the trigger stops matching (the
 * detection rejects a token followed by whitespace), which is what closes the
 * menu after the pick. */
function literalFormatter(
  serialize: (item: TriggerItem) => string
): DirectiveFormatter {
  return {
    serialize,
    parse: (text: string): readonly DirectiveSegment[] => [
      { kind: "text", text },
    ],
  };
}

const SLASH_FORMATTER = literalFormatter(
  (item: TriggerItem): string => `${item.label} `
);

const MENTION_FORMATTER = literalFormatter(
  (item: TriggerItem): string => `@${item.label} `
);

const SKILL_FORMATTER = literalFormatter(
  (item: TriggerItem): string => `$${item.label} `
);

/**
 * The shared detection rule (legacy `detectMenu`): slash only at the start
 * with no space, otherwise the nearest `@`/`$` with no whitespace between it
 * and the caret — and only when that nearest character is this trigger.
 */
function matchComposerToken(
  char: TriggerChar,
  text: string,
  caret: number
): TriggerMatch | null {
  const before = text.slice(0, caret);

  if (char === "/") {
    if (!before.startsWith("/") || before.includes(" ")) return null;

    return { query: before.slice(1), offset: 0, endOffset: caret };
  }

  for (let i = before.length - 1; i >= 0; i -= 1) {
    const ch = before[i];

    if (ch === " " || ch === "\n" || ch === "\t") return null;

    if (ch === "@" || ch === "$") {
      if (ch !== char) return null;

      return { query: before.slice(i + 1), offset: i, endOffset: caret };
    }
  }

  return null;
}

function slashMatcher(
  text: string,
  _char: string,
  caret: number
): TriggerMatch | null {
  return matchComposerToken("/", text, caret);
}

function mentionMatcher(
  text: string,
  _char: string,
  caret: number
): TriggerMatch | null {
  return matchComposerToken("@", text, caret);
}

function skillMatcher(
  text: string,
  _char: string,
  caret: number
): TriggerMatch | null {
  return matchComposerToken("$", text, caret);
}

/** The slash catalogue, filtered with the legacy prefix rule. In a GROUP
 * conversation `/compact` is hidden (spec chat-view "Compact composer
 * command": a group has no single session to compact); `/new` stays — the
 * group surface routes its literal text like any other message. Exported
 * for the catalogue test's direct items assertion. */
export function slashItems(
  query: string,
  group: boolean
): readonly TriggerItem[] {
  const needle = query.toLowerCase();

  return BASE_COMMANDS.flatMap(
    (command: { cmd: string; desc: string }): TriggerItem[] =>
      group && command.cmd === "/compact"
        ? []
        : command.cmd.slice(1).startsWith(needle)
          ? [
              {
                id: command.cmd.slice(1),
                type: "command",
                label: command.cmd,
                description: command.desc,
                metadata: { icon: "command" },
              },
            ]
          : []
  );
}

/** The agents list (the legacy @-mention source), prefix-filtered. */
function agentItems(agents: Agent[], query: string): readonly TriggerItem[] {
  const needle = query.toLowerCase();

  return agents.flatMap((agent: Agent): TriggerItem[] =>
    agent.Name.toLowerCase().startsWith(needle)
      ? [
          {
            id: agent.ID,
            type: "agent",
            label: agent.Name,
            metadata: { icon: "agent" },
          },
        ]
      : []
  );
}

/** The eligible skills (registry tier allowlist-filtered plus the agent's
 * own workspace tier, merged by the store), prefix-filtered. */
function skillItems(
  skills: PickerSkill[],
  query: string
): readonly TriggerItem[] {
  const needle = query.toLowerCase();

  return skills.flatMap((skill: PickerSkill): TriggerItem[] =>
    skill.Name.toLowerCase().startsWith(needle)
      ? [
          {
            id: skill.Name,
            type: "skill",
            label: skill.Name,
            description: skill.Description,
            metadata: { icon: "skill" },
          },
        ]
      : []
  );
}

/** One trigger's adapter: no categories, so the popover always renders the
 * flat search list the legacy menus showed. */
function triggerAdapter(
  search: (query: string) => readonly TriggerItem[]
): TriggerAdapter {
  return {
    categories: (): readonly TriggerCategory[] => [],
    categoryItems: (): readonly TriggerItem[] => [],
    search,
  };
}

/** The three trigger menus, mounted once inside TriggerPopoverRoot. In a
 * GROUP conversation the `@` menu offers the group's members and `@everyone`
 * instead of the agents list (add-agent-groups task 5.4): a member pick also
 * records the explicit recipient the send binding carries (design D4). The
 * `/` catalogue follows the same surface switch (add-manual-compaction D3):
 * with a group open `/compact` drops out — no single session to compact. */
export function ComposerTriggers(): ReactElement {
  const agents = useChatStore((s: ChatStore) => s.agents);
  const skills = useChatStore((s: ChatStore) => s.skills);
  const activeGroupID = useChatStore((s: ExtendedChatStore) => s.activeGroupID);
  const groupMembers = useChatStore((s: ExtendedChatStore) => s.groupMembers);

  const setGroupRecipient = useChatStore(
    (s: ExtendedChatStore) => s.setGroupRecipient
  );

  const groupMention = activeGroupID !== null;

  const slashAdapter = useMemo(
    (): TriggerAdapter =>
      triggerAdapter((query: string) => slashItems(query, groupMention)),
    [groupMention]
  );

  const mentionAdapter = useMemo(
    (): TriggerAdapter =>
      triggerAdapter((query: string) =>
        groupMention
          ? groupMentionItems(groupMembers, agents, query)
          : agentItems(agents, query)
      ),
    [groupMention, groupMembers, agents]
  );

  const skillAdapter = useMemo(
    (): TriggerAdapter =>
      triggerAdapter((query: string) => skillItems(skills, query)),
    [skills]
  );

  return (
    <>
      <ComposerTriggerPopover
        char="/"
        matcher={slashMatcher}
        adapter={slashAdapter}
        directive={{ formatter: SLASH_FORMATTER }}
        iconMap={TRIGGER_ICONS}
        fallbackIcon={Terminal}
        aria-label="Slash commands"
      />
      <ComposerTriggerPopover
        char="@"
        matcher={mentionMatcher}
        adapter={mentionAdapter}
        directive={
          groupMention
            ? {
                formatter: MENTION_FORMATTER,
                onInserted: (item: TriggerItem): void => {
                  // An explicit member pick rides the send as the recipient
                  // (design D4); @everyone is parsed host-side from the
                  // text alone.
                  setGroupRecipient(isEveryoneMention(item) ? null : item.id);
                },
              }
            : { formatter: MENTION_FORMATTER }
        }
        iconMap={TRIGGER_ICONS}
        fallbackIcon={UserRound}
        aria-label="Mentions"
      />
      <ComposerTriggerPopover
        char="$"
        matcher={skillMatcher}
        adapter={skillAdapter}
        directive={{ formatter: SKILL_FORMATTER }}
        iconMap={TRIGGER_ICONS}
        fallbackIcon={Sparkles}
        aria-label="Skills"
      />
    </>
  );
}
