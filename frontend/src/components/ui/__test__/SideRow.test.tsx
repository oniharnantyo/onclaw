/**
 * SideRow tests (task 2.1): a type=button row that renders icon/label/sub/
 * right nodes, defaults its title to a string label, tints the active row
 * with the accent color-mix and the inactive row with the hover chain, and
 * reports clicks plus the odId. State is semantic as well as tinted
 * (refine-chat-surface-identity design D6): `active` emits aria-current and
 * the optional `expanded` emits aria-expanded, omitted on plain rows.
 */
import { act } from "react";
import { fireEvent } from "@testing-library/dom";
import { describe, expect, it, vi } from "vite-plus/test";

import { SideRow } from "../SideRow";
import { renderUI } from "../../__test__/test-utils";

function rowEl(container: HTMLElement): HTMLButtonElement {
  const el = container.querySelector("button");

  if (!el) throw new Error("SideRow rendered no button");

  return el;
}

describe("SideRow", () => {
  it("renders a button row with icon, label, sub, and right nodes", async () => {
    const { container, getByTestId, getByText, unmount } = await renderUI(
      <SideRow
        label="Atlas"
        odId="side-agent-1"
        icon={<i data-testid="row-icon" />}
        sub={<span data-testid="row-sub">gpt-5</span>}
        right={<span data-testid="row-right">3</span>}
      />
    );

    const row = rowEl(container);

    expect(row.type).toBe("button");
    expect(row.getAttribute("data-od-id")).toBe("side-agent-1");
    expect(getByText("Atlas")).not.toBeNull();
    expect(getByTestId("row-icon")).not.toBeNull();
    expect(getByTestId("row-sub")).not.toBeNull();
    expect(getByTestId("row-right")).not.toBeNull();
    // String labels become the fallback title, like onclaw's `title || label`.
    expect(row.title).toBe("Atlas");
    // The optional test hook is absent when omitted (replace-menu-island-
    // git-helper D2): plain rows carry no data-testid attribute at all.
    expect(row.getAttribute("data-testid")).toBeNull();

    await unmount();
  });

  it("carries the optional testId and ariaCurrent page marker when given", async () => {
    const { container, unmount } = await renderUI(
      <SideRow label="Settings" testId="rail-settings" ariaCurrent />
    );

    const row = rowEl(container);

    expect(row.getAttribute("data-testid")).toBe("rail-settings");
    expect(row.getAttribute("aria-current")).toBe("page");

    await unmount();
  });

  it("tints the active row with the accent mix and inactive with the hover chain", async () => {
    const active = await renderUI(<SideRow label="On" active />);
    const inactive = await renderUI(<SideRow label="Off" />);

    const activeClass = rowEl(active.container).className;
    const inactiveClass = rowEl(inactive.container).className;

    expect(activeClass).toContain("var(--accent)");
    expect(activeClass).toContain("text-fg");
    expect(inactiveClass).toContain("text-fg2");
    expect(inactiveClass).toContain("hover:text-fg");
    // Colors are token utilities (both themes re-skin), never literal colors.
    expect(activeClass).not.toMatch(/#[0-9a-fA-F]{3,8}|rgb\(/i);

    await active.unmount();
    await inactive.unmount();
  });

  it("emits aria-current from active and aria-expanded only when expanded is passed", async () => {
    const active = await renderUI(<SideRow label="On" active />);
    const inactive = await renderUI(<SideRow label="Off" />);
    const open = await renderUI(<SideRow label="Group" expanded />);
    const closed = await renderUI(<SideRow label="Group" expanded={false} />);
    const plain = await renderUI(<SideRow label="Plain" />);

    // The active row is the current one — semantic state, not just the
    // tint; accordion headers report their open state (both boolean states
    // render, so the attribute flips), and plain rows omit the attribute.
    expect(rowEl(active.container).getAttribute("aria-current")).toBe("true");
    expect(rowEl(inactive.container).getAttribute("aria-current")).toBeNull();
    expect(rowEl(open.container).getAttribute("aria-expanded")).toBe("true");
    expect(rowEl(closed.container).getAttribute("aria-expanded")).toBe("false");
    expect(rowEl(plain.container).getAttribute("aria-expanded")).toBeNull();

    await active.unmount();
    await inactive.unmount();
    await open.unmount();
    await closed.unmount();
    await plain.unmount();
  });

  it("prefers the explicit title and reports clicks", async () => {
    const onClick = vi.fn();

    const { container, unmount } = await renderUI(
      <SideRow label="Atlas" title="Open agent" onClick={onClick} />
    );

    const row = rowEl(container);

    expect(row.title).toBe("Open agent");

    await act(async () => {
      fireEvent.click(row);
    });

    expect(onClick).toHaveBeenCalledTimes(1);

    await unmount();
  });
});

describe("SideRow two-line variant (chat-session-previews design D1)", () => {
  it("stacks a muted truncated description and grows the row py-wise", async () => {
    const twoLine = await renderUI(
      <SideRow label="Scout" description="here is the plan" />
    );

    const single = await renderUI(<SideRow label="Quiet" />);

    const grown = rowEl(twoLine.container);

    // The row swaps its fixed 30px for the ~38px two-line minimum
    // (refine-roster-space-search design D2); the tint grammar is untouched.
    expect(grown.className).not.toContain("h-[30px]");
    expect(grown.className).toContain("min-h-[38px]");
    expect(grown.className).toContain("py-1");
    expect(grown.className).toContain("items-center");
    expect(grown.className).toContain("gap-2");
    expect(grown.className).toContain("transition-colors");

    // The description stacks as the second line: its own muted, truncated
    // block inside the same min-w-0 flex-1 column, so both lines truncate
    // independently.
    const description = twoLine.getByText("here is the plan");

    expect(description.className).toContain("text-[12px]");
    expect(description.className).toContain("text-muted");
    expect(description.className).toContain("truncate");
    expect(description.parentElement!.className).toContain("min-w-0");
    expect(description.parentElement!.className).toContain("flex-1");

    // Rows without a description render exactly the single-line grammar.
    expect(rowEl(single.container).className).toContain("h-[30px]");
    expect(rowEl(single.container).className).not.toContain("py-1");

    await twoLine.unmount();
    await single.unmount();
  });

  it("keeps the fallback title text-agnostic; an explicit title wins", async () => {
    // The variant stays text-agnostic (no runtime node inspection): the
    // fallback stays the label for ANY description — the caller wanting
    // the snippet in the tooltip composes `title` itself (the rail's
    // preview rows do).
    const stringy = await renderUI(
      <SideRow label="Scout" description="here is the plan" />
    );

    const node = await renderUI(
      <SideRow
        label="Scout"
        description={<span data-testid="presence-word">working…</span>}
      />
    );

    const explicit = await renderUI(
      <SideRow label="Scout" description="here is the plan" title="Open" />
    );

    expect(rowEl(stringy.container).title).toBe("Scout");
    expect(rowEl(node.container).title).toBe("Scout");
    // An explicit title wins on a two-line row too.
    expect(rowEl(explicit.container).title).toBe("Open");

    await stringy.unmount();
    await node.unmount();
    await explicit.unmount();
  });
});
