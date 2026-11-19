/**
 * Delete-confirmation tests (task 6.2): the copy must keep promising that
 * past sessions are preserved — deleting an agent keeps its session history,
 * and the server-side workspace-directory cleanup is invisible to the user —
 * and the type-the-name gate still arms the destructive call.
 */
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { fireEvent, screen, waitFor } from "@testing-library/dom";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";

import type { Agent } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type { Client, KnowledgeDocument } from "../../../lib/client";

vi.mock("../../../lib/client", () => ({ client: makeClient() }));

// Import after the mock is registered.
import { DeleteAgentModal } from "../components/DeleteAgentModal";
import { client } from "../../../lib/client";

// SAFETY: the client module is mocked with makeClient(), so its runtime shape
// is exactly this mock object.
const mockedClient = client as MockedClient;

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the agent delete call plus the machine-deletion
 * step the delete dialog's machine option drives (add-machine-sandbox task
 * 2.3), and the knowledge list the modal reads to state the scoped-documents
 * consequence. */
type MockedClient = Client & {
  agents: {
    delete: MockFn;
    deleteMachine: MockFn;
  };
  knowledge: {
    list: MockFn;
  };
};

function makeClient(): MockedClient {
  const c = {
    agents: {
      delete: vi.fn(async (): Promise<void> => undefined),
      deleteMachine: vi.fn(async (): Promise<void> => undefined),
    },
    knowledge: {
      list: vi.fn(async (): Promise<KnowledgeDocument[]> => knowledgeDocs),
    },
  };

  // SAFETY: the object literal above satisfies the Client surface with its
  // vi.fn members matching the MockedClient contract.
  return c as MockedClient;
}

/** One knowledge document row override for the list mock. */
function makeDoc(
  overrides: Partial<KnowledgeDocument> = {}
): KnowledgeDocument {
  return {
    id: "d1",
    filename: "runbook.txt",
    mime: "text/plain",
    size: 128,
    scope: "agent",
    agentId: "a1",
    agentSlug: "scout",
    description: "",
    source: "user",
    createdAt: "2026-01-01T00:00:00Z",
    ...overrides,
  };
}

let knowledgeDocs: KnowledgeDocument[];

function makeAgent(): Agent {
  return {
    ID: "a1",
    Name: "Scout",
    Slug: "scout",
    Description: "",
    Brief: "",
    Avatar: null,
    SubagentsEnabled: true,
    PromptsStatus: "ready",
    PromptsError: "",
    ProviderID: "openai",
    Model: "gpt-test",
    Effort: "",
    Temperature: 0.7,
    MaxTokens: 0,
    ContextWindow: 0,
    Tools: null,
    Skills: null,
    MCPServers: null,
    CreatedAt: "2026-01-01T00:00:00Z",
    UpdatedAt: "2026-01-01T00:00:00Z",
  };
}

// --- tiny mount helper over react-dom/client (@testing-library/react absent)
const roots: Root[] = [];

/** Handlers the modal drives at the flow's terminals; spies for assertions. */
type DeleteHandlers = {
  onClose: () => void;
  onDeleted: (id: string) => void;
};

async function renderDelete(handlers?: Partial<DeleteHandlers>): Promise<void> {
  // SAFETY: the flag is an optional boolean on the global object.
  (
    globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
  ).IS_REACT_ACT_ENVIRONMENT = true;
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  roots.push(root);
  await act(async () => {
    root.render(
      <DeleteAgentModal
        agent={makeAgent()}
        onClose={handlers?.onClose ?? (() => undefined)}
        onDeleted={handlers?.onDeleted ?? (() => undefined)}
      />
    );
  });
}

/** Types the agent's exact name — the gate that arms the confirm button. */
async function armConfirm(): Promise<void> {
  const nameInput = screen.getByTestId(
    "delete-agent-name-input"
  ) as HTMLInputElement;

  await act(async () => {
    fireEvent.change(nameInput, { target: { value: "Scout" } });
  });
}

beforeEach(() => {
  vi.clearAllMocks();
  knowledgeDocs = [];
});

afterEach(() => {
  while (roots.length) {
    const root = roots.pop()!;
    act(() => {
      root.unmount();
    });
  }

  document.body.innerHTML = "";
});

describe("DeleteAgentModal", () => {
  it("promises that past sessions are kept", async () => {
    await renderDelete();

    const copy = screen
      .getByTestId("delete-agent-modal")
      .querySelector("p:last-of-type");

    expect(copy?.textContent).toContain("Past sessions are kept");
    expect(copy?.textContent).toContain("cannot be undone");
  });

  it("fires the delete only after the exact name is typed", async () => {
    await renderDelete();

    // SAFETY: this test id renders a button element.
    const confirm = screen.getByTestId(
      "btn-confirm-delete"
    ) as HTMLButtonElement;

    expect(confirm.disabled).toBe(true);

    await act(async () => {
      fireEvent.click(confirm);
    });
    expect(mockedClient.agents.delete).not.toHaveBeenCalled();

    // SAFETY: this test id renders an input element.
    const nameInput = screen.getByTestId(
      "delete-agent-name-input"
    ) as HTMLInputElement;

    await act(async () => {
      fireEvent.change(nameInput, { target: { value: "Scout" } });
    });
    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-confirm-delete"));
    });

    await waitFor(() =>
      expect(mockedClient.agents.delete).toHaveBeenCalledWith("a1")
    );
  });

  // add-knowledge-corpus D9: the confirmation states the knowledge
  // consequence when the agent's scope holds documents.
  it("names the scoped knowledge documents when the agent has some", async () => {
    knowledgeDocs = [makeDoc(), makeDoc({ id: "d2", filename: "spec.md" })];
    await renderDelete();

    const note = await waitFor(() =>
      screen.getByTestId("delete-agent-knowledge-note")
    );

    expect(note.textContent).toContain(
      "2 knowledge documents saved to this agent will be deleted"
    );
    expect(mockedClient.knowledge.list).toHaveBeenCalled();
  });

  it("uses the singular when exactly one scoped document exists", async () => {
    knowledgeDocs = [makeDoc()];
    await renderDelete();

    const note = await waitFor(() =>
      screen.getByTestId("delete-agent-knowledge-note")
    );

    expect(note.textContent).toContain(
      "1 knowledge document saved to this agent will be deleted"
    );
  });

  it("stays silent when no documents are scoped to the agent", async () => {
    knowledgeDocs = [
      makeDoc({ scope: "global", agentId: "", agentSlug: "" }),
      // Another agent's scoped document must not count either.
      makeDoc({ id: "d2", agentId: "a2", agentSlug: "sentinel" }),
    ];
    await renderDelete();

    await waitFor(() => expect(mockedClient.knowledge.list).toHaveBeenCalled());
    expect(screen.queryByTestId("delete-agent-knowledge-note")).toBeNull();
  });

  // add-machine-sandbox task 2.3: the machine's disk keeps the agent's
  // logins and files — destroying it is a separate opt-in, off by default,
  // and the copy says so honestly.
  it("offers machine deletion off by default and states the disk consequence", async () => {
    await renderDelete();

    const box = screen.getByTestId(
      "delete-agent-machine-option"
    ) as HTMLInputElement;

    expect(box.checked).toBe(false);
    expect(screen.getByTestId("delete-agent-modal").textContent).toContain(
      "The agent's machine keeps its logins and files unless deleted"
    );
  });

  it("never calls machine deletion when the option stays unticked", async () => {
    await renderDelete();

    await armConfirm();
    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-confirm-delete"));
    });

    await waitFor(() =>
      expect(mockedClient.agents.delete).toHaveBeenCalledWith("a1")
    );
    expect(mockedClient.agents.deleteMachine).not.toHaveBeenCalled();
  });

  it("deletes the machine before the agent when the option is ticked", async () => {
    await renderDelete();

    await act(async () => {
      fireEvent.click(screen.getByTestId("delete-agent-machine-option"));
    });
    await armConfirm();
    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-confirm-delete"));
    });

    await waitFor(() =>
      expect(mockedClient.agents.delete).toHaveBeenCalledWith("a1")
    );
    expect(mockedClient.agents.deleteMachine).toHaveBeenCalledWith("a1");
    // Ordering is the contract: the machine's disk is destroyed first — a
    // failure there must not leave a half-deleted agent behind.
    expect(
      mockedClient.agents.deleteMachine.mock.invocationCallOrder[0]
    ).toBeLessThan(mockedClient.agents.delete.mock.invocationCallOrder[0]);
  });

  // The confirmed step is honest: a machine-deletion failure surfaces in the
  // dialog and aborts the flow — the agent still exists, the agent delete
  // never ran.
  it("aborts the delete when machine deletion fails", async () => {
    mockedClient.agents.deleteMachine.mockImplementation(async () => {
      throw new Error("machine delete failed");
    });
    const onClose = vi.fn();
    const onDeleted = vi.fn();
    await renderDelete({ onClose, onDeleted });

    await act(async () => {
      fireEvent.click(screen.getByTestId("delete-agent-machine-option"));
    });
    await armConfirm();
    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-confirm-delete"));
    });

    const errorNote = await waitFor(() =>
      screen.getByTestId("delete-agent-error")
    );

    expect(errorNote.textContent).toContain("machine delete failed");
    expect(mockedClient.agents.delete).not.toHaveBeenCalled();
    expect(onDeleted).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
  });
});
