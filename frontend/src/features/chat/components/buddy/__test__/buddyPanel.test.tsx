/**
 * BuddyPanel tests (add-buddy-panel tasks 1.2 + 2.1): the scaffold renders
 * the three sections (Details / Library / Computer) stacked on one surface,
 * each section fetches on its own so a failed Library (the agentsservice
 * ListWorkspaceSkills binding through the client seam) leaves Details with
 * the agent's name and Computer's stub standing (design D4), Details
 * resolves the effective model/effort from the TAB agent's own session
 * row — never the open session's override fields, even when another
 * agent's session with overrides is open (the tab's agent and the active
 * agent can differ) — falling back to the configured values as inherited,
 * and an absent agent renders the not-found state without blanking the
 * siblings.
 */
import { screen, waitFor } from "@testing-library/dom";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

import type {
  Agent,
  Session,
} from "../../../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type { WorkspaceSkill } from "../../../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import type { Client } from "../../../../../lib/client";

import { BuddyPanel } from "../BuddyPanel";
import { useChatStore } from "../../../store";
import { renderUI } from "../../../__test__/test-utils";

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the Client surface with vi.fn mock members. */
type MockedClient = Client & {
  agents: {
    get: MockFn;
    listWorkspaceSkills: MockFn;
  };
};

vi.mock("../../../../../lib/client", () => ({
  client: {
    agents: {
      get: vi.fn(async (): Promise<Agent | null> => null),
      listWorkspaceSkills: vi.fn(
        async (): Promise<WorkspaceSkill[] | null> => []
      ),
    },
  },
}));

import { client } from "../../../../../lib/client";

// SAFETY: the client module is mocked with vi.fn members above.
const mockedClient = client as MockedClient;

/** One agent row; the model/effort defaults carry the configured values
 * the override scenarios distinguish themselves against. */
function agent(overrides: Partial<Agent> = {}): Agent {
  return {
    ID: "a1",
    Name: "Scout",
    Slug: "scout",
    Description: "The scout",
    Brief: "",
    Avatar: null,
    PromptsStatus: "ready",
    PromptsError: "",
    ProviderID: "p1",
    Model: "prov/configured-model",
    Effort: "medium",
    Temperature: 0,
    MaxTokens: 0,
    ContextWindow: 0,
    Tools: null,
    Skills: null,
    MCPServers: null,
    SubagentsEnabled: false,
    CreatedAt: "2026-01-01T00:00:00Z",
    UpdatedAt: "2026-01-01T00:00:00Z",
    ...overrides,
  };
}

/** One session row; Model/Effort are the per-conversation overrides the
 * details resolution reads ("" inherits the agent's configuration). */
function sessionRow(overrides: Partial<Session> = {}): Session {
  return {
    ID: "sA",
    AgentID: "a1",
    Title: "",
    Model: "",
    Effort: "",
    CreatedAt: "2026-01-01T00:00:00Z",
    LastActivityAt: "2026-01-01T00:00:00Z",
    ArchivedAt: "",
    Preview: "",
    ...overrides,
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  // Details reads the tab agent's session row off the module-level chat
  // store's all-agents listing; a previous test's rows must not leak into
  // the next.
  useChatStore.setState({
    sessions: [],
    modelOverride: "",
    effortOverride: "",
  });
});

describe("BuddyPanel scaffold", () => {
  it("renders the three sections stacked (add-buddy-panel design D1)", async () => {
    mockedClient.agents.get.mockResolvedValue(agent());
    mockedClient.agents.listWorkspaceSkills.mockResolvedValue([]);

    await renderUI(<BuddyPanel agentID="a1" />);

    // Details resolves its agent; the two stubs render their sections.
    await waitFor(() =>
      expect(screen.getByTestId("buddy-details-name").textContent).toBe("Scout")
    );
    expect(screen.getByTestId("buddy-details")).toBeTruthy();
    expect(screen.getByTestId("buddy-library")).toBeTruthy();
    expect(screen.getByTestId("buddy-computer")).toBeTruthy();
    expect(mockedClient.agents.get).toHaveBeenCalledWith("a1");
  });
});

describe("BuddyPanel section error isolation", () => {
  it("a failed Library leaves Details and Computer standing (design D4)", async () => {
    mockedClient.agents.get.mockResolvedValue(agent());
    mockedClient.agents.listWorkspaceSkills.mockRejectedValue(
      new Error("skills unavailable")
    );

    await renderUI(<BuddyPanel agentID="a1" />);

    // The failed section names its own failure…
    await waitFor(() =>
      expect(screen.getByTestId("buddy-library-error").textContent).toBe(
        "skills unavailable"
      )
    );
    // …while the siblings keep rendering theirs: Details resolved the
    // agent, Computer's stub holds its section.
    expect(screen.getByTestId("buddy-details-name").textContent).toBe("Scout");
    expect(screen.getByTestId("buddy-computer")).toBeTruthy();
  });
});

describe("DetailsSection effective config", () => {
  it("shows the tab agent's own session row as the effective override", async () => {
    // The override lives on the tab agent's own live-thread row (the
    // persisted carrier a new turn uses), not the store's open-session
    // override fields.
    useChatStore.setState({
      sessions: [
        sessionRow({
          ID: "sA",
          AgentID: "a1",
          Model: "prov/session-model",
          Effort: "high",
        }),
      ],
    });
    mockedClient.agents.get.mockResolvedValue(agent());
    mockedClient.agents.listWorkspaceSkills.mockResolvedValue([]);

    await renderUI(<BuddyPanel agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-details-model").textContent).toBe(
        "prov/session-model"
      )
    );
    expect(screen.getByTestId("buddy-details-model-source").textContent).toBe(
      "override"
    );
    expect(screen.getByTestId("buddy-details-effort").textContent).toBe("high");
    expect(screen.getByTestId("buddy-details-effort-source").textContent).toBe(
      "override"
    );
  });

  it("shows the tab agent's own row values when another agent's session with overrides is open", async () => {
    // The roster affordance never activates the row, so a buddy tab can
    // display a1 while a2's session — carrying its own overrides — is
    // open: the open session's overrides must not be attributed to a1.
    useChatStore.setState({
      activeAgentID: "a2",
      activeSessionID: "sB",
      sessions: [
        sessionRow({
          ID: "sB",
          AgentID: "a2",
          Model: "prov/active-override",
          Effort: "high",
        }),
        sessionRow({
          ID: "sC",
          AgentID: "a1",
          Model: "prov/scout-override",
          Effort: "low",
        }),
      ],
    });
    mockedClient.agents.get.mockResolvedValue(agent());
    mockedClient.agents.listWorkspaceSkills.mockResolvedValue([]);

    await renderUI(<BuddyPanel agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-details-model").textContent).toBe(
        "prov/scout-override"
      )
    );
    expect(screen.getByTestId("buddy-details-model-source").textContent).toBe(
      "override"
    );
    expect(screen.getByTestId("buddy-details-effort").textContent).toBe("low");
    expect(screen.getByTestId("buddy-details-effort-source").textContent).toBe(
      "override"
    );
  });

  it("falls back to the configured values as inherited when the tab agent has no row of its own", async () => {
    // a1 has no live thread; the open session's overrides (a2's) must not
    // bleed into a1's projection.
    useChatStore.setState({
      activeAgentID: "a2",
      activeSessionID: "sB",
      sessions: [
        sessionRow({
          ID: "sB",
          AgentID: "a2",
          Model: "prov/active-override",
          Effort: "high",
        }),
      ],
    });
    mockedClient.agents.get.mockResolvedValue(agent());
    mockedClient.agents.listWorkspaceSkills.mockResolvedValue([]);

    await renderUI(<BuddyPanel agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-details-model").textContent).toBe(
        "prov/configured-model"
      )
    );
    expect(screen.getByTestId("buddy-details-model-source").textContent).toBe(
      "from agent config"
    );
    expect(screen.getByTestId("buddy-details-effort").textContent).toBe(
      "medium"
    );
    expect(screen.getByTestId("buddy-details-effort-source").textContent).toBe(
      "from agent config"
    );
  });

  it("shows the agent's configured values as inherited without overrides", async () => {
    mockedClient.agents.get.mockResolvedValue(agent());
    mockedClient.agents.listWorkspaceSkills.mockResolvedValue([]);

    await renderUI(<BuddyPanel agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-details-model").textContent).toBe(
        "prov/configured-model"
      )
    );
    expect(screen.getByTestId("buddy-details-model-source").textContent).toBe(
      "from agent config"
    );
    expect(screen.getByTestId("buddy-details-effort").textContent).toBe(
      "medium"
    );
    expect(screen.getByTestId("buddy-details-effort-source").textContent).toBe(
      "from agent config"
    );
  });

  it("renders the not-found state without blanking the siblings", async () => {
    // An explicit null (an absent agent); mockResolvedValue impls survive
    // the shared clearAllMocks, so the resolution is pinned per test.
    mockedClient.agents.get.mockResolvedValue(null);
    mockedClient.agents.listWorkspaceSkills.mockResolvedValue([]);

    await renderUI(<BuddyPanel agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-details-notfound")).toBeTruthy()
    );
    expect(screen.getByTestId("buddy-library")).toBeTruthy();
    expect(screen.getByTestId("buddy-computer")).toBeTruthy();
  });
});
