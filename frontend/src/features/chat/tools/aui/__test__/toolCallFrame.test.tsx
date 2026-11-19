/**
 * ToolCallFrame tests (task 4.3): ports the ToolCallCard and toolCollapse
 * scenarios onto the new card — collapsed by default with disclosure, the
 * raw toggle's verbatim panes, the >10-line clamp, the running state as a
 * shimmer label with a live elapsed counter (no spinner; static under
 * reduced motion), in-place running→completed updates, failure styling, the
 * latency rules (none without a timing, formatted with one), edit_file
 * auto-open once with explicit-close precedence, body-failure degradation
 * that leaves siblings intact, and the same flat grammar under both themes.
 * The card is a quiet line, not a panel: no card surface, a receding tool
 * name behind the sentence that carries the payload, and a body that opens
 * under a left hairline rail. Renderers mount standalone with hand-built
 * part props.
 */
import { act } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/dom";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

import { renderUI } from "../../../__test__/test-utils";
import { resetCollapseMap } from "../../collapse";
import { useChatStore } from "../../../store";
import type { Entry } from "../../../types";
import { ToolCallFrame } from "../ToolCallFrame";
import { ExecuteTool } from "../ExecuteTool";
import { EditFileTool, ReadFileTool } from "../FileTools";
import { WebSearchTool } from "../WebTools";
import { partProps, renderWithEntries } from "./harness";
import {
  ToolStatus,
  type ToolActivity,
} from "../../../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";

vi.mock("../../../../../lib/client", () => ({
  client: {
    settings: {
      tools: vi.fn(async (): Promise<never[]> => []),
    },
    chat: {
      browserScreenshot: vi.fn(async (): Promise<never> => {
        throw new Error("no screenshots in tests");
      }),
    },
    // The takeover availability store registers its gateway-presence
    // subscription at import time (add-client-takeover task 4.1) whenever
    // this suite pulls in the tool registry's takeover card.
    events: {
      onClientPresence: vi.fn((): (() => void) => () => undefined),
    },
  },
}));

// The previews' lazy Shiki loader stays out of these chrome assertions.
vi.mock("../../primitives/shikiHighlight", () => ({
  highlightTokens: async (): Promise<null> => null,
  isKnownLanguage: (): boolean => false,
  tokenStyle: (): Record<string, string> => ({}),
}));

beforeEach(async () => {
  vi.clearAllMocks();
  resetCollapseMap();

  await act(async () => {
    useChatStore.setState({ activeAgentID: "a1", entries: [] });
  });
});

describe("ToolCallFrame chrome (task 4.3)", () => {
  it("starts collapsed and opens the body on disclosure", async () => {
    const { unmount } = await renderUI(
      <ReadFileTool
        {...partProps({
          toolCallId: "c1",
          toolName: "read_file",
          argsText: '{"file_path":"/workspace/a.md"}',
          result: "     1\tcontent\n",
        })}
      />
    );

    expect(screen.getByTestId("entry-tool-c1")).toBeTruthy();
    expect(screen.queryByTestId("tool-body-c1")).toBeNull();

    await act(async () => {
      fireEvent.click(screen.getByTestId("tool-header-c1"));
    });

    expect(screen.getByTestId("tool-body-c1")).toBeTruthy();
    expect(
      screen.getByTestId("tool-header-c1").getAttribute("aria-expanded")
    ).toBe("true");

    await act(async () => {
      fireEvent.click(screen.getByTestId("tool-header-c1"));
    });

    expect(screen.queryByTestId("tool-body-c1")).toBeNull();

    await unmount();
  });

  it("the toggle survives a re-render (module collapse map, not local state)", async () => {
    const props = partProps({
      toolCallId: "c1",
      toolName: "read_file",
      argsText: '{"file_path":"/workspace/a.md"}',
      result: "     1\tcontent\n",
    });

    const h = await renderUI(<ReadFileTool {...props} />);

    await act(async () => {
      fireEvent.click(screen.getByTestId("tool-header-c1"));
    });

    expect(screen.getByTestId("tool-body-c1")).toBeTruthy();

    // A streaming re-render mounts a fresh element tree for the same call.
    await h.rerender(<ReadFileTool key="second" {...props} />);

    expect(screen.getByTestId("tool-body-c1")).toBeTruthy();

    await h.unmount();
  });

  it("the raw toggle shows the delivered strings and replaces the formatted body", async () => {
    const { unmount } = await renderUI(
      <ReadFileTool
        {...partProps({
          toolCallId: "c1",
          toolName: "read_file",
          argsText: '{"file_path":"/workspace/a.md"}',
          result: "plain result text",
        })}
      />
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("tool-header-c1"));
    });

    expect(screen.queryByTestId("tool-raw-c1-panes")).toBeNull();

    await act(async () => {
      fireEvent.click(screen.getByTestId("tool-raw-c1-toggle"));
    });

    const panes = screen.getByTestId("tool-raw-c1-panes");

    expect(panes.textContent).toContain('{"file_path":"/workspace/a.md"}');
    expect(panes.textContent).toContain("plain result text");

    await act(async () => {
      fireEvent.click(screen.getByTestId("tool-raw-c1-toggle"));
    });

    expect(screen.queryByTestId("tool-raw-c1-panes")).toBeNull();

    await unmount();
  });

  it("clamps long output behind a show-all control", async () => {
    const longResult = Array.from(
      { length: 15 },
      (_line: undefined, i: number): string => `line ${i}`
    ).join("\n");

    const { unmount } = await renderUI(
      <ReadFileTool
        {...partProps({
          toolCallId: "c1",
          toolName: "read_file",
          argsText: '{"file_path":"/workspace/a.md"}',
          result: longResult,
        })}
      />
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("tool-header-c1"));
    });

    await act(async () => {
      fireEvent.click(screen.getByTestId("tool-raw-c1-toggle"));
    });

    const clamp = screen.getByTestId("tool-raw-c1-result-text");

    expect(clamp.getAttribute("data-clamped")).toBe("true");
    expect(clamp.textContent).not.toContain("line 14");

    await act(async () => {
      fireEvent.click(screen.getByTestId("tool-raw-c1-result-show-all"));
    });

    expect(screen.getByTestId("tool-raw-c1-result-text").textContent).toContain(
      "line 14"
    );

    await unmount();
  });

  it("shows the running state as a shimmer label with a live elapsed counter — no spinner", async () => {
    const call: ToolActivity = {
      call_id: "c1",
      name: "execute",
      arguments: '{"command":"go test ./..."}',
    };

    await act(async () => {
      useChatStore.setState({
        entries: [{ kind: "tool", id: "c1", call, at: recentClock() }],
      });
    });

    const { unmount } = await renderUI(
      <ExecuteTool
        {...partProps({
          toolCallId: "c1",
          toolName: "execute",
          argsText: '{"command":"go test ./..."}',
          status: { type: "running" },
        })}
      />
    );

    const status = screen.getByTestId("tool-status-c1");

    // The glyph carries the state now; the clock stays as the live stat.
    expect(status.textContent).toMatch(/^\d+:\d\d$/);
    const glyph = screen.getByTestId("tool-glyph-c1");

    expect(glyph.getAttribute("data-glyph-state")).toBe("running");
    expect(glyph.querySelector(".animate-pulse")).toBeTruthy();
    // No spinning icon anywhere in the card (the body stays collapsed).
    expect(document.querySelector(".animate-spin")).toBeNull();
    // The command is presented while running (the sentence carries it).
    expect(screen.getByTestId("entry-tool-c1").textContent).toContain(
      "go test ./..."
    );
    expect(screen.queryByTestId("tool-body-c1")).toBeNull();

    await unmount();
  });

  it("under reduced motion the running label is static text", async () => {
    stubReducedMotion(true);

    try {
      const { unmount } = await renderUI(
        <ExecuteTool
          {...partProps({
            toolCallId: "c1",
            toolName: "execute",
            argsText: '{"command":"ls"}',
            status: { type: "running" },
          })}
        />
      );

      const status = screen.getByTestId("tool-status-c1");

      expect(status.getAttribute("data-reduced-motion")).toBe("true");
      expect(status.querySelector(".shimmer")).toBeNull();

      // The running glyph flattens with the label: no pulse, the state
      // reads from the static mark.
      const glyph = screen.getByTestId("tool-glyph-c1");

      expect(glyph.getAttribute("data-reduced-motion")).toBe("true");
      expect(glyph.getAttribute("data-glyph-state")).toBe("running");
      expect(glyph.querySelector(".animate-pulse")).toBeNull();

      await unmount();
    } finally {
      stubReducedMotion(false);
    }
  });

  it("completes in place: one card, no second, outcome sentence replaces the running label", async () => {
    const running = partProps({
      toolCallId: "c1",
      toolName: "web_search",
      argsText: '{"query":"weather"}',
      status: { type: "running" },
    });

    const completed = partProps({
      toolCallId: "c1",
      toolName: "web_search",
      argsText: '{"query":"weather"}',
      result: '{"results":[{"title":"a","url":"https://a.dev","snippet":"s"}]}',
    });

    const h = await renderUI(<WebSearchTool {...running} />);

    expect(screen.getByTestId("tool-status-c1")).toBeTruthy();
    expect(
      screen.getByTestId("tool-glyph-c1").getAttribute("data-glyph-state")
    ).toBe("running");

    // The terminal record re-reports the same call id.
    await h.rerender(<WebSearchTool {...completed} />);

    expect(screen.getAllByTestId("entry-tool-c1")).toHaveLength(1);
    // The glyph advances to the done mark in place — no second card.
    expect(
      screen.getByTestId("tool-glyph-c1").getAttribute("data-glyph-state")
    ).toBe("done");
    expect(screen.queryByTestId("tool-status-c1")).toBeNull();
    expect(screen.queryByTestId("tool-error-c1")).toBeNull();
    expect(screen.getByTestId("entry-tool-c1").textContent).toContain(
      "Found 1 result"
    );

    await h.unmount();
  });

  it("a failed call carries failure styling with the error readable in the body", async () => {
    const { unmount } = await renderUI(
      <ExecuteTool
        {...partProps({
          toolCallId: "c1",
          toolName: "execute",
          argsText: '{"command":"boom"}',
          result: "exit status 1: command not found",
          isError: true,
        })}
      />
    );

    const card = screen.getByTestId("entry-tool-c1");

    // The failed badge is gone — the glyph carries the state now.
    expect(screen.queryByTestId("tool-error-c1")).toBeNull();

    const glyph = screen.getByTestId("tool-glyph-c1");

    expect(glyph.getAttribute("data-glyph-state")).toBe("failed");
    expect(glyph.getAttribute("aria-label")).toBe("failed");
    expect(glyph.className).toContain("text-dangertext");
    // The failure rides the line — the card itself carries no bordered
    // surface (design D3).
    expect(card.className).toContain("text-dangertext");
    expect(card.className).not.toContain("border");
    expect(card.getAttribute("data-tool-state")).toBe("failed");

    await act(async () => {
      fireEvent.click(screen.getByTestId("tool-header-c1"));
    });

    await waitFor((): void => {
      expect(screen.getByTestId("tool-body-c1").textContent).toContain(
        "exit status 1: command not found"
      );
    });

    await unmount();
  });

  it("a part without a timing shows no latency; a timing renders formatted", async () => {
    const first = await renderUI(
      <ReadFileTool
        {...partProps({
          toolCallId: "legacy",
          toolName: "read_file",
          argsText: "{}",
          result: "old",
        })}
      />
    );

    expect(screen.queryByTestId("tool-duration-legacy")).toBeNull();
    // The unnumbered result derives no count either — no micro-stat.
    expect(screen.queryByTestId("tool-stat-legacy")).toBeNull();

    await first.unmount();

    const end = Date.parse("2026-01-01T00:00:02Z");

    const second = await renderUI(
      <ReadFileTool
        {...partProps({
          toolCallId: "timed",
          toolName: "read_file",
          argsText: "{}",
          result: "ok",
          timing: { startedAt: end - 1500, completedAt: end },
        })}
      />
    );

    expect(screen.getByTestId("tool-duration-timed").textContent).toBe("1.5s");

    await second.unmount();
  });

  it("edit_file auto-opens once on the live running→completed edge; explicit close wins", async () => {
    const running = partProps({
      toolCallId: "c-edit",
      toolName: "edit_file",
      argsText:
        '{"file_path":"/workspace/app.ts","old_string":"const a = 1;","new_string":"const a = 2;"}',
      status: { type: "running" },
    });

    const completed = partProps({
      toolCallId: "c-edit",
      toolName: "edit_file",
      argsText:
        '{"file_path":"/workspace/app.ts","old_string":"const a = 1;","new_string":"const a = 2;"}',
      result: "replaced",
    });

    const h = await renderUI(<EditFileTool {...running} />);

    // Running: collapsed (no body yet).
    expect(screen.queryByTestId("tool-body-c-edit")).toBeNull();

    await h.rerender(<EditFileTool {...completed} />);

    // The edge auto-opened the card to show the diff.
    expect(screen.getByTestId("tool-body-c-edit")).toBeTruthy();

    // The reader closes it by hand…
    await act(async () => {
      fireEvent.click(screen.getByTestId("tool-header-c-edit"));
    });

    expect(screen.queryByTestId("tool-body-c-edit")).toBeNull();

    // …and the same call re-reporting its terminal state stays closed.
    await h.rerender(<EditFileTool {...completed} />);

    expect(screen.queryByTestId("tool-body-c-edit")).toBeNull();

    await h.unmount();
  });

  it("a reloaded completed edit (no live edge) starts collapsed", async () => {
    const { unmount } = await renderUI(
      <EditFileTool
        {...partProps({
          toolCallId: "c-edit",
          toolName: "edit_file",
          argsText:
            '{"file_path":"/workspace/app.ts","old_string":"a","new_string":"b"}',
          result: "replaced",
        })}
      />
    );

    expect(screen.queryByTestId("tool-body-c-edit")).toBeNull();

    await unmount();
  });

  it("a body throwing on a malformed payload degrades to the fallback without touching siblings", async () => {
    const spy = vi.spyOn(console, "error").mockImplementation(() => undefined);

    try {
      const { unmount } = await renderUI(
        <>
          <EditFileTool
            {...partProps({
              toolCallId: "c-bad",
              toolName: "edit_file",
              // Parses as an object but carries no usable fields: the
              // shaped body throws and the boundary degrades the card.
              argsText: "{}",
              result: "replaced",
            })}
          />
          <ReadFileTool
            {...partProps({
              toolCallId: "c-good",
              toolName: "read_file",
              argsText: '{"file_path":"/workspace/a.md"}',
              result: "     1\tcontent\n",
            })}
          />
        </>
      );

      await act(async () => {
        fireEvent.click(screen.getByTestId("tool-header-c-bad"));
      });

      expect(screen.getByTestId("tool-fallback-c-bad")).toBeTruthy();

      await act(async () => {
        fireEvent.click(screen.getByTestId("tool-header-c-good"));
      });

      expect(screen.getByTestId("read-body")).toBeTruthy();

      await unmount();
    } finally {
      spy.mockRestore();
    }
  });

  it("renders the header as a quiet line, not a card", async () => {
    const { unmount } = await renderUI(
      <ReadFileTool
        {...partProps({
          toolCallId: "c1",
          toolName: "read_file",
          argsText: '{"file_path":"/workspace/a.md"}',
          result: "     1\tcontent\n",
        })}
      />
    );

    const header = screen.getByTestId("tool-header-c1");

    // The header is a line: no fill, no border, no panel.
    expect(header.className).not.toContain("bg-card");
    expect(header.className).not.toContain("border");
    expect(header.className).toContain("text-muted-foreground");

    // The tool name recedes; the sentence carries the payload.
    expect(screen.getByTestId("tool-name-c1").className).toContain(
      "text-muted-foreground"
    );
    expect(screen.getByTestId("tool-sentence-c1").textContent).toContain(
      "a.md"
    );

    // The body is absent while the line is collapsed…
    expect(screen.queryByTestId("tool-body-c1")).toBeNull();

    await act(async () => {
      fireEvent.click(header);
    });

    // …and opens beneath the header under a left hairline rail.
    const body = screen.getByTestId("tool-body-c1");

    expect(body.className).toContain("border-s");
    expect(body.className).toContain("ps-3");
    expect(body.className).not.toContain("border-t");

    await unmount();
  });

  it("renders the same flat grammar under light and dark themes", async () => {
    for (const theme of ["light", "dark"] as const) {
      document.documentElement.dataset.theme = theme;

      const { unmount } = await renderUI(
        <ReadFileTool
          {...partProps({
            toolCallId: "c1",
            toolName: "read_file",
            argsText: '{"file_path":"/workspace/a.md"}',
            result: "     1\tcontent\n",
          })}
        />
      );

      const card = screen.getByTestId("entry-tool-c1");

      // No card surface in either theme: the call is a line.
      expect(card.className).not.toContain("bg-card");
      expect(card.className).not.toContain("border");
      expect(card.className).not.toContain("rounded");

      // The name recedes behind the sentence in either theme.
      expect(screen.getByTestId("tool-name-c1").className).toContain(
        "text-muted-foreground"
      );
      expect(screen.getByTestId("tool-sentence-c1").className).toContain(
        "text-foreground/90"
      );

      await unmount();
    }

    delete document.documentElement.dataset.theme;
  });
});

describe("status glyph and micro-stat (task 3.2, design D4)", () => {
  it("the four glyph states render: done, running, paused, failed", async () => {
    const { unmount } = await renderUI(
      <>
        <ToolCallFrame
          part={partProps({
            toolCallId: "g-done",
            toolName: "read_file",
            argsText: '{"file_path":"/workspace/a.md"}',
            result: "     1\tcontent\n",
          })}
        />
        <ToolCallFrame
          part={partProps({
            toolCallId: "g-run",
            toolName: "execute",
            argsText: '{"command":"ls"}',
            status: { type: "running" },
          })}
        />
        <ToolCallFrame
          part={partProps({
            toolCallId: "g-paused",
            toolName: "execute",
            args: { command: "rm -rf build/" },
            argsText: "rm -rf build/",
            approval: { id: "int1" },
          })}
        />
        <ToolCallFrame
          part={partProps({
            toolCallId: "g-failed",
            toolName: "execute",
            argsText: '{"command":"boom"}',
            result: "exit status 1",
            isError: true,
          })}
        />
      </>
    );

    // Done: the success tint over the check mark.
    const done = screen.getByTestId("tool-glyph-g-done");

    expect(done.getAttribute("data-glyph-state")).toBe("done");
    expect(done.getAttribute("aria-label")).toBe("done");
    expect(done.className).toContain("text-successtext");

    // Running: the pulsing chevron on the muted line.
    const running = screen.getByTestId("tool-glyph-g-run");

    expect(running.getAttribute("data-glyph-state")).toBe("running");
    expect(running.className).toContain("text-muted-foreground");
    expect(running.querySelector(".animate-pulse")).toBeTruthy();

    // Paused: the warn tint while the call parks the turn on its pending
    // approval (the interrupt id keys it, no decision recorded).
    const paused = screen.getByTestId("tool-glyph-g-paused");

    expect(paused.getAttribute("data-glyph-state")).toBe("paused");
    expect(paused.getAttribute("aria-label")).toBe("paused");
    expect(paused.className).toContain("text-warntext");

    // Failed: the danger tint over the error mark.
    const failed = screen.getByTestId("tool-glyph-g-failed");

    expect(failed.getAttribute("data-glyph-state")).toBe("failed");
    expect(failed.className).toContain("text-dangertext");

    await unmount();
  });

  it("seeded calls carry the glyph through the real mapping, and the count stat when no timing exists", async () => {
    const entries: Entry[] = [
      {
        kind: "user",
        id: "u1",
        turnID: "t1",
        text: "go",
        at: recentClock(),
      },
      {
        kind: "tool",
        id: "seed-done",
        turnID: "t1",
        call: {
          call_id: "c1",
          name: "read_file",
          arguments: '{"file_path":"/workspace/a.md"}',
          status: ToolStatus.ToolStatusCompleted,
          result: "     1\tcontent\n",
        },
        at: recentClock(),
      },
      {
        kind: "tool",
        id: "seed-failed",
        turnID: "t1",
        call: {
          call_id: "c2",
          name: "execute",
          arguments: '{"command":"boom"}',
          status: ToolStatus.ToolStatusFailed,
          is_error: true,
          result: "exit status 1",
        },
        at: recentClock(),
      },
      {
        kind: "tool",
        id: "seed-list",
        turnID: "t1",
        call: {
          call_id: "c3",
          name: "ls",
          arguments: '{"path":"/workspace/src"}',
          status: ToolStatus.ToolStatusCompleted,
          result: "a.ts\nb.ts\n",
        },
        at: recentClock(),
      },
    ];

    await renderWithEntries(entries);

    // Three calls sit below the fold threshold: one line each, glyphs up.
    expect(
      screen
        .getByTestId("tool-glyph-seed-done")
        .getAttribute("data-glyph-state")
    ).toBe("done");
    expect(
      screen
        .getByTestId("tool-glyph-seed-failed")
        .getAttribute("data-glyph-state")
    ).toBe("failed");
    expect(
      screen
        .getByTestId("tool-glyph-seed-list")
        .getAttribute("data-glyph-state")
    ).toBe("done");

    // No timing rides the seeded records — the count stat stands in.
    expect(screen.queryByTestId("tool-duration-seed-done")).toBeNull();
    expect(screen.getByTestId("tool-stat-seed-done").textContent).toBe(
      "1 line"
    );
    expect(screen.getByTestId("tool-stat-seed-list").textContent).toBe(
      "2 entries"
    );
    // A failed call derives no count from its error payload.
    expect(screen.queryByTestId("tool-stat-seed-failed")).toBeNull();
  });

  it("latency wins over the count; the count shows only without a duration", async () => {
    const end = Date.parse("2026-01-01T00:00:02Z");

    const timed = await renderUI(
      <ReadFileTool
        {...partProps({
          toolCallId: "timed",
          toolName: "read_file",
          argsText: '{"file_path":"/workspace/a.md"}',
          result: "     1\tcontent\n",
          timing: { startedAt: end - 1500, completedAt: end },
        })}
      />
    );

    expect(screen.getByTestId("tool-duration-timed").textContent).toBe("1.5s");
    expect(screen.queryByTestId("tool-stat-timed")).toBeNull();

    await timed.unmount();

    const counted = await renderUI(
      <ReadFileTool
        {...partProps({
          toolCallId: "counted",
          toolName: "read_file",
          argsText: '{"file_path":"/workspace/notes.md"}',
          result: "     1\tfirst\n     2\tsecond\n",
        })}
      />
    );

    expect(screen.queryByTestId("tool-duration-counted")).toBeNull();
    expect(screen.getByTestId("tool-stat-counted").textContent).toBe("2 lines");

    await counted.unmount();
  });
});

/** An ISO timestamp a few seconds ago — the live clock's start. */
function recentClock(): string {
  return new Date(Date.now() - 4_000).toISOString();
}

/** jsdom has no matchMedia; the stub mirrors the legacy suites' idiom. */
function stubReducedMotion(reduced: boolean): void {
  interface MediaMatches {
    matches: boolean;
    addEventListener: (type: string, listener: () => void) => void;
    removeEventListener: (type: string, listener: () => void) => void;
  }

  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: (query: string): MediaMatches => ({
      matches: reduced && query.includes("prefers-reduced-motion"),
      addEventListener: (): void => undefined,
      removeEventListener: (): void => undefined,
    }),
  });
}
