# Spec Delta

## ADDED Requirements

### Requirement: Buddy tab

The right panel SHALL offer a per-agent buddy tab, opened from an affordance
on that agent's roster row in the chat column. The tab SHALL scope to its
agent: opening it for another agent re-scopes in place or opens a new tab
per the panel's existing tab grammar, and the tab SHALL close or re-scope
when its agent is deleted.

The tab SHALL present three sections:

- **Details** — a read view of the agent: avatar, name, description, and the
  effective model and effort in force for new turns. It SHALL afford a path
  to the agent's existing configuration editor; the tab itself MUST NOT edit
  agent configuration.
- **Library** — the agent's workspace skills, listed with name and
  description. Promote and delete affordances SHALL ride the existing skills
  actions and their rules unchanged.
- **Computer** — the agent's workspace browser (directory navigation with
  file preview through the panel's existing preview sources) and a live
  computer peek rendering the agent's computer screenshot; the peek SHALL
  afford entry into the existing takeover flow to control the computer.

A section whose data cannot load SHALL show its error state without
blanking the other sections. The tab MUST work in both themes and under
reduced motion per the panel kit.

#### Scenario: Open from the roster

- **WHEN** the user activates a buddy row's details affordance in the chat column
- **THEN** the right panel opens the buddy tab scoped to that agent, showing the Details section

#### Scenario: Details read the effective configuration

- **WHEN** an agent's session overrides differ from its configured model
- **THEN** the Details section reports the effective model and effort new turns will use, with a path to the configuration editor

#### Scenario: Library lists and manages skills

- **WHEN** the user opens the Library section for an agent with workspace skills
- **THEN** the skills are listed with their descriptions, and promote or delete behaves exactly as it does on the existing skills surface

#### Scenario: Computer browses and peeks

- **WHEN** the user navigates the Computer section into a workspace directory and activates the live peek
- **THEN** files preview through the existing preview sources and the peek renders the agent's current computer screenshot with a take-control affordance into the takeover flow

#### Scenario: Section error isolation

- **WHEN** the Computer section's listing fails to load
- **THEN** the Computer section shows its error state while Details and Library keep rendering
