package services

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/oniharnantyo/buddies/internal/capabilities"
)

// presenceTTL is how long an announcement stays live without a refresh: the
// shell heartbeats well inside it, so one missed beat or a vanished client
// expires the presence promptly (add-client-takeover spec: disconnect removes
// the path).
const presenceTTL = 90 * time.Second

// presenceSweepInterval is the expiry sweep's tick. Expiry is lazy — it only
// fires when someone asks — so the sweep asks on an interval and makes the
// expiry transition emit promptly for open takeover cards, not just at the
// next spawn boundary.
const presenceSweepInterval = 30 * time.Second

// ClientBridgeService tracks whether a capable connected client (the buddies
// desktop shell, add-client-takeover) is currently announced to this gateway.
// The shell heartbeats Announce while it holds the gateway's workspace on
// screen; transitions — and capability changes while available — emit
// EventClientPresence so workspaces gate the takeover cards' client path, and
// HasClientTakeover answers the Browser Use child's client-resolution spawn
// flag. Announcements expire presenceTTL after the last heartbeat; the
// service emits nothing until a transition actually happens.
type ClientBridgeService struct {
	emitter Emitter
	now     func() time.Time
	// sweepInterval is the sweep's tick; a field so tests can shorten it (the
	// production value is presenceSweepInterval).
	sweepInterval time.Duration

	mu           sync.Mutex
	available    bool
	capabilities []string
	expiresAt    time.Time
	stop         context.CancelFunc
}

// NewClientBridgeService returns the client presence service over the host's
// emitter. Construction emits nothing: presence exists only from the first
// announcement on.
func NewClientBridgeService(emitter Emitter) *ClientBridgeService {
	return &ClientBridgeService{emitter: emitter, now: time.Now, sweepInterval: presenceSweepInterval}
}

// Announce records the client's presence heartbeat (add-client-takeover task
// 4.1): available re-arms the presenceTTL window, unavailable withdraws
// immediately. Unknown capability names are dropped — the vocabulary is the
// gateway's — and an announcement without a known capability is not a capable
// client: it answers unavailable. Transitions, and capability changes while
// available, emit EventClientPresence; a repeated identical heartbeat (the
// shell's 60 s beat) refreshes the window silently.
func (s *ClientBridgeService) Announce(_ context.Context, available bool, caps []string) {
	known := make([]string, 0, len(caps))
	for _, c := range caps {
		if c == capabilities.ClientTakeover {
			known = append(known, c)
		}
	}
	if available && len(known) == 0 {
		available = false
	}

	s.mu.Lock()
	changed := available != s.available || (available && !slices.Equal(known, s.capabilities))
	s.available = available
	s.capabilities = nil
	if available {
		s.capabilities = known
	}
	s.expiresAt = s.now().Add(presenceTTL)
	ev := ClientPresenceEvent{Available: s.available, Capabilities: slices.Clone(s.capabilities)}
	s.mu.Unlock()
	if changed {
		s.emitter.Emit(EventClientPresence, ev)
	}
}

// Available reports the client presence: whether a capable client is
// announced and the capabilities it declared (nil when none). The window
// expires lazily — a read past the TTL flips the presence to unavailable and
// emits the transition, so every caller sees current state.
func (s *ClientBridgeService) Available() (bool, []string) {
	s.mu.Lock()
	if s.available && !s.now().Before(s.expiresAt) {
		s.available = false
		s.capabilities = nil
		s.mu.Unlock()
		s.emitter.Emit(EventClientPresence, ClientPresenceEvent{Available: false})
		return false, nil
	}
	available, caps := s.available, slices.Clone(s.capabilities)
	s.mu.Unlock()
	return available, caps
}

// HasClientTakeover reports whether an available client advertised the
// client-takeover capability (add-client-takeover): the Browser Use child's
// client-resolution flag rides it at the next spawn boundary.
func (s *ClientBridgeService) HasClientTakeover() bool {
	available, caps := s.Available()
	return available && slices.Contains(caps, capabilities.ClientTakeover)
}

// Start runs the expiry sweep until Stop or ctx cancellation. It is the
// server host's lifecycle hook: without the sweep, expiry transitions would
// wait for the next reader (the spawn boundary) instead of emitting promptly.
// Starting twice keeps the first sweep; construction emits nothing.
func (s *ClientBridgeService) Start(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.stop != nil {
		s.mu.Unlock()
		cancel()
		return
	}
	s.stop = cancel
	s.mu.Unlock()
	go func() {
		ticker := time.NewTicker(s.sweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.Available() // the lazy flip emits when the window has expired
			}
		}
	}()
}

// Stop ends the sweep goroutine. Safe without Start, and idempotent.
func (s *ClientBridgeService) Stop() {
	s.mu.Lock()
	cancel := s.stop
	s.stop = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
