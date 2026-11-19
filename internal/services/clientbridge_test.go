package services

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/capabilities"
)

// The client presence service (add-client-takeover task 4.1): heartbeats
// announce, transitions and capability changes emit exactly one
// EventClientPresence each, repeated identical beats refresh silently, and
// the TTL expiry flips + emits lazily (on the next read or the sweep tick).

// TestClientBridge_AnnounceTransitions walks the announcement matrix.
func TestClientBridge_AnnounceTransitions(t *testing.T) {
	em := &recordingEmitter{}
	svc := NewClientBridgeService(em)
	now := time.Now()
	svc.now = func() time.Time { return now }

	lastEvent := func() ClientPresenceEvent {
		events := em.recorded()
		require.NotEmpty(t, events)
		require.Equal(t, EventClientPresence, events[len(events)-1].Name)
		return events[len(events)-1].Data[0].(ClientPresenceEvent)
	}

	t.Run("construction emits nothing", func(t *testing.T) {
		require.Empty(t, em.recorded())
		available, caps := svc.Available()
		require.False(t, available)
		require.Nil(t, caps)
	})

	t.Run("the first capable announce emits available", func(t *testing.T) {
		svc.Announce(context.Background(), true, []string{capabilities.ClientTakeover})
		ev := lastEvent()
		require.True(t, ev.Available)
		require.Equal(t, []string{capabilities.ClientTakeover}, ev.Capabilities)

		available, caps := svc.Available()
		require.True(t, available)
		require.Equal(t, []string{capabilities.ClientTakeover}, caps)
	})

	t.Run("a repeated identical heartbeat refreshes silently", func(t *testing.T) {
		before := len(em.recorded())
		now = now.Add(time.Minute) // a fresh window from a later beat
		svc.Announce(context.Background(), true, []string{capabilities.ClientTakeover})
		require.Len(t, em.recorded(), before, "the heartbeat must not re-emit")
		require.True(t, svc.HasClientTakeover())
	})

	t.Run("announcing without a known capability is a withdrawal", func(t *testing.T) {
		svc.Announce(context.Background(), true, nil)
		ev := lastEvent()
		require.False(t, ev.Available, "no known capability means not capable")
	})

	t.Run("withdrawal emits once and stays silent on repeats", func(t *testing.T) {
		svc.Announce(context.Background(), true, []string{capabilities.ClientTakeover})
		count := len(em.recorded())
		svc.Announce(context.Background(), false, nil)
		require.Len(t, em.recorded(), count+1)
		ev := em.recorded()[count].Data[0].(ClientPresenceEvent)
		require.False(t, ev.Available)
		require.Nil(t, ev.Capabilities)

		count = len(em.recorded())
		svc.Announce(context.Background(), false, nil)
		require.Len(t, em.recorded(), count, "repeated withdrawal is silent")
	})

	t.Run("unknown capabilities are dropped", func(t *testing.T) {
		svc.Announce(context.Background(), true, []string{"teleport", capabilities.ClientTakeover, "files-v1"})
		ev := lastEvent()
		require.True(t, ev.Available)
		require.Equal(t, []string{capabilities.ClientTakeover}, ev.Capabilities,
			"only the known vocabulary survives the clamp")
	})
}

// TestClientBridge_TTLExpiry pins the lazy window: a read past the TTL flips
// the presence to unavailable, emits the transition, and HasClientTakeover
// answers false from then on.
func TestClientBridge_TTLExpiry(t *testing.T) {
	em := &recordingEmitter{}
	svc := NewClientBridgeService(em)
	now := time.Now()
	svc.now = func() time.Time { return now }

	svc.Announce(context.Background(), true, []string{capabilities.ClientTakeover})
	require.Len(t, em.recorded(), 1)

	// Inside the window: still available.
	now = now.Add(presenceTTL - time.Second)
	available, caps := svc.Available()
	require.True(t, available)
	require.Equal(t, []string{capabilities.ClientTakeover}, caps)
	require.Len(t, em.recorded(), 1)

	// Past the window: the read flips and emits.
	now = now.Add(2 * time.Second)
	require.False(t, svc.HasClientTakeover())
	events := em.recorded()
	require.Len(t, events, 2, "the lazy expiry emits the transition")
	ev := events[1].Data[0].(ClientPresenceEvent)
	require.False(t, ev.Available)
	require.Nil(t, ev.Capabilities)

	// Staying quiet: no further reads re-emit the expired state.
	require.False(t, svc.HasClientTakeover())
	require.Len(t, em.recorded(), 2)
}

// TestClientBridge_StartSweep pins the sweep's role: a started service flips
// and emits an expired window on its own tick, without anyone asking.
func TestClientBridge_StartSweep(t *testing.T) {
	em := &recordingEmitter{}
	svc := NewClientBridgeService(em)
	now := time.Now()
	svc.now = func() time.Time { return now }

	svc.Announce(context.Background(), true, []string{capabilities.ClientTakeover})
	require.Len(t, em.recorded(), 1)

	svc.sweepInterval = 10 * time.Millisecond // the test-grade tick
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)
	defer svc.Stop()

	// Expire the window while only the sweep is watching.
	now = now.Add(presenceTTL + time.Minute)
	require.Eventually(t, func() bool {
		return len(em.recorded()) == 2
	}, 2*time.Second, 10*time.Millisecond, "the sweep tick flips the expired window")
	ev := em.recorded()[1].Data[0].(ClientPresenceEvent)
	require.False(t, ev.Available)

	svc.Stop()
	// Stop is idempotent and safe without Start.
	svc.Stop()
}
