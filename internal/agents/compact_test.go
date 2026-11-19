package agents

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/workspaces"
)

// TestManager_CompactionAtThreshold is 4.5's acceptance test: a session
// driven past the compaction threshold compacts on the next turn — the older
// history is summarized into a persisted checkpoint, a compaction marker is
// recorded, and the next turn runs with the compacted working context (the
// summary replaces the old messages; nothing older than the boundary is
// replayed to the model).
func TestManager_CompactionAtThreshold(t *testing.T) {
	const summaryText = "summary: the user greeted the agent and was answered"

	f := newFixture(t, func(input []*schema.Message) fakeReply {
		if isSummarizeCall(input) {
			return fakeReply{text: summaryText, promptTokens: 500, completionTokens: 30}
		}
		// Normal turns: turn 1 lands above the compaction threshold
		// (0.8 x 200000 = 160000), so the NEXT turn must compact first.
		return fakeReply{text: "turn answer", promptTokens: 170000, completionTokens: 1000}
	}, WithPromptDocs(&fakePromptDocs{identity: "You are terse."}))
	sess := f.newSession(t)

	// Turn 1: a normal turn that pushes usage past the threshold.
	turn1, err := f.mgr.Send(t.Context(), sess.ID, "hello")
	require.NoError(t, err)
	require.NoError(t, turn1.Wait())

	// Nothing compacted yet.
	events, err := f.sessions.Events(t.Context(), sess.ID)
	require.NoError(t, err)
	require.Empty(t, eventsOfKind(events, sessions.KindCompaction))

	// Turn 2: the gate trips; the summarizer runs and the turn proceeds.
	turn2, err := f.mgr.Send(t.Context(), sess.ID, "what happened so far?")
	require.NoError(t, err)
	require.NoError(t, turn2.Wait())

	// The compaction marker is persisted with its estimates and checkpoint
	// reference, in order before this turn's user message.
	events, err = f.sessions.Events(t.Context(), sess.ID)
	require.NoError(t, err)
	markers := eventsOfKind(events, sessions.KindCompaction)
	require.Len(t, markers, 1)
	marker := markers[0]
	require.NotNil(t, marker.Compaction)
	require.Equal(t, sessions.CheckpointID(sess.ID), marker.Compaction.CheckpointID)
	require.Equal(t, summaryText, marker.Compaction.Summary)
	require.Equal(t, 171000, marker.Compaction.TokensBefore, "the usage that tripped the gate")
	require.Positive(t, marker.Compaction.TokensAfter)

	// The checkpoint is persisted and bounded at the log position before
	// turn 2 (turn 1's three events: user, assistant, completed).
	cp, ok, err := f.sessions.Checkpoint(t.Context(), sess.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, summaryText, cp.Summary)
	require.Equal(t, int64(3), cp.UpToSeq)

	// Turn 2's model input is compacted: system prompt + summary, then the
	// new user message — the old turns are summarized, not replayed.
	// Recorded calls: turn 1's normal call, turn 2's summarizer, turn 2's
	// normal call.
	calls := f.model.calls()
	require.Len(t, calls, 3)

	normal := calls[2]
	require.False(t, isSummarizeCall(normal))
	require.Equal(t, schema.System, normal[0].Role)
	// The system message carries the composed persona (identity) plus the
	// compaction summary — the summarizer call is persona-free, the turn
	// call is not.
	require.Contains(t, normal[0].Content, "You are terse.", "the persona must ride the working context")
	require.Contains(t, normal[0].Content, summaryText, "the summary must ride the working context")
	require.Len(t, normal, 2, "no pre-compaction messages may be replayed")
	require.Equal(t, "what happened so far?", normal[1].Content)
	for _, msg := range normal {
		require.NotContains(t, msg.Content, "hello", "turn 1's user message must be out of the working context")
	}

	// The stored transcript is NEVER truncated by compaction (spec:
	// compaction affects the working context only).
	full, err := f.sessions.Events(t.Context(), sess.ID)
	require.NoError(t, err)
	turn1User := eventsOfKind(full, sessions.KindUserMessage)
	require.Len(t, turn1User, 2)
	require.Equal(t, "hello", turn1User[0].Text, "turn 1's transcript must survive compaction")
	require.Len(t, full, len(events), "compaction only appends; the log is intact")
}

// TestManager_CompactionUsageFoldsIntoTurn pins the accounting: the
// summarizer call's real tokens fold into the compacting turn's usage, and
// the turn completes with the compacted context's final input size.
func TestManager_CompactionUsageFoldsIntoTurn(t *testing.T) {
	// Turn 1 reports above-threshold usage; the post-compaction turns run on
	// a small (compacted) context and report little.
	normalCalls := 0
	f := newFixture(t, func(input []*schema.Message) fakeReply {
		if isSummarizeCall(input) {
			return fakeReply{text: "summary", promptTokens: 500, completionTokens: 30}
		}
		normalCalls++
		if normalCalls == 1 {
			return fakeReply{text: "answer", promptTokens: 170000, completionTokens: 1000}
		}
		return fakeReply{text: "answer", promptTokens: 900, completionTokens: 100}
	})
	sess := f.newSession(t)

	turn1, err := f.mgr.Send(t.Context(), sess.ID, "push the context up")
	require.NoError(t, err)
	require.NoError(t, turn1.Wait())

	turn2, err := f.mgr.Send(t.Context(), sess.ID, "again")
	require.NoError(t, err)
	require.NoError(t, turn2.Wait())

	events, err := f.sessions.Events(t.Context(), sess.ID)
	require.NoError(t, err)
	completed := eventsOfKind(events, sessions.KindTurnCompleted)
	require.Len(t, completed, 2)
	require.NotNil(t, completed[1].Usage)
	require.Equal(t, 500+900, completed[1].Usage.InputTokens, "summarizer + turn calls sum")
	require.Equal(t, 30+100, completed[1].Usage.OutputTokens)
	require.Equal(t, 900, completed[1].Usage.FinalInputTokens, "the last call's input wins")

	// After compaction the used tokens drop back under the limit.
	usage, err := f.mgr.ContextUsage(t.Context(), sess.ID)
	require.NoError(t, err)
	require.Less(t, usage.Used, 160000, "the session continues within the limit")
}

// TestManager_CompactionMarkerRidesLiveStream covers the live view of a
// compaction: subscribers see the marker between the user message and the
// turn's output.
func TestManager_CompactionMarkerRidesLiveStream(t *testing.T) {
	f := newFixture(t, func(input []*schema.Message) fakeReply {
		if isSummarizeCall(input) {
			return fakeReply{text: "summary", promptTokens: 500, completionTokens: 30}
		}
		return fakeReply{text: "answer", promptTokens: 170000, completionTokens: 1000}
	})
	sess := f.newSession(t)

	turn1, err := f.mgr.Send(t.Context(), sess.ID, "fill up")
	require.NoError(t, err)
	require.NoError(t, turn1.Wait())

	collector := collect(t, f.mgr, sess.ID)
	turn2, err := f.mgr.Send(t.Context(), sess.ID, "continue")
	require.NoError(t, err)
	require.NoError(t, turn2.Wait())

	live := collector.Wait()
	kinds := kindsOf(live)
	markerIdx := -1
	for i, kind := range kinds {
		if kind == string(sessions.KindCompaction) {
			markerIdx = i
		}
	}
	require.NotEqual(t, -1, markerIdx, "the marker must ride the live stream")
	require.Equal(t, string(sessions.KindUserMessage), kinds[markerIdx-1],
		"the marker lands after this turn's user message and before its deltas and outputs")

	// The turn's outputs still follow on the same live stream.
	after := kinds[markerIdx+1:]
	require.Contains(t, after, string(sessions.KindAssistantMessage))
	require.Contains(t, after, string(sessions.KindTurnCompleted))
}

// TestManager_CompactionDualLayering covers the dual-layering invariant between
// cross-turn checkpoint compaction (0.8 threshold) and the in-run summarization
// safety net (~0.9 threshold):
//  1. Pre-turn checkpoint compaction triggers independently when prior turn's usage >= 0.8 limit,
//     persisting a checkpoint to SQLite, advancing the UpToSeq boundary, and emitting a KindCompaction marker.
//  2. Mid-run summarization triggers when in-run working state crosses ~0.9 limit, collapsing working
//     context in-run without writing a DB checkpoint, without emitting a KindCompaction marker,
//     and without truncating the stored session transcript.
//  3. Checkpoint boundary arithmetic and session continuation remain intact across subsequent turns.
func TestManager_CompactionDualLayering(t *testing.T) {
	ctx := t.Context()
	wsRoot := t.TempDir()
	wsMgr := workspaces.NewManager(wsRoot)
	_, err := wsMgr.Create("tester")
	require.NoError(t, err)

	wsDir, err := wsMgr.Dir("tester")
	require.NoError(t, err)

	// An 8000-character payload in the workspace.
	// For limit 2000:
	// - Compaction threshold (0.8) = 1600 tokens
	// - In-run summarization threshold (0.9) = 1800 tokens
	// 8000 chars / 4 = 2000 tokens (> 1800), which trips in-run summarizer.
	payload := strings.Repeat("Important diagnostic report entry section.\n", 200)
	require.NoError(t, os.WriteFile(filepath.Join(wsDir, "report.txt"), []byte(payload), 0644))

	const preTurnSummary = "pre-turn summary: previous turn completed successfully"
	const inRunSummary = "in-run summary: report.txt was examined"

	var (
		turnCalls           int
		inRunSummarizerRan  bool
		preTurnSummarizeRan bool
	)

	f := newFixture(t, func(input []*schema.Message) fakeReply {
		// 1. Pre-turn compaction summarizer call
		if isSummarizeCall(input) {
			preTurnSummarizeRan = true
			return fakeReply{text: preTurnSummary, promptTokens: 300, completionTokens: 40}
		}

		// 2. In-run summarizer call (from eino summarization middleware)
		for _, msg := range input {
			if strings.Contains(msg.Content, "tasked with summarizing conversations") ||
				strings.Contains(msg.Content, "create a detailed summary") {
				inRunSummarizerRan = true
				return fakeReply{text: inRunSummary, promptTokens: 400, completionTokens: 50}
			}
		}

		// 3. Normal turn execution
		turnCalls++
		switch turnCalls {
		case 1:
			// Turn 1 normal response: returns usage that trips pre-turn compaction for Turn 2
			// (1650 + 50 = 1700 >= 1600 tokens = 0.8 * 2000)
			return fakeReply{text: "turn 1 done", promptTokens: 1650, completionTokens: 50}
		case 2:
			// Turn 2 call 1: proposes reading report.txt
			return toolCallsReply("call-1", ToolReadFile, `{"file_path":"/workspace/report.txt"}`)
		case 3:
			// Turn 2 call 2: after reading report.txt and in-run summarization, finishes turn
			return fakeReply{text: "turn 2 done after in-run summary", promptTokens: 500, completionTokens: 50}
		default:
			// Subsequent turns
			return fakeReply{text: "subsequent turn done", promptTokens: 200, completionTokens: 30}
		}
	}, WithWorkspaces(wsMgr))

	// Configure agent with slug "tester" and ContextWindow = 2000
	agent := f.agent
	agent.Slug = "tester"
	agent.ContextWindow = 2000
	require.NoError(t, f.store.Agents().Update(ctx, &agent))
	f.agent = agent

	sess := f.newSession(t)

	// --- Turn 1 ---
	turn1, err := f.mgr.Send(ctx, sess.ID, "start task")
	require.NoError(t, err)
	require.NoError(t, turn1.Wait())

	// Verify after Turn 1: no pre-turn compaction yet, no checkpoint
	events, err := f.sessions.Events(ctx, sess.ID)
	require.NoError(t, err)
	require.Empty(t, eventsOfKind(events, sessions.KindCompaction))
	_, cpExists, err := f.sessions.Checkpoint(ctx, sess.ID)
	require.NoError(t, err)
	require.False(t, cpExists, "no checkpoint before compaction threshold trips")

	// --- Turn 2 ---
	// Turn 1 usage was 1700 >= 1600 (0.8 * 2000). Pre-turn compaction must trigger before Turn 2.
	// Mid-turn, reading report.txt trips the 0.9 in-run summarizer.
	turn2, err := f.mgr.Send(ctx, sess.ID, "read the diagnostic report")
	require.NoError(t, err)
	require.NoError(t, turn2.Wait())

	// Verifications after Turn 2:
	// Both summarizers ran:
	require.True(t, preTurnSummarizeRan, "pre-turn compaction must have run at 0.8 threshold")
	require.True(t, inRunSummarizerRan, "in-run summarization must have run at 0.9 threshold")

	events, err = f.sessions.Events(ctx, sess.ID)
	require.NoError(t, err)

	// 1. Compaction marker check: exactly ONE KindCompaction marker exists (the pre-turn one).
	// In-run summarizer MUST NOT emit a compaction marker event.
	markers := eventsOfKind(events, sessions.KindCompaction)
	require.Len(t, markers, 1, "only pre-turn compaction emits a KindCompaction marker")
	require.Equal(t, preTurnSummary, markers[0].Compaction.Summary)

	// 2. Checkpoint check: checkpoint was persisted by pre-turn compaction, and was NOT overwritten by in-run summarizer.
	cp, cpExists, err := f.sessions.Checkpoint(ctx, sess.ID)
	require.NoError(t, err)
	require.True(t, cpExists)
	require.Equal(t, preTurnSummary, cp.Summary, "checkpoint summary must be from pre-turn compaction")
	require.Equal(t, int64(3), cp.UpToSeq, "checkpoint boundary covers Turn 1 (events 1-3)")

	// 3. Stored transcript check: transcript is NOT truncated.
	// All events (Turn 1 messages, compaction marker, Turn 2 user, tool call, tool result, assistant message, completed) exist.
	userEvents := eventsOfKind(events, sessions.KindUserMessage)
	require.Len(t, userEvents, 2)
	require.Equal(t, "start task", userEvents[0].Text)
	require.Equal(t, "read the diagnostic report", userEvents[1].Text)

	// 4. Boundary check on next turn (Turn 3)
	turn3, err := f.mgr.Send(ctx, sess.ID, "final check")
	require.NoError(t, err)
	require.NoError(t, turn3.Wait())

	// Checkpoint boundary was untouched
	cpAfter, _, err := f.sessions.Checkpoint(ctx, sess.ID)
	require.NoError(t, err)
	require.Equal(t, int64(3), cpAfter.UpToSeq, "checkpoint boundary remains at Turn 1 until next compaction")
}

// TestManager_CompactSession_CompactsOnDemand covers the manual compaction
// happy path (add-manual-compaction task 1.1): the user invokes compaction
// far below the automatic threshold — the log carries no usage at all, so
// the gate could never fire — and the checkpoint, the summarizer's memory
// flush, and the transcript marker land exactly as for an automatic
// compaction.
func TestManager_CompactSession_CompactsOnDemand(t *testing.T) {
	const summaryText = "summary: the user greeted the agent and was answered"
	f := newFixture(t, func(input []*schema.Message) fakeReply {
		if isSummarizeCall(input) {
			return fakeReply{text: summaryText, promptTokens: 50, completionTokens: 10}
		}
		return fakeReply{err: errors.New("no turn is expected on this path")}
	})
	sess := f.newSession(t)
	// A compactable view: one exchanged message pair on the transcript.
	require.NoError(t, f.sessions.Append(t.Context(), sess.ID, []sessions.Event{
		{Kind: sessions.KindUserMessage, Text: "hello"},
		{Kind: sessions.KindAssistantMessage, Text: "hello there"},
	}))
	// The session's overrides resolve per field (design D1/D2).
	require.NoError(t, f.sessions.SetOverrides(t.Context(), sess.ID, "claude-sonnet-4-5", "high"))
	collector := collect(t, f.mgr, sess.ID)

	res, err := f.mgr.CompactSession(t.Context(), sess.ID)
	require.NoError(t, err)
	require.True(t, res.Compacted)
	require.NotEmpty(t, res.Note)

	// The checkpoint landed whole, bounded at the log's last turn edge.
	cp, ok, err := f.sessions.Checkpoint(t.Context(), sess.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, summaryText, cp.Summary)
	require.Equal(t, int64(2), cp.UpToSeq)

	// The marker entered the transcript: the stored log grew by exactly the
	// marker, and nothing was truncated.
	events := mustEvents(t, f, sess.ID)
	markers := eventsOfKind(events, sessions.KindCompaction)
	require.Len(t, markers, 1)
	require.NotNil(t, markers[0].Compaction)
	require.Equal(t, sessions.CheckpointID(sess.ID), markers[0].Compaction.CheckpointID)
	require.Equal(t, summaryText, markers[0].Compaction.Summary)
	require.Len(t, events, 3, "compaction only appends: the pair plus the marker")
	require.Equal(t, "hello", events[0].Text, "the transcript is never truncated")

	// The marker rode the live stream, like an automatic compaction's.
	live := collector.Wait()
	require.Contains(t, kindsOf(live), string(sessions.KindCompaction))

	// The summarizer call was exactly the compaction shape: the summarize
	// prompt leading, the transcript following.
	calls := f.model.calls()
	require.Len(t, calls, 1)
	require.True(t, isSummarizeCall(calls[0]))
	require.Contains(t, calls[0][1].Content, "hello")

	// The model resolved through the session's effective configuration.
	require.Equal(t, ModelOverride{Model: "claude-sonnet-4-5", Effort: "high"}, f.registry.overrideAt(0))
}

// TestManager_CompactSession_ResolvesEffectiveModel pins the resolution path
// (add-manual-compaction task 1.1): the session row's overrides win per
// field, and an empty session effort inherits the agent's — the same
// resolution the turn gate runs.
func TestManager_CompactSession_ResolvesEffectiveModel(t *testing.T) {
	const summaryText = "summary"
	tests := []struct {
		name        string
		sessionMod  string
		sessionEff  string
		agentEffort string
		want        ModelOverride
	}{
		{
			name:       "session overrides win per field",
			sessionMod: "claude-sonnet-4-5", sessionEff: "high",
			want: ModelOverride{Model: "claude-sonnet-4-5", Effort: "high"},
		},
		{
			name:        "empty session effort inherits the agent's",
			sessionMod:  "claude-sonnet-4-5",
			agentEffort: "low",
			want:        ModelOverride{Model: "claude-sonnet-4-5", Effort: "low"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, func(input []*schema.Message) fakeReply {
				if isSummarizeCall(input) {
					return fakeReply{text: summaryText, promptTokens: 10, completionTokens: 1}
				}
				return fakeReply{err: errors.New("no turn is expected on this path")}
			})
			agent := f.agent
			agent.Effort = tt.agentEffort
			require.NoError(t, f.store.Agents().Update(t.Context(), &agent))
			sess := f.newSession(t)
			require.NoError(t, f.sessions.SetOverrides(t.Context(), sess.ID, tt.sessionMod, tt.sessionEff))
			require.NoError(t, f.sessions.Append(t.Context(), sess.ID, []sessions.Event{
				{Kind: sessions.KindUserMessage, Text: "hello"},
				{Kind: sessions.KindAssistantMessage, Text: "hello there"},
			}))

			_, err := f.mgr.CompactSession(t.Context(), sess.ID)
			require.NoError(t, err)
			require.Equal(t, tt.want, f.registry.overrideAt(0))
		})
	}
}

// TestManager_CompactSession_RefusesWhileTurnBusy covers the running-turn
// guard (add-manual-compaction spec "Refused while a turn is in flight"): a
// manual compaction on a session with a turn in flight is refused with
// ErrCompactBusy and leaves the log and the checkpoint untouched; once the
// turn releases, the same invocation compacts.
func TestManager_CompactSession_RefusesWhileTurnBusy(t *testing.T) {
	const summaryText = "summary: the user greeted the agent and was answered"
	gate := make(chan struct{})
	f := newFixture(t, func(input []*schema.Message) fakeReply {
		if isSummarizeCall(input) {
			return fakeReply{text: summaryText, promptTokens: 10, completionTokens: 1}
		}
		return fakeReply{text: "one two three", promptTokens: 5, completionTokens: 1}
	})
	// The fake stream pauses after its first chunk: the turn stays in flight.
	f.model.midStream = func() { <-gate }
	sess := f.newSession(t)
	collector := collect(t, f.mgr, sess.ID)

	turn, err := f.mgr.Send(t.Context(), sess.ID, "hello")
	require.NoError(t, err)
	collector.waitDelta(t, 1)

	before := mustEvents(t, f, sess.ID)
	_, err = f.mgr.CompactSession(t.Context(), sess.ID)
	require.ErrorIs(t, err, ErrCompactBusy)
	require.Contains(t, err.Error(), "the session has a turn in flight")

	// Neither the log nor the checkpoint changed.
	events := mustEvents(t, f, sess.ID)
	require.Equal(t, before, events, "a refused compaction leaves the log untouched")
	require.Empty(t, eventsOfKind(events, sessions.KindCompaction))
	_, ok, err := f.sessions.Checkpoint(t.Context(), sess.ID)
	require.NoError(t, err)
	require.False(t, ok)

	// Release the turn; the same invocation compacts once the session is
	// idle.
	require.NoError(t, f.mgr.Cancel(t.Context(), sess.ID))
	require.ErrorIs(t, turn.Wait(), ErrTurnCancelled)
	close(gate) // nothing is listening anymore; release the fake stream
	require.Eventually(t, func() bool {
		return !f.mgr.Busy(t.Context(), sess.ID)
	}, 5*time.Second, 10*time.Millisecond)

	res, err := f.mgr.CompactSession(t.Context(), sess.ID)
	require.NoError(t, err)
	require.True(t, res.Compacted)
	cp, ok, err := f.sessions.Checkpoint(t.Context(), sess.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, summaryText, cp.Summary)
}

// TestManager_CompactSession_RefusesWhileApprovalParked covers the parked
// guard (add-manual-compaction spec "Refused while a turn is in flight"):
// the distinct "waiting on you" refusal names the pending approval's
// command; neither the log nor the checkpoint changes while parked.
func TestManager_CompactSession_RefusesWhileApprovalParked(t *testing.T) {
	const summaryText = "summary: the user asked to close Safari and it was closed"
	src := newComputerUseSource(map[string]string{"kill_app": `{"status":"killed"}`})
	calls := 0
	f := computerUseFixture(t, func(input []*schema.Message) fakeReply {
		if isSummarizeCall(input) {
			return fakeReply{text: summaryText, promptTokens: 10, completionTokens: 1}
		}
		calls++
		if calls == 1 {
			return toolCallsReply("call-1", "mcp__computer-use__kill_app", `{"app":"Safari"}`)
		}
		sawResult := false
		for _, msg := range input {
			if msg.Role == schema.Tool && msg.ToolCallID == "call-1" {
				sawResult = true
			}
		}
		if !sawResult {
			return fakeReply{err: errors.New("the tool result never reached the model")}
		}
		return fakeReply{text: "Safari is closed", promptTokens: 10, completionTokens: 2}
	}, src)
	sess := f.newSession(t)

	turn, err := f.mgr.Send(t.Context(), sess.ID, "close Safari")
	require.NoError(t, err)
	events := f.awaitEvent(t, sess.ID, sessions.KindApprovalRequired)
	pending := events[1]
	require.NotNil(t, pending.Approval)

	before := mustEvents(t, f, sess.ID)
	_, err = f.mgr.CompactSession(t.Context(), sess.ID)
	require.ErrorIs(t, err, ErrCompactApprovalPending)
	require.Contains(t, err.Error(), "the session is waiting on a pending approval")
	require.Contains(t, err.Error(), pending.Approval.Command,
		"the refusal must name the pending approval's command")

	// Nothing was compacted while parked.
	_, ok, err := f.sessions.Checkpoint(t.Context(), sess.ID)
	require.NoError(t, err)
	require.False(t, ok)
	require.Equal(t, before, mustEvents(t, f, sess.ID), "a refused compaction leaves the log untouched")

	// Resolve the park (deny); once the turn released, the same invocation
	// compacts.
	require.NoError(t, f.mgr.ResolveApproval(t.Context(), sess.ID, pending.Approval.InterruptID, false))
	require.NoError(t, turn.Wait())
	require.Eventually(t, func() bool {
		return !f.mgr.Busy(t.Context(), sess.ID)
	}, 5*time.Second, 10*time.Millisecond)
	res, err := f.mgr.CompactSession(t.Context(), sess.ID)
	require.NoError(t, err)
	require.True(t, res.Compacted)
}

// TestManager_CompactSession_NothingToCompactIsQuietNoOp covers the quiet
// no-op (add-manual-compaction spec "Nothing to compact"): a fresh thread —
// and a thread whose only event is the previous compaction's marker, nothing
// message-bearing beyond the last compaction — reports a no-op with a note,
// never an empty checkpoint, and never a summarizer call.
func TestManager_CompactSession_NothingToCompactIsQuietNoOp(t *testing.T) {
	f := newFixture(t, func(input []*schema.Message) fakeReply {
		if isSummarizeCall(input) {
			return fakeReply{err: errors.New("the summarizer must never run for a no-op")}
		}
		return fakeReply{err: errors.New("no turn is expected on this path")}
	})

	t.Run("fresh thread", func(t *testing.T) {
		sess := f.newSession(t)
		res, err := f.mgr.CompactSession(t.Context(), sess.ID)
		require.NoError(t, err)
		require.False(t, res.Compacted)
		require.Contains(t, res.Note, "nothing to compact")
		_, ok, err := f.sessions.Checkpoint(t.Context(), sess.ID)
		require.NoError(t, err)
		require.False(t, ok, "no empty checkpoint is written")
	})

	t.Run("nothing beyond the last compaction", func(t *testing.T) {
		sess := f.newSession(t)
		require.NoError(t, f.sessions.Append(t.Context(), sess.ID, []sessions.Event{
			{Kind: sessions.KindCompaction, Compaction: &sessions.Compaction{
				CheckpointID: sessions.CheckpointID(sess.ID),
				Summary:      "earlier summary",
			}},
		}))
		before := mustEvents(t, f, sess.ID)

		res, err := f.mgr.CompactSession(t.Context(), sess.ID)
		require.NoError(t, err)
		require.False(t, res.Compacted)
		require.Contains(t, res.Note, "nothing to compact")
		_, ok, err := f.sessions.Checkpoint(t.Context(), sess.ID)
		require.NoError(t, err)
		require.False(t, ok, "no empty checkpoint is written")
		require.Len(t, mustEvents(t, f, sess.ID), len(before), "the log is untouched")
	})
}

// TestManager_CompactSession_SummarizerFailureLeavesNoTrace pins the
// whole-or-nothing rule through the manual entry (add-manual-compaction
// spec "Summarizer failure leaves no trace"): a failing summarizer call
// surfaces as the wrapped error and mutates nothing — no new checkpoint,
// the existing checkpoint untouched, the log byte-identical.
func TestManager_CompactSession_SummarizerFailureLeavesNoTrace(t *testing.T) {
	f := newFixture(t, func(input []*schema.Message) fakeReply {
		if isSummarizeCall(input) {
			return fakeReply{err: errors.New("provider unreachable")}
		}
		return fakeReply{err: errors.New("no turn is expected on this path")}
	})
	sess := f.newSession(t)
	require.NoError(t, f.sessions.Append(t.Context(), sess.ID, []sessions.Event{
		{Kind: sessions.KindUserMessage, Text: "hello"},
		{Kind: sessions.KindAssistantMessage, Text: "hello there"},
	}))
	// An existing checkpoint stands; the failure must not disturb it.
	require.NoError(t, f.sessions.SaveCheckpoint(t.Context(), sess.ID, sessions.Checkpoint{
		Version: sessions.CheckpointVersionAgenticV1,
		Summary: "earlier summary",
	}))
	before := mustEvents(t, f, sess.ID)

	_, err := f.mgr.CompactSession(t.Context(), sess.ID)
	require.Error(t, err)
	require.ErrorContains(t, err, "provider unreachable")
	require.ErrorContains(t, err, "compact session")

	cp, ok, err := f.sessions.Checkpoint(t.Context(), sess.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "earlier summary", cp.Summary, "the existing checkpoint is unchanged")
	require.Equal(t, before, mustEvents(t, f, sess.ID), "the log is untouched")
	require.Empty(t, eventsOfKind(mustEvents(t, f, sess.ID), sessions.KindCompaction))
}

// TestManager_CompactSession_UnknownSession pins the absent-target refusal:
// an unknown session fails with store.ErrNotFound.
func TestManager_CompactSession_UnknownSession(t *testing.T) {
	f := newFixture(t, func(_ []*schema.Message) fakeReply { return fakeReply{} })

	_, err := f.mgr.CompactSession(t.Context(), "nope")
	require.ErrorIs(t, err, store.ErrNotFound)
}
