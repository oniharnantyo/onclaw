## Purpose

Render each tool call in the transcript as a card that says what the tool did in plain words, shows its arguments and result on demand, and — for the tools the app ships — presents an interactive body shaped to the tool: a file diff for edits, code previews for files, a terminal block for shell commands, result cards for searches, element tables and screenshots for the browser, and a plan checklist, with an honest fallback for anything unknown.

## Requirements

### Requirement: Tool card anatomy

A tool call SHALL render as a card with a collapsed header and an expandable body. The header SHALL show the tool's icon and display name (falling back to the raw tool name), a one-line sentence for tools the app ships — stating intent while the call runs and outcome once it ends — the call's latency when a duration is known, and a disclosure control. The expanded body SHALL present labeled arguments and result sections; output longer than ten lines SHALL be clamped behind a show-all control; and a raw toggle SHALL show the arguments and result exactly as delivered. A card MUST NOT show a sentence for a tool it does not know, MUST NOT show a latency it does not have, and SHALL render legibly in both the light and dark themes.

The card's header SHALL carry no bordered or filled surface of its own: it renders as a quiet line whose tool name recedes behind the sentence, so the payload the sentence names is the brightest thing on the line. The expanded body SHALL be revealed beneath the header under a hairline rail on the column's left edge, with the body's content inset from that rail, and the card as a whole SHALL NOT be enclosed in a rounded, bordered, or filled panel. The header SHALL remain a disclosure control that opens and closes the body, and the body SHALL NOT be mounted while the card is collapsed.

#### Scenario: Collapsed card for a known tool

- **WHEN** a completed read-file call is in the transcript
- **THEN** its collapsed header shows the file icon, "Read File", a sentence naming the file that was read, and the call's latency

#### Scenario: Expanding a card

- **WHEN** the user activates the card's disclosure control
- **THEN** the body opens with labeled arguments and result sections, clamping any section longer than ten lines behind a show-all control

#### Scenario: Raw toggle shows delivered text

- **WHEN** the user activates the raw toggle on an expanded card
- **THEN** the arguments and result render verbatim as the strings the runtime delivered, replacing the formatted body until toggled back

#### Scenario: Unknown tool carries no sentence

- **WHEN** a tool the app does not ship (such as an MCP tool) is called
- **THEN** its header shows the display name or raw name and the status word, with no generated sentence

#### Scenario: Record without a duration

- **WHEN** a tool record persisted before durations were recorded is displayed
- **THEN** the header shows no latency

#### Scenario: Card header is a quiet line

- **WHEN** a tool call is displayed in the transcript
- **THEN** its header carries no bordered or filled surface, its tool name recedes behind the sentence naming the target, and the body is absent until the disclosure control is activated

### Requirement: Tool call states

A card SHALL reflect its call's state: while running it SHALL indicate activity on its label without a spinning icon, show a live elapsed time, and present the arguments already known; when completed it SHALL show the outcome and the result; when failed it SHALL carry failure styling with the error text available. A card SHALL update in place when the same call reaches its terminal state and MUST NOT be duplicated. Motion used to indicate activity MUST be disabled when the user prefers reduced motion.

A failed call's failure styling SHALL be carried by the header's failure chip and by the danger treatment on the line, not by a bordered surface around the card.

#### Scenario: Running card completes in place

- **WHEN** a tool call that was rendering as running reaches completion
- **THEN** the same card switches to its completed outcome and result without a second card appearing

#### Scenario: Failed call

- **WHEN** a tool call ends with an error
- **THEN** the card carries failure styling, its header states the failure, and the error text is readable in the body

#### Scenario: Reduced motion

- **WHEN** the user prefers reduced motion and a tool call is running
- **THEN** the running indication renders as static text with no animation

### Requirement: Interactive tool bodies

For the tools the app ships, the expanded body SHALL be shaped to the tool rather than a generic text dump:

- An edit-file call SHALL show a header naming the edited file with the counts of added and removed lines, followed by a unified line diff of the replaced text against its replacement, with line numbers, added and removed rows distinguished by color in both themes, unchanged runs collapsed to a few lines of context that can be expanded, and a marker when all occurrences were replaced.
- A write-file call SHALL show the written content as a code preview with its line count.
- A read-file call SHALL show the lines that were read as a numbered code preview.
- A shell call SHALL show the command and its output as a terminal block that states the exit status once the call ends — success, a failed exit with its code, a timeout, or truncated output — and the call's duration when known; the block SHALL offer a copy control for the output and SHALL show a cursor at the output's tail while the call is still running. A failed exit, a timeout, and truncation SHALL each be styled as a distinct state; a call that produced no output SHALL say so rather than show an empty block.
- A grep call SHALL list matches grouped by file with the pattern highlighted in each line.
- Glob and list-files calls SHALL show the returned paths as a file list.
- A web-search call SHALL show the query as a pill, a searching state while the call runs, a line stating how many sources were read once results arrive, and each result as a card with its title as a link, the site's hostname, and the snippet, with results landing one after another rather than all at once; staggered arrival MUST be disabled under reduced motion.
- A web-fetch call SHALL show the fetched address and the readable text, clamped.
- A browser navigation or action call SHALL show the page address and title with the action's outcome; a snapshot SHALL render the page's elements as a table of reference, role, and name.
- A browser screenshot call SHALL show the captured image as a thumbnail that can be enlarged.
- A plan-write call SHALL show the plan items with their pending, in-progress, and done states as a checklist snapshot.
- Other shipped tools SHALL render their result as key-value pairs when structured and as text otherwise.

Every file path shown in a body SHALL open that file's preview in the right panel under the same workspace restrictions as transcript links.

#### Scenario: Edit renders a diff

- **WHEN** an edit-file call completes
- **THEN** its body shows a header with the file name and the added and removed counts, then removed and added lines with line numbers and color, with unchanged surrounding lines collapsed to brief context that the user can expand

#### Scenario: Written file preview

- **WHEN** a write-file call completes
- **THEN** its body shows the written content as a code preview with the number of lines written

#### Scenario: Shell command block

- **WHEN** a shell call completes successfully
- **THEN** its body shows the command in a terminal block followed by the command's output, a success status, and the call's duration

#### Scenario: Shell failure shows the exit code

- **WHEN** a shell call ends with a non-zero exit
- **THEN** the terminal block states the exit code in a failure state and the output remains readable

#### Scenario: Shell timeout and truncation are distinct states

- **WHEN** a shell call was stopped for exceeding its time limit, or its output was cut for size
- **THEN** the terminal block states the timeout or the truncation as its own status, distinct from a failed exit

#### Scenario: Shell block while running

- **WHEN** a shell call is still running
- **THEN** the terminal block shows the command with a cursor at the output's tail and no exit status yet

#### Scenario: Grep matches grouped by file

- **WHEN** a grep call returns matching lines
- **THEN** the body groups the matches by file and highlights the searched pattern within each line

#### Scenario: Search results as cards

- **WHEN** a web-search call returns results
- **THEN** the body shows the query pill, a line stating how many sources were read, and each result as a card with a linked title, the hostname, and the snippet

#### Scenario: Search shows a searching state

- **WHEN** a web-search call is still running
- **THEN** the body shows the query pill with a searching state and no results yet

#### Scenario: Browser snapshot table

- **WHEN** a browser snapshot call completes
- **THEN** the body shows the page title and address and a table of element references, roles, and names

#### Scenario: Screenshot thumbnail enlarges

- **WHEN** the user activates a browser screenshot's thumbnail
- **THEN** the image opens enlarged over the transcript and closes with Escape or a click outside it, returning focus to the thumbnail

#### Scenario: Plan snapshot

- **WHEN** a plan-write call completes
- **THEN** the body lists the plan items with their states as a checklist

#### Scenario: Path in a body opens the preview

- **WHEN** the user activates a file path shown in a tool body
- **THEN** the right panel opens that file's preview, refusing paths outside the agent's workspace

### Requirement: Honest fallback

A tool the app does not ship, or a shipped tool whose arguments or result cannot be interpreted, SHALL render a fallback body: the display name or raw name, the arguments and result pretty-printed when they are structured and verbatim otherwise, and no generated sentence. A failure inside any tool body's rendering MUST degrade to the fallback body for that card and MUST NOT blank the card or the transcript.

#### Scenario: MCP tool falls back

- **WHEN** an MCP tool call completes
- **THEN** its card shows the tool's name with pretty-printed arguments and result and no sentence

#### Scenario: Unparseable arguments

- **WHEN** a shipped tool's arguments cannot be interpreted as structured data
- **THEN** the card shows the arguments verbatim in the fallback body instead of its shaped body

#### Scenario: Body rendering failure degrades

- **WHEN** rendering a tool's shaped body fails on a malformed payload
- **THEN** that card shows the fallback body and the rest of the transcript renders normally

### Requirement: Heavy-turn folding

When a turn produces four or more consecutive tool and task calls, the transcript SHALL fold them behind one summary row stating the number of steps and the number of distinct files changed by completed edit and write calls. While the turn is still running, the summary SHALL name the tool currently running. Activating the summary SHALL reveal the run as compact trace rows — one per call, each with the tool's icon, its verb, and a chip naming its target — followed by a trailing row of per-file change statistics from the completed edit and write calls; while the turn is running the last trace row SHALL shimmer, disabled under reduced motion. Activating a trace row SHALL open that call's full card beneath it. A pending approval MUST NOT be folded — it splits the run so it stays actionable. A failed call inside a folded run SHALL tint the summary with failure styling and reveal the rows. Repeated plan-write calls within one turn SHALL collapse to a "plan updated" line except the last, which renders its snapshot.

#### Scenario: Four calls fold

- **WHEN** a turn completes with five consecutive tool calls, two of which edited distinct files
- **THEN** the transcript shows one summary row reading five steps and two files changed, and activating it reveals five trace rows and a change-statistics row naming the two files

#### Scenario: Trace row opens its card

- **WHEN** the user activates a trace row in a revealed run
- **THEN** that call's full card opens beneath the row with its arguments and result

#### Scenario: Running turn names its current tool

- **WHEN** a turn with four or more calls is still running
- **THEN** the summary row names the tool currently running, and when revealed the last trace row shimmers

#### Scenario: Pending approval stays visible

- **WHEN** a run of tool calls contains a call awaiting approval
- **THEN** the approval card renders unfolded and actionable, with the other calls folded around it

#### Scenario: Failure reveals the run

- **WHEN** one call in a folded run fails
- **THEN** the summary carries failure styling and the trace rows are revealed with the failed row tinted

### Requirement: Collapse state persistence and auto-open

A card's open or closed state SHALL persist for the duration of the app session when the card re-renders, is scrolled out of and back into the rendered window, or is shown again after a variant switch. Cards SHALL start collapsed. Edit-file and write-file cards SHALL open automatically once when they complete; a user's explicit close MUST NOT be reversed by a later automatic open.

#### Scenario: Toggle survives a re-render

- **WHEN** the user opens a card and the transcript re-renders during streaming
- **THEN** the card remains open

#### Scenario: Edit auto-opens on completion

- **WHEN** an edit-file call completes while its card is in its initial collapsed state
- **THEN** the card opens to show the diff

#### Scenario: Explicit close wins

- **WHEN** the user closes an edit-file card and the same call later re-reports its terminal state
- **THEN** the card stays closed

### Requirement: Browser screenshot access

The webview SHALL obtain a browser screenshot's bytes only through a bound read addressed by the file name the browser tool wrote plus the session the card belongs to. The read MUST accept only names of that exact shape, MUST resolve them solely inside the calling session's workspace screenshots directory (`sessions/<session id>/browser/` under the calling agent's workspace — the same directory the browser tool writes through its per-call `_meta`), and MUST refuse any name carrying directory components or not matching the shape before touching the filesystem. A session that resolves to no workspace or no screenshots directory MUST yield a wiring or lookup error, never a fallback read outside the session's workspace. The on-disk path MUST NOT be exposed to the webview. A screenshot SHALL render in the card at the dimensions the tool reported so the transcript does not shift when the image arrives.

#### Scenario: Valid screenshot name served

- **WHEN** a card requests the screenshot named in its result
- **THEN** the image bytes are returned from the calling session's workspace screenshots directory and the thumbnail renders at the reported dimensions

#### Scenario: Traversal refused

- **WHEN** a read names a path with directory components or a name outside the tool's naming shape
- **THEN** the read is refused and no file content is returned

#### Scenario: Missing screenshot

- **WHEN** the screenshot file no longer exists on disk
- **THEN** the card shows an unavailable state in place of the thumbnail and the rest of the card renders normally

#### Scenario: Another session's screenshot is never served

- **WHEN** a card's read names a screenshot that exists only in a different session's screenshots directory
- **THEN** the read resolves only inside the calling session's directory and reports not found

### Requirement: Generated document access

A `create_document` tool card SHALL present the generated PDF for viewing. The webview SHALL obtain a generated document's bytes only through a bound read addressed by the plain file name the tool reported. The read MUST accept only a plain file name with no directory components, MUST resolve it inside the calling agent's workspace `artifacts/` directory first and, when no file exists there, at the workspace root — so cards recorded before generated documents moved under `artifacts/` keep rendering — and MUST refuse any other name before touching the filesystem. Both locations are inside the agent's workspace; nothing else is ever served. The on-disk absolute path MUST NOT be exposed to the webview.

#### Scenario: Generated PDF renders on the card

- **WHEN** a create_document call succeeds
- **THEN** its card offers the generated PDF, fetched through the bound read by the reported file name

#### Scenario: Legacy root document still renders

- **WHEN** a card requests a name whose file exists only at the workspace root, generated before the `artifacts/` directory was introduced
- **THEN** the bound read serves it from the root and the card renders the PDF

#### Scenario: Artifacts copy takes precedence

- **WHEN** a name exists both under `artifacts/` and at the workspace root
- **THEN** the bound read serves the `artifacts/` copy

#### Scenario: Name with directory components is refused

- **WHEN** a card requests a name carrying directory components or traversing upward
- **THEN** the bound read refuses the name before touching the filesystem

#### Scenario: Missing file is a readable failure

- **WHEN** a card requests a name whose file exists neither under `artifacts/` nor at the workspace root
- **THEN** the read fails with a readable error and the card shows the failure

### Requirement: Artifact export

A `create_document` tool card SHALL offer a Save As control for the generated document in every format the tool produces. The export SHALL resolve the source exactly like the card's view read — a plain file name with no directory components, resolved inside the calling agent's workspace `artifacts/` directory first and at the workspace root when absent, refused before touching the filesystem otherwise. The destination SHALL be chosen through the host's native save dialog, seeded with the artifact's file name; confirming the dialog copies the file to the chosen destination and the UI reports the outcome, while cancelling it is a silent no-op. The chosen destination path is the user's own dialog selection and MAY be reported to the UI; the workspace's on-disk paths remain internal as before. On a host without a native dialog service the export SHALL be reported unavailable and the card SHALL NOT offer the control.

#### Scenario: Save As exports the generated document

- **WHEN** the user picks Save As on a generated document's card and confirms a destination in the native dialog
- **THEN** the file is copied to the chosen destination and the UI confirms the export

#### Scenario: Export resolves the jailed source

- **WHEN** an export is requested for a plain file name that exists under the calling agent's workspace `artifacts/` directory
- **THEN** the copy sources that file, and the same request for a name with directory components or traversal is refused before any filesystem access

#### Scenario: Cancel is a silent no-op

- **WHEN** the user cancels the native save dialog
- **THEN** no copy happens and the UI shows nothing

#### Scenario: Host without dialogs

- **WHEN** the app runs on a host without a native dialog service and the card renders
- **THEN** the Save As control is not offered and an export attempt reports unavailable

### Requirement: Computer-use trajectory card

A run of consecutive computer-use tool calls within a turn SHALL render as one trajectory card instead of separate tool cards: the latest observation screenshot as the backdrop, an animated cursor marking each completed coordinate action with a fading trail, and a step footer listing every call in order — including non-coordinate calls (keyboard, element-value, clipboard) as footer steps without cursor markers. The desktop frame SHALL render only when the run carries an observation image — a run with no capture shows the step footer alone, never an empty frame. The card SHALL reflect live state while calls stream (the running step highlighted) and persist the finished trajectory on the transcript. Typed-text arguments SHALL be masked in the footer (never shown verbatim), and approval-gated calls SHALL carry their approval state.

#### Scenario: Consecutive calls group into one card

- **WHEN** a turn runs observe, click, type, and click again through computer-use tools
- **THEN** the transcript shows one trajectory card whose footer lists the four steps and whose backdrop is the latest observation screenshot

#### Scenario: A run with no observation shows no frame

- **WHEN** a turn's computer-use calls all fail before any observation succeeded
- **THEN** the transcript shows the step footer alone and no desktop frame

#### Scenario: Typed text is masked

- **WHEN** a trajectory step typed text into a field
- **THEN** the footer shows a masked placeholder for that text, not its content

### Requirement: Computer screenshot bound read

The webview SHALL obtain a computer-use screenshot's bytes only through a bound read addressed by the file name the observation wrote plus the session the card belongs to. The read MUST accept only names matching the same strict shape the browser screenshot read enforces, and MUST resolve them only inside the calling session's computer screenshots directory — never an arbitrary filesystem path.

#### Scenario: Bound read serves the trajectory backdrop

- **WHEN** a trajectory card renders
- **THEN** the backdrop image loads through the bound read for that session's `sessions/<session id>/computer/` directory

#### Scenario: Path escape is refused

- **WHEN** a read is attempted with a name carrying a path separator or one outside the strict shape
- **THEN** the read fails and no file bytes leave the session jail

### Requirement: Status glyph and micro-stat

A tool-card header SHALL carry a leading status glyph — a done mark, a
running chevron, a paused mark, or a failed mark — reflecting the call's
state, alongside the existing icon, display name, one-line sentence, and
disclosure control. The header SHALL also carry a right-aligned micro-stat:
the call's latency when a duration is known, otherwise a compact count the
tool's display mapping derives (rows read, files touched, hits found) when
one exists. The glyph and micro-stat MUST honor both themes, and activity
motion on the glyph MUST flatten under reduced motion. The existing folding,
collapse persistence, and quiet-line anatomy are unchanged.

#### Scenario: Glyph tracks the call state

- **WHEN** a tool call moves from running to completed in the transcript
- **THEN** its header's leading glyph changes from the running chevron to the done mark without the card being duplicated

#### Scenario: Micro-stat prefers latency then counts

- **WHEN** a completed call has a known duration
- **THEN** the header's right micro-stat shows the latency; a completed call without a duration but with a derived count shows the count instead

### Requirement: Paused step pairing with its approval card

When a tool call parks the turn on a pending approval, its card's paused
glyph and the approval card rendered for that interruption SHALL read as one
region: the approval card SHALL indent beneath the paused step's position in
the transcript flow with a shared guide line binding them, so the paused
action and the card awaiting the user are visually bound. The pairing SHALL
key on the approval's existing interrupt identity — no new approval state is
introduced — and MUST hold across transcript reloads. When the approval
resolves, the card retires per its own rules and the step's glyph advances
with the resumed call.

#### Scenario: Paused step and card read as one

- **WHEN** a tool call parks the turn on an approval in the transcript
- **THEN** the card shows the paused glyph and the approval card renders indented beneath it on a shared guide line

#### Scenario: Pairing survives reload

- **WHEN** the user reloads the transcript while the approval is still pending
- **THEN** the paused step and its approval card re-render as the same bound region

#### Scenario: Resolution unbinds the region

- **WHEN** the user resolves the approval
- **THEN** the approval card retires and the step's glyph advances to the resumed state without leaving a stray bound region

