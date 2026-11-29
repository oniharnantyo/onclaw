/**
 * The roster branch (add-group-threads task 4.1, design D7 — the
 * refine-roster-session-history grammar re-owned): ONE implementation of the
 * disclosure branch both rail row kinds render, so the agent rows and the
 * group rows cannot drift. The caller composes the row BODY (the two-line
 * agent SideRow with its preview grammar, or the single-line group SideRow —
 * the preview grammar does not apply to groups) and hands over the branch's
 * contract: the trailing disclosure chevron BESIDE the row's trailing dot
 * (dot inboard, chevron outboard), the grid-template-rows 0fr↔1fr reveal,
 * the live children and the archived children with their relative times,
 * the window-4/load-more-8 progression retiring at exhaustion, and the
 * child's hover delete cross-fade.
 *
 * The reveal (task 4.1, the old rail's grammar): a grid-template-rows track
 * — 0fr collapsed, content-sized when open — with the clip in the row item
 * (min-h-0, overflow-hidden) so the 0fr track collapses fully. Rows stay
 * mounted through both states (bounded by the window, never every archived
 * row) so the 0fr close keeps its animation; a collapsed branch freezes them
 * inert + aria-hidden (toggled in the commit, React-18-safe) — neither
 * focusable nor announced. The HEIGHT transition rides the close only: an
 * open track is content-sized in an auto-height grid, and Chrome resolves a
 * transitioning 1fr track against zero free space — it stuck at 0px (the old
 * rail's live-found round 10). Opening lands immediately; the close keeps
 * the 1fr→0fr animation. Reduced motion needs no branch: the global contract
 * collapses every transition to opacity-only, which snaps these moves.
 *
 * The chevron (design D1/D2) is a sibling of the row button — no
 * nested-button HTML — rotating right-collapsed ↔ down-expanded on the same
 * motion tokens as the reveal it fronts, `aria-expanded` reporting the
 * state. The reveal's wrapper reserves the chevron's corner
 * (`[&>button:first-child]:pe-11`) so the body's trailing content clears it.
 *
 * The children (design D3, the 2026-11-21 multi-live revision): the LIVE
 * children pinned FIRST in the caller's most-recent-first order — several
 * may coexist on the agent rows (the group rows keep their single live
 * chapter) — each with its accent dot and its OWN pulse (`busy` per child:
 * the agent's per-session turn phase, the group's busy set), the newest
 * carrying the `now` marker and the rest relative times; the archived rows
 * follow with their relative times (the caller picks the time source: the
 * agents' LastActivityAt, the chapters' CreatedAt). Each child carries the
 * hover delete affordance — the trash trading places with the time (the old
 * rail's cross-fade) — except where the caller withholds it (`allowLiveDelete`
 * false keeps the pinned group chapter undeletable; the backend's
 * ErrLiveThread stands). Clicks land explicitly through the caller's
 * handlers (the live child's landing and the archived child's open differ
 * per row kind).
 */
import { ChevronDown, Trash2 } from "lucide-react";
import type { ReactElement, ReactNode } from "react";

import { cn } from "../../../lib/cn";
import { relativeTime } from "../../../lib/relativeTime";
import { SideRow } from "../../../components/ui/SideRow";

/**
 * The expanded branch's initial window (refine-roster-session-history
 * design D3): the four most recent archived rows. Trimmed one from the old
 * rail's five because the 280px two-line agent rows eat more column height
 * than the old 26px group rows did.
 */
export const INITIAL_WINDOW = 4;

/**
 * Each load-more activation appends the next batch (design D3 — the old
 * rail's grammar carried over).
 */
export const LOAD_MORE_BATCH = 8;

/**
 * One branch child (design D3): a Session row for the agent branches, an
 * AgentGroupThread row for the group branches — the caller's handlers
 * receive the full `source` record back, so no re-lookup at the call site.
 */
export interface RosterBranchChild<Source> {
  /** The child's id — the key, the testids, the click/delete targets. */
  id: string;
  /** The raw title; "" renders the caller's untitled placeholder. */
  title: string;
  /** The relative-time source (the agent's last activity, the chapter's
   * creation — the caller labels which). */
  time: string;
  /** The live child: pinned first, accent dot, newest reads `now`. */
  live: boolean;
  /** The child's own pulse source: true while THIS child's turn is in
   * flight (the multi-live grammar — one child streaming leaves its
   * siblings still). */
  busy?: boolean;
  /** The viewed-tint join (the active session / the browsed chapter). */
  active: boolean;
  /** The backing record the handlers act on. */
  source: Source;
}

/**
 * One roster row's branch (D7): the caller-composed row body with its
 * trailing chevron and the revealing child list beneath it.
 */
export function RosterBranch<Source>({
  testPrefix,
  metaPrefix,
  childOdPrefix,
  id,
  row,
  displayName,
  noun,
  live,
  archived,
  reducedMotion,
  untitledLabel,
  deleteTitle,
  allowLiveDelete,
  loadMoreLabel,
  windowCount,
  onLoadMore,
  expanded,
  onToggle,
  onChildClick,
  onChildDelete,
}: {
  /** The row kind's testid voice — "agent" or "group": the row, chevron,
   * reveal, child, load-more, and pinned-live testids all derive from it. */
  testPrefix: string;
  /** The child meta/delete testid voice — "session" or "group". */
  metaPrefix: string;
  /** The child rows' od-id prefix — "chat-session" or "chat-group-thread". */
  childOdPrefix: string;
  /** The row's id (the agent's or the group's) — keys the testids and the
   * branch's aria wiring. */
  id: string;
  /** The row body: the caller's SideRow (two-line agent, single-line
   * group). It renders as the wrapper's first child, so the branch's
   * `pe-11` corner reservation applies to it. */
  row: ReactNode;
  /** The row's display voice for the chevron's a11y labels. */
  displayName: string;
  /** What the branch lists — "sessions" or "threads" — for the same
   * labels. */
  noun: string;
  /** The live children, most-recent first; every one is listed — they are
   * the working set and are never windowed (the 2026-11-21 multi-live
   * revision). Empty renders archived children only. */
  live: RosterBranchChild<Source>[];
  /** The archived children in the caller's most-recent-first order (the
   * store's own order — the branch never re-sorts). */
  archived: RosterBranchChild<Source>[];
  /** The reduced-motion read — the pulse stays still under it. */
  reducedMotion: boolean;
  /** The untitled placeholder for a "" title, in the rail's voice. */
  untitledLabel: string;
  /** The delete control's tooltip voice — "Delete session" / "Delete
   * thread". */
  deleteTitle: string;
  /** Whether the LIVE children carry the delete affordance: true on the
   * agent rows (delete is the only removal path for minted threads — /new
   * no longer archives), false on the group rows (the live chapter is
   * backend-refused, ErrLiveThread). */
  allowLiveDelete?: boolean;
  /** The load-more control's label — "Load more sessions" / "Load more
   * threads". */
  loadMoreLabel: string;
  /** The archived window (design D3): initial 4, batches of 8 via
   * onLoadMore. The counter is the caller's component-local state, so it
   * survives expand/collapse and search round-trips untouched. */
  windowCount: number;
  onLoadMore: () => void;
  expanded: boolean;
  onToggle: () => void;
  onChildClick: (child: RosterBranchChild<Source>) => void;
  onChildDelete: (child: RosterBranchChild<Source>) => void;
}): ReactElement {
  // The windowed children (design D3): the live children pinned FIRST (all
  // of them — never windowed), then the archived rows up to the window —
  // the slice is the whole windowing grammar's render half.
  const children = [...live, ...archived.slice(0, windowCount)];
  const showsLoadMore = windowCount < archived.length;

  return (
    <div
      className="flex min-h-0 flex-col"
      data-testid={`${testPrefix}-row-${id}`}
    >
      <div className="group relative [&>button:first-child]:pe-11">
        {row}
        {/* The disclosure chevron (task 4.1, design D1/D2): the row's ONE
            inline control, a sibling of the row button so no nested-button
            HTML — the activation moves the conversation, the chevron only
            toggles the branch IN PLACE, never touching the store (the open
            conversation stays wherever it was). Rotation right-collapsed ↔
            down-expanded rides the same tokens as the reveal it fronts, so
            the two stay in step; aria-expanded reports the state. */}
        <button
          type="button"
          aria-label={
            expanded
              ? `Collapse ${displayName}'s ${noun}`
              : `Expand ${displayName}'s ${noun}`
          }
          aria-expanded={expanded}
          aria-controls={`${testPrefix}-sessions-${id}`}
          data-testid={`${testPrefix}-chevron-${id}`}
          onClick={onToggle}
          className="absolute end-1 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded text-muted transition-colors hover:bg-[color-mix(in_oklab,var(--fg)_8%,transparent)] hover:text-fg"
        >
          <ChevronDown
            aria-hidden="true"
            className={cn(
              // Same tokens as the reveal (D1): the rotation keeps pace
              // with the grid-rows transition.
              "size-3.5 transition-transform duration-[var(--motion-base)] ease-[var(--ease-standard)]",
              !expanded && "-rotate-90"
            )}
          />
        </button>
      </div>
      {/* The branch reveal (task 4.1, the old rail's grammar — the header
          comment carries the full contract). */}
      <div
        className={cn(
          "grid",
          !expanded &&
            "transition-[grid-template-rows] duration-[var(--motion-base)] ease-[var(--ease-standard)]"
        )}
        style={{ gridTemplateRows: expanded ? "1fr" : "0fr" }}
      >
        <div className="flex min-h-0 flex-col overflow-hidden">
          <div
            ref={(el: HTMLDivElement | null): void => {
              // React 18 does not reliably model a conditional `inert`
              // prop; the attribute toggles in the commit, keeping
              // collapsed rows unfocusable for keyboard and assistive
              // tech while the track animates.
              if (el) el.toggleAttribute("inert", !expanded);
            }}
            className="shrink-0 pb-1"
            aria-hidden={!expanded || undefined}
            id={`${testPrefix}-sessions-${id}`}
            data-testid={`${testPrefix}-sessions-${id}`}
          >
            {children.map((child: RosterBranchChild<Source>) => {
              // The `now` marker rides the FIRST live child only (the most
              // recent one); the other live children and the archived rows
              // read their relative times (the multi-live grammar — an
              // older live thread's `now` would lie).
              const newestLive = child.live && live[0]?.id === child.id;
              const deletable = !child.live || allowLiveDelete === true;
              return (
                // Compact indented child rows (design D3): titles align
                // beneath the row's leading column (ml-9 clears the 28px
                // avatar's slot), the row shrinks to 26px via the
                // child-selector override. The live children are pinned
                // FIRST with their accent dots (each pulsing while ITS OWN
                // turn streams — motion allowed) and the newest's `now`
                // marker; archived rows follow with their relative times
                // and the hover delete.
                <div
                  key={child.id}
                  className="group relative ml-9 [&>button]:h-[26px]"
                  data-testid={`${testPrefix}-child-${child.id}`}
                >
                  <SideRow
                    odId={`${childOdPrefix}-${child.id}`}
                    active={child.active}
                    label={child.title || untitledLabel}
                    sub={
                      <span className="flex shrink-0 items-center gap-1.5">
                        {child.live && (
                          // The live child's accent dot: pulsing while
                          // this child's own turn streams (motion
                          // allowed), still otherwise.
                          <span
                            className="flex shrink-0"
                            role={child.busy ? "status" : undefined}
                            data-testid={`${testPrefix}-live-${child.id}`}
                          >
                            <span
                              aria-hidden="true"
                              className={cn(
                                "inline-block h-2 w-2 rounded-full bg-accent",
                                child.busy && !reducedMotion && "od-live"
                              )}
                            />
                            <span className="sr-only">Live</span>
                          </span>
                        )}
                        <span
                          className={cn(
                            "text-[11px] tabular-nums text-muted",
                            deletable &&
                              // The time fades out of the trailing slot on
                              // hover/focus — the delete affordance trades
                              // places with it (design D7, the old rail's
                              // cross-fade); children without delete keep
                              // their time steady.
                              "transition-opacity group-hover:opacity-0 group-focus-within:opacity-0"
                          )}
                          data-testid={`${metaPrefix}-meta-${child.id}`}
                        >
                          {newestLive ? "now" : relativeTime(child.time)}
                        </span>
                      </span>
                    }
                    onClick={() => onChildClick(child)}
                  />
                  {deletable && (
                    // The child's delete affordance (task 4.3, design D7):
                    // a sibling of the row button (no nested-button HTML),
                    // revealed on hover/focus as the time fades out of the
                    // same trailing slot. On the agent rows it now covers
                    // the live children too — delete is the only removal
                    // path for minted threads (/new no longer archives,
                    // refine-roster-session-history section 7); on the group
                    // rows the pinned live chapter keeps none (the backend's
                    // ErrLiveThread stands).
                    <button
                      type="button"
                      aria-label={`Delete ${child.title || untitledLabel}`}
                      title={deleteTitle}
                      data-testid={`${metaPrefix}-delete-${child.id}`}
                      onClick={() => onChildDelete(child)}
                      className="absolute end-1.5 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded text-muted opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100 hover:bg-[color-mix(in_oklab,var(--fg)_8%,transparent)] hover:text-dangertext"
                    >
                      <Trash2
                        aria-hidden="true"
                        className="size-3"
                      />
                    </button>
                  )}
                </div>
              );
            })}
            {showsLoadMore && (
              // The progressive window (task 4.2, design D3): child-
              // aligned quiet control, indented with the rows it extends;
              // retires once every archived row is listed (the
              // showsLoadMore gate).
              <div className="ml-9 flex pb-1 pt-0.5">
                <button
                  type="button"
                  data-testid={`${testPrefix}-load-more-${id}`}
                  onClick={onLoadMore}
                  className="flex h-6 items-center gap-1 rounded-md px-2 text-[11px] text-muted transition-colors hover:bg-[color-mix(in_oklab,var(--fg)_6%,transparent)] hover:text-fg2"
                >
                  <ChevronDown
                    aria-hidden="true"
                    className="size-3"
                  />
                  {loadMoreLabel}
                </button>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
