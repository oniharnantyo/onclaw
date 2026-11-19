/**
 * ChatAssistantMessage (tasks 3.2–3.3, design D2/D5; flattened by
 * `flatten-chat-transcript` design D5/D6): one assistant turn on the
 * MessagePrimitive.GroupedParts switch — reasoning folds behind the
 * vendored reasoning disclosure (its `ghost` variant: a quiet line, not a
 * panel), consecutive tool calls group through the wave-2B ChatToolGroup
 * contract, text renders through the vendored
 * MarkdownText with the shiki highlighter and the mermaid wrapper
 * registered as props, `data-error` parts render the human error card
 * (refine-chat-surface-identity design D3: the classified plain-language
 * headline, the raw error behind a collapsed details disclosure, Retry on
 * the reload path), a
 * `data-compaction` message renders the divider, and a turn's trailing
 * `data-artifacts` part renders the artifacts chips row (add-turn-artifacts
 * design D7). The turn opens with a
 * hairline rule and the session agent's static attribution stub
 * (refine-chat-surface-identity design D2 — the right bar's live face stays
 * the transcript's only live avatar), and the message root carries no width
 * cap and no inset, so
 * the answer, the reasoning line and the tool rows share one left edge and
 * one measure. The footer carries the
 * `n / total` branch picker (offline through the runtime's branch switch)
 * beside the copy and regenerate actions, revealed on hover/focus.
 *
 * Streaming text renders through StreamedMarkdown — react-markdown behind
 * `stabilizeMarkdown` — because the vendored MarkdownText animates its
 * reveal (`useSmooth`), which hides partial text until animation frames
 * land; the stabilizer pre-pass keeps dangling constructs from painting
 * artifacts (spec "Streaming-safe markdown") and is byte-identical on
 * complete text. A completed part always renders through MarkdownText, so
 * the final render of a streamed message equals a one-pass render.
 */
import {
  Suspense,
  createContext,
  lazy,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import type {
  ComponentPropsWithoutRef,
  PropsWithChildren,
  ReactElement,
  ReactNode,
} from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import type { Components } from "react-markdown";
import {
  Check,
  CheckIcon,
  ChevronLeft,
  ChevronRight,
  Copy,
  CopyIcon,
  RefreshCw,
} from "lucide-react";

import {
  type AssistantState,
  type GroupByContext,
  type PartState,
  BranchPickerPrimitive,
  MessagePrimitive,
  groupPartByType,
  useAui,
  useAuiState,
} from "@assistant-ui/react";
import {
  type CodeHeaderProps,
  type MarkdownTextPrimitiveProps,
  type SyntaxHighlighterProps,
} from "@assistant-ui/react-markdown";

import { MermaidDiagram } from "@/components/assistant-ui/elements/mermaid-diagram.aui";
import {
  ReasoningContent,
  ReasoningRoot,
  ReasoningText,
  ReasoningTrigger,
} from "@/components/assistant-ui/elements/reasoning.aui";
import { useCopyToClipboard } from "@/components/assistant-ui/hooks/use-copy-to-clipboard";
import { TooltipIconButton } from "@/components/assistant-ui/elements/tooltip-icon-button";

import type { Artifact } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";
import type { Agent } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import { formatTokens } from "../format";
import { toast } from "../../../lib/toasts";
import { useCapabilities } from "../../../lib/capabilities";
import { copyText } from "../lib/copyText";
import { isNumber, isString, type JsonObject } from "../tools/parse";
import { stabilizeMarkdown } from "../lib/markdownStream";
import { usePanelStore, type PanelStoreState } from "../../panel/store";
import { useChatStore, type ExtendedChatStore } from "../store";
import { toWorkspaceRel } from "../toolPaths";
import { workspaceFileTab } from "../components/panelRenderers";
import { ArtifactsView } from "../components/ArtifactsView";
import { PLAIN_DOC_NAME, exportGeneratedDocument } from "../exportDocument";
import {
  ChatToolGroup,
  resolveToolRenderer,
  type ToolGroupPart,
} from "../tools/aui";
import {
  computerUseApprovalActionOf,
  isComputerUseTool,
} from "../tools/aui/ComputerTool";
import { authorOfMessage } from "../../groups/groupEntries";
import { GroupAttribution } from "../../groups/GroupAttribution";
import { AgentAvatar } from "../../../components";
import { DayGate, MessageTime, useDayBoundary } from "./DayDivider";

/** Adjacent reasoning parts fold behind one disclosure; adjacent tool calls
 * group behind the 2B fold; everything else renders standalone (the
 * thread.aui.tsx reference composition, minus the chain-of-thought tier).
 * Computer-use runs sit one tier above (add-computer-use design D8, user
 * feedback): the run's calls AND the reasoning narrating between them share
 * the `group-computer-run` prefix, so adjacent-coalescing keeps one
 * trajectory card per run instead of a card per call — the reasoning the
 * run absorbs is stream-of-thought, the footer steps carry the actions. */
/** Whether one tool-call part joins a computer-use run: a
 * `mcp__computer-use__*` call, or the "execute"-named approval part the
 * gate parks for one (payload names the computer-use action, design D7). */
function joinsComputerRunPart(part: { type: string }): boolean {
  if (part.type !== "tool-call") return false;

  // SAFETY: the guard above proved the part is a tool-call, and the
  // message primitives' tool-call parts carry the toolName/argsText fields
  // the checks below read.
  const call = part as { toolName?: string; argsText?: string };

  return (
    isComputerUseTool(call.toolName ?? "") ||
    (call.toolName === "execute" &&
      computerUseApprovalActionOf(call.argsText ?? "") !== null)
  );
}

/** The message's groupBy: the base scheme, with computer-run members and
 * every reasoning part lifted under the shared `group-computer-run` prefix.
 * Parts the base leaves standalone keep their standalone path. Recomputed
 * per message render (no memo fingerprint — the tree is small and streams),
 * which keeps the helper's registry-driven standalone resolution intact. */
function useMessageGroupBy(): (
  part: PartState,
  context: GroupByContext
) => readonly `group-${string}`[] {
  return useMemo((): ((
    part: PartState,
    context: GroupByContext
  ) => readonly `group-${string}`[]) => {
    const base = groupPartByType({
      reasoning: ["group-reasoning"],
      "tool-call": ["group-tool"],
      "standalone-tool-call": [],
    });

    return (
      part: PartState,
      context: GroupByContext
    ): readonly `group-${string}`[] => {
      const path = base(part, context);

      if (path.length === 0) return path;

      if (joinsComputerRunPart(part) || part.type === "reasoning") {
        return ["group-computer-run", ...path];
      }

      return path;
    };
  }, []);
}

/** Schemes/fragments that make a markdown href an external navigation
 * target rather than a workspace path (covers http:, mailto:, #anchors,
 * protocol-relative URLs). */
const EXTERNAL_HREF = /^(?:[a-z][a-z0-9+.-]*:|\/\/|#)/i;

/** How long the copy check holds after a copied message (design D12). */
const CHECK_RESET_MS = 1200;

/** The action-row buttons' shared reveal grammar (the message group's
 * hover/focus drives both). */
const ACTION_CLASS =
  "flex h-6 items-center gap-1 rounded px-1.5 text-[11px] text-muted transition-opacity hover:bg-[color-mix(in_oklab,var(--fg)_6%,transparent)] hover:text-fg";

/** The completed-text path loads LAZILY: the vendored markdown element and the
 * shiki element pull the highlighter core (megabytes) into the bundle, and
 * the design wants the first paint of an empty chat to stay lean ("heavy
 * dependencies load lazily"). The chunk lands when the first completed
 * message renders; the streaming path never needs it. */
const MarkdownText = lazy(async () => {
  const mod = await import("@/components/assistant-ui/elements/markdown-text");

  return { default: mod.MarkdownText };
});

const SyntaxHighlighter = lazy(async () => {
  const mod =
    await import("@/components/assistant-ui/elements/shiki-highlighter.aui");

  return { default: mod.SyntaxHighlighter };
});

/** The code block's wrap state (spec chat-view "Code block presentation":
 * "a header with the language label when known, a copy control, and a wrap
 * toggle"). The vendored `CodeHeader` renders the label and the copy control
 * only, and the vendored files are never hand-edited (design D13), so the
 * header is overridden HERE and the wrap is applied through a data attribute
 * on a buddies-side wrapper around the highlighter — the vendored element
 * renders its own `<pre>` and drops the `components` prop, so the rule that
 * switches the wrap lives in the app stylesheet. */
interface CodeWrapValue {
  wrapped: boolean;
  toggle: () => void;
}

const CodeWrapContext = createContext<CodeWrapValue>({
  wrapped: false,
  toggle: (): void => undefined,
});

/** Provides the per-message wrap state to the header and the highlighter. */
function CodeWrapProvider({ children }: { children: ReactNode }): ReactElement {
  const [wrapped, setWrapped] = useState(false);

  const value = useMemo(
    (): CodeWrapValue => ({
      wrapped,
      toggle: (): void => {
        setWrapped((current: boolean): boolean => !current);
      },
    }),
    [wrapped]
  );

  return (
    <CodeWrapContext.Provider value={value}>
      {children}
    </CodeWrapContext.Provider>
  );
}

/** The code block's header: the language label, the copy control and the
 * wrap toggle — the vendored header's grammar (and its class names, so the
 * vendored stylesheet keeps applying) plus the toggle. */
function ChatCodeHeader({ language, code }: CodeHeaderProps): ReactElement {
  const { wrapped, toggle } = useContext(CodeWrapContext);
  const { isCopied, copyToClipboard } = useCopyToClipboard();

  return (
    <div className="aui-code-header-root border-border/50 bg-muted/50 mt-3 flex items-center justify-between rounded-t-xl border border-b-0 px-3.5 py-1.5 text-xs">
      <span className="aui-code-header-language text-muted-foreground font-medium lowercase">
        {language}
      </span>
      <div className="flex items-center gap-1">
        <button
          type="button"
          aria-pressed={wrapped}
          title="Toggle line wrap"
          data-testid="code-wrap-toggle"
          onClick={toggle}
          className="text-muted-foreground hover:text-foreground rounded px-1.5 py-0.5 text-[10px] hover:bg-foreground/10"
        >
          {wrapped ? "No wrap" : "Wrap"}
        </button>
        <TooltipIconButton
          tooltip="Copy"
          onClick={(): void => {
            copyToClipboard(code);
          }}
        >
          {isCopied ? (
            <CheckIcon className="animate-in zoom-in-50 fade-in duration-150" />
          ) : (
            <CopyIcon className="animate-in zoom-in-75 fade-in duration-150" />
          )}
        </TooltipIconButton>
      </div>
    </div>
  );
}

/** Markdown component overrides for the completed-text path: workspace
 * links open the right panel (chat-panels "Preview sources") and fenced code
 * flows through the vendored shiki highlighter — registered at the
 * `SyntaxHighlighter` key the markdown-text element routes code fences to,
 * behind a wrapper that satisfies the slot's narrower prop type. Module-level
 * constants keep the object identities stable for the element's
 * shallow-stable props gate. The wrapper carries the wrap state the header
 * toggles (the element renders its own `<pre>`, so the rule that switches
 * the wrap lives in the app stylesheet). */
const HighlighterSlot: NonNullable<
  MarkdownTextPrimitiveProps["components"]
>["SyntaxHighlighter"] = (props: SyntaxHighlighterProps): ReactElement => {
  const { wrapped } = useContext(CodeWrapContext);

  return (
    <div data-code-wrap={wrapped ? "true" : "false"}>
      <SyntaxHighlighter {...props} />
    </div>
  );
};

const MD_TEXT_COMPONENTS = {
  a: ChatMarkdownLink,
  CodeHeader: ChatCodeHeader,
  SyntaxHighlighter: HighlighterSlot,
};

/** Language-specific overrides: mermaid fences render through the vendored
 * diagram wrapper (design D5). */
const MD_BY_LANGUAGE = { mermaid: { SyntaxHighlighter: MermaidDiagram } };

/** Streaming-markdown overrides — the old layer's token-styled set, minus
 * the code-block chrome a streaming fence does not earn yet (plain monospace
 * while arriving, spec "Code block presentation"). */
const STREAM_COMPONENTS: Components = {
  p: (props: ComponentPropsWithoutRef<"p">) => (
    <p className="mb-2 last:mb-0">{props.children}</p>
  ),
  a: (props: ComponentPropsWithoutRef<"a">) => <ChatMarkdownLink {...props} />,
  blockquote: (props: ComponentPropsWithoutRef<"blockquote">) => (
    <blockquote className="mb-2 border-s-2 border-line ps-3 text-fg2">
      {props.children}
    </blockquote>
  ),
  li: (props: ComponentPropsWithoutRef<"li">) => (
    <li className="mb-1 ml-5 list-disc">{props.children}</li>
  ),
  code: (props: ComponentPropsWithoutRef<"code">) => (
    <code className="rounded-[4px] bg-[color-mix(in_oklab,var(--fg)_6%,transparent)] px-1 py-0.5 font-mono text-[13px]">
      {props.children}
    </code>
  ),
  pre: (props: ComponentPropsWithoutRef<"pre">) => (
    <pre
      data-streaming="true"
      className="od-scroll mb-2 overflow-x-auto rounded-lg border border-line bg-[color-mix(in_oklab,var(--fg)_4%,transparent)] p-3 font-mono text-[12.5px] leading-5 text-fg2"
    >
      {props.children}
    </pre>
  ),
};

/**
 * The markdown link renderer: a path href opens the right panel's preview
 * tab; anything with a scheme, a fragment, or no active agent stays a
 * regular link.
 */
function ChatMarkdownLink(props: ComponentPropsWithoutRef<"a">): ReactElement {
  const activeAgentID = useChatStore((s: ExtendedChatStore) => s.activeAgentID);
  // The tab state lives in the panel kit's store now (add-panel-host D3).
  const openTab = usePanelStore((s: PanelStoreState) => s.open);

  const href = props.href ?? "";

  if (href === "" || EXTERNAL_HREF.test(href) || activeAgentID === null) {
    return (
      <a
        href={href || undefined}
        target="_blank"
        rel="noreferrer"
        className="text-accenttext underline underline-offset-2 hover:opacity-80"
      >
        {props.children}
      </a>
    );
  }

  const relPath = toWorkspaceRel(href);

  return (
    <button
      type="button"
      className="cursor-pointer text-left text-accenttext underline underline-offset-2 hover:opacity-80"
      data-testid={`md-link-${href}`}
      title="Preview in the right panel"
      onClick={() => openTab(workspaceFileTab(activeAgentID, relPath))}
    >
      {props.children}
    </button>
  );
}

/** The streaming text renderer: the partial source stabilized, then parsed
 * synchronously — the text is on the page within the render that received
 * it (the smooth-reveal animation cannot hide it from a reader or a test).
 * remark-gfm rides the stream too: the partial source parses to the same
 * GFM constructs (tables, task lists) the completed path's MarkdownText
 * carries, and streaming is the state the reader sits in longest. */
function StreamedMarkdown({ text }: { text: string }): ReactElement {
  return (
    <div data-streaming="true">
      <Markdown remarkPlugins={[remarkGfm]} components={STREAM_COMPONENTS}>
        {stabilizeMarkdown(text)}
      </Markdown>
    </div>
  );
}

/** The part-payload record guard: `part.data` surfaces as unknown from the
 * aui runtime, so this predicate establishes the record's contract at the
 * render's boundary — every field is again a Json value (the decode domain
 * shared with the tool payload parser) — and the payload predicates below
 * read parsed domain values. */
function isRecord(value: unknown): value is JsonObject {
  return typeof value === "object" && value !== null;
}

/** Reads an error part's message: the record shape the D2 mapping mints for
 * data-error parts ({ message }); a degraded payload keeps the card honest
 * with the reducer's fallback line. */
function errorMessageOf(data: unknown): data is { message: string } {
  return isRecord(data) && isString(data.message);
}

/** Reads the compaction payload's token counters: the record shape the D2
 * mapping mints for data-compaction parts (
 * { tokens_before, tokens_after }); the field checks keep a degraded
 * payload from rendering nonsense. */
function compactionTokens(
  data: unknown
): data is { tokens_before: number; tokens_after: number } {
  return (
    isRecord(data) &&
    isNumber(data.tokens_before) &&
    isNumber(data.tokens_after)
  );
}

/** Reads the compaction payload's checkpoint summary (add-manual-compaction
 * design D2: no checkpoint-fetch binding — the marker event's own payload
 * carries the text, so the reveal is a pure client-local read): the record
 * shape the D2 mapping mints for data-compaction parts ({ summary }); a
 * degraded or pre-summary payload (the field is `omitempty` on the binding)
 * fails the guard and renders no control — the same degraded-payload rule
 * the token guard follows. */
function compactionSummary(data: unknown): data is { summary: string } {
  return isRecord(data) && isString(data.summary);
}

/** The classified failure the error card speaks (refine-chat-surface-identity
 * design D3): the plain-language headline and, when the failure class is
 * recognized, its recovery hint. */
interface TurnErrorClass {
  /** The card's headline — never the raw error string. */
  headline: string;
  /** The recovery path; present only for a recognized failure class. */
  hint?: string;
}

/** The failure classes the card recognizes (refine-chat-surface-identity
 * design D3): a conservative case-insensitive scan of the raw error string,
 * mapped to the plain-language headline and, where the class has one, the
 * recovery hint. Anything unrecognized falls to the honest generic — no
 * invented cause — with the raw string one disclosure away. The classifier
 * is a named bridge: `classify-turn-errors` (backend, typed ErrorKind at
 * the turn loop terminal via the codebase's `errors.As` idiom) retires it. */
function classifyTurnError(message: string): TurnErrorClass {
  const raw = message.toLowerCase();

  if (/connection refused|dial tcp|no such host/.test(raw)) {
    return {
      headline: "The agent couldn't reach the model provider.",
      hint: "Check the network connection and the provider's status, then retry.",
    };
  }

  if (/\b401\b|\b403\b|api key|unauthorized/.test(raw)) {
    return {
      headline: "The model provider rejected the credentials.",
      hint: "Check the provider API key in Settings, then retry.",
    };
  }

  if (/context length|token limit|maximum context|too many tokens/.test(raw)) {
    return {
      headline: "The conversation doesn't fit the model's context window.",
      hint: "Start a new session, then retry.",
    };
  }

  return { headline: "This turn failed." };
}

/** The inline error card (the old ErrorEntry's danger hairline anatomy,
 * re-voiced — refine-chat-surface-identity design D3): the classified
 * plain-language headline (never the raw string), the recovery hint when
 * the failure class is recognized, the complete raw error verbatim behind
 * the collapsed mono details disclosure, and Retry riding the message's
 * existing reload path — the same regeneration the footer's action and the
 * branch picker compose with (failed regeneration keeps the prior variant).
 * Alert semantics stay on the card; Retry stands down while the turn runs. */
function ErrorLine({ message }: { message: string }): ReactElement {
  const aui = useAui();

  const messageRunning = useAuiState(
    (s: AssistantState) => s.message.status?.type === "running"
  );

  // The adapter maps a failed turn to incomplete/error — never running —
  // so the message-status gate alone is unreachable for this card. The
  // store's busy flag is the honest "turn is running" signal reachable
  // from it: the same turn lifecycle the retry path itself sets (and the
  // store refuses regeneration under).
  const turnBusy = useChatStore((s: ExtendedChatStore) => s.busy);

  const running = messageRunning || turnBusy;

  const [detailsOpen, setDetailsOpen] = useState(false);

  const { headline, hint } = classifyTurnError(message);

  return (
    <div
      className="flex flex-col gap-1.5 rounded-md border border-danger/35 bg-danger/5 px-3 py-2"
      data-testid="entry-error"
      role="alert"
    >
      <p className="break-words text-[13px] font-medium leading-5 text-dangertext">
        {headline}
      </p>
      {hint !== undefined && (
        <p className="break-words text-xs leading-4 text-muted">{hint}</p>
      )}
      <div className="flex items-center gap-2">
        {!running && (
          <button
            type="button"
            title="Retry this turn"
            data-testid="btn-retry-turn"
            onClick={() => aui.message.reload()}
            className={ACTION_CLASS}
          >
            <RefreshCw aria-hidden="true" className="size-3" />
            Retry
          </button>
        )}
        <button
          type="button"
          aria-expanded={detailsOpen}
          data-testid="entry-error-details-toggle"
          onClick={() => setDetailsOpen((open: boolean): boolean => !open)}
          className={ACTION_CLASS}
        >
          {detailsOpen ? "Hide technical details" : "Technical details"}
        </button>
      </div>
      {detailsOpen && (
        <pre
          className="text-fg2 max-h-40 overflow-auto rounded-md border border-danger/20 bg-[color-mix(in_oklab,var(--fg)_4%,transparent)] p-2 font-mono text-[12px] leading-4 break-words whitespace-pre-wrap"
          data-testid="entry-error-details"
        >
          {message}
        </pre>
      )}
    </div>
  );
}

/** The compaction divider between turns: hairlines around the display-grade
 * token estimates (the old CompactionDivider's anatomy). When the payload
 * carries the checkpoint's summary (add-manual-compaction design D2: the
 * marker event's own payload), a quiet toggle reveals the text below the
 * divider — the error card's details-disclosure interaction, re-voiced for
 * the spec's "Compaction marker summary affordance". The reveal is pure
 * local view state: nothing reaches the model's working context or the
 * stored log, so there is nothing to persist. */
function CompactionLine({ data }: { data: unknown }): ReactElement | null {
  // The reveal state sits above the tokens guard: hooks must not sit behind
  // a conditional return (the ArtifactsLine rule).
  const [summaryOpen, setSummaryOpen] = useState(false);

  if (!compactionTokens(data)) return null;

  const summary = compactionSummary(data) ? data.summary : "";

  // A payload without summary text (degraded or pre-summary): exactly the
  // bare divider, no control.
  if (summary === "") {
    return (
      <div
        className="flex items-center gap-3 px-2 py-1"
        data-testid="entry-compaction"
      >
        <span className="h-px flex-1 bg-line" />
        <span className="text-xs text-muted">
          Context compacted · {formatTokens(data.tokens_before)} →{" "}
          {formatTokens(data.tokens_after)} tokens
        </span>
        <span className="h-px flex-1 bg-line" />
      </div>
    );
  }

  return (
    <div
      className="flex flex-col gap-1 px-2 py-1"
      data-testid="entry-compaction"
    >
      <div className="flex items-center gap-3">
        <span className="h-px flex-1 bg-line" />
        <span className="text-xs text-muted">
          Context compacted · {formatTokens(data.tokens_before)} →{" "}
          {formatTokens(data.tokens_after)} tokens
        </span>
        <button
          type="button"
          aria-expanded={summaryOpen}
          data-testid="compaction-summary-toggle"
          onClick={() => setSummaryOpen((open: boolean): boolean => !open)}
          className={ACTION_CLASS}
        >
          {summaryOpen ? "Hide summary" : "View summary"}
        </button>
        <span className="h-px flex-1 bg-line" />
      </div>
      {summaryOpen && (
        <p
          className="text-fg2 max-h-64 overflow-y-auto whitespace-pre-wrap break-words border-s-2 border-line ps-3 text-xs leading-relaxed"
          data-testid="compaction-summary-text"
        >
          {summary}
        </p>
      )}
    </div>
  );
}

/** The artifact record a chip renders from: the generated binding's shape
 * (workspace-relative path, byte size, change kind). */
function isArtifact(value: unknown): value is Artifact {
  return isRecord(value) && isString(value.path) && isNumber(value.size);
}

/** Reads an artifacts part's payload: the record shape the D2 mapping mints
 * for data-artifacts parts ({ artifacts, truncated }); a degraded payload
 * renders nothing rather than nonsense (the compaction guard's rule). */
function artifactsPayload(
  data: unknown
): data is { artifacts: Artifact[]; truncated?: boolean } {
  return (
    isRecord(data) &&
    Array.isArray(data.artifacts) &&
    data.artifacts.every(isArtifact)
  );
}

/** The turn's artifacts chips row (add-turn-artifacts design D7): renders
 * from the data-artifacts payload the D2 mapping appends after every other
 * part — outside the tool-call fold by construction. Activation opens the
 * workspace-file preview tab, the same call ChatMarkdownLink makes; with no
 * active agent the chips render non-interactive. A Save As affordance
 * (add-artifact-save-as design D4) rides each chip when an active agent
 * exists AND the host advertises save-dialog (add-host-capabilities task
 * 3.3): the plain base name exports through the host's save dialog, the
 * open session locating the generation's session-scoped artifacts home. */
function ArtifactsLine({ data }: { data: unknown }): ReactElement | null {
  const activeAgentID = useChatStore((s: ExtendedChatStore) => s.activeAgentID);
  // The tab state lives in the panel kit's store now (add-panel-host D3).
  const openTab = usePanelStore((s: PanelStoreState) => s.open);

  // The save-dialog capability gate (add-host-capabilities task 3.3): the
  // chip disappears on hosts without the dialog binding — hidden before it
  // can be invoked, never shown and then failed. The hook sits BEFORE the
  // early return below; hooks must not sit behind one.
  const { has } = useCapabilities();

  if (!artifactsPayload(data)) return null;

  return (
    <ArtifactsView
      artifacts={data.artifacts}
      truncated={data.truncated}
      onOpen={
        activeAgentID === null
          ? undefined
          : (path: string): void =>
              openTab(workspaceFileTab(activeAgentID, path))
      }
      onSaveAs={
        activeAgentID === null || !has("save-dialog")
          ? undefined
          : (path: string): void => {
              const name = path.slice(path.lastIndexOf("/") + 1);

              if (name === "" || !PLAIN_DOC_NAME.test(name)) return;

              const sessionID = useChatStore.getState().activeSessionID ?? "";

              void exportGeneratedDocument(activeAgentID, sessionID, name);
            }
      }
    />
  );
}

/** Wall-clock span a reasoning group spent reasoning, in whole seconds —
 * the vendored trigger's duration read. */
function reasoningDuration(
  timing:
    | {
        startedAt: number;
        completedAt?: number;
      }
    | undefined
): number | undefined {
  if (timing?.completedAt === undefined) return undefined;

  return Math.round((timing.completedAt - timing.startedAt) / 1000);
}

/** The hairline that separates one assistant turn from the one before it
 * (design D6). A message that opens a new day already carries the day
 * divider's own hairlines, so the rule stands down there and the two never
 * stack. */
function TurnRule(): ReactElement | null {
  const { changed } = useDayBoundary();

  if (changed) return null;

  return (
    <div
      aria-hidden="true"
      className="bg-foreground/[0.08] my-3 h-px w-full"
      data-testid="turn-rule"
    />
  );
}

/** The turn's attribution stub (refine-chat-surface-identity design D2):
 * the session agent's face and name opening every assistant turn. The
 * avatar is deliberately STATIC — `useLiveAvatar` is architected as the
 * right bar's single live face (one imperative handle owns the nod/shake
 * reactions; a second instance would make two faces fight over them) — so
 * the stub renders the shared AgentAvatar with no live props under every
 * motion setting. Subagent work stays attributed to the session agent: a
 * subagent's identity lives inside its task tool card, never here.
 *
 * In a GROUP conversation the same stub attributes to the entry's own
 * author instead (add-agent-groups design D7): the per-entry author branch
 * activates only while a group is open — ordinary sessions keep the
 * session-agent path above untouched. */
function TurnAttribution(): ReactElement | null {
  const agents = useChatStore((s: ExtendedChatStore) => s.agents);
  const activeAgentID = useChatStore((s: ExtendedChatStore) => s.activeAgentID);
  const activeGroupID = useChatStore((s: ExtendedChatStore) => s.activeGroupID);
  const messageID = useAuiState((s: AssistantState) => s.message.id);

  const author = useChatStore((s: ExtendedChatStore) =>
    s.activeGroupID === null
      ? null
      : authorOfMessage(s.entries, messageID ?? "")
  );

  if (activeGroupID !== null) {
    // No task state rides the attribution: task state never renders beneath
    // transcript messages (align-group-task-lifecycle design D6, agent-groups
    // spec "State stays off messages") — live work shows on the activity
    // line, stopped roots on the tail notice.
    return <GroupAttribution author={author} />;
  }

  const agent = agents.find((a: Agent) => a.ID === activeAgentID) ?? null;

  if (agent === null) return null;

  return (
    <div
      className="mb-1.5 flex items-center gap-1.5"
      data-testid="turn-attribution"
    >
      <AgentAvatar id={agent.ID} avatar={agent.Avatar} size={16} />
      <span className="text-xs font-medium text-muted">
        {agent.Name || agent.ID}
      </span>
    </div>
  );
}

/** One assistant turn. A compaction message renders as the divider alone. */
/** One `group-computer-run` outer group (add-computer-use design D8, user
 * feedback): when the run carries computer-use calls it renders as ONE
 * trajectory card over the whole span — the reasoning the run bridges rides
 * inside, unrendered, instead of splitting the card per call. A run with no
 * computer-use calls (reasoning beside other tools) renders its children
 * exactly as the base scheme would have. */
function ComputerRunGroup({
  group,
  children,
}: PropsWithChildren<{ group: ToolGroupPart }>): ReactElement {
  const parts = useAuiState((s: AssistantState) => s.message.content);

  const hasComputer = useMemo((): boolean => {
    for (const index of group.indices) {
      // SAFETY: the message content array's parts are union-typed at the
      // primitive boundary; the probe only reads the type/toolName fields
      // and treats absence as undefined.
      const part = parts[index] as
        | { type?: string; toolName?: string }
        | undefined;

      if (
        part?.type === "tool-call" &&
        // SAFETY: the guard above proved the part is a tool-call, the
        // narrower shape joinsComputerRunPart asserts on.
        joinsComputerRunPart(part as { type: string })
      ) {
        return true;
      }
    }

    return false;
  }, [group.indices, parts]);

  if (!hasComputer) {
    return <>{children}</>;
  }

  return <ChatToolGroup group={group}>{children}</ChatToolGroup>;
}

export function ChatAssistantMessage(): ReactElement {
  const content = useAuiState((s: AssistantState) => s.message.content);
  const lead = content[0];

  // Hooks stay above the compaction early return: a hook behind a
  // conditional return violates the rules of hooks (the scheme factory is
  // side-effect-free and its memo runs once per instance either way, so the
  // compaction path is unaffected).
  const groupBy = useMessageGroupBy();

  if (
    lead !== undefined &&
    lead.type === "data" &&
    lead.name === "compaction"
  ) {
    return (
      <div className="group/msg relative">
        <DayGate />
        <CompactionLine data={lead.data} />
      </div>
    );
  }

  return (
    <div className="group/msg group/answer relative">
      <DayGate />
      <TurnRule />
      <TurnAttribution />
      <MessagePrimitive.Root
        data-testid="entry-assistant"
        data-role="assistant"
        className="text-sm leading-relaxed text-fg wrap-break-word"
      >
        <MessagePrimitive.GroupedParts groupBy={groupBy} indicator="never">
          {({
            part,
            children,
          }: MessagePrimitive.GroupedParts.RenderInfo): ReactNode => {
            switch (part.type) {
              case "group-reasoning": {
                const running = part.status.type === "running";

                // The reasoning group is a quiet disclosure line, not a panel
                // (design D5): the vendored element keeps its collapsible
                // mechanics, its streaming preview, and its scroll lock, and
                // the `ghost` variant drops the bordered surface. The trigger
                // carries the glyph, the word, and the chevron on one line;
                // the body opens into an indented, dimmed aside.
                return (
                  <ReasoningRoot
                    variant="ghost"
                    streaming={running}
                    className="my-2"
                  >
                    <ReasoningTrigger
                      active={running}
                      duration={reasoningDuration(part.timing)}
                      className="max-w-none gap-1.5 py-0.5 text-[13px] text-muted-foreground/90 hover:text-foreground"
                    />
                    <ReasoningContent aria-busy={running}>
                      <ReasoningText className="mt-1 max-h-80 ps-3 text-[13px] leading-relaxed text-muted-foreground/80">
                        {children}
                      </ReasoningText>
                    </ReasoningContent>
                  </ReasoningRoot>
                );
              }

              case "group-tool":
                return <ChatToolGroup group={part}>{children}</ChatToolGroup>;
              case "group-computer-run":
                return (
                  <ComputerRunGroup group={part}>{children}</ComputerRunGroup>
                );
              case "text":
                return part.status?.type === "running" ? (
                  <StreamedMarkdown text={part.text} />
                ) : (
                  <CodeWrapProvider>
                    <Suspense fallback={null}>
                      <MarkdownText
                        components={MD_TEXT_COMPONENTS}
                        componentsByLanguage={MD_BY_LANGUAGE}
                      />
                    </Suspense>
                  </CodeWrapProvider>
                );
              case "reasoning":
                return (
                  <div className="text-muted-foreground leading-relaxed whitespace-pre-wrap">
                    {part.text}
                  </div>
                );
              case "tool-call": {
                const Renderer = resolveToolRenderer(part.toolName);

                // A call that renders outside the group (an MCP app, a
                // standalone tool UI) carries its own breathing room; inside
                // a group the group's own margin wraps the whole run and
                // the rows stay tight with each other.
                return (
                  <div className="my-2">
                    {part.toolUI ?? <Renderer {...part} />}
                  </div>
                );
              }

              case "data":
                return part.name === "error" ? (
                  <ErrorLine
                    message={
                      errorMessageOf(part.data)
                        ? part.data.message
                        : "Turn failed"
                    }
                  />
                ) : part.name === "artifacts" ? (
                  <ArtifactsLine data={part.data} />
                ) : null;
              // Tail activity (typing dots / running-tool status line) is
              // owned by the thread's TurnActivity slot; the synthetic
              // indicator would double it.
              case "indicator":
              default:
                return null;
            }
          }}
        </MessagePrimitive.GroupedParts>
      </MessagePrimitive.Root>
      <MessageFooter />
      <MessageTime side="end" />
    </div>
  );
}

/** The hover/focus-revealed footer: the `n / total` branch picker (switching
 * goes through the runtime's branch switch — the adapter's setMessages →
 * setActiveVariant — so it is pure local state, no request) beside the
 * regenerate and copy actions. Copy rides the shared clipboard writer with
 * the danger-toast refusal path (design D12).
 *
 * Regenerate's gate is the turn's real liveness, not the message's: the
 * derived message status only knows streaming text/reasoning entries, so a
 * turn executing a tool (or between iterations) derives "complete"
 * (mapping.ts turnStatus) and the status gate alone would offer a
 * regeneration the store refuses under busy — the same gap ErrorLine works
 * around. The store's busy flag closes it, and both actions stand down
 * while the turn runs. */
function MessageFooter(): ReactElement {
  const aui = useAui();

  const messageRunning = useAuiState(
    (s: AssistantState) => s.message.status?.type === "running"
  );

  const turnBusy = useChatStore((s: ExtendedChatStore) => s.busy);

  const [copied, setCopied] = useState(false);
  const resetRef = useRef<number | null>(null);

  // An unmount mid-window must not setState from the pending reset timer.
  useEffect(
    (): (() => void) => (): void => {
      if (resetRef.current !== null) window.clearTimeout(resetRef.current);
    },
    []
  );

  const onCopy = (): void => {
    // copyText writes on the click gesture — the user-activation window;
    // nothing may await before it (design D12).
    void copyText(aui.message.getCopyText()).then((ok: boolean): void => {
      if (!ok) {
        toast("Copy failed — clipboard access was refused", "danger");

        return;
      }

      if (resetRef.current !== null) window.clearTimeout(resetRef.current);

      setCopied(true);
      resetRef.current = window.setTimeout((): void => {
        resetRef.current = null;
        setCopied(false);
      }, CHECK_RESET_MS);
    });
  };

  return (
    <div
      className="mt-1 flex min-h-7 items-center gap-2 opacity-0 transition-opacity group-hover/msg:opacity-100 group-focus-within/msg:opacity-100"
      data-testid="message-actions"
    >
      <BranchPickerPrimitive.Root
        hideWhenSingleBranch
        className="inline-flex items-center gap-1 text-xs text-muted"
        data-testid="variant-picker"
      >
        <BranchPickerPrimitive.Previous asChild>
          <button
            type="button"
            aria-label="Previous variant"
            data-testid="variant-prev"
            className={ACTION_CLASS}
          >
            <ChevronLeft aria-hidden="true" className="size-3" />
          </button>
        </BranchPickerPrimitive.Previous>
        <span className="font-medium tabular-nums" data-testid="variant-count">
          <BranchPickerPrimitive.Number /> / <BranchPickerPrimitive.Count />
        </span>
        <BranchPickerPrimitive.Next asChild>
          <button
            type="button"
            aria-label="Next variant"
            data-testid="variant-next"
            className={ACTION_CLASS}
          >
            <ChevronRight aria-hidden="true" className="size-3" />
          </button>
        </BranchPickerPrimitive.Next>
      </BranchPickerPrimitive.Root>
      {!messageRunning && !turnBusy && (
        <>
          <button
            type="button"
            aria-label="Regenerate answer"
            data-testid="btn-regenerate"
            title="Regenerate"
            onClick={() => aui.message.reload()}
            className={ACTION_CLASS}
          >
            <RefreshCw aria-hidden="true" className="size-3" />
            Regenerate
          </button>
          <button
            type="button"
            aria-label={copied ? "Copied" : "Copy message"}
            data-copied={copied ? "true" : "false"}
            data-testid="btn-copy-message"
            title="Copy"
            onClick={onCopy}
            className={ACTION_CLASS}
          >
            {copied ? (
              <Check aria-hidden="true" className="size-3 text-success" />
            ) : (
              <Copy aria-hidden="true" className="size-3" />
            )}
            {copied ? "Copied" : "Copy"}
          </button>
        </>
      )}
    </div>
  );
}
