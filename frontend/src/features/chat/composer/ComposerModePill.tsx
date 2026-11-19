/**
 * Composer mode pill (refine-main-chat-surface tasks 2.1/2.2, spec chat-view
 * "Composer controls"): the composer's three session controls (agent, model,
 * effort) fused into ONE pill. The label reads `family · effort` — family is
 * the final `/`-delimited segment of the model id (shortModelName) and the
 * effective resolution mirrors the store's rule: the override when set, else
 * the agent's configured default (the same source ChatComposer's
 * effectiveModel precedent reads). While NEITHER override is set the pill
 * carries a quiet "default" marker indicating inheritance from the agent's
 * configuration (the UXUI audit's inherited-defaults marker; hidden when
 * there is nothing to inherit — no agent model configured). Activating the
 * pill opens one popover with a MODEL section (the session provider's
 * capability set, mapped onto PickableModel exactly as the old model picker
 * did), an EFFORT section offering only the selected model's supported
 * reasoning-effort levels (the section is hidden when the model supports
 * none), and a reset row returning both to the agent's defaults — the
 * composed form of the two per-picker "agent default" rows the old rail
 * had: both store actions run in order, so the final persistence write is
 * the same cleared pair.
 *
 * There is no agent picker here anymore: switching agents happens on the
 * roster (task 2.2, spec "The composer MUST NOT present an agent picker"),
 * so the old picker's openChat wiring is gone from the composer entirely.
 * Picks route through the same store actions as before (design D2: the
 * fusion is presentation-only — the override rides the session row and the
 * sticky per-agent default seeds newly created sessions).
 *
 * Squeeze contract (the audit fix + the old rail's live 1100px lesson): the
 * absorb/keep split moved INSIDE the pill — the model segment carries
 * min-w-0 + truncate and yields its width first, while the effort segment
 * and the marker are shrink-0 and never ellipsize. The button keeps min-w-0
 * so the squeeze chain from the toolbar reaches the segments, and in
 * extremis the model truncates rather than the pill overflowing. The
 * chevron is pinned absolute inside a pe-6 reserve so the ellipsis can
 * never eat it (the same contract the vendored trigger needed: a flex
 * container cannot ellipsize a bare text node, hence the segment spans).
 * The vendored ComposerModelTrigger renders one text node and cannot host
 * two segments with distinct truncation contracts, so the pill button
 * copies its class grammar for visual continuity instead of mounting it.
 */
import { useEffect, useRef, useState } from "react";
import type {
  ComponentProps,
  KeyboardEvent as ReactKeyboardEvent,
  ReactElement,
} from "react";
import { ChevronDownIcon } from "lucide-react";

import type { Agent } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type { ModelCapability } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";

import {
  ComposerMenu,
  ComposerMenuItem,
} from "@/components/assistant-ui/elements/composer";
import {
  ModelPicker as ModelPickerList,
  type PickableModel,
} from "@/components/assistant-ui/elements/model-picker";
import {
  ReasoningEffort,
  type EffortLevel,
} from "@/components/assistant-ui/elements/reasoning-effort";

import { formatTokens, shortModelName } from "../format";
import { useChatStore } from "../store";
import type { ChatStore } from "../types";

/** The effective config one resolution rule (design D2) shares: the session
 * override when set, else the agent's configured default; the effort levels
 * come from the effective model's capability row. */
interface EffectiveConfig {
  agent: Agent | null;
  model: string;
  effort: string;
  efforts: string[];
  modelOverride: string;
  effortOverride: string;
}

function useEffectiveConfig(): EffectiveConfig {
  const agents = useChatStore((s: ChatStore) => s.agents);
  const models = useChatStore((s: ChatStore) => s.models);
  const activeAgentID = useChatStore((s: ChatStore) => s.activeAgentID);
  const modelOverride = useChatStore((s: ChatStore) => s.modelOverride);
  const effortOverride = useChatStore((s: ChatStore) => s.effortOverride);

  const agent = agents.find((a: Agent) => a.ID === activeAgentID) ?? null;
  const model = modelOverride || agent?.Model || "";
  const effort = effortOverride || agent?.Effort || "";

  const efforts =
    models.find((m: ModelCapability) => m.ID === model)?.Efforts ?? [];

  return { agent, model, effort, efforts, modelOverride, effortOverride };
}

/** Maps one capability row onto the vendored model list: only the fields the
 * store actually knows are filled (no invented family or price). */
function pickableModel(model: ModelCapability): PickableModel {
  const capabilities: string[] = [];

  if (model.ImageInput) capabilities.push("image");

  if (model.PDFInput) capabilities.push("pdf");

  if (model.VideoInput) capabilities.push("video");

  return {
    id: model.ID,
    name: model.ID,
    family: "",
    context: formatTokens(model.ContextWindow),
    price: "",
    capabilities,
  };
}

/** The selected model's supported thinking levels, at face value: the
 * capability row carries no per-level budget, so the bar shows the spend
 * alone. */
function effortLevels(efforts: string[]): readonly EffortLevel[] {
  return efforts.map((effort: string): EffortLevel => ({
    key: effort,
    label: effort,
    budget: 0,
  }));
}

/** Reset-row activation: pointer-down, so the pick lands before the focus
 * move (and the popover unmounts before the follow-up click), plus click for
 * keyboard activation. */
function rowHandlers(
  select: () => void
): Pick<ComponentProps<"button">, "onMouseDown" | "onClick"> {
  return {
    onMouseDown: (): void => select(),
    onClick: (): void => select(),
  };
}

/** The one mode pill: `family · effort` on the composer's rail, with the
 * inherited-defaults marker, the model/effort/reset popover, and the
 * model-first squeeze contract. The whole control drops on the group
 * surface (add-agent-groups D9): a group send targets the group, every
 * member runs its own configured model and effort, and there is no single
 * session to override. */
export function ComposerModePill(): ReactElement | null {
  const activeGroupID = useChatStore((s: ChatStore) => s.activeGroupID);
  const models = useChatStore((s: ChatStore) => s.models);
  const setModelOverride = useChatStore((s: ChatStore) => s.setModelOverride);
  const setEffortOverride = useChatStore((s: ChatStore) => s.setEffortOverride);

  const { agent, model, effort, efforts, modelOverride, effortOverride } =
    useEffectiveConfig();

  const [open, setOpen] = useState(false);
  const containerRef = useRef<HTMLDivElement | null>(null);

  useEffect((): (() => void) | undefined => {
    if (!open) return undefined;

    const onMouseDown = (event: MouseEvent): void => {
      // SAFETY: DOM event targets are nodes, and contains() takes one.
      const target = event.target as Node | null;

      if (
        containerRef.current &&
        target &&
        !containerRef.current.contains(target)
      ) {
        setOpen(false);
      }
    };

    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.key === "Escape") setOpen(false);
    };

    document.addEventListener("mousedown", onMouseDown);
    document.addEventListener("keydown", onKeyDown);

    return (): void => {
      document.removeEventListener("mousedown", onMouseDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);

  if (activeGroupID !== null) return null;

  // The marker means "both values are inherited, not chosen" (the audit's
  // inherited-defaults marker): it needs both overrides unset AND a model to
  // inherit — with no agent model configured there is nothing inherited to
  // mark (the old model picker's marker rule).
  const inherited =
    modelOverride === "" && effortOverride === "" && model !== "";

  const family = shortModelName(model);

  // The tooltip keeps the full values the squeeze may ellipsize away (spec:
  // "the full values remain available in the popover and tooltip").
  const tooltip =
    model !== "" ? `${model}${effort !== "" ? ` · ${effort}` : ""}` : undefined;

  /** Returns both overrides to the agent's defaults: the model write settles
   * first (it may drop an effort override the model cannot express), then
   * the effort write clears what remains — the same store actions and the
   * same final cleared pair the two old per-picker default rows produced. */
  const reset = (): void => {
    void (async (): Promise<void> => {
      await setModelOverride("");
      await setEffortOverride("");
    })();

    setOpen(false);
  };

  return (
    <div
      ref={containerRef}
      className="relative flex min-w-0 shrink-[0.01] items-center"
    >
      {/* The pill button copies the vendored trigger's class grammar (the
          trigger cannot host two truncation segments — see the header
          note). px-3 + pe-6 reserve the chevron's corner so the ellipsis
          can never eat it. */}
      <button
        type="button"
        data-testid="composer-mode-pill"
        aria-label="Session model and effort"
        aria-haspopup="true"
        aria-expanded={open}
        title={tooltip}
        onClick={() => setOpen((current: boolean) => !current)}
        onKeyDown={(event: ReactKeyboardEvent<HTMLButtonElement>): void => {
          if (event.key === "Escape") setOpen(false);
        }}
        className="relative flex h-8 min-w-0 items-center rounded-full px-3 pe-6 text-[12.5px] text-muted-foreground transition-colors hover:bg-foreground/[0.06] hover:text-foreground/90 dark:hover:bg-foreground/[0.09]"
      >
        {/* The label row: the model span absorbs squeeze first (min-w-0 +
            truncate); the effort segment and the marker are shrink-0 and
            never ellipsize (spec: the pill ellipsizes the model segment
            first). */}
        <span className="flex min-w-0 items-center gap-1">
          <span data-testid="composer-pill-model" className="min-w-0 truncate">
            {family || "Model"}
          </span>
          {effort !== "" && (
            <>
              <span aria-hidden="true">·</span>
              <span data-testid="composer-pill-effort" className="shrink-0">
                {effort}
              </span>
            </>
          )}
          {inherited && (
            <span
              data-testid="composer-pill-default"
              className="shrink-0 text-[10px] text-muted"
            >
              default
            </span>
          )}
        </span>
        <ChevronDownIcon
          aria-hidden="true"
          className="absolute end-3 top-1/2 size-3 -translate-y-1/2 opacity-60"
        />
      </button>
      <ComposerMenu
        open={open}
        align="start"
        data-testid="composer-pill-popover"
        aria-label="Session mode options"
      >
        {open ? (
          <>
            <div data-testid="composer-pill-model-section">
              <p className="px-2.5 py-1 font-mono text-[10px] tracking-wider text-muted uppercase">
                Model
              </p>
              <ModelPickerList
                models={models.map(pickableModel)}
                selectedId={modelOverride}
                onSelect={(id: string): void => {
                  void setModelOverride(id);
                  setOpen(false);
                }}
                className="max-w-none border-0 p-0"
              />
            </div>
            {/* Only the selected model's supported levels; the whole section
                drops when the model supports none (design D2). */}
            {efforts.length > 0 && (
              <div data-testid="composer-pill-effort-section">
                <p className="px-2.5 py-1 font-mono text-[10px] tracking-wider text-muted uppercase">
                  Effort
                </p>
                <ReasoningEffort
                  levels={effortLevels(efforts)}
                  selectedKey={effortOverride}
                  spent={0}
                  onSelect={(key: string): void => {
                    void setEffortOverride(key);
                    setOpen(false);
                  }}
                  className="max-w-none px-2 pb-2"
                />
              </div>
            )}
            <div className="bg-foreground/[0.06] h-px" />
            <ComposerMenuItem
              data-testid="composer-pill-reset"
              active={modelOverride === "" && effortOverride === ""}
              {...rowHandlers(reset)}
            >
              <span className="flex-1 text-start">Agent defaults</span>
              {agent?.Model && (
                <span className="font-mono text-[10px] text-muted">
                  {agent.Model}
                  {agent.Effort ? ` · ${agent.Effort}` : ""}
                </span>
              )}
            </ComposerMenuItem>
          </>
        ) : null}
      </ComposerMenu>
    </div>
  );
}
