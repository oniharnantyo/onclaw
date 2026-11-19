# Spec Delta

## MODIFIED Requirements

### Requirement: Right panel shell

The chat view SHALL provide a single right bar that presents one preview at a time as tabs. When no tab is open the bar SHALL show the session's identity view (the agent avatar, name, and effective model); opening a preview SHALL replace that identity in place — the identity and the preview MUST NOT render as separate columns — and closing the last open tab SHALL return the bar to its identity view. While one or more tabs are open, the tab strip SHALL lead with a pinned identity tab — labelled by the agent's avatar, with the agent's name as its accessible label — that MUST NOT carry a close affordance and MUST NOT be removed or reordered; activating it SHALL show the identity view in the same bar while every open tab stays open in the strip, and opening or re-activating a preview from there SHALL activate that preview. Closing a tab that is not the active one while the identity view is shown SHALL keep the identity view showing. The bar docks as a resizable column at wide widths and presents previews as a full-height overlay sheet at narrow widths, remembers its width across sessions, and opens or closes without interrupting an in-flight turn. Opening a preview SHALL restore a collapsed bar. Each preview tab SHALL carry its own close affordance, and switching chat sessions SHALL reset the panel to the identity view.

#### Scenario: Open panel during a turn

- **WHEN** the user opens a preview while the agent is responding
- **THEN** the preview replaces the identity view in the same bar beside the transcript and the turn continues uninterrupted

#### Scenario: Preview replaces the identity view

- **WHEN** the user opens a file preview while the bar shows the agent identity
- **THEN** the same bar shows the preview in place of the identity, and no second column appears

#### Scenario: Closing the last tab restores identity

- **WHEN** the user closes the only open preview tab
- **THEN** the bar shows the session's identity view again

#### Scenario: Panel state resets on session switch

- **WHEN** the user switches to a different session
- **THEN** the panel is reset to the identity view, ready to be reopened for the new session's content

#### Scenario: Pinned identity tab returns to the identity view with tabs open

- **WHEN** the user activates the pinned identity tab while one or more preview tabs are open
- **THEN** the bar shows the session's identity view and the strip still lists every open preview tab

#### Scenario: Identity tab cannot be closed

- **WHEN** one or more preview tabs are open
- **THEN** the strip's first entry is the identity tab, it offers no close control, and no tab strip shows at all once every preview tab is closed

#### Scenario: Preview opened from the identity tab takes over

- **WHEN** the user opens a preview, or re-activates an already open one, while the identity tab is active
- **THEN** that preview becomes the active tab and replaces the identity view in place

#### Scenario: Closing a background tab keeps the identity showing

- **WHEN** the user closes a preview tab that is not the active one while the identity tab is active
- **THEN** the identity view stays shown and the remaining preview tabs stay listed

#### Scenario: Identity reachable in the narrow overlay

- **WHEN** the view is narrower than the docked breakpoint and the user activates the pinned identity tab in the overlay sheet
- **THEN** the sheet shows the session's identity view

#### Scenario: Opening a preview restores a collapsed bar

- **WHEN** the user opens a preview while the bar is collapsed
- **THEN** the bar restores and shows the opened preview instead of silently keeping the collapsed state
