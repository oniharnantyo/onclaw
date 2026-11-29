## MODIFIED Requirements

### Requirement: Create agent

The user SHALL create a new agent through a three-step wizard — Identity,
Model, Capabilities, opened from the chat column's roster header create
control (see `chat-view`, "Roster header create control"). Creation SHALL
require a name, a slug, and a goal-and-behavior brief; description SHALL be
optional and entered as multi-line text. The slug SHALL follow DNS-label
rules, be unique among agents, be suggested automatically from the name, and
be immutable after creation. The wizard SHALL validate each step before
advancing. Creating SHALL persist the agent row with prompt status
`generating` and complete only after synchronous prompt generation, showing
a rotating informal onboarding loader while in flight. The Identity step
SHALL present an AvatarPicker — a procedural-avatar preview with Randomize
and a Customize trait grid — whose full config the wizard submits and the
agent row stores verbatim; avatar surfaces SHALL render the stored config
when present and fall back to the deterministic id-derived avatar when the
row has none. The agent SHALL be immediately usable in chat once a provider
and model are selected in the Model step. On completion the created agent
SHALL appear in the chat roster; there is no card-grid list to land on.

#### Scenario: Create minimal agent

- **WHEN** the user creates an agent named "Scout" with a suggested slug and
  a one-sentence brief, accepting the defaults elsewhere
- **THEN** the agent appears in the chat roster with its own generated avatar
  and can be configured

#### Scenario: Wizard collects identity in three steps

- **WHEN** the user advances through Identity, Model, and Capabilities and
  submits
- **THEN** the agent is created with the entered name, slug, description,
  brief, provider/model, and capability allowlists

#### Scenario: Slug is suggested, validated, and immutable

- **WHEN** the user types the name "Research Scout", edits the suggested slug
  to an invalid value, or reuses another agent's slug
- **THEN** "research-scout" is suggested from the name, invalid and duplicate
  slugs are rejected at the step, and the slug cannot be changed in the
  configuration editor

#### Scenario: Brief is required

- **WHEN** the user tries to advance past the Identity step without a brief
- **THEN** the step shows a validation error explaining that the brief drives
  prompt generation

#### Scenario: Create shows the onboarding loader

- **WHEN** the user submits the wizard and generation is in flight
- **THEN** the wizard shows the onboarding loader with rotating informal
  status lines until the create call returns

#### Scenario: Failed generation keeps the wizard's agent

- **WHEN** prompt generation fails during create
- **THEN** the agent appears in the chat roster, its configuration editor
  shows the failed generation status with a retry affordance, and the
  documents stay editable after a successful retry

### Requirement: Theme parity

Agent creation and agent configuration — the creation wizard, the
configuration editor in its panel presentation inside the chat right bar,
and the agent home sections — SHALL render correctly in both the light and
dark app themes.

#### Scenario: Theme switch

- **WHEN** the user toggles between light and dark themes while creating an
  agent or viewing an agent home with its configuration editor open
- **THEN** the wizard, the editor's sections, and the home's sections all
  render legibly in the selected theme

## REMOVED Requirements

### Requirement: Agent list layout

**Rationale**: the Agents menu's card-grid master-detail retires with the
navigation destination. The chat roster is the agent list (browsing,
activation, presence); per-agent configuration is reached from the agent
home's Configure door (`chat-view`, "Chat right sidebar"); creation re-hosts
behind the roster header create control (`agent-management`, "Create
agent"). The prompt-generation status indicator and retry affordance move to
the configuration editor; the list entry's chat affordance is subsumed by
the roster row itself.
