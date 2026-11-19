/**
 * Tool display grammar (task 3.2, design D3): one-liner sentences for the
 * fifteen builtin tools — an intent form while the call runs, an outcome
 * form when it ends — ported from onclaw-v2's table and re-keyed to
 * buddies' tool catalog. A tiny markup grammar rides inside the sentence
 * strings: `` `x` `` renders a mono chip, `'x'` a quoted literal; the card
 * splits them with `parseSentenceMarkup`. Unknown and MCP tools mint no
 * sentence (null) — the header shows the display name and status word only.
 * Nothing here invents information: counts come from the delivered result,
 * and a form that cannot be computed degrades to the plain intent form.
 */
import type { IconName } from "../../../components/ui/Icon";
import {
  isObject,
  isString,
  parseToolResult,
  str,
  type ToolArgs,
} from "./parse";

/** The MCP namespace prefix the Browser Use system server's tools surface
 * under (design D6). Matched as a PREFIX — never exact equality — because a
 * name collision can suffix the server key in pathological cases. */
const BROWSER_USE_PREFIX = "mcp__browser-use__";

/** The MCP namespace prefix the Computer Use system server's curated tools
 * surface under (add-computer-use design D8). Matched as a PREFIX for the
 * same collision-suffix reason as the browser prefix. */
const COMPUTER_USE_PREFIX = "mcp__computer-use__";

/** Which form of the sentence the card needs. "failed" and legacy terminal
 * records (no status) read the outcome form when one exists. */
export type SentenceState = "running" | "done";

/** One renderable chunk of a sentence. */
export interface SentenceSegment {
  text: string;
  /** "chip" (`` `x` ``) renders mono; "literal" ('x') renders quoted. */
  kind: "text" | "chip" | "literal";
}

/** The display metadata the settings tools catalog carries per tool. */
export interface ToolCatalogEntry {
  name: string;
  displayName: string;
  iconKey: string;
}

/** The catalog keyed by raw tool name (the chat store's slice, task 3.3). */
export type ToolCatalog = Record<string, ToolCatalogEntry>;

/** Splits a sentence string into renderable segments (markup per D3). */
export function parseSentenceMarkup(sentence: string): SentenceSegment[] {
  const segments: SentenceSegment[] = [];

  let plain = "";
  let cursor = 0;

  const flushPlain = (): void => {
    if (plain !== "") {
      segments.push({ text: plain, kind: "text" });
      plain = "";
    }
  };

  while (cursor < sentence.length) {
    const char = sentence[cursor];

    if (char === "`" || char === "'") {
      const end = sentence.indexOf(char, cursor + 1);

      if (end > cursor + 1) {
        flushPlain();
        segments.push({
          text: sentence.slice(cursor + 1, end),
          kind: char === "`" ? "chip" : "literal",
        });
        cursor = end + 1;

        continue;
      }
    }

    plain += char;
    cursor += 1;
  }

  flushPlain();

  return segments;
}

/** Counts the lines of a text payload (a trailing newline opens no line). */
export function countLines(text: string): number {
  if (text === "") return 0;

  return text.replace(/\n$/, "").split("\n").length;
}

/** The number carried by a web_search / browser result list, or null. */
function resultCount(result: string, listKey?: string): number | null {
  if (listKey === undefined) return null;

  const parsed = parseToolResult(result);

  if (!isObject(parsed)) return null;

  const list = parsed[listKey];

  return Array.isArray(list) ? list.length : null;
}

/** Line count of a read_file result (the `%6d\t` numbered form) or null. */
function readLineCount(result: string): number | null {
  if (/^No content read from /.test(result)) return 0;

  const numbered = result
    .split("\n")
    .filter((line: string): boolean => /^\s*\d+\t/.test(line)).length;

  return numbered > 0 ? numbered : null;
}

/** Path count of a glob/ls result (newline-joined paths, optional header). */
function pathCount(result: string): number | null {
  const header = /^Found \d+ files?\n/.exec(result);

  const body = header === null ? result : result.slice(header[0].length);

  if (body === "" || /^No files found/.test(body)) return 0;

  return body.replace(/\n$/, "").split("\n").length;
}

/** Match/file counts of a grep result, per its output mode. */
interface GrepCounts {
  matches: number | null;
  files: number | null;
}

function grepCounts(result: string, outputMode: string): GrepCounts {
  if (/^No (files found|matches found)/.test(result))
    return { matches: 0, files: 0 };

  if (outputMode === "content") {
    const lines = result.replace(/\n$/, "").split("\n");

    if (lines.length === 0 || (lines.length === 1 && lines[0] === ""))
      return { matches: 0, files: 0 };

    const files = new Set(
      lines.map((line: string): string => {
        // `path:line:content` (line numbers default on) or `path:content`.
        const secondColon = line.indexOf(":", line.indexOf(":") + 1);
        const cut = secondColon > 0 ? secondColon : line.indexOf(":");

        return line.slice(0, cut);
      })
    );

    return { matches: lines.length, files: files.size };
  }

  const files = pathCount(result);

  return { matches: files, files };
}

/** Splits a URL into a display host, or returns the input unchanged. */
export function urlHost(url: string): string {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}

interface SentenceInput {
  name: string;
  args: ToolArgs | null;
  result: string;
  state: SentenceState;
  isError: boolean;
}

type SentenceFn = (input: SentenceInput) => string | null;

/** The `path` field of the browser screenshot's typed JSON result. */
function resultJSONPath(result: string): string | null {
  const parsed = parseToolResult(result);

  if (!isObject(parsed)) return null;

  const path = parsed.path;

  return isString(path) && path !== "" ? path : null;
}

function sentenceReadFile(input: SentenceInput): string | null {
  const { args, result, state } = input;
  const path = str(args, "file_path");

  if (path === "") return null;

  if (state === "running") return `Reading \`${path}\``;

  const lines = readLineCount(result);

  return lines === null
    ? `Read \`${path}\``
    : `Read \`${path}\` · ${lines} ${lines === 1 ? "line" : "lines"}`;
}

function sentenceWriteFile(input: SentenceInput): string | null {
  const { args, state } = input;
  const path = str(args, "file_path");

  if (path === "") return null;

  if (state === "running") return `Writing \`${path}\``;

  const lines = countLines(str(args, "content"));

  return lines > 0
    ? `Wrote \`${path}\` · ${lines} ${lines === 1 ? "line" : "lines"}`
    : `Wrote \`${path}\``;
}

function sentenceEditFile(input: SentenceInput): string | null {
  const { args, state } = input;
  const path = str(args, "file_path");

  if (path === "") return null;

  return state === "running" ? `Editing \`${path}\`` : `Edited \`${path}\``;
}

function sentenceLs(input: SentenceInput): string | null {
  const { args, result, state } = input;
  const path = str(args, "path");

  const target = path === "" ? "the workspace" : `\`${path}\``;

  if (state === "running") return `Listing ${target}`;

  const count = pathCount(result);

  return count === null
    ? `Listed ${target}`
    : `Listed ${target} · ${count} ${count === 1 ? "entry" : "entries"}`;
}

function sentenceGlob(input: SentenceInput): string | null {
  const { args, result, state } = input;
  const pattern = str(args, "pattern");

  if (pattern === "") return null;

  if (state === "running") return `Finding \`${pattern}\``;

  const count = pathCount(result);

  return count === null
    ? `Found \`${pattern}\` matches`
    : `Found ${count} ${count === 1 ? "path" : "paths"}`;
}

function sentenceGrep(input: SentenceInput): string | null {
  const { args, result, state } = input;
  const pattern = str(args, "pattern");
  const outputMode = str(args, "output_mode");

  if (pattern === "") return null;

  if (state === "running") return `Searching \`${pattern}\``;

  const { matches, files } = grepCounts(result, outputMode);

  if (matches === null || files === null) return `Searched \`${pattern}\``;

  if (matches === 0) return `No matches for \`${pattern}\``;

  if (outputMode === "content" && files > 1)
    return `Found ${matches} ${matches === 1 ? "match" : "matches"} in ${files} files`;

  return `Found ${matches} ${matches === 1 ? "match" : "matches"}`;
}

/** The `execute` special case (design D3): the command IS the sentence. The
 * backend also registers the same jailed shell under the alias `shell`,
 * which renders identically. */
function sentenceExecute(input: SentenceInput): string | null {
  const command = str(input.args, "command").trim();

  if (command === "") return null;

  return `\`${command}\``;
}

function sentenceDeleteFile(input: SentenceInput): string | null {
  const { args, state } = input;
  const path = str(args, "file_path");

  if (path === "") return null;

  return state === "running" ? `Deleting \`${path}\`` : `Deleted \`${path}\``;
}

function sentenceTodoWrite(input: SentenceInput): string | null {
  const { args, result, state } = input;

  if (state === "running") return "Updating the plan";

  const items = resultCount(result, "items");
  const argItems = args?.items;
  const count = items ?? (Array.isArray(argItems) ? argItems.length : null);

  return count === null
    ? "Plan updated"
    : `Plan updated · ${count} ${count === 1 ? "item" : "items"}`;
}

function sentenceTodoRead(input: SentenceInput): string | null {
  const { args, result, state } = input;

  if (state === "running") return "Reading the plan";

  const items = resultCount(result, "items");
  const argItems = args?.items;
  const count = items ?? (Array.isArray(argItems) ? argItems.length : null);

  return count === null
    ? "Read the plan"
    : `Read the plan · ${count} ${count === 1 ? "item" : "items"}`;
}

function sentenceWebSearch(input: SentenceInput): string | null {
  const { args, result, state } = input;
  const query = str(args, "query");

  if (query === "") return null;

  if (state === "running") return `Searching '${query}'`;

  const count = resultCount(result, "results");

  return count === null
    ? `Searched '${query}'`
    : `Found ${count} ${count === 1 ? "result" : "results"}`;
}

function sentenceWebFetch(input: SentenceInput): string | null {
  const { args, state } = input;
  const url = str(args, "url");

  if (url === "") return null;

  return state === "running"
    ? `Fetching '${url}'`
    : `Fetched '${urlHost(url)}'`;
}

function sentenceHttpGet(input: SentenceInput): string | null {
  const { args, state } = input;
  const url = str(args, "url");

  if (url === "") return null;

  return state === "running" ? `Requesting '${url}'` : `Got '${urlHost(url)}'`;
}

function sentenceCurrentTime(input: SentenceInput): string | null {
  return input.state === "running" ? "Getting the time" : "Got the time";
}

/** The browser sentence is keyed by the tool name's action suffix (design
 * D5): the discrete MCP tools carry the action in the NAME, not the args. */
function sentenceBrowser(input: SentenceInput, action: string): string | null {
  const { args, result, state } = input;

  switch (action) {
    case "":
      return null;
    case "navigate": {
      const url = str(args, "url");

      if (url === "") return "Opening the page";

      return state === "running"
        ? `Opening '${url}'`
        : `Opened '${urlHost(url)}'`;
    }

    case "snapshot":
      return state === "running"
        ? "Capturing the page"
        : `Captured ${resultCount(result, "elements") ?? "the page's"} elements`;
    case "screenshot": {
      const path = resultJSONPath(result);

      return state === "running" || path === null
        ? "Taking a screenshot"
        : `Screenshot saved \`${path}\``;
    }

    case "cookies":
      return state === "running"
        ? "Reading cookies"
        : `Read ${resultCount(result, "cookies") ?? "the"} cookies`;
    default:
      // Click, type, press, scroll, and friends: the action names the step.
      return state === "running"
        ? `Performing '${action}'`
        : `Performed '${action}'`;
  }
}

function sentenceTaskCreate(input: SentenceInput): string | null {
  const { args, state } = input;
  const subject = str(args, "subject");

  if (state === "running") {
    return subject !== "" ? `Creating task '${subject}'` : "Creating task";
  }

  return subject !== "" ? `Created task '${subject}'` : "Created task";
}

function sentenceTaskGet(input: SentenceInput): string | null {
  const { args, state } = input;
  const id = str(args, "taskId");
  const target = id !== "" ? `#${id}` : "task";

  return state === "running" ? `Getting task ${target}` : `Got task ${target}`;
}

function sentenceTaskUpdate(input: SentenceInput): string | null {
  const { args, state } = input;
  const id = str(args, "taskId");
  const status = str(args, "status");
  const target = id !== "" ? `#${id}` : "task";

  if (state === "running") {
    return status !== ""
      ? `Updating task ${target} (${status})`
      : `Updating task ${target}`;
  }

  return status !== ""
    ? `Updated task ${target} (${status})`
    : `Updated task ${target}`;
}

function sentenceTaskList(input: SentenceInput): string | null {
  const { result, state } = input;

  if (state === "running") return "Listing tasks";

  const parsed = parseToolResult(result);

  const text =
    isObject(parsed) && isString(parsed.result) ? parsed.result : result;

  if (/^No tasks found/i.test(text)) return "No tasks found";

  const count = text
    .split("\n")
    .filter((line: string): boolean => /^#\d+/.test(line.trim())).length;

  return count > 0
    ? `Listed ${count} ${count === 1 ? "task" : "tasks"}`
    : "Listed tasks";
}

function sentenceAgent(input: SentenceInput): string | null {
  const { args, state } = input;

  const target =
    str(args, "description") ||
    str(args, "prompt") ||
    str(args, "subagent_type") ||
    "task";

  if (state === "running") {
    return `Delegating '${target}'`;
  }

  return `Delegated '${target}'`;
}

function sentenceTaskOutput(input: SentenceInput): string | null {
  const { args, state } = input;
  const id = str(args, "task_id");
  const target = id !== "" ? `#${id}` : "task";

  return state === "running"
    ? `Reading task output ${target}`
    : `Read task output ${target}`;
}

function sentenceTaskStop(input: SentenceInput): string | null {
  const { args, state } = input;
  const id = str(args, "task_id");
  const target = id !== "" ? `#${id}` : "task";

  return state === "running"
    ? `Stopping task ${target}`
    : `Stopped task ${target}`;
}

/** The computer-use sentences are keyed by the tool name's action suffix
 * (add-computer-use design D8): the curated MCP tools carry the action in
 * the NAME, not the args. Sentences stay args-free wherever the payload
 * could be sensitive — typed text and clipboard values never ride a
 * sentence (the approval gate's credential discipline, add-computer-use
 * design D7) — and only plainly safe names (a key, a hotkey, an app name)
 * are quoted. */
function sentenceComputerUse(
  input: SentenceInput,
  action: string
): string | null {
  const { args, state } = input;

  switch (action) {
    case "":
      return null;
    case "list_apps":
      return state === "running"
        ? "Listing the running apps"
        : "Listed the running apps";
    case "list_windows":
      return state === "running"
        ? "Listing the open windows"
        : "Listed the open windows";
    case "observe_window": {
      const app = str(args, "app");

      if (app === "") {
        return state === "running"
          ? "Observing the window"
          : "Observed the window";
      }

      return state === "running" ? `Observing '${app}'` : `Observed '${app}'`;
    }

    case "observe_desktop":
      return state === "running"
        ? "Observing the desktop"
        : "Observed the desktop";
    case "click":
      return state === "running" ? "Clicking the target" : "Clicked the target";
    case "double_click":
      return state === "running"
        ? "Double-clicking the target"
        : "Double-clicked the target";
    case "right_click":
      return state === "running"
        ? "Right-clicking the target"
        : "Right-clicked the target";
    case "drag":
      return state === "running" ? "Dragging the mouse" : "Dragged the mouse";
    case "scroll":
      return state === "running"
        ? "Scrolling the window"
        : "Scrolled the window";
    case "type":
      // The text can be a credential — the sentence names the step only.
      return state === "running"
        ? "Typing into the field"
        : "Typed into the field";
    case "key": {
      const key = str(args, "key");

      return state === "running"
        ? key !== ""
          ? `Pressing '${key}'`
          : "Pressing the key"
        : key !== ""
          ? `Pressed '${key}'`
          : "Pressed the key";
    }

    case "hotkey": {
      const keys = str(args, "keys");

      return state === "running"
        ? keys !== ""
          ? `Pressing '${keys}'`
          : "Pressing the shortcut"
        : keys !== ""
          ? `Pressed '${keys}'`
          : "Pressed the shortcut";
    }

    case "set_value":
      // The value can be a credential — the sentence names the step only.
      return state === "running"
        ? "Setting the field's value"
        : "Set the field's value";
    case "read_clipboard":
      return state === "running"
        ? "Reading the clipboard"
        : "Read the clipboard";
    case "write_clipboard":
      return state === "running"
        ? "Copying to the clipboard"
        : "Copied to the clipboard";
    case "verify":
      return state === "running" ? "Checking the screen" : "Checked the screen";
    case "zoom":
      return state === "running"
        ? "Zooming into the capture"
        : "Zoomed into the capture";
    case "wait":
      return state === "running"
        ? "Waiting for the interface to settle"
        : "Waited for the interface to settle";
    case "stop":
      return state === "running"
        ? "Releasing the desktop"
        : "Released the desktop";
    case "kill_app": {
      const app = str(args, "app");

      return state === "running"
        ? app !== ""
          ? `Quitting '${app}'`
          : "Quitting the app"
        : app !== ""
          ? `Quit '${app}'`
          : "Quit the app";
    }

    default:
      // An unknown computer-use name falls back to the generic action
      // sentence (tasks 3.3) — the display name still shows it verbatim.
      return state === "running"
        ? `Performing '${action}'`
        : `Performed '${action}'`;
  }
}

/**
 * The sentence table (design D3): one entry per builtin tool. The running
 * form states intent; the completed one states the outcome — when an
 * outcome cannot be computed from the payload the intent form stands in.
 */
const SENTENCES = new Map<string, SentenceFn>([
  ["read_file", sentenceReadFile],
  ["write_file", sentenceWriteFile],
  ["edit_file", sentenceEditFile],
  ["ls", sentenceLs],
  ["glob", sentenceGlob],
  ["grep", sentenceGrep],
  ["execute", sentenceExecute],
  ["shell", sentenceExecute],
  ["delete_file", sentenceDeleteFile],
  ["todo_write", sentenceTodoWrite],
  ["todo_read", sentenceTodoRead],
  ["task_create", sentenceTaskCreate],
  ["task_get", sentenceTaskGet],
  ["task_update", sentenceTaskUpdate],
  ["task_list", sentenceTaskList],
  ["TaskCreate", sentenceTaskCreate],
  ["TaskGet", sentenceTaskGet],
  ["TaskUpdate", sentenceTaskUpdate],
  ["TaskList", sentenceTaskList],
  ["agent", sentenceAgent],
  ["task_output", sentenceTaskOutput],
  ["task_stop", sentenceTaskStop],
  ["web_search", sentenceWebSearch],
  ["web_fetch", sentenceWebFetch],
  ["http_get", sentenceHttpGet],
  ["current_time", sentenceCurrentTime],
]);

/**
 * The sentence for one call, or null when the tool is unknown to the table
 * (MCP and future tools mint no sentence — design D3). A malformed args
 * payload degrades to the plain intent form rather than throwing.
 */
export function toolSentence(input: SentenceInput): string | null {
  const entry = SENTENCES.get(input.name);

  if (entry !== undefined) {
    try {
      return entry(input);
    } catch {
      return null;
    }
  }

  // The Browser Use MCP tools mint sentences keyed by the tool name's
  // action suffix (design D6): `mcp__browser-use__navigate` and friends.
  // The retired built-in `browser` name keys nothing — historical
  // transcripts fall back to the generic card with no sentence.
  if (input.name.startsWith(BROWSER_USE_PREFIX)) {
    try {
      return sentenceBrowser(
        input,
        input.name.slice(BROWSER_USE_PREFIX.length)
      );
    } catch {
      return null;
    }
  }

  // The Computer Use MCP tools mint sentences keyed by the tool name's
  // action suffix the same way (add-computer-use design D8): the curated
  // surface's names, with an unknown name falling back to the generic
  // action sentence (tasks 3.3).
  if (input.name.startsWith(COMPUTER_USE_PREFIX)) {
    try {
      return sentenceComputerUse(
        input,
        input.name.slice(COMPUTER_USE_PREFIX.length)
      );
    } catch {
      return null;
    }
  }

  return null;
}

/** One entry of the micro-stat count table (design D4): the same view of
 * the call the sentence table reads, returning the compact `N unit` string
 * the header renders right-aligned when no latency exists. */
type CountFn = (input: SentenceInput) => string | null;

/** The compact `N unit` string with the sentence table's singular/plural
 * idiom. */
function counted(count: number, singular: string, plural: string): string {
  return `${count} ${count === 1 ? singular : plural}`;
}

function countReadFile(input: SentenceInput): string | null {
  const lines = readLineCount(input.result);

  return lines === null ? null : counted(lines, "line", "lines");
}

function countWriteFile(input: SentenceInput): string | null {
  const lines = countLines(str(input.args, "content"));

  return lines > 0 ? counted(lines, "line", "lines") : null;
}

function countLs(input: SentenceInput): string | null {
  const count = pathCount(input.result);

  return count === null ? null : counted(count, "entry", "entries");
}

function countGlob(input: SentenceInput): string | null {
  const count = pathCount(input.result);

  return count === null ? null : counted(count, "path", "paths");
}

function countGrep(input: SentenceInput): string | null {
  const { matches } = grepCounts(input.result, str(input.args, "output_mode"));

  return matches === null ? null : counted(matches, "match", "matches");
}

function countWebSearch(input: SentenceInput): string | null {
  const count = resultCount(input.result, "results");

  return count === null ? null : counted(count, "result", "results");
}

/** The plan items (the delivered snapshot, else the call's own argument). */
function countTodoItems(input: SentenceInput): string | null {
  const items = resultCount(input.result, "items");
  const argItems = input.args?.items;
  const count = items ?? (Array.isArray(argItems) ? argItems.length : null);

  return count === null ? null : counted(count, "item", "items");
}

function countTaskList(input: SentenceInput): string | null {
  const parsed = parseToolResult(input.result);

  const text =
    isObject(parsed) && isString(parsed.result) ? parsed.result : input.result;

  if (/^No tasks found/i.test(text)) return null;

  const count = text
    .split("\n")
    .filter((line: string): boolean => /^#\d+/.test(line.trim())).length;

  return count > 0 ? counted(count, "task", "tasks") : null;
}

/** The browser count rides the tool name's action suffix (design D6): the
 * two actions whose delivered lists carry a count. */
function countBrowser(input: SentenceInput, action: string): string | null {
  switch (action) {
    case "snapshot": {
      const count = resultCount(input.result, "elements");

      return count === null ? null : counted(count, "element", "elements");
    }

    case "cookies": {
      const count = resultCount(input.result, "cookies");

      return count === null ? null : counted(count, "cookie", "cookies");
    }

    default:
      return null;
  }
}

/**
 * The micro-stat count table (design D4): one entry per tool whose delivered
 * payload derives a count — rows read, entries and paths listed, matches
 * and results found, plan items. Mirrors the sentence table's honesty rules:
 * nothing is invented, so a payload the counts cannot be read from mints no
 * stat.
 */
const COUNTS = new Map<string, CountFn>([
  ["read_file", countReadFile],
  ["write_file", countWriteFile],
  ["ls", countLs],
  ["glob", countGlob],
  ["grep", countGrep],
  ["web_search", countWebSearch],
  ["todo_write", countTodoItems],
  ["todo_read", countTodoItems],
  ["task_list", countTaskList],
  ["TaskList", countTaskList],
]);

/**
 * The compact count one call's display mapping derives (design D4), or null
 * when the header shows no micro-stat: a running call has no delivered
 * result to count, a failed one carries an error payload the counts must
 * not misread, and tools without a count mapping (and MCP tools) mint none.
 */
export function toolCount(input: SentenceInput): string | null {
  if (input.state === "running" || input.isError) return null;

  const entry = COUNTS.get(input.name);

  if (entry !== undefined) {
    try {
      return entry(input);
    } catch {
      return null;
    }
  }

  // The Browser Use MCP tools carry their action in the NAME (design D6),
  // the same dispatch the sentences use.
  if (input.name.startsWith(BROWSER_USE_PREFIX)) {
    try {
      return countBrowser(input, input.name.slice(BROWSER_USE_PREFIX.length));
    } catch {
      return null;
    }
  }

  return null;
}

/** The display name and kit glyph a card header renders for one tool. */
export interface ToolDisplayInfo {
  displayName: string;
  iconKey: IconName;
}

/**
 * Resolves a tool's display name and icon key (task 3.3, design D3): the
 * settings catalog wins, the raw name is the fallback — an unknown or MCP
 * tool displays exactly the name the runtime delivered.
 */
export function toolDisplayInfo(
  name: string,
  catalog: ToolCatalog | null | undefined
): ToolDisplayInfo {
  const entry = catalog?.[name];

  // SAFETY: IconKey names a kit glyph per the Go catalog contract; an absent
  // or unknown key falls back to the neutral plug glyph.
  const iconKey = (entry?.iconKey ?? "plug") as IconName;

  return {
    displayName: entry?.displayName || name,
    iconKey,
  };
}

/**
 * Latency formatting for the header (design D5): only a real duration
 * renders — the caller passes `undefined` through for records without one.
 */
export function formatLatency(ms: number): string {
  if (ms < 1000) return `${Math.max(0, Math.round(ms))}ms`;

  if (ms < 60_000) {
    const s = ms / 1000;

    return `${s < 10 ? s.toFixed(1) : Math.round(s)}s`;
  }

  const minutes = Math.floor(ms / 60_000);
  const seconds = Math.floor((ms % 60_000) / 1000);

  return `${minutes}m ${String(seconds).padStart(2, "0")}s`;
}

/** Live elapsed clock for a running card, from the running event's time. */
export function formatElapsed(sinceISO: string, now: number): string {
  const started = new Date(sinceISO).getTime();

  const elapsed = Number.isNaN(started)
    ? 0
    : Math.max(0, Math.floor((now - started) / 1000));

  const minutes = Math.floor(elapsed / 60);
  const seconds = elapsed % 60;

  return `${minutes}:${String(seconds).padStart(2, "0")}`;
}
