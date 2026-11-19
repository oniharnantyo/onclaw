/**
 * Panel host (add-panel-host): the feature-agnostic aside shell ported from
 * the chat right bar's container (merge-right-bar-previews D1–D2,
 * refine-chat-surface-identity D8) — ONE collapsible surface that swaps
 * between the consumer's home element and the open tab strip + renderer,
 * never two columns. The kit owns only the shell: home content comes from
 * the consumer (design D5), view renderers come from the registry
 * (design D2/D6), tab state lives in the panel store (design D3).
 *
 * The home slot (design D5): the SAME home element renders at zero tabs
 * (the island) and, while tabs are open, inside the shell when the pinned
 * entry is active — one shared element, so the two surfaces cannot drift
 * (the shared-element rule from merge-right-bar-previews D3 /
 * add-pinned-identity-tab D3). The pinned entry leads the strip, never
 * carries a close affordance, never moves, and carries `aria-current` while
 * the home is the active surface; activating it shows the home element
 * while every open tab stays listed. With no home provided and no tabs open
 * the host renders nothing.
 *
 * `tabsEnabled` (design D5): false suppresses the tab surface entirely —
 * the aside holds the home content alone (group sessions). Like today's
 * group branch, the suppression runs before any tab rendering: tabs already
 * open stay in the store, invisible, and return when the surface is
 * tab-enabled again.
 *
 * Shell grammar (ported verbatim from the chat bar):
 * - Collapse (design D5) folds the bar to zero inline size but keeps it
 *   mounted — nothing paints or intercepts pointers (`inert` drops the
 *   subtree from the interaction tree), the restore replays from the same
 *   nodes, and `open()` un-collapses (the store's rule). Collapsing lives
 *   in the panel store, not any feature's store.
 * - Below xl the island state is hidden outright (`hidden xl:flex`) and the
 *   tab state renders as a full-height overlay sheet capped to the view,
 *   docking back into the flex row as a column at xl.
 * - One width preference per `widthKey` (default `buddies.chatSidebarWidth`)
 *   for both states: the docked column is drag-resizable by its left edge
 *   through pointer and keyboard affordances, clamped to
 *   `minWidth`/`maxWidth`; the width transition stands down while a drag is
 *   live (1:1 pointer tracking) and re-arms on release.
 *
 * The tab strip rides the shared tablist grammar (fix-ui-audit-findings
 * 3.2): roving tabindex + arrow/Home/End movement, the content panel
 * labelled by the active tab. The pinned home entry is `aria-current`, not
 * a tab, and stays outside the tablist group. The active tab renders its
 * kind's registered view through `getPanelView` — an unknown kind degrades
 * to the not-registered fallback instead of crashing (design D2). Every
 * hook sits above the early returns — the bar stays mounted across
 * home ↔ tab swaps, so the hook order never changes.
 */
import { useEffect, useRef, useState } from "react";
import type {
  CSSProperties,
  KeyboardEvent as ReactKeyboardEvent,
  PointerEvent as ReactPointerEvent,
  ReactElement,
} from "react";
import { X } from "lucide-react";

import { cn } from "../../lib/cn";
import { useLocalNumberPreference } from "../../lib/useLocalPreference";
import { useTablist } from "../../lib/useTablist";
// Side-effect import (design D2, the chat renderers' registration pattern):
// the kit's own machine-screen kind registers at module init, and the host is
// the one module guaranteed to load before any tab of any kind renders — so
// the lookup stays synchronous for it too (add-machine-sandbox task 3.3).
import "./MachineScreen";
import { getPanelView } from "./registry";
import { usePanelStore, type PanelStoreState } from "./store";
import type { PanelTab } from "./types";

const DEFAULT_WIDTH_KEY = "buddies.chatSidebarWidth";

const DEFAULT_WIDTH = 280;

const DEFAULT_MIN_WIDTH = 220;

const DEFAULT_MAX_WIDTH = 560;

export interface PanelHostProps {
  /**
   * The consumer's home element (design D5): the host's content at zero
   * tabs and, while tabs are open, inside the shell when the pinned entry
   * is active — the same element in both places. Null/omitted with no tabs
   * open renders nothing.
   */
  home?: ReactElement | null;
  /**
   * The pinned first strip entry's label and accessible name (design D5):
   * no close affordance, never reordered, `aria-current` while home is the
   * active surface; clicking it activates the home surface.
   */
  homeTab: { label: string; ariaLabel: string };
  /**
   * When false the tab surface is suppressed entirely — the aside holds the
   * home content alone (group sessions, design D5).
   */
  tabsEnabled?: boolean;
  /** The namespaced width preference key (one width per host). */
  widthKey?: string;
  /** Width clamps for the drag and keyboard resizers. */
  minWidth?: number;
  maxWidth?: number;
}

export function PanelHost({
  home,
  homeTab,
  tabsEnabled = true,
  widthKey = DEFAULT_WIDTH_KEY,
  minWidth = DEFAULT_MIN_WIDTH,
  maxWidth = DEFAULT_MAX_WIDTH,
}: PanelHostProps): ReactElement | null {
  const collapsed = usePanelStore((s: PanelStoreState) => s.collapsed);
  const tabs = usePanelStore((s: PanelStoreState) => s.tabs);
  const activeID = usePanelStore((s: PanelStoreState) => s.activeID);
  const activate = usePanelStore((s: PanelStoreState) => s.activate);
  const close = usePanelStore((s: PanelStoreState) => s.close);

  // The home surface is active when no tab is (the pinned entry's
  // `aria-current` state and the shell's home content flag in one).
  const homeActive = activeID === null;

  // One width preference for both states, namespaced per host (design D5).
  const [width, setWidth] = useLocalNumberPreference(widthKey, DEFAULT_WIDTH);

  const asideRef = useRef<HTMLElement | null>(null);

  // The collapsed fold is inert (refine-chat-surface-identity D8): the bar
  // stays mounted at zero inline size, so focus could still tab into its
  // invisible controls — `inert` drops the whole subtree from the
  // interaction tree while the same nodes keep the restore animation alive
  // (no display:none, no unmount).
  useEffect((): void => {
    asideRef.current?.toggleAttribute("inert", collapsed);
  }, [collapsed]);

  // Drag state (refine-chat-surface-identity D8): while a drag is live the
  // width transition stands down for 1:1 pointer tracking and re-arms on
  // release (or cancellation).
  const [resizing, setResizing] = useState(false);

  // The handle rides the bar's left edge, so widening follows the pointer
  // leftward: width = right edge − pointer, clamped. Shared by both states.
  const onResizeStart = (e: ReactPointerEvent<HTMLDivElement>): void => {
    e.preventDefault();
    const aside = asideRef.current;

    if (!aside) return;

    setResizing(true);

    const move = (ev: PointerEvent): void => {
      const right = aside.getBoundingClientRect().right;

      setWidth(
        Math.min(maxWidth, Math.max(minWidth, Math.round(right - ev.clientX)))
      );
    };

    const stop = (): void => {
      setResizing(false);
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", stop);
      window.removeEventListener("pointercancel", stop);
    };

    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", stop);
    window.addEventListener("pointercancel", stop);
  };

  // Keyboard resize (fix-ui-audit-findings 3.3, design D7c): the handle is
  // focusable and reports the bar's width; the handle rides the bar's left
  // edge, so widening follows the edge leftward — ArrowLeft grows the bar,
  // ArrowRight shrinks it — by the same 4px step the drag's pointer moves
  // use, Home/End jump to the clamps. setWidth is the same persist-on-set
  // path a drag release takes, so the width lands in the preference too.
  const onResizeKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>): void => {
    const target =
      e.key === "ArrowLeft"
        ? width + 4
        : e.key === "ArrowRight"
          ? width - 4
          : e.key === "Home"
            ? minWidth
            : e.key === "End"
              ? maxWidth
              : null;

    if (target === null) return;
    e.preventDefault();
    setWidth(Math.min(maxWidth, Math.max(minWidth, target)));
  };

  // The active tab, looked up above the early returns because the hooks
  // below need it before the home-only branch runs (the lookup is pure, so
  // hoisting it is safe). The active surface (add-pinned-identity-tab D4):
  // the home flag wins (a null active id), else the find ?? last fallback
  // keeps a stale id from emptying the bar.
  const activeTab =
    homeActive || tabs.length === 0
      ? null
      : (tabs.find((t: PanelTab) => t.id === activeID) ??
        tabs[tabs.length - 1]);

  // The active tab's registered view (design D2): an unknown kind degrades
  // to the not-registered fallback def. The lookup is synchronous —
  // registration happens at module init, before first render — so no
  // reactivity machinery is needed.
  const activeView = getPanelView(activeTab?.kind ?? "");

  // The preview tabs ride the shared tablist grammar (fix-ui-audit-findings
  // 3.2, design D7b): roving tabindex + arrow/Home/End movement (arrows stop
  // at the ends), the content panel labelled by the active tab. With the
  // pinned home active no preview tab is selected; an arrow key then enters
  // the strip at its near end.
  const { tab: tabProps, panel: panelProps } = useTablist<string>({
    idPrefix: "panel-tab",
    ids: tabs.map((t: PanelTab): string => t.id),
    active: activeID,
    onChange: activate,
  });

  // One inline style for every aside this component returns (the D5 width
  // var; D8's motion): the width transition drives minimize/restore AND the
  // drag width, so it stands down only while a drag is live. SAFETY: the bar
  // reads its width through the CSS custom property in the width class;
  // React's style typing does not model custom properties, so the record is
  // asserted once here.
  const shellStyle = {
    "--sidebar-width": `${width}px`,
    transition: resizing
      ? "none"
      : [
          "width var(--motion-base) var(--ease-standard)",
          "padding var(--motion-base) var(--ease-standard)",
          "margin var(--motion-base) var(--ease-standard)",
          "border-width var(--motion-base) var(--ease-standard)",
        ].join(", "),
  } as CSSProperties;

  // Collapsed (refine-chat-surface-identity D8): the bar folds to zero
  // inline size but stays mounted — nothing paints, nothing intercepts
  // pointers, and the restore animates from these same nodes.
  if (collapsed) {
    shellStyle.width = 0;
    shellStyle.minWidth = 0;
    shellStyle.padding = 0;
    shellStyle.margin = 0;
    shellStyle.borderWidth = 0;
    shellStyle.boxShadow = "none";
    shellStyle.overflow = "hidden";
    shellStyle.pointerEvents = "none";
  }

  // The resize handle, shared by every state of the bar (one width
  // preference drives them all). Offered only while docked (xl+).
  const resizeHandle = (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label="Resize panel"
      tabIndex={0}
      aria-valuemin={minWidth}
      aria-valuemax={maxWidth}
      aria-valuenow={width}
      onPointerDown={onResizeStart}
      onKeyDown={onResizeKeyDown}
      className="absolute inset-y-0 left-0 z-10 hidden w-1.5 cursor-col-resize hover:bg-[color-mix(in_oklab,var(--fg)_8%,transparent)] xl:block"
      data-testid="sidebar-resize"
    />
  );

  // Home-only mode (design D5): zero tabs with a home (the island), or the
  // tab surface suppressed (`tabsEnabled = false` — group sessions; the
  // suppression runs before any tab rendering, so open tabs stay invisible
  // exactly like today's group branch). No home and no tabs: nothing.
  if (!tabsEnabled || tabs.length === 0) {
    if (home === null || home === undefined) return null;

    return (
      <aside
        ref={asideRef}
        className="glass-panel relative m-2 hidden w-[var(--sidebar-width)] shrink-0 flex-col items-center gap-3 rounded-lg border border-line bg-surface p-4 xl:flex"
        style={shellStyle}
        data-testid="chat-right-bar"
      >
        {home}
        {resizeHandle}
      </aside>
    );
  }

  // Which surface owns the content area (refine-chat-surface-identity D8):
  // keying the wrapper on it remounts the node on every home↔tab swap,
  // replaying the fade below.
  const surfaceKey = activeTab?.id ?? "home";

  return (
    <aside
      ref={asideRef}
      className={cn(
        "absolute inset-y-0 right-0 z-30 flex w-[min(100%,var(--sidebar-width))] shrink-0 flex-col border-l border-line bg-surface",
        "shadow-[var(--elev-raised)] xl:relative xl:z-auto xl:w-[var(--sidebar-width)] xl:shadow-none"
      )}
      style={shellStyle}
      data-testid="chat-right-bar"
    >
      <div
        className="flex items-center gap-1 overflow-x-auto border-b border-line p-1"
        data-testid="panel-tabs"
      >
        {home !== null && home !== undefined && (
          <button
            type="button"
            className={cn(
              "flex shrink-0 cursor-pointer items-center rounded-md border px-1.5 py-1",
              homeActive
                ? "border-line bg-[color-mix(in_oklab,var(--fg)_5%,transparent)] text-fg"
                : "border-transparent text-muted"
            )}
            data-testid="panel-identity-tab"
            aria-label={homeTab.ariaLabel}
            title={homeTab.label}
            aria-current={homeActive ? "true" : undefined}
            onClick={(): void => activate(null)}
          >
            {/* Static label (add-pinned-identity-tab D6): the strip entry
                  renders the consumer's plain label — never a live widget. */}
            <span className="min-w-0 truncate text-xs">{homeTab.label}</span>
          </button>
        )}
        {/* Preview tabs own the tablist (fix-ui-audit-findings D7b): the
            pinned home button above carries aria-current and is not a tab,
            so it stays outside the group. The wrapper repeats the strip's
            flex/gap so the row lays out identically. */}
        <div
          role="tablist"
          aria-label="Preview tabs"
          className="flex items-center gap-1"
        >
          {tabs.map((tab: PanelTab) => (
            <div
              key={tab.id}
              className={cn(
                "flex min-w-0 items-center gap-1 rounded-md border px-1.5 py-1",
                tab.id === activeTab?.id
                  ? "border-line bg-[color-mix(in_oklab,var(--fg)_5%,transparent)] text-fg"
                  : "border-transparent text-muted"
              )}
            >
              <button
                type="button"
                {...tabProps(tab.id)}
                className="min-w-0 cursor-pointer truncate text-xs"
                data-testid={`panel-tab-${tab.id}`}
                onClick={() => activate(tab.id)}
              >
                {tab.title}
              </button>
              {/* 24px hit area around the small glyph (fix-ui-audit-findings
                    7.3): the button grows, the X stays size-3. */}
              <button
                type="button"
                className="flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-full text-muted hover:text-fg"
                aria-label={`Close ${tab.title}`}
                title={`Close ${tab.title}`}
                data-testid={`panel-tab-close-${tab.id}`}
                onClick={() => close(tab.id)}
              >
                <X aria-hidden="true" className="size-3" />
              </button>
            </div>
          ))}
        </div>
      </div>
      <div
        className="od-scroll min-h-0 flex-1 overflow-y-auto p-3 text-sm leading-relaxed text-fg"
        data-testid="panel-content"
      >
        <div
          key={surfaceKey}
          {...(activeTab !== null ? panelProps(activeTab.id) : {})}
          className="od-fade"
          data-testid="panel-surface"
        >
          {/* D5 shared-element rule: the consumer's home element renders
              here exactly as it does in the island — one element, both
              surfaces, no drift. */}
          {homeActive && activeTab === null ? home : null}
          {activeTab !== null && (
            <activeView.component key={activeTab.id} tab={activeTab} />
          )}
        </div>
      </div>
      {resizeHandle}
    </aside>
  );
}
