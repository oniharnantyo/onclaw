/**
 * /compact command suite (add-manual-compaction task 2.1, design D3, spec
 * chat-view "Compact composer command"): submitting the literal command
 * compacts the open session through the store instead of sending; a success
 * clears the composer (the marker arrives through the live stream alone),
 * while a refusal and the quiet no-op keep the draft and surface their
 * reason through the store's error slot. With a group open there is no
 * interception — the literal text routes to the group like any message —
 * and the slash catalogue drops the session-only command.
 */
import { waitFor } from "@testing-library/dom";
import userEvent from "@testing-library/user-event";
import type { TriggerItem } from "@assistant-ui/react";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

import type { ChatCompactResult } from "../../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";

// The hoisted `vi.mock` below pulls the shared mock factory itself (the
// other suites' static-import idiom) through an await import, because this
// suite extends the factory's client with the compaction members it
// predates (add-manual-compaction).
import type { MockFn, MockedClient } from "./clientMock";
import { composerInput, renderComposer, seedStore } from "./harness";

type CompactionClient = MockedClient & {
  chat: MockedClient["chat"] & { compactSession: MockFn };
  groups: MockedClient["groups"] & { send: MockFn };
};

vi.mock(
  "../../../../lib/client",
  async (): Promise<{ client: CompactionClient }> => {
    const [{ makeClient }, { mockedSurface }] = await Promise.all([
      import("./clientMock"),
      import("../../__test__/mockedSurface"),
    ]);

    const base = makeClient();

    // The shared factory predates the compaction surface: this suite's
    // client adds exactly the members its cases drive (the chat compaction
    // binding, the group send the no-interception case routes through) and
    // keeps every other mock identical to the other suites'.
    const client = mockedSurface<CompactionClient, object>({
      ...base,
      chat: {
        ...base.chat,
        compactSession: vi.fn(async (): Promise<ChatCompactResult> => ({
          compacted: true,
          note: "compacted: the conversation was summarized",
        })),
      },
      groups: {
        ...base.groups,
        send: vi.fn(async (): Promise<void> => undefined),
      },
    });

    return { client };
  }
);

import { client } from "../../../../lib/client";
import { useChatStore } from "../../store";
import { slashItems } from "../composerTriggers";

// SAFETY: the client module is mocked above with the extended makeClient(),
// so its runtime shape is exactly that mock object plus the compaction
// members.
const mockedClient = client as CompactionClient;

/** Submits the literal command the way a user lands on it: the typed token
 * closes the trigger popover (a space after it breaks the detection rule),
 * then Enter reaches the composer's submit. */
async function submitCommand(
  user: ReturnType<typeof userEvent.setup>,
  command: string
): Promise<void> {
  await user.type(composerInput(), `${command} `);
  await user.keyboard("{Enter}");
}

beforeEach(() => {
  vi.clearAllMocks();
  mockedClient.chat.compactSession.mockResolvedValue({
    compacted: true,
    note: "compacted: the conversation was summarized",
  });
  seedStore({ activeGroupID: null, groupTasks: [] });
});

describe("the /compact command (add-manual-compaction task 2.1)", () => {
  it("submits into the compaction binding and clears the composer on success", async () => {
    const user = userEvent.setup();
    await renderComposer();

    await submitCommand(user, "/compact");

    await waitFor(() =>
      expect(mockedClient.chat.compactSession).toHaveBeenCalledWith("s1")
    );
    // Success clears the draft; the marker is the transcript's job, so no
    // notice is set.
    await waitFor(() => expect(composerInput().value).toBe(""));
    expect(useChatStore.getState().error).toBeNull();
    // The command never rides the send path.
    expect(mockedClient.chat.send).not.toHaveBeenCalled();
  });

  it("a busy refusal keeps the draft and surfaces the sentinel sentence alone", async () => {
    // The exact wrapped chain the ChatService rejects with — the plumbing
    // prefix ("compact session <id>: ") before the stable refusal sentence.
    mockedClient.chat.compactSession.mockRejectedValueOnce(
      new Error("compact session s1: the session has a turn in flight")
    );

    const user = userEvent.setup();
    await renderComposer();

    await submitCommand(user, "/compact");

    await waitFor(() =>
      expect(useChatStore.getState().error).toBe(
        "the session has a turn in flight"
      )
    );
    // Spec chat-view "Refusal surfaces inline": the composer keeps its text.
    expect(composerInput().value).toBe("/compact ");
    expect(mockedClient.chat.send).not.toHaveBeenCalled();
  });

  it("a pending-approval refusal surfaces the parked command and keeps the draft", async () => {
    mockedClient.chat.compactSession.mockRejectedValueOnce(
      new Error(
        'compact session s1: the session is waiting on a pending approval: awaiting approval of "rm -rf /tmp/x"'
      )
    );

    const user = userEvent.setup();
    await renderComposer();

    await submitCommand(user, "/compact");

    await waitFor(() =>
      expect(useChatStore.getState().error).toBe(
        'the session is waiting on a pending approval: awaiting approval of "rm -rf /tmp/x"'
      )
    );
    expect(composerInput().value).toBe("/compact ");
  });

  it("the quiet no-op surfaces the note and keeps the draft", async () => {
    mockedClient.chat.compactSession.mockResolvedValueOnce({
      compacted: false,
      note: "nothing to compact yet",
    });

    const user = userEvent.setup();
    await renderComposer();

    await submitCommand(user, "/compact");

    await waitFor(() =>
      expect(useChatStore.getState().error).toBe("nothing to compact yet")
    );
    // Only a success clears (spec: "a success SHALL clear the composer").
    expect(composerInput().value).toBe("/compact ");
  });

  it("with no open session the note surfaces and the binding is never called", async () => {
    // The fresh-chat state: the agent is open but the send path has not
    // minted a thread yet — nothing exists to compact.
    seedStore({ activeSessionID: null });

    const user = userEvent.setup();
    await renderComposer();

    await submitCommand(user, "/compact");

    await waitFor(() =>
      expect(useChatStore.getState().error).toBe("nothing to compact yet")
    );
    expect(mockedClient.chat.compactSession).not.toHaveBeenCalled();
    expect(composerInput().value).toBe("/compact ");
  });

  it("with a group open the literal text routes to the group like any message", async () => {
    seedStore({
      activeAgentID: null,
      sessions: [],
      activeSessionID: null,
      activeGroupID: "g1",
      groupTasks: [],
    });

    const user = userEvent.setup();
    await renderComposer();

    await submitCommand(user, "/compact");

    // No interception: the compaction binding is never touched, the group
    // send carries the literal text.
    await waitFor(() =>
      expect(mockedClient.groups.send).toHaveBeenCalledWith(
        expect.objectContaining({ GroupID: "g1", Text: "/compact" })
      )
    );
    expect(mockedClient.chat.compactSession).not.toHaveBeenCalled();
  });

  it("with a group open the slash catalogue drops /compact but keeps /new", async () => {
    seedStore({
      activeAgentID: null,
      sessions: [],
      activeSessionID: null,
      activeGroupID: "g1",
      groupTasks: [],
    });

    const user = userEvent.setup();
    await renderComposer();

    // DOM level: the open popover drops the session-only command.
    await user.type(composerInput(), "/");

    await waitFor(() =>
      expect(
        document.querySelector('[data-slot="composer-trigger-popover"]')
      ).not.toBeNull()
    );

    const list = document.querySelector(
      '[data-slot="composer-trigger-popover-items"]'
    );

    expect(list?.textContent).toContain("/new");
    expect(list?.textContent).not.toContain("/compact");

    // Unit level: the filtered items function directly.
    const sessionItems = slashItems("", false);
    const groupItems = slashItems("", true);

    expect(sessionItems.map((item: TriggerItem): string => item.label)).toEqual(
      ["/new", "/compact"]
    );
    expect(groupItems.map((item: TriggerItem): string => item.label)).toEqual([
      "/new",
    ]);
  });
});
