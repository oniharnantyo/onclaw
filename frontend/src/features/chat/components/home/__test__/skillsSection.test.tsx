/**
 * SkillsSection tests (refine-right-bar-agent-home task 3.2): LibrarySection
 * moved into the home stack verbatim (design D2), so the buddy-panel cases
 * carry over unchanged — the section lists the agent's workspace skills
 * with name and description, promote and delete ride the SAME client
 * wrappers with the SAME (agentID, name) argument shape the agent config
 * pane's skills surface uses (asserted against the mocked seam), the list
 * refetches after each action, delete fires immediately (the existing
 * surface confirms nothing), an action rejection surfaces the backend's
 * message inline without blanking the list, and the empty, loading, and
 * error states render as their own lines — the empty one collapsing to the
 * quiet line with no list chrome (design D1's quiet empty line).
 */
import { act } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/dom";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

import type { WorkspaceSkill } from "../../../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import type { Client } from "../../../../../lib/client";

import { SkillsSection } from "../SkillsSection";
import { renderUI } from "../../../__test__/test-utils";

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the Client surface with vi.fn mock members. */
type MockedClient = Client & {
  agents: {
    listWorkspaceSkills: MockFn;
    promoteWorkspaceSkill: MockFn;
    deleteWorkspaceSkill: MockFn;
  };
};

vi.mock("../../../../../lib/client", () => ({
  client: {
    agents: {
      listWorkspaceSkills: vi.fn(
        async (): Promise<WorkspaceSkill[] | null> => []
      ),
      promoteWorkspaceSkill: vi.fn(async (): Promise<void> => undefined),
      deleteWorkspaceSkill: vi.fn(async (): Promise<void> => undefined),
    },
  },
}));

import { client } from "../../../../../lib/client";

// SAFETY: the client module is mocked with vi.fn members above.
const mockedClient = client as MockedClient;

/** One workspace skill row; the description is optional on the model. */
function skill(name: string, description: string): WorkspaceSkill {
  return { Name: name, Description: description };
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("SkillsSection listing", () => {
  it("lists the agent's workspace skills with name and description", async () => {
    mockedClient.agents.listWorkspaceSkills.mockResolvedValue([
      skill("deploy-site", "Ships the static site to the host"),
      skill("triage-inbox", ""),
    ]);

    await renderUI(<SkillsSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-library-skill-deploy-site")).toBeTruthy()
    );
    expect(
      screen.getByTestId("buddy-library-skill-deploy-site").textContent
    ).toContain("deploy-site");
    expect(
      screen.getByTestId("buddy-library-skill-deploy-site").textContent
    ).toContain("Ships the static site to the host");
    // A description-less skill still renders its row, name only — its
    // sibling's description never leaks in (the row text also carries the
    // Promote label, so only the absence is asserted).
    expect(
      screen.getByTestId("buddy-library-skill-triage-inbox").textContent
    ).toContain("triage-inbox");
    expect(
      screen.getByTestId("buddy-library-skill-triage-inbox").textContent
    ).not.toContain("Ships the static site");
    // The list rides the section's own fetch, scoped to the agent.
    expect(mockedClient.agents.listWorkspaceSkills).toHaveBeenCalledWith("a1");
  });

  it("renders the empty state when the agent has no workspace skills", async () => {
    mockedClient.agents.listWorkspaceSkills.mockResolvedValue([]);

    const { container } = await renderUI(<SkillsSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-library-empty")).toBeTruthy()
    );
    expect(screen.getByTestId("buddy-library-empty").textContent).toContain(
      "No skills saved yet"
    );
    // The empty state collapses to the quiet line (design D1): no list
    // chrome stands behind it.
    expect(container.querySelector("ul")).toBeNull();
  });

  it("renders the loading state while the list is in flight", async () => {
    // A list that never resolves pins the section in its loading state.
    mockedClient.agents.listWorkspaceSkills.mockImplementation(
      (): Promise<WorkspaceSkill[]> => new Promise(() => {})
    );

    await renderUI(<SkillsSection agentID="a1" />);

    expect(screen.getByTestId("buddy-library-loading").textContent).toBe(
      "Loading…"
    );
  });

  it("renders the error state when the listing rejects", async () => {
    mockedClient.agents.listWorkspaceSkills.mockRejectedValue(
      new Error("workspace unreadable")
    );

    await renderUI(<SkillsSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-library-error").textContent).toBe(
        "workspace unreadable"
      )
    );
  });
});

describe("SkillsSection promote", () => {
  it("calls the skills surface's promote wrapper with (agentID, name) and refetches the list", async () => {
    // First resolution: the mount-time list; second: the post-promote
    // refetch, carrying changed content so the refresh is observable.
    mockedClient.agents.listWorkspaceSkills
      .mockResolvedValueOnce([skill("deploy-site", "Ships the static site")])
      .mockResolvedValueOnce([
        skill("deploy-site", "Ships the static site, refreshed"),
      ]);

    await renderUI(<SkillsSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-library-skill-deploy-site")).toBeTruthy()
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("buddy-library-promote-deploy-site"));
    });

    // The SAME wrapper and argument shape the config pane's skills surface
    // uses (design D2).
    expect(mockedClient.agents.promoteWorkspaceSkill).toHaveBeenCalledTimes(1);
    expect(mockedClient.agents.promoteWorkspaceSkill).toHaveBeenCalledWith(
      "a1",
      "deploy-site"
    );
    // The list refetches after the promote resolves.
    await waitFor(() =>
      expect(
        screen.getByTestId("buddy-library-skill-deploy-site").textContent
      ).toContain("refreshed")
    );
    expect(mockedClient.agents.listWorkspaceSkills).toHaveBeenCalledTimes(2);
    expect(mockedClient.agents.listWorkspaceSkills).toHaveBeenLastCalledWith(
      "a1"
    );
  });

  it("surfaces a promote rejection's backend message inline without blanking the list", async () => {
    mockedClient.agents.listWorkspaceSkills.mockResolvedValue([
      skill("deploy-site", "Ships the static site"),
    ]);
    // The seed-never-overwrites guard's collision: the backend names it.
    mockedClient.agents.promoteWorkspaceSkill.mockRejectedValue(
      new Error('a global skill named "deploy-site" already exists')
    );

    await renderUI(<SkillsSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-library-skill-deploy-site")).toBeTruthy()
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("buddy-library-promote-deploy-site"));
    });

    await waitFor(() =>
      expect(screen.getByTestId("buddy-library-action-error").textContent).toBe(
        'a global skill named "deploy-site" already exists'
      )
    );
    // The rejection is the action's alone: the list line stays standing.
    expect(screen.getByTestId("buddy-library-skill-deploy-site")).toBeTruthy();
    expect(screen.queryByTestId("buddy-library-error")).toBeNull();
  });
});

describe("SkillsSection delete", () => {
  it("calls the skills surface's delete wrapper with (agentID, name) immediately — no confirmation — and refetches", async () => {
    mockedClient.agents.listWorkspaceSkills
      .mockResolvedValueOnce([skill("deploy-site", "Ships the static site")])
      .mockResolvedValueOnce([]);

    await renderUI(<SkillsSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-library-skill-deploy-site")).toBeTruthy()
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("buddy-library-delete-deploy-site"));
    });

    // The existing skills surface confirms nothing, so neither does this
    // row: one click, the wrapper fires with the pane's (agentID, name).
    expect(mockedClient.agents.deleteWorkspaceSkill).toHaveBeenCalledTimes(1);
    expect(mockedClient.agents.deleteWorkspaceSkill).toHaveBeenCalledWith(
      "a1",
      "deploy-site"
    );
    expect(screen.queryByRole("dialog")).toBeNull();
    // The list refetches after the delete resolves; the row is gone.
    await waitFor(() =>
      expect(screen.getByTestId("buddy-library-empty")).toBeTruthy()
    );
    expect(mockedClient.agents.listWorkspaceSkills).toHaveBeenCalledTimes(2);
  });

  it("surfaces a delete rejection's backend message inline", async () => {
    mockedClient.agents.listWorkspaceSkills.mockResolvedValue([
      skill("deploy-site", "Ships the static site"),
    ]);
    mockedClient.agents.deleteWorkspaceSkill.mockRejectedValue(
      new Error("workspace skill is read-only")
    );

    await renderUI(<SkillsSection agentID="a1" />);

    await waitFor(() =>
      expect(screen.getByTestId("buddy-library-skill-deploy-site")).toBeTruthy()
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("buddy-library-delete-deploy-site"));
    });

    await waitFor(() =>
      expect(screen.getByTestId("buddy-library-action-error").textContent).toBe(
        "workspace skill is read-only"
      )
    );
    expect(screen.getByTestId("buddy-library-skill-deploy-site")).toBeTruthy();
  });
});
