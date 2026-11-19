package telegram

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/stretchr/testify/require"
)

// TestParseCommandTable pins the command grammar: known commands, the group
// @bot suffix, and pass-through for everything else.
func TestParseCommandTable(t *testing.T) {
	tests := []struct {
		text  string
		isCmd bool
		name  string
	}{
		{"/new", true, "new"},
		{"/new@buddies_bot", true, "new"},
		{"/STOP", true, "stop"},
		{"/stop@buddies_bot ", true, "stop"},
		{"/status", true, "status"},
		{"/new@other_bot", false, ""},
		{"hello", false, ""},
		{"/unknown", false, ""},
		{"run /new", false, ""},
		{"@buddies_bot hi", false, ""},
	}
	for _, tt := range tests {
		cmd, ok := parseCommand(tt.text, "buddies_bot")
		require.Equal(t, tt.isCmd, ok, tt.text)
		if tt.isCmd {
			require.Equal(t, tt.name, cmd.name, tt.text)
		}
	}
}

// TestStopCommandBypassesQueue pins /stop: it cancels the in-flight turn
// immediately, without queueing (design D5).
func TestStopCommandBypassesQueue(t *testing.T) {
	fx := newFixture(t)

	dispatchOne(t, fx, dmUpdate(1, 42, "long running"))
	eventually(t, "the turn", func() bool { return len(fx.rt.submittedReqs()) == 1 })
	sess := fx.rt.firstSession()

	fx.svc.handleMessage(context.Background(), dmUpdate(2, 42, "/stop").Message)

	eventually(t, "the cancel", func() bool { return len(fx.rt.cancels) == 1 })
	require.Equal(t, sess, fx.rt.cancels[0])
	// The cancelled turn's notice rides the pump.
	eventually(t, "the stop confirmation", func() bool {
		for _, c := range fx.bot.callsOf("sendMessage") {
			if strings.Contains(c.Text, "Stopped.") {
				return true
			}
		}
		return false
	})
}

// TestStopWithoutSession pins the no-op branch.
func TestStopWithoutSession(t *testing.T) {
	fx := newFixture(t)

	fx.svc.handleMessage(context.Background(), dmUpdate(1, 42, "/stop").Message)
	eventually(t, "the notice", func() bool { return len(fx.bot.callsOf("sendMessage")) == 1 })
	require.Empty(t, fx.rt.cancels)
	require.Contains(t, fx.bot.callsOf("sendMessage")[0].Text, "Nothing is running.")
}

// TestNewRefusesWhileTurnRunning pins the archive guard's busy refusal
// (adopt-single-thread-per-agent design D4): /new mid-turn reports the
// refusal with its reason, mutates nothing, and the running turn continues.
func TestNewRefusesWhileTurnRunning(t *testing.T) {
	fx := newFixture(t)

	dispatchOne(t, fx, dmUpdate(1, 42, "long running"))
	eventually(t, "the turn", func() bool { return len(fx.rt.submittedReqs()) == 1 })
	sess := fx.rt.firstSession()

	fx.svc.handleMessage(context.Background(), dmUpdate(2, 42, "/new").Message)

	eventually(t, "the refusal", func() bool {
		for _, c := range fx.bot.callsOf("sendMessage") {
			if strings.Contains(c.Text, "Could not start a new session") &&
				strings.Contains(c.Text, "turn in flight") {
				return true
			}
		}
		return false
	})
	require.Empty(t, fx.rt.archived, "a refusal archives nothing")
	chat, err := fx.st.Channels().GetChannelChat(context.Background(), 42)
	require.NoError(t, err)
	require.Equal(t, sess, chat.SessionID, "the binding stays intact")
	require.Len(t, fx.rt.submittedReqs(), 1, "the running turn is untouched")
}

// TestNewRefusesWhileApprovalPending pins the distinct "waiting on you"
// refusal (design D4): the message names the parked approval's command.
func TestNewRefusesWhileApprovalPending(t *testing.T) {
	fx := newFixture(t)
	fx.rt.archiveErr = fmt.Errorf("%w: awaiting approval of %q",
		agents.ErrArchiveApprovalPending, "rm -rf /tmp/scratch")

	fx.svc.handleMessage(context.Background(), dmUpdate(1, 42, "/new").Message)

	eventually(t, "the refusal naming the approval", func() bool {
		for _, c := range fx.bot.callsOf("sendMessage") {
			if strings.Contains(c.Text, "Could not start a new session") &&
				strings.Contains(c.Text, "rm -rf /tmp/scratch") {
				return true
			}
		}
		return false
	})
	require.Empty(t, fx.rt.archived, "a refusal archives nothing")
}

// TestStatusCommand pins /status: agent, pin, model, busy — no turn starts.
func TestStatusCommand(t *testing.T) {
	fx := newFixture(t)

	dispatchOne(t, fx, dmUpdate(1, 42, "hello"))
	eventually(t, "the turn", func() bool { return len(fx.rt.submittedReqs()) == 1 })
	// Wait for the session binding to persist before /status reads it.
	chat, err := fx.st.Channels().GetChannelChat(context.Background(), 42)
	require.NoError(t, err)
	require.NotEmpty(t, chat.SessionID)

	fx.svc.handleMessage(context.Background(), dmUpdate(2, 42, "/status").Message)
	eventually(t, "the status reply", func() bool {
		for _, c := range fx.bot.callsOf("sendMessage") {
			if strings.Contains(c.Text, "Agent:") {
				return true
			}
		}
		return false
	})
	var status string
	for _, c := range fx.bot.callsOf("sendMessage") {
		if strings.Contains(c.Text, "Agent:") {
			status = c.Text
		}
	}
	require.Contains(t, status, "Agent: agent-default")
	require.Contains(t, status, "Pinned: none")
	require.Contains(t, status, "Busy: yes")
	require.Len(t, fx.rt.submittedReqs(), 1, "a command never starts a turn")
}

// TestUnknownCommandPassesThrough pins the pass-through rule: an unknown
// command is ordinary text for the agent.
func TestUnknownCommandPassesThrough(t *testing.T) {
	fx := newFixture(t)

	fx.svc.handleMessage(context.Background(), dmUpdate(1, 42, "/whatever do a thing").Message)
	eventually(t, "the pass-through dispatch", func() bool { return len(fx.rt.submittedReqs()) == 1 })
	require.Equal(t, "/whatever do a thing", fx.rt.submittedReqs()[0].Message)
}
