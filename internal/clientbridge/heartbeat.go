package clientbridge

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"
)

// heartbeatInterval is the presence heartbeat's cadence: the gateway keeps
// an announced client alive for 90s, so a beat every 60s holds presence with
// slack (spec: re-announce every 60s).
const heartbeatInterval = 60 * time.Second

// withdrawTimeout bounds one best-effort presence withdrawal POST, run off
// the caller's goroutine so the navigator never waits on the network.
const withdrawTimeout = 5 * time.Second

// ensureHeartbeat starts the presence heartbeat for one gateway unless the
// bridge already beats for it. The beat needs the Bearer credential the
// page presented — a workspace whose page has not spoken yet has no
// heartbeat until rememberToken sees its first message (presence then
// converges within one interval; the announce event, not the heartbeat, is
// the immediate signal).
func (b *Bridge) ensureHeartbeat(entryID, origin, token string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureHeartbeatLocked(entryID, origin, token)
}

// ensureHeartbeatLocked is ensureHeartbeat with the bridge mutex held.
// Caller holds b.mu.
func (b *Bridge) ensureHeartbeatLocked(entryID, origin, token string) {
	if b.hbCancel != nil && b.hbEntryID == entryID {
		return // already beating for this gateway
	}
	if !b.registry.ClientActionsEnabled(entryID) {
		return // switch off: no presence, nothing to offer
	}
	if b.hbCancel != nil {
		// Switching gateways: the previous beat dies without ceremony here —
		// SetActiveOrigin already withdrew it before retargeting.
		b.hbCancel()
	}
	ctx, cancel := context.WithCancel(b.rootCtx)
	b.hbCancel = cancel
	b.hbEntryID = entryID
	b.hbOrigin = origin
	b.hbToken = token
	go b.beat(ctx, origin, token)
}

// StopHeartbeat withdraws presence for the gateway being beaten and stops
// the ticker. The withdrawal POST runs off the caller's goroutine (the
// navigator), best-effort: a failed withdrawal is answered by the gateway's
// own presence TTL.
func (b *Bridge) StopHeartbeat() {
	b.mu.Lock()
	cancel, origin, token, beating := b.stopBeatLocked()
	b.mu.Unlock()
	if !beating {
		return
	}
	cancel()
	go b.withdraw(origin, token)
}

// stopBeatLocked clears the heartbeat state, returning the beat's cancel and
// the last-beat coordinates for a withdrawal POST. beating is false when no
// beat is active. Caller holds b.mu.
func (b *Bridge) stopBeatLocked() (cancel context.CancelFunc, origin, token string, beating bool) {
	if b.hbCancel == nil {
		return nil, "", "", false
	}
	cancel, origin, token = b.hbCancel, b.hbOrigin, b.hbToken
	b.hbCancel = nil
	b.hbEntryID = ""
	b.hbOrigin = ""
	b.hbToken = ""
	return cancel, origin, token, true
}

// beat runs one gateway's presence ticker: an immediate beat so presence
// converges at once, then one beat per interval. Failures count at debug
// and never stop the ticker.
func (b *Bridge) beat(ctx context.Context, origin, token string) {
	b.postAnnounce(ctx, origin, token, true)
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			b.postAnnounce(ctx, origin, token, true)
		}
	}
}

// withdraw posts one presence withdrawal for a gateway the shell stopped
// beating for.
func (b *Bridge) withdraw(origin, token string) {
	ctx, cancel := context.WithTimeout(context.Background(), withdrawTimeout)
	defer cancel()
	b.postAnnounce(ctx, origin, token, false)
}

// postAnnounce posts one announce body to the gateway's announce route with
// the page-presented token. Only the status reaches a log, and only when it
// is not a clean 2xx.
func (b *Bridge) postAnnounce(ctx context.Context, origin, token string, available bool) {
	capabilities := []string{}
	if available {
		capabilities = []string{announceCapability}
	}
	body, err := json.Marshal(announceBody{Available: available, Capabilities: capabilities})
	if err != nil {
		slog.Debug("clientbridge: announce encode failed")
		return
	}
	status, err := b.deliverer.PostJSON(ctx, origin+announceRoute, token, body)
	if err != nil || status < 200 || status > 299 {
		slog.Debug("clientbridge: announce beat failed", "status", status, "transportError", err != nil)
	}
}
