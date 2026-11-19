/**
 * Unit tests for the transcript reducer (task 9.2): every session event kind
 * folds into the right entry shape, deltas accumulate live-only, durable
 * events reconcile against streaming ones, and event-id dedupe keeps the
 * replay from duplicating rows the live stream already applied.
 */
import { describe, expect, it } from "vite-plus/test";

import {
  ArtifactChange,
  Kind,
  ToolStatus,
  type Event as SessionEvent,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";
import { applyEvent, expireUnresolvedInputs, type Entry } from "../entries";

function ev(
  kind: SessionEvent["kind"],
  extra: Partial<SessionEvent> = {}
): SessionEvent {
  return { kind, occurred_at: "2026-01-01T00:00:00Z", ...extra };
}

function fold(...events: SessionEvent[]): Entry[] {
  return events.reduce<Entry[]>(
    (entries: Entry[], e: SessionEvent) => applyEvent(entries, e),
    []
  );
}

describe("transcript reducer", () => {
  it("folds a user message into a user entry", () => {
    const entries = fold(
      ev(Kind.KindUserMessage, { text: "hello", turn_id: "t1", id: "e1" })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "user",
      text: "hello",
      turnID: "t1",
    });
  });

  it("accumulates text deltas into one streaming assistant entry", () => {
    const entries = fold(
      ev(Kind.KindTextDelta, { text: "He", turn_id: "t1" }),
      ev(Kind.KindTextDelta, { text: "llo", turn_id: "t1" })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "assistant",
      text: "Hello",
      streaming: true,
    });
  });

  it("accumulates reasoning deltas into a reasoning entry", () => {
    const entries = fold(
      ev(Kind.KindReasoningDelta, { text: "think", turn_id: "t1" }),
      ev(Kind.KindReasoningDelta, { text: "ing", turn_id: "t1" })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "reasoning",
      text: "thinking",
      streaming: true,
    });
  });

  it("a delta after a tool card opens a new assistant entry (order preserved)", () => {
    const entries = fold(
      ev(Kind.KindTextDelta, { text: "checking", turn_id: "t1" }),
      ev(Kind.KindToolActivity, {
        turn_id: "t1",
        tool: { call_id: "c1", name: "search", arguments: "{}" },
      }),
      ev(Kind.KindTextDelta, { text: "done", turn_id: "t1" })
    );

    expect(entries.map((e: Entry) => e.kind)).toEqual([
      "assistant",
      "tool",
      "assistant",
    ]);
    expect(entries[2]).toMatchObject({ text: "done", streaming: true });
  });

  it("assistant_message finalizes the streaming entry with the durable text", () => {
    const entries = fold(
      ev(Kind.KindTextDelta, { text: "Hel", turn_id: "t1" }),
      ev(Kind.KindAssistantMessage, {
        text: "Hello world",
        turn_id: "t1",
        id: "e2",
      })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "assistant",
      text: "Hello world",
      streaming: false,
    });
  });

  it("assistant_message without a prior streaming entry appends", () => {
    const entries = fold(
      ev(Kind.KindAssistantMessage, { text: "hi", id: "e1" })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "assistant",
      text: "hi",
      streaming: false,
    });
  });

  it("reasoning (durable) finalizes the streaming reasoning entry", () => {
    const entries = fold(
      ev(Kind.KindReasoningDelta, { text: "thi", turn_id: "t1" }),
      ev(Kind.KindReasoning, { text: "thinking", turn_id: "t1", id: "e2" })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "reasoning",
      text: "thinking",
      streaming: false,
    });
  });

  it("tool activity mints one card per call id; a repeat mutates it", () => {
    const entries = fold(
      ev(Kind.KindToolActivity, {
        turn_id: "t1",
        tool: { call_id: "c1", name: "search", arguments: "{}" },
      }),
      ev(Kind.KindToolActivity, {
        turn_id: "t1",
        tool: {
          call_id: "c1",
          name: "search",
          arguments: "{}",
          result: "found it",
        },
      })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "tool",
      call: { call_id: "c1", result: "found it" },
    });
  });

  it("task activity mints one card per task id; the terminal record mutates it", () => {
    const entries = fold(
      ev(Kind.KindTaskActivity, {
        turn_id: "t1",
        task: {
          task_id: "task-1",
          description: "Research",
          status: ToolStatus.ToolStatusRunning,
          background: true,
        },
      }),
      ev(Kind.KindTaskActivity, {
        turn_id: "t1",
        task: {
          task_id: "task-1",
          description: "Research",
          status: ToolStatus.ToolStatusCompleted,
          result: "done",
          transcript_path: ".tasks/task-1.md",
          background: true,
        },
      })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "task",
      task: { task_id: "task-1", status: "completed", result: "done" },
    });
  });

  it("task activity without a task payload is ignored", () => {
    const entries = fold(ev(Kind.KindTaskActivity, { turn_id: "t1" }));

    expect(entries).toHaveLength(0);
  });

  it("plan activity mints one plan entry from the snapshot", () => {
    const entries = fold(
      ev(Kind.KindPlanActivity, {
        turn_id: "t1",
        plan: {
          tasks: [
            { id: "1", subject: "First step", status: "in_progress" },
            {
              id: "2",
              subject: "Second step",
              status: "pending",
              blocked_by: ["1"],
            },
          ],
        },
      })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "plan",
      turnID: "t1",
      plan: {
        tasks: [
          { id: "1", subject: "First step", status: "in_progress" },
          { id: "2", subject: "Second step", status: "pending" },
        ],
      },
    });
  });

  it("a second plan snapshot replaces the entry in place (same id, no duplicate)", () => {
    const first = fold(
      ev(Kind.KindPlanActivity, {
        turn_id: "t1",
        plan: {
          tasks: [{ id: "1", subject: "First step", status: "pending" }],
        },
      })
    );

    const second = applyEvent(
      first,
      ev(Kind.KindPlanActivity, {
        turn_id: "t1",
        plan: {
          tasks: [{ id: "1", subject: "First step", status: "completed" }],
        },
      })
    );

    expect(second).toHaveLength(1);
    expect(second[0].id).toBe(first[0].id);
    expect(second[0]).toMatchObject({
      kind: "plan",
      plan: {
        tasks: [{ id: "1", subject: "First step", status: "completed" }],
      },
    });
  });

  it("plan activity without a plan payload is ignored", () => {
    const entries = fold(ev(Kind.KindPlanActivity, { turn_id: "t1" }));

    expect(entries).toHaveLength(0);
  });

  it("compaction appends a marker entry", () => {
    const entries = fold(
      ev(Kind.KindCompaction, {
        compaction: {
          checkpoint_id: "cp1",
          tokens_before: 150000,
          tokens_after: 9000,
        },
      })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0].kind).toBe("compaction");
  });

  it("turn_completed finalizes streaming entries and drops empty ones", () => {
    const entries = fold(
      ev(Kind.KindReasoningDelta, { text: "hmm", turn_id: "t1" }),
      ev(Kind.KindTextDelta, { text: "", turn_id: "t1" }),
      ev(Kind.KindTurnCompleted, {
        turn_id: "t1",
        id: "e3",
        usage: { input_tokens: 1, output_tokens: 1, total_tokens: 2 },
      })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "reasoning",
      text: "hmm",
      streaming: false,
    });
  });

  it("turn_error finalizes and appends an inline error entry", () => {
    const entries = fold(
      ev(Kind.KindTextDelta, { text: "partial", turn_id: "t1" }),
      ev(Kind.KindTurnError, {
        turn_id: "t1",
        id: "e2",
        error: "provider exploded",
      })
    );

    expect(entries).toHaveLength(2);
    expect(entries[0]).toMatchObject({
      kind: "assistant",
      text: "partial",
      streaming: false,
    });
    expect(entries[1]).toMatchObject({
      kind: "error",
      message: "provider exploded",
      turnID: "t1",
    });
  });

  it("turn_cancelled finalizes the streaming entry keeping its partial text (task 3.3)", () => {
    const entries = fold(
      ev(Kind.KindTextDelta, { text: "Hel", turn_id: "t1" }),
      ev(Kind.KindTextDelta, { text: "lo", turn_id: "t1" }),
      ev(Kind.KindTurnCancelled, {
        turn_id: "t1",
        id: "e2",
        text: "Hello (partial)",
      })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "assistant",
      text: "Hello",
      streaming: false,
      turnID: "t1",
    });
  });

  it("turn_cancelled on replay mints the finalized entry from the payload partial", () => {
    // Deltas are live-only; a replay sees the persisted terminal alone.
    const entries = fold(
      ev(Kind.KindUserMessage, { text: "hi", turn_id: "t1", id: "e1" }),
      ev(Kind.KindTurnCancelled, {
        turn_id: "t1",
        id: "e2",
        text: "partial answ",
      })
    );

    expect(entries).toHaveLength(2);
    expect(entries[1]).toMatchObject({
      kind: "assistant",
      text: "partial answ",
      streaming: false,
      turnID: "t1",
    });
  });

  it("turn_cancelled finalizes a streaming reasoning entry and drops empty ones", () => {
    const entries = fold(
      ev(Kind.KindReasoningDelta, { text: "thinking", turn_id: "t1" }),
      ev(Kind.KindTextDelta, { text: "", turn_id: "t1" }),
      ev(Kind.KindTurnCancelled, { turn_id: "t1", id: "e2" })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "reasoning",
      text: "thinking",
      streaming: false,
    });
  });

  it("turn_cancelled without partial output or streaming entries changes nothing", () => {
    const entries = fold(
      ev(Kind.KindUserMessage, { text: "hi", turn_id: "t1", id: "e1" }),
      ev(Kind.KindTurnCancelled, { turn_id: "t1", id: "e2" })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0].kind).toBe("user");
  });

  it("skips a persisted event already applied (store-level dedupe contract)", () => {
    // The store dedupes by event id before calling applyEvent; folding the
    // same event twice through that gate yields one entry.
    const e = ev(Kind.KindUserMessage, { text: "hello", id: "e1" });
    const seen = new Set<string>();

    const entries = [e, e].reduce<Entry[]>(
      (acc: Entry[], ev2: SessionEvent) => {
        if (ev2.id) {
          if (seen.has(ev2.id)) return acc;
          seen.add(ev2.id);
        }

        return applyEvent(acc, ev2);
      },
      []
    );

    expect(entries).toHaveLength(1);
  });

  it("applies live-only deltas without ids repeatedly", () => {
    const entries = fold(
      ev(Kind.KindTextDelta, { text: "a" }),
      ev(Kind.KindTextDelta, { text: "b" })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({ text: "ab", streaming: true });
  });
});

describe("stream sync fold (enhance-resumable-streams design D7)", () => {
  const syncEvent = (
    stream: Partial<NonNullable<SessionEvent["stream"]>>
  ): SessionEvent =>
    ev(Kind.KindStreamSync, {
      turn_id: "t1",
      stream: {
        text: "",
        reasoning: "",
        tools: [],
        tasks: [],
        deltas: 0,
        ...stream,
      },
    });

  it("REPLACES the streaming entry with the snapshot text, not appends", () => {
    const entries = fold(
      ev(Kind.KindTextDelta, { text: "Hel", turn_id: "t1" }),
      ev(Kind.KindTextDelta, { text: "lo", turn_id: "t1" }),
      syncEvent({ text: "Hello world", deltas: 2 })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "assistant",
      text: "Hello world",
      streaming: true,
      turnID: "t1",
    });
  });

  it("mints the streaming entry when the turn has none", () => {
    const entries = fold(
      ev(Kind.KindUserMessage, { text: "go", turn_id: "t1", id: "e1" }),
      syncEvent({ text: "mid-stream partial" })
    );

    expect(entries).toHaveLength(2);
    expect(entries[1]).toMatchObject({
      kind: "assistant",
      text: "mid-stream partial",
      streaming: true,
      turnID: "t1",
    });
  });

  it("an empty snapshot text mints nothing (an empty bubble would only be dropped at finalize)", () => {
    const entries = fold(
      ev(Kind.KindUserMessage, { text: "go", turn_id: "t1", id: "e1" }),
      syncEvent({ text: "", reasoning: "" })
    );

    expect(entries).toHaveLength(1);
    expect(entries[0].kind).toBe("user");
  });

  it("mint-or-replaces the reasoning entry the same way", () => {
    const replaced = fold(
      ev(Kind.KindReasoningDelta, { text: "thi", turn_id: "t1" }),
      syncEvent({ reasoning: "thinking hard" })
    );

    expect(replaced).toHaveLength(1);
    expect(replaced[0]).toMatchObject({
      kind: "reasoning",
      text: "thinking hard",
      streaming: true,
    });

    const minted = fold(syncEvent({ reasoning: "thinking hard" }));

    expect(minted).toHaveLength(1);
    expect(minted[0]).toMatchObject({
      kind: "reasoning",
      text: "thinking hard",
      streaming: true,
    });
  });

  it("reconciles running tool rows: a known call id mutates in place, an unknown one mints", () => {
    const entries = fold(
      ev(Kind.KindToolActivity, {
        turn_id: "t1",
        tool: {
          call_id: "c1",
          name: "search",
          arguments: "{}",
          status: ToolStatus.ToolStatusRunning,
        },
      }),
      syncEvent({
        tools: [
          {
            call_id: "c1",
            name: "search",
            arguments: '{"q":"resumable"}',
            status: ToolStatus.ToolStatusRunning,
          },
          {
            call_id: "c2",
            name: "read_file",
            arguments: "{}",
            status: ToolStatus.ToolStatusRunning,
          },
        ],
      })
    );

    const toolEntries = entries.filter((e: Entry) => e.kind === "tool");

    expect(toolEntries).toHaveLength(2);
    expect(toolEntries[0]).toMatchObject({
      call: { call_id: "c1", arguments: '{"q":"resumable"}' },
    });
    expect(toolEntries[1]).toMatchObject({ call: { call_id: "c2" } });
  });

  it("reconciles running task rows the same way", () => {
    const entries = fold(
      ev(Kind.KindTaskActivity, {
        turn_id: "t1",
        task: {
          task_id: "task-1",
          description: "Research",
          status: ToolStatus.ToolStatusRunning,
          background: true,
        },
      }),
      syncEvent({
        tasks: [
          {
            task_id: "task-1",
            description: "Research",
            status: ToolStatus.ToolStatusRunning,
            progress: "reading sources",
            background: true,
          },
          {
            task_id: "task-2",
            description: "Draft",
            status: ToolStatus.ToolStatusRunning,
            background: true,
          },
        ],
      })
    );

    const taskEntries = entries.filter((e: Entry) => e.kind === "task");

    expect(taskEntries).toHaveLength(2);
    expect(taskEntries[0]).toMatchObject({
      task: { task_id: "task-1", progress: "reading sources" },
    });
    expect(taskEntries[1]).toMatchObject({ task: { task_id: "task-2" } });
  });

  it("a terminal record after a sync finalizes the reconstructed rows exactly like the live ones", () => {
    const completed = fold(
      ev(Kind.KindUserMessage, { text: "go", turn_id: "t1", id: "e1" }),
      syncEvent({ text: "mid-stream partial" }),
      ev(Kind.KindTurnCompleted, { turn_id: "t1", id: "e2" })
    );

    expect(completed).toHaveLength(2);
    expect(completed[1]).toMatchObject({
      kind: "assistant",
      text: "mid-stream partial",
      streaming: false,
    });

    const failed = fold(
      syncEvent({ text: "mid-stream partial" }),
      ev(Kind.KindTurnError, { turn_id: "t1", id: "e2", error: "boom" })
    );

    expect(failed[0]).toMatchObject({
      kind: "assistant",
      text: "mid-stream partial",
      streaming: false,
    });
    expect(failed[1]).toMatchObject({ kind: "error", message: "boom" });
  });

  it("folds a stream ping as a no-op", () => {
    const before = fold(ev(Kind.KindTextDelta, { text: "abc", turn_id: "t1" }));

    const after = applyEvent(
      before,
      ev(Kind.KindStreamPing, { turn_id: "t1", deltas: 7 })
    );

    expect(after).toBe(before);
  });
});

describe("delta targeting around a sync-minted sibling pair (design D7)", () => {
  // A surface that cold-joins a busy session holds nothing streaming, so the
  // composite sync's fold mints [assistant][reasoning] and leaves the
  // reasoning sibling LAST; the deltas that follow must still reach their own
  // sibling instead of minting a duplicate (the live ghost tail).
  const syncEvent = (
    stream: Partial<NonNullable<SessionEvent["stream"]>>
  ): SessionEvent =>
    ev(Kind.KindStreamSync, {
      turn_id: "t1",
      stream: {
        text: "",
        reasoning: "",
        tools: [],
        tasks: [],
        deltas: 0,
        ...stream,
      },
    });

  it("a text delta after a cold-join sync extends the sync-minted assistant entry, not a second one", () => {
    const entries = fold(
      syncEvent({ text: "partial text", reasoning: "thinking..." }),
      ev(Kind.KindTextDelta, { text: " more", turn_id: "t1" })
    );

    const assistants = entries.filter((e: Entry) => e.kind === "assistant");

    expect(assistants).toHaveLength(1);
    expect(assistants[0]).toMatchObject({
      text: "partial text more",
      streaming: true,
      turnID: "t1",
    });

    const reasoning = entries.filter((e: Entry) => e.kind === "reasoning");

    expect(reasoning).toHaveLength(1);
    expect(reasoning[0]).toMatchObject({
      text: "thinking...",
      streaming: true,
    });
  });

  it("a reasoning delta after the cold-join sync extends the sync-minted reasoning entry", () => {
    const entries = fold(
      syncEvent({ text: "partial text", reasoning: "thinking..." }),
      ev(Kind.KindReasoningDelta, { text: " harder", turn_id: "t1" })
    );

    const reasoning = entries.filter((e: Entry) => e.kind === "reasoning");

    expect(reasoning).toHaveLength(1);
    expect(reasoning[0]).toMatchObject({
      text: "thinking... harder",
      streaming: true,
    });

    const assistants = entries.filter((e: Entry) => e.kind === "assistant");

    expect(assistants).toHaveLength(1);
    expect(assistants[0]).toMatchObject({ text: "partial text" });
  });

  it("a text delta after a tool card still opens a new assistant entry (segment boundary kept)", () => {
    const entries = fold(
      syncEvent({ text: "partial text", reasoning: "thinking..." }),
      ev(Kind.KindToolActivity, {
        turn_id: "t1",
        tool: { call_id: "c1", name: "search", arguments: "{}" },
      }),
      ev(Kind.KindTextDelta, { text: "done", turn_id: "t1" })
    );

    expect(entries.map((e: Entry) => e.kind)).toEqual([
      "assistant",
      "reasoning",
      "tool",
      "assistant",
    ]);

    const assistants = entries.filter((e: Entry) => e.kind === "assistant");

    expect(assistants[0]).toMatchObject({ text: "partial text" });
    expect(assistants[1]).toMatchObject({ text: "done", streaming: true });
  });

  it("a text delta after the durable assistant_message finalized the entry opens a new streaming entry", () => {
    const entries = fold(
      syncEvent({ text: "partial text", reasoning: "thinking..." }),
      ev(Kind.KindAssistantMessage, {
        text: "final answer",
        turn_id: "t1",
        id: "e2",
      }),
      ev(Kind.KindTextDelta, { text: "post-durable", turn_id: "t1" })
    );

    const assistants = entries.filter((e: Entry) => e.kind === "assistant");

    expect(assistants).toHaveLength(2);
    expect(assistants[0]).toMatchObject({
      text: "final answer",
      streaming: false,
    });
    expect(assistants[1]).toMatchObject({
      text: "post-durable",
      streaming: true,
    });
  });
});

describe("artifact stamping (add-turn-artifacts tasks 6.1, design D4)", () => {
  it("a completed turn carries the terminal event's artifacts on its assistant entry", () => {
    const artifacts = [
      {
        path: "artifacts/report.md",
        size: 1200,
        change: ArtifactChange.ArtifactCreated,
      },
    ];

    const entries = fold(
      ev(Kind.KindUserMessage, { text: "go", turn_id: "t1", id: "e1" }),
      ev(Kind.KindAssistantMessage, {
        text: "done",
        turn_id: "t1",
        id: "e2",
      }),
      ev(Kind.KindTurnCompleted, {
        turn_id: "t1",
        id: "e3",
        artifacts,
        artifacts_truncated: true,
      })
    );

    expect(entries[1]).toMatchObject({
      kind: "assistant",
      artifacts,
      artifactsTruncated: true,
    });
  });

  it("an empty or absent artifacts list stamps nothing", () => {
    const empty = fold(
      ev(Kind.KindUserMessage, { text: "go", turn_id: "t1", id: "e1" }),
      ev(Kind.KindAssistantMessage, { text: "done", turn_id: "t1", id: "e2" }),
      ev(Kind.KindTurnCompleted, {
        turn_id: "t1",
        id: "e3",
        artifacts: [],
        artifacts_truncated: false,
      })
    );

    expect(empty[1]).not.toHaveProperty("artifacts");
    expect(empty[1]).not.toHaveProperty("artifactsTruncated");

    const absent = fold(
      ev(Kind.KindUserMessage, { text: "go", turn_id: "t1", id: "e1" }),
      ev(Kind.KindAssistantMessage, { text: "done", turn_id: "t1", id: "e2" }),
      ev(Kind.KindTurnCompleted, { turn_id: "t1", id: "e3" })
    );

    expect(absent[1]).not.toHaveProperty("artifacts");
    expect(absent[1]).not.toHaveProperty("artifactsTruncated");
  });

  it("a regenerated variant carries its own list separately from the original", () => {
    const original = [
      {
        path: "artifacts/first.md",
        size: 10,
        change: ArtifactChange.ArtifactCreated,
      },
    ];

    const variant = [
      {
        path: "artifacts/second.md",
        size: 20,
        change: ArtifactChange.ArtifactModified,
      },
    ];

    const entries = fold(
      ev(Kind.KindUserMessage, { text: "ask", turn_id: "t1", id: "e1" }),
      ev(Kind.KindAssistantMessage, {
        text: "original",
        turn_id: "t1",
        id: "e2",
      }),
      ev(Kind.KindTurnCompleted, {
        turn_id: "t1",
        id: "e3",
        artifacts: original,
      }),
      ev(Kind.KindUserMessage, { turn_id: "t2", variant_of: "t1", id: "e4" }),
      ev(Kind.KindAssistantMessage, {
        text: "variant",
        turn_id: "t2",
        variant_of: "t1",
        id: "e5",
      }),
      ev(Kind.KindTurnCompleted, {
        turn_id: "t2",
        variant_of: "t1",
        id: "e6",
        artifacts: variant,
      })
    );

    const originalEntry = entries.find(
      (en: Entry): boolean => en.kind === "assistant" && en.turnID === "t1"
    );

    const variantEntry = entries.find(
      (en: Entry): boolean => en.kind === "assistant" && en.turnID === "t2"
    );

    expect(originalEntry).toMatchObject({ artifacts: original });
    expect(variantEntry).toMatchObject({ artifacts: variant });
    expect(originalEntry).not.toBe(variantEntry);
  });
});

describe("input expiry normalization (add-browser-login-handover)", () => {
  it("folds a still-pending input entry as an expired receipt", () => {
    const pending = fold(
      ev(Kind.KindInputRequired, {
        turn_id: "t1",
        id: "e1",
        input: { interrupt_id: "int-1", prompt: "Enter the password" },
      })
    );

    expect(pending[0]).toMatchObject({ kind: "input", resolved: false });

    const expired = expireUnresolvedInputs(pending);

    expect(expired[0]).toMatchObject({
      kind: "input",
      resolved: true,
      outcome: "expired",
    });
  });

  it("leaves entries carrying an input_resolved receipt untouched", () => {
    const resolved = fold(
      ev(Kind.KindInputRequired, {
        turn_id: "t1",
        id: "e1",
        input: { interrupt_id: "int-1", prompt: "Enter the password" },
      }),
      ev(Kind.KindInputResolved, {
        turn_id: "t1",
        id: "e2",
        input: { interrupt_id: "int-1", outcome: "completed", length: 12 },
      })
    );

    const after = expireUnresolvedInputs(resolved);

    expect(after).toEqual(resolved);
    expect(after[0]).toMatchObject({ resolved: true, outcome: "completed" });
  });

  it("returns the same array when nothing is pending (identity preserved)", () => {
    const entries = fold(
      ev(Kind.KindUserMessage, { text: "hi", turn_id: "t1", id: "e1" })
    );

    expect(expireUnresolvedInputs(entries)).toBe(entries);
  });
});
