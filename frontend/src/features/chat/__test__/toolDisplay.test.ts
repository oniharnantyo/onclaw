/**
 * toolDisplay.ts sentence-table tests (task 3.2, design D3): every one of
 * the fifteen builtin tools in both forms (intent while running, outcome
 * when done), the `execute` command-as-sentence special case, browser by
 * `args.action`, the computer-use curated surface keyed by name suffix
 * (add-computer-use design D8), the chip/literal markup grammar, and an
 * MCP name minting no sentence. Counts come only from the delivered
 * payloads.
 */
import { describe, expect, it } from "vite-plus/test";

import {
  countLines,
  formatElapsed,
  formatLatency,
  parseSentenceMarkup,
  toolCount,
  toolDisplayInfo,
  toolSentence,
  urlHost,
  type ToolCatalog,
} from "../tools/toolDisplay";
import type { ToolArgs } from "../tools/parse";

const RUNNING = "running" as const;

const DONE = "done" as const;

/** One row of the table: tool name, args, result, and the two sentences. */
const CASES: {
  name: string;
  args: ToolArgs;
  result?: string;
  intent: string | null;
  outcome: string | null;
}[] = [
  {
    name: "read_file",
    args: { file_path: "/workspace/notes.md" },
    result: "     1\tfirst\n     2\tsecond\n",
    intent: "Reading `/workspace/notes.md`",
    outcome: "Read `/workspace/notes.md` · 2 lines",
  },
  {
    name: "write_file",
    args: { file_path: "/workspace/new.go", content: "package main\n" },
    result: "wrote the file",
    intent: "Writing `/workspace/new.go`",
    outcome: "Wrote `/workspace/new.go` · 1 line",
  },
  {
    name: "edit_file",
    args: { file_path: "/workspace/app.ts" },
    result: "replaced",
    intent: "Editing `/workspace/app.ts`",
    outcome: "Edited `/workspace/app.ts`",
  },
  {
    name: "ls",
    args: { path: "/workspace/src" },
    result: "src/a.ts\nsrc/b.ts\n",
    intent: "Listing `/workspace/src`",
    outcome: "Listed `/workspace/src` · 2 entries",
  },
  {
    name: "ls",
    args: {},
    result: "README.md\n",
    intent: "Listing the workspace",
    outcome: "Listed the workspace · 1 entry",
  },
  {
    name: "glob",
    args: { pattern: "**/*.go" },
    result: "Found 2 files\nmain.go\nutil.go\n",
    intent: "Finding `**/*.go`",
    outcome: "Found 2 paths",
  },
  {
    name: "grep",
    args: { pattern: "TODO", output_mode: "content" },
    result: "/workspace/a.go:4: TODO fix\n/workspace/b.go:9: TODO later\n",
    intent: "Searching `TODO`",
    outcome: "Found 2 matches in 2 files",
  },
  {
    name: "execute",
    args: { command: "go test ./..." },
    result: "ok",
    intent: "`go test ./...`",
    outcome: "`go test ./...`",
  },
  {
    // The backend's alias of `execute` (the same jailed shell): identical
    // sentence, both forms.
    name: "shell",
    args: { command: "go test ./..." },
    result: "ok",
    intent: "`go test ./...`",
    outcome: "`go test ./...`",
  },
  {
    name: "delete_file",
    args: { file_path: "/workspace/old.md" },
    result: "deleted",
    intent: "Deleting `/workspace/old.md`",
    outcome: "Deleted `/workspace/old.md`",
  },
  {
    name: "todo_write",
    args: { items: [{ key: "1", text: "ship", status: "pending" }] },
    result:
      '{"items":[{"key":"1","text":"ship","status":"pending"}],"revision":3}',
    intent: "Updating the plan",
    outcome: "Plan updated · 1 item",
  },
  {
    name: "todo_read",
    args: {},
    result:
      '{"items":[{"key":"1","text":"a","status":"pending"},{"key":"2","text":"b","status":"done"}],"revision":2}',
    intent: "Reading the plan",
    outcome: "Read the plan · 2 items",
  },
  {
    name: "web_search",
    args: { query: "wails v3 release" },
    result:
      '{"results":[{"title":"a","url":"https://a.dev","snippet":"s"},{"title":"b","url":"https://b.dev","snippet":"t"}]}',
    intent: "Searching 'wails v3 release'",
    outcome: "Found 2 results",
  },
  {
    name: "web_fetch",
    args: { url: "https://example.com/docs" },
    result: "<readable text>",
    intent: "Fetching 'https://example.com/docs'",
    outcome: "Fetched 'example.com'",
  },
  {
    name: "http_get",
    args: { url: "https://api.example.com/v1" },
    result: '{"status":"ok"}',
    intent: "Requesting 'https://api.example.com/v1'",
    outcome: "Got 'api.example.com'",
  },
  {
    name: "current_time",
    args: {},
    result: '{"utc":"2026-01-01T00:00:00Z"}',
    intent: "Getting the time",
    outcome: "Got the time",
  },
  {
    // The Browser Use MCP tools key the sentence on the NAME's action
    // suffix (rebrand-browser-use-system-mcp design D5), not args.action.
    name: "mcp__browser-use__navigate",
    args: { url: "https://example.com" },
    result: '{"url":"https://example.com","title":"Example"}',
    intent: "Opening 'https://example.com'",
    outcome: "Opened 'example.com'",
  },
  {
    name: "mcp__browser-use__snapshot",
    args: {},
    result:
      '{"url":"https://example.com","title":"Example","elements":[{"ref":"e1","role":"button","name":"Go"}]}',
    intent: "Capturing the page",
    outcome: "Captured 1 elements",
  },
  {
    name: "mcp__browser-use__screenshot",
    args: {},
    result: '{"path":".browsers/screenshots/1.png","width":800,"height":600}',
    intent: "Taking a screenshot",
    outcome: "Screenshot saved `.browsers/screenshots/1.png`",
  },
  {
    name: "mcp__browser-use__click",
    args: { ref: "e1" },
    result: '{"ok":true,"url":"https://example.com","title":"Example"}',
    intent: "Performing 'click'",
    outcome: "Performed 'click'",
  },
  {
    // The Computer Use MCP tools key the sentence on the NAME's action
    // suffix too (add-computer-use design D8): the curated surface.
    name: "mcp__computer-use__list_apps",
    args: {},
    result: '{"apps":[{"name":"Notes"}]}',
    intent: "Listing the running apps",
    outcome: "Listed the running apps",
  },
  {
    name: "mcp__computer-use__observe_window",
    args: { app: "Notes" },
    result: '{"tree":"...","path":"1.png"}',
    intent: "Observing 'Notes'",
    outcome: "Observed 'Notes'",
  },
  {
    name: "mcp__computer-use__click",
    args: { element: "e1" },
    result: '{"ok":true}',
    intent: "Clicking the target",
    outcome: "Clicked the target",
  },
  {
    // The typed text can be a credential — the sentence names the step
    // only, in both forms (add-computer-use design D7's discipline).
    name: "mcp__computer-use__type",
    args: { element: "e2", text: "hunter2" },
    result: '{"ok":true}',
    intent: "Typing into the field",
    outcome: "Typed into the field",
  },
  {
    name: "mcp__computer-use__key",
    args: { key: "Enter" },
    result: '{"ok":true}',
    intent: "Pressing 'Enter'",
    outcome: "Pressed 'Enter'",
  },
  {
    name: "mcp__computer-use__hotkey",
    args: { keys: "cmd+c" },
    result: '{"ok":true}',
    intent: "Pressing 'cmd+c'",
    outcome: "Pressed 'cmd+c'",
  },
  {
    name: "mcp__computer-use__kill_app",
    args: { app: "Safari" },
    result: '{"ok":true}',
    intent: "Quitting 'Safari'",
    outcome: "Quit 'Safari'",
  },
  {
    name: "mcp__computer-use__stop",
    args: {},
    result: '{"ok":true}',
    intent: "Releasing the desktop",
    outcome: "Released the desktop",
  },
  {
    name: "agent",
    args: { prompt: "research catalog", subagent_type: "researcher" },
    result: "done",
    intent: "Delegating 'research catalog'",
    outcome: "Delegated 'research catalog'",
  },
  {
    name: "task_output",
    args: { task_id: "t-123" },
    result: "ok",
    intent: "Reading task output #t-123",
    outcome: "Read task output #t-123",
  },
  {
    name: "task_stop",
    args: { task_id: "t-123" },
    result: "stopped",
    intent: "Stopping task #t-123",
    outcome: "Stopped task #t-123",
  },
];

describe("toolSentence table (all fifteen builtins, both forms)", () => {
  for (const tc of CASES) {
    it(`${tc.name}: intent and outcome`, () => {
      const intent = toolSentence({
        name: tc.name,
        args: tc.args,
        result: "",
        state: RUNNING,
        isError: false,
      });

      const outcome = toolSentence({
        name: tc.name,
        args: tc.args,
        result: tc.result ?? "",
        state: DONE,
        isError: false,
      });

      expect(intent).toBe(tc.intent);
      expect(outcome).toBe(tc.outcome);
    });
  }

  it("an MCP name mints no sentence (design D3)", () => {
    expect(
      toolSentence({
        name: "mcp__github__search",
        args: { q: "x" },
        result: "{}",
        state: DONE,
        isError: false,
      })
    ).toBeNull();
  });

  it("an unknown computer-use name falls back to the generic action sentence (add-computer-use 3.3)", () => {
    expect(
      toolSentence({
        name: "mcp__computer-use__frobnicate",
        args: { x: 1 },
        result: "{}",
        state: RUNNING,
        isError: false,
      })
    ).toBe("Performing 'frobnicate'");
    expect(
      toolSentence({
        name: "mcp__computer-use__frobnicate",
        args: { x: 1 },
        result: "{}",
        state: DONE,
        isError: false,
      })
    ).toBe("Performed 'frobnicate'");
  });

  it("the bare computer-use prefix with no action mints no sentence", () => {
    expect(
      toolSentence({
        name: "mcp__computer-use__",
        args: {},
        result: "{}",
        state: DONE,
        isError: false,
      })
    ).toBeNull();
  });

  it("computer-use typed text never rides the sentence (add-computer-use D7)", () => {
    const sentence = toolSentence({
      name: "mcp__computer-use__type",
      args: { element: "e2", text: "hunter2" },
      result: '{"ok":true}',
      state: DONE,
      isError: false,
    });

    expect(sentence).toBe("Typed into the field");
    expect(sentence).not.toContain("hunter2");
  });

  it("the retired built-in browser name mints no sentence — historical transcripts fall back", () => {
    expect(
      toolSentence({
        name: "browser",
        args: { action: "navigate", url: "https://example.com" },
        result: "{}",
        state: DONE,
        isError: false,
      })
    ).toBeNull();
  });

  it("a tool with no derivable payload mints no sentence", () => {
    expect(
      toolSentence({
        name: "read_file",
        args: {},
        result: "",
        state: DONE,
        isError: false,
      })
    ).toBeNull();
    expect(
      toolSentence({
        name: "execute",
        args: {},
        result: "",
        state: DONE,
        isError: false,
      })
    ).toBeNull();
  });

  it("counts never fabricate: empty search result says zero", () => {
    expect(
      toolSentence({
        name: "web_search",
        args: { query: "q" },
        result: '{"results":[]}',
        state: DONE,
        isError: false,
      })
    ).toBe("Found 0 results");
  });
});

describe("parseSentenceMarkup (D3 grammar)", () => {
  it("splits chips, literals, and plain runs", () => {
    const segments = parseSentenceMarkup("Read `/a.md` · 2 lines");

    expect(segments).toEqual([
      { text: "Read ", kind: "text" },
      { text: "/a.md", kind: "chip" },
      { text: " · 2 lines", kind: "text" },
    ]);
  });

  it("parses quoted literals", () => {
    expect(parseSentenceMarkup("Searching 'wails v3' now")).toEqual([
      { text: "Searching ", kind: "text" },
      { text: "wails v3", kind: "literal" },
      { text: " now", kind: "text" },
    ]);
  });

  it("an unterminated marker stays plain text", () => {
    expect(parseSentenceMarkup("a `b")).toEqual([
      { text: "a `b", kind: "text" },
    ]);
  });
});

describe("display metadata (task 3.3 fallback)", () => {
  const catalog: ToolCatalog = {
    read_file: { name: "read_file", displayName: "Read File", iconKey: "file" },
  };

  it("the catalog wins for a known name", () => {
    expect(toolDisplayInfo("read_file", catalog)).toEqual({
      displayName: "Read File",
      iconKey: "file",
    });
  });

  it("the raw name is the fallback for an unknown or MCP name", () => {
    expect(toolDisplayInfo("mcp__x__y", catalog)).toEqual({
      displayName: "mcp__x__y",
      iconKey: "plug",
    });
    expect(toolDisplayInfo("grep", null)).toEqual({
      displayName: "grep",
      iconKey: "plug",
    });
  });
});

describe("latency and clock formatting", () => {
  it("formats latencies without fabricating precision", () => {
    expect(formatLatency(340)).toBe("340ms");
    expect(formatLatency(1200)).toBe("1.2s");
    expect(formatLatency(15400)).toBe("15s");
    expect(formatLatency(64_000)).toBe("1m 04s");
  });

  it("formats the live elapsed clock", () => {
    const start = "2026-01-01T00:00:00Z";

    expect(formatElapsed(start, Date.parse(start) + 5_000)).toBe("0:05");
    expect(formatElapsed(start, Date.parse(start) + 65_000)).toBe("1:05");
  });

  it("counts lines the way the sentence table does", () => {
    expect(countLines("")).toBe(0);
    expect(countLines("a\n")).toBe(1);
    expect(countLines("a\nb\n")).toBe(2);
  });

  it("splits hosts from URLs", () => {
    expect(urlHost("https://example.com/x?y=1")).toBe("example.com");
    expect(urlHost("not a url")).toBe("not a url");
  });
});

describe("micro-stat counts (task 3.2, design D4)", () => {
  /** One toolCount call: a completed call with the given fields. */
  function count(
    name: string,
    args: ToolArgs,
    result: string,
    overrides: { state?: "running" | "done"; isError?: boolean } = {}
  ): string | null {
    return toolCount({
      name,
      args,
      result,
      state: overrides.state ?? DONE,
      isError: overrides.isError ?? false,
    });
  }

  it("derives the count the display mapping computes for the delivered payload", () => {
    expect(
      count(
        "read_file",
        { file_path: "/w/a.md" },
        "     1\tfirst\n     2\tsecond\n"
      )
    ).toBe("2 lines");
    expect(
      count("read_file", { file_path: "/w/a.md" }, "     1\tfirst\n")
    ).toBe("1 line");
    expect(
      count(
        "write_file",
        { file_path: "/w/new.go", content: "package main\n" },
        "wrote"
      )
    ).toBe("1 line");
    expect(count("ls", { path: "/w/src" }, "a.ts\nb.ts\n")).toBe("2 entries");
    expect(count("glob", { pattern: "**/*.ts" }, "a.ts\nb.ts\nc.ts\n")).toBe(
      "3 paths"
    );
    expect(
      count(
        "grep",
        { pattern: "x", output_mode: "content" },
        "a.ts:1:let x\nb.ts:2:let x\n"
      )
    ).toBe("2 matches");
    expect(
      count(
        "web_search",
        { query: "weather" },
        '{"results":[{"title":"a","url":"https://a.dev","snippet":"s"}]}'
      )
    ).toBe("1 result");
    expect(
      count(
        "todo_write",
        { items: [{ key: "k1" }] },
        '{"items":[{"key":"k1"}]}'
      )
    ).toBe("1 item");
    expect(count("task_list", {}, "#1 first\n#2 second\n")).toBe("2 tasks");
    expect(
      count(
        "mcp__browser-use__snapshot",
        {},
        '{"elements":[{"role":"button"},{"role":"textbox"}]}'
      )
    ).toBe("2 elements");
  });

  it("mints no count where the mapping derives none", () => {
    // The command is the sentence — no count rides it.
    expect(count("execute", { command: "ls" }, "out")).toBeNull();
    // The diff is the body — no count.
    expect(count("edit_file", { file_path: "/w/a.ts" }, "replaced")).toBeNull();
    // An unnumbered read result has no rows to count.
    expect(
      count("read_file", { file_path: "/w/a.md" }, "plain text")
    ).toBeNull();
    // Unknown and MCP tools mint no count.
    expect(count("mcp__other__tool", {}, "{}")).toBeNull();
    // The browser actions without a delivered list mint none.
    expect(
      count("mcp__browser-use__navigate", { url: "https://a.dev" }, "ok")
    ).toBeNull();
  });

  it("reads nothing from a running or failed call", () => {
    expect(
      count("read_file", { file_path: "/w/a.md" }, "     1\tc\n", {
        state: RUNNING,
      })
    ).toBeNull();
    expect(
      count("grep", { pattern: "x", output_mode: "content" }, "exit status 1", {
        isError: true,
      })
    ).toBeNull();
  });
});
