package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/groups"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/fake"
)

// Group-delivery thread routing (add-group-threads task 5.1): a group-target
// webhook delivery dispatched after a chapter start lands in the NEW live
// thread — the append choke point (appendToLive) resolves-or-mints at send
// time, so no dispatch logic change was needed; this pins the regression.

// TestGroupSender_Send_RoutesToLiveThreadAcrossChapterStart fires two
// group-targeted deliveries around a chapter start over the REAL groups
// service and asserts (a) the post-start delivery lands in the new live
// thread, (b) per-thread reads isolate the chapters both ways, and (c) the
// group-wide Seq order survives the boundary.
func TestGroupSender_Send_RoutesToLiveThreadAcrossChapterStart(t *testing.T) {
	sender, st, _ := newGroupSender(t)
	ctx := context.Background()

	g, err := sender.groups.CreateGroup(ctx, "Ops", "", "", nil)
	require.NoError(t, err)

	// Genesis chapter: an existing message seeds the live thread before any
	// delivery fires.
	require.NoError(t, sender.groups.Send(ctx, groups.SendRequest{GroupID: g.ID, Text: "genesis standup notes"}))
	genesis, err := st.Groups().LiveThreadByGroup(ctx, g.ID)
	require.NoError(t, err)

	// Delivery 1 — pre-start. It lands in the genesis (live) thread.
	id1, err := sender.Send(ctx, g.ID, "CI failed on main — @Lead please look")
	require.NoError(t, err)
	preStart := senderRow(t, st, g.ID, id1)
	require.Equal(t, genesis.ID, preStart.ThreadID, "a pre-start delivery lands in the genesis live thread")

	// Chapter start — the quiet path: no turn or task in flight, no guard
	// trips.
	minted, err := sender.groups.StartThread(ctx, g.ID)
	require.NoError(t, err)
	require.NotEqual(t, genesis.ID, minted.ID, "the chapter start mints a successor thread")

	live, err := st.Groups().LiveThreadByGroup(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, minted.ID, live.ID)

	// Delivery 2 — post-start. It must land in the NEW live thread.
	id2, err := sender.Send(ctx, g.ID, "deploy finished — @Lead please verify")
	require.NoError(t, err)
	postStart := senderRow(t, st, g.ID, id2)
	require.Equal(t, minted.ID, postStart.ThreadID,
		"a delivery dispatched after the chapter start lands in the new live thread")

	// (b) Per-thread reads isolate: each chapter's transcript holds only its
	// own rows.
	newRows, err := sender.groups.GroupThreadTranscript(ctx, minted.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, newRows, 1, "the new chapter holds only its own delivery")
	require.Equal(t, id2, newRows[0].MessageID)

	oldRows, err := sender.groups.GroupThreadTranscript(ctx, genesis.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, oldRows, 2, "the genesis chapter keeps its seed and its delivery")
	require.Equal(t, id1, oldRows[1].MessageID, "the pre-start delivery stays in the genesis thread")

	// (c) Seq continuity: the post-start delivery's Seq exceeds every
	// pre-start Seq in the group — the group-wide total order survives the
	// chapter boundary.
	require.Greater(t, postStart.Seq, preStart.Seq)
	require.Greater(t, postStart.Seq, oldRows[0].Seq, "the post-start Seq exceeds the genesis seed's Seq too")
}

// senderRow finds the transcript row a delivery's returned message id names.
func senderRow(t *testing.T, st *fake.Store, groupID, messageID string) store.AgentGroupMessage {
	t.Helper()
	rows, err := st.Groups().ListMessages(context.Background(), groupID, 0, 100)
	require.NoError(t, err)
	for _, row := range rows {
		if row.MessageID == messageID {
			return row
		}
	}
	t.Fatalf("delivery row %s not found in group %s transcript", messageID, groupID)
	return store.AgentGroupMessage{}
}
