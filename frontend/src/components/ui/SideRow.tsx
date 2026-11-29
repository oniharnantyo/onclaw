/**
 * SideRow: the rail's navigation row (onclaw-v2 parity, design D3) — icon,
 * truncated label, optional sub/right nodes, active state tinted with the
 * accent at 15% (token `color-mix`, both themes). `title` falls back to the
 * label, exactly like onclaw-v2's `title || label`. State is semantic, not
 * just tinted: `active` emits `aria-current`, and an `expanded` value
 * (accordion headers) emits `aria-expanded`.
 *
 * The optional `description` opts a row into the two-line variant
 * (chat-session-previews design D1): a second, muted, single-line-truncated
 * line stacks under the label inside the same min-w-0 flex-1 column (both
 * lines truncate independently) and the row grows from the fixed 30px to a
 * min-h-[38px] py-based height (refine-roster-space-search design D2);
 * `items-center` keeps the content centered in the taller row. Rows without
 * a `description` render exactly the
 * single-line grammar. The `title` fallback stays the label — the variant
 * stays text-agnostic — so a caller wanting the snippet in the tooltip
 * composes `title` itself (the rail's preview rows do).
 */
import type { ReactElement, ReactNode } from "react";

import { cn } from "../../lib/cn";

export function SideRow({
  active = false,
  expanded,
  icon,
  label,
  description,
  sub,
  right,
  onClick,
  odId,
  testId,
  title,
  ariaCurrent,
  ariaControls,
}: {
  active?: boolean;
  /** Accordion headers pass the open state; plain rows omit it. */
  expanded?: boolean;
  icon?: ReactNode;
  label: string;
  /** Opts the row into the two-line variant (design D1); omitting it keeps
   * the single-line row. */
  description?: ReactNode;
  sub?: ReactNode;
  right?: ReactNode;
  onClick?: () => void;
  odId?: string;
  /** Optional test hook; the attribute is absent when omitted. */
  testId?: string;
  title?: string;
  /** Emits `aria-current="page"` even on a non-`active` row. */
  ariaCurrent?: boolean;
  /** Accordion headers point at their content region's id (design D9's
   * aria-controls grammar); omitted on plain rows. */
  ariaControls?: string;
}): ReactElement {
  return (
    <button
      type="button"
      onClick={onClick}
      data-od-id={odId}
      data-testid={testId}
      title={title || label}
      aria-current={ariaCurrent ? "page" : active || undefined}
      aria-expanded={expanded}
      aria-controls={ariaControls}
      className={cn(
        "flex w-full items-center gap-2 rounded-md px-2.5 text-left transition-colors",
        // The variant grows to the ~38px two-line minimum (refine-roster-
        // space-search D2); the single-line grammar keeps its exact 30px.
        description === undefined ? "h-[30px]" : "min-h-[38px] py-1",
        active
          ? "bg-[color-mix(in_oklab,var(--accent)_15%,transparent)] text-fg"
          : "text-fg2 hover:bg-[color-mix(in_oklab,var(--fg)_6%,transparent)] hover:text-fg"
      )}
    >
      {icon}
      {description === undefined ? (
        <span className="min-w-0 flex-1 truncate text-[13px]">{label}</span>
      ) : (
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[13px]">{label}</span>
          <span className="block truncate text-[12px] text-muted">
            {description}
          </span>
        </span>
      )}
      {sub}
      {right}
    </button>
  );
}
