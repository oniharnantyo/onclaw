package clientbridge

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/oniharnantyo/buddies/internal/browseruse"
	"github.com/oniharnantyo/buddies/internal/services"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// harvestTimeout bounds one cookie-jar export round-trip against the live
// browser: a wedged Chromium must not hold the bridge's single slot forever.
const harvestTimeout = 30 * time.Second

// Bridge is the shell's client action bridge. It owns the wire protocol
// (raw postMessage in, Wails events out), the per-gateway switch checks,
// consent, the single in-flight takeover slot, the presence heartbeat, and
// the delivery of harvested jars to the registry-resolved gateway URL.
//
// Concurrency: HandleRawMessage runs on Wails' message-pump goroutine and
// must not block, so every message's synchronous part is bookkeeping only;
// consent, launches, harvests, and deliveries run on their own goroutines.
// One mutex guards the slot, the active-workspace record, the remembered
// tokens, and the heartbeat state. It is always taken before any registry
// lock and never the reverse, and never held across consent, launches,
// harvests, or HTTP. Tokens are memory-only: never logged, never persisted,
// dropped at Shutdown.
type Bridge struct {
	registry  GatewayRegistry
	consenter Consenter
	launcher  Launcher
	deliverer Deliverer
	emitter   services.Emitter

	// rootCtx is the bridge's own lifetime: Shutdown cancels it, failing any
	// launch in flight and stopping the heartbeat ticker.
	rootCtx  context.Context
	rootStop context.CancelFunc

	mu       sync.Mutex
	inflight *inflightTakeover
	// activeOrigin is the workspace on screen: a gateway origin, or "" for
	// the Local workspace. activeEntryID is its registry id ("" when none).
	activeOrigin  string
	activeEntryID string
	// tokens remembers, per origin, the last device-session token a bridge
	// message from that origin presented — the heartbeat's Bearer credential
	// (the shell holds no token of its own; the page does).
	tokens map[string]string
	// heartbeat state: at most one beat, for the active workspace's entry.
	hbCancel  context.CancelFunc
	hbEntryID string
	hbOrigin  string
	hbToken   string
}

// NewBridge constructs the bridge over its seams. Every dependency is
// required; a nil dependency is a wiring bug, not a runtime condition.
func NewBridge(registry GatewayRegistry, consenter Consenter, launcher Launcher, deliverer Deliverer, emitter services.Emitter) *Bridge {
	ctx, stop := context.WithCancel(context.Background())
	return &Bridge{
		registry:  registry,
		consenter: consenter,
		launcher:  launcher,
		deliverer: deliverer,
		emitter:   emitter,
		rootCtx:   ctx,
		rootStop:  stop,
		tokens:    make(map[string]string),
	}
}

// HandleRawMessage is the application.Options.RawMessageHandler entry (the
// Wails raw postMessage channel). Envelopes that are not the bridge's are
// dropped silently — the channel is shared — and anything else is answered
// by request id through the result event, with the caller resolved from the
// origin alone.
func (b *Bridge) HandleRawMessage(_ application.Window, message string, originInfo *application.OriginInfo) {
	msg, ok := parseWireMessage(message)
	if !ok {
		return // not our envelope (or malformed): dropped, no behavior
	}
	if originInfo == nil {
		slog.Debug("clientbridge: message without origin info dropped", "requestId", msg.RequestID)
		return
	}
	b.dispatch(msg, originInfo.Origin)
}

// dispatch resolves the caller from the message origin only — a message
// field claiming another origin is ignored, because OriginInfo carries what
// the webview reported and nothing else is trustworthy — then routes the
// validated envelope to its handler.
func (b *Bridge) dispatch(msg wireMessage, rawOrigin string) {
	origin, err := services.NormalizeGatewayOrigin(rawOrigin)
	if err != nil {
		// The Local workspace's asset origin (and any non-http(s) caller)
		// normalizes to an error: the Local gateway is not a bridge caller
		// in v1 (takeover there uses the host path).
		slog.Debug("clientbridge: unpaired origin refused", "origin", rawOrigin, "requestId", msg.RequestID)
		b.emitResult(msg.RequestID, false, reasonUnpairedOrigin)
		return
	}
	id, name, entryURL, ok := b.registry.EntryByOrigin(origin)
	if !ok || id == services.LocalID {
		slog.Debug("clientbridge: unpaired origin refused", "origin", origin, "requestId", msg.RequestID)
		b.emitResult(msg.RequestID, false, reasonUnpairedOrigin)
		return
	}
	gw := pairedGateway{id: id, name: name, url: entryURL}
	// The paired page's token is remembered for the presence heartbeat only.
	b.rememberToken(origin, msg.SessionToken)

	switch msg.Type {
	case typeTakeoverLaunch:
		b.launch(msg, gw)
	case typeTakeoverDone:
		b.done(msg, gw)
	case typeTakeoverCancel:
		b.cancelAction(msg, gw)
	}
}

// rememberToken records the paired page's device-session token for the
// heartbeat, and starts presence the first time the active workspace's page
// speaks (no token exists before that moment — the shell never holds one).
func (b *Bridge) rememberToken(origin, token string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tokens[origin] = token
	if origin == b.activeOrigin && b.activeEntryID != "" {
		b.ensureHeartbeatLocked(b.activeEntryID, origin, token)
	}
}

// launch handles takeover-launch: the per-gateway switch and the target are
// checked, the single in-flight slot is claimed (a second concurrent launch
// is refused busy, and a pending consent is a live offer), and the consented
// half runs off the message pump.
func (b *Bridge) launch(msg wireMessage, gw pairedGateway) {
	// The switch is the first transition's refusal point: off refuses before
	// consent is ever shown.
	if !b.registry.ClientActionsEnabled(gw.id) {
		slog.Debug("clientbridge: launch refused, client actions disabled", "requestId", msg.RequestID, "origin", gw.url)
		b.emitResult(msg.RequestID, false, reasonClientActionsDisabled)
		return
	}
	if !validLaunchTarget(msg.URL) {
		slog.Debug("clientbridge: invalid launch target", "requestId", msg.RequestID, "origin", gw.url)
		b.emitResult(msg.RequestID, false, reasonLaunchFailed)
		return
	}
	b.mu.Lock()
	if b.inflight != nil {
		b.mu.Unlock()
		slog.Debug("clientbridge: launch refused, takeover in flight", "requestId", msg.RequestID, "origin", gw.url)
		b.emitResult(msg.RequestID, false, reasonBusy)
		return
	}
	ctx, cancel := context.WithCancel(b.rootCtx)
	sess := &inflightTakeover{
		requestID:   msg.RequestID,
		entryID:     gw.id,
		gatewayName: gw.name,
		origin:      gw.url,
		ctx:         ctx,
		cancel:      cancel,
	}
	b.inflight = sess
	b.mu.Unlock()

	go b.runLaunch(sess, msg.URL, msg.SessionToken)
}

// validLaunchTarget reports whether url may name the takeover window's
// landing page: an http/https URL with a host, nothing else.
func validLaunchTarget(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// runLaunch performs the blocking half of takeover-launch: the native
// consent dialog, the browser launch, and the launch result. Switch-off is
// re-checked immediately after consent (a pending consent is a live offer —
// design D2), so a flip during the dialog refuses even an accepted one.
func (b *Bridge) runLaunch(sess *inflightTakeover, target, token string) {
	if !b.consenter.RequestConsent(sess.gatewayName, string(ActionTakeoverClient)) {
		if b.clearInflight(sess) {
			slog.Debug("clientbridge: consent declined", "requestId", sess.requestID, "origin", sess.origin)
			b.emitResult(sess.requestID, false, reasonConsentDeclined)
		}
		return
	}
	if !b.registry.ClientActionsEnabled(sess.entryID) {
		if b.clearInflight(sess) {
			slog.Debug("clientbridge: launch refused, client actions disabled", "requestId", sess.requestID, "origin", sess.origin)
			b.emitResult(sess.requestID, false, reasonClientActionsDisabled)
		}
		return
	}
	session, err := b.launcher.Launch(sess.ctx, target, func(jar Jar, err error) {
		b.handleSessionEnd(sess, jar, err)
	})
	if err != nil {
		if b.clearInflight(sess) {
			slog.Debug("clientbridge: launch failed", "requestId", sess.requestID, "origin", sess.origin)
			b.emitResult(sess.requestID, false, reasonLaunchFailed)
		}
		return
	}
	b.mu.Lock()
	sess.session = session
	active := b.activeOrigin == sess.origin
	b.mu.Unlock()
	slog.Debug("clientbridge: takeover launched", "requestId", sess.requestID, "origin", sess.origin)
	b.emitResult(sess.requestID, true, "")
	// Presence beats only for the workspace on screen (the first beat may
	// already run through rememberToken; ensureHeartbeat deduplicates).
	if active {
		b.ensureHeartbeat(sess.entryID, sess.origin, token)
	}
}

// clearInflight releases the in-flight slot iff it still belongs to sess,
// reporting whether the caller owns the terminal outcome; the loser of the
// race (switch-off, shutdown, or a concurrent terminal) stays silent.
func (b *Bridge) clearInflight(sess *inflightTakeover) bool {
	b.mu.Lock()
	owned := b.inflight == sess
	if owned {
		b.inflight = nil
	}
	b.mu.Unlock()
	if owned {
		sess.cancel()
	}
	return owned
}

// done handles takeover-done: the request must be the in-flight one, the
// switch must still be on at the delivery transition, and the jar is
// harvested in memory and delivered to the registry-resolved URL only.
func (b *Bridge) done(msg wireMessage, gw pairedGateway) {
	b.mu.Lock()
	sess := b.inflight
	if sess == nil || sess.requestID != msg.RequestID {
		b.mu.Unlock()
		b.emitResult(msg.RequestID, false, reasonUnknownRequest)
		return
	}
	// The switch re-check is the delivery transition's refusal point:
	// switch-off refuses even a finished harvest.
	if !b.registry.ClientActionsEnabled(sess.entryID) {
		b.mu.Unlock()
		slog.Debug("clientbridge: done refused, client actions disabled", "requestId", msg.RequestID, "origin", gw.url)
		b.emitResult(msg.RequestID, false, reasonClientActionsDisabled)
		return
	}
	if sess.session == nil {
		// The launch has not landed yet; there is nothing harvested to
		// deliver, so the request is not actionable yet.
		b.mu.Unlock()
		b.emitResult(msg.RequestID, false, reasonUnknownRequest)
		return
	}
	b.inflight = nil // claim the terminal outcome; the async callback no-ops
	b.mu.Unlock()
	sess.cancel()

	harvestCtx, cancelHarvest := context.WithTimeout(b.rootCtx, harvestTimeout)
	defer cancelHarvest()
	jar, err := sess.session.Done(harvestCtx)
	if err != nil {
		// Abandoned (window closed) and cancelled (a claimed terminal raced
		// us) both mean: nothing was sent, nothing will be.
		reason := reasonHarvestFailed
		if errors.Is(err, browseruse.ErrClientTakeoverAbandoned) || errors.Is(err, browseruse.ErrClientTakeoverCancelled) {
			reason = reasonAbandoned
		}
		slog.Debug("clientbridge: harvest failed", "requestId", msg.RequestID, "reason", reason)
		b.emitResult(msg.RequestID, false, reason)
		return
	}
	b.deliver(msg.RequestID, gw, msg.SessionToken, jar)
}

// cancelAction handles takeover-cancel: the matching in-flight session is
// cancelled (idempotent if the window already died), nothing is delivered,
// and the answer is ok. A non-matching request is refused unknown-request
// without hard failure.
func (b *Bridge) cancelAction(msg wireMessage, gw pairedGateway) {
	b.mu.Lock()
	sess := b.inflight
	if sess == nil || sess.requestID != msg.RequestID {
		b.mu.Unlock()
		b.emitResult(msg.RequestID, false, reasonUnknownRequest)
		return
	}
	b.inflight = nil
	b.mu.Unlock()
	sess.cancel()
	if sess.session != nil {
		sess.session.Cancel()
	}
	slog.Debug("clientbridge: takeover cancelled", "requestId", msg.RequestID, "origin", gw.url)
	b.emitResult(msg.RequestID, true, "")
}

// handleSessionEnd is the launcher's async terminal callback. It owns only
// outcomes nobody else claimed — in practice the abandonment watcher (the
// person closed the window): the done and cancel paths claim the slot
// before acting, so a success or cancel callback never finds it held.
func (b *Bridge) handleSessionEnd(sess *inflightTakeover, jar Jar, err error) {
	b.mu.Lock()
	if b.inflight != sess {
		b.mu.Unlock()
		return // a synchronous path already owned the outcome
	}
	b.inflight = nil
	b.mu.Unlock()
	sess.cancel()

	reason := reasonAbandoned
	if err != nil && !errors.Is(err, browseruse.ErrClientTakeoverAbandoned) && !errors.Is(err, browseruse.ErrClientTakeoverCancelled) {
		reason = reasonHarvestFailed
	}
	_ = jar // never delivered: nothing was claimed, nothing is sent
	slog.Debug("clientbridge: takeover ended unclaimed", "requestId", sess.requestID, "origin", sess.origin, "reason", reason)
	b.emitResult(sess.requestID, false, reason)
}

// Announce emits the bridge's action vocabulary to every window — remote
// gateway workspaces included — so the viewer's takeover card learns which
// client actions the shell supports. Available is false on withdrawal
// (switch-off, workspace navigated away); the actions list is emitted either
// way, because the page needs the vocabulary to know what exists.
func (b *Bridge) Announce(available bool) {
	b.emitter.Emit(services.EventClientBridgeAnnounce, services.ClientBridgeAnnounceEvent{
		Available: available,
		Actions:   []string{string(ActionTakeoverClient)},
	})
}

// SetActiveOrigin records which workspace is on screen: a gateway origin for
// a remote workspace, "" for the Local workspace. The navigator seam calls
// it on every workspace change. The bridge answers with the announce event —
// available reflects the per-gateway switch, because the card must not
// offer what the shell will refuse — and manages the presence heartbeat
// lifecycle (a beat only for the active workspace, and only once its page
// has presented a token).
func (b *Bridge) SetActiveOrigin(origin string) {
	b.mu.Lock()
	if origin == b.activeOrigin {
		b.mu.Unlock()
		return
	}
	b.activeOrigin = origin
	entryID := ""
	if origin != "" {
		if id, _, _, ok := b.registry.EntryByOrigin(origin); ok {
			entryID = id
		}
	}
	b.activeEntryID = entryID
	available := entryID != "" && b.registry.ClientActionsEnabled(entryID)
	stale := b.hbCancel != nil && b.hbEntryID != entryID
	b.mu.Unlock()

	if stale {
		// Navigating away from the gateway being beaten (or to another one):
		// withdraw its presence before anything else.
		b.StopHeartbeat()
	}
	if !available {
		b.Announce(false)
		return
	}
	b.Announce(true)
	b.mu.Lock()
	token := b.tokens[origin]
	b.mu.Unlock()
	if token != "" {
		// The page spoke on an earlier visit: presence can start now. A
		// first-ever visit starts its heartbeat at the page's first bridge
		// message (rememberToken), converging within one heartbeat.
		b.ensureHeartbeat(entryID, origin, token)
	}
}

// ClientActionsChanged reacts to a per-gateway switch flip (the servers
// service's hook). Turning the switch on re-announces so the card offers
// again without a navigation; turning it off withdraws presence immediately
// and refuses even an in-flight takeover (design D2 — the standing
// revocation: a pending consent is a live offer).
func (b *Bridge) ClientActionsChanged(entryID string, on bool) {
	if on {
		b.mu.Lock()
		matches := b.activeEntryID == entryID
		b.mu.Unlock()
		if matches {
			b.Announce(true)
		}
		return
	}

	b.mu.Lock()
	cancel, origin, token, beating := b.stopBeatLocked()
	sess := b.inflight
	if sess != nil && sess.entryID == entryID {
		b.inflight = nil
	} else {
		sess = nil
	}
	matches := b.activeEntryID == entryID
	b.mu.Unlock()

	if beating {
		cancel()
		go b.withdraw(origin, token)
	}
	if matches {
		b.Announce(false)
	}
	if sess == nil {
		return
	}
	sess.cancel()
	if sess.session != nil {
		sess.session.Cancel() // the launched window dies; nothing is exported
	}
	slog.Debug("clientbridge: in-flight takeover cancelled by switch-off", "requestId", sess.requestID, "origin", sess.origin)
	b.emitResult(sess.requestID, false, reasonClientActionsDisabled)
}

// Shutdown tears the bridge down: any in-flight takeover is cancelled (the
// launched window dies, nothing is exported or delivered), the heartbeat
// stops, and the root context fails any launch still in flight. Safe to
// call more than once.
func (b *Bridge) Shutdown() {
	b.mu.Lock()
	sess := b.inflight
	b.inflight = nil
	cancel, _, _, beating := b.stopBeatLocked()
	b.mu.Unlock()
	if sess != nil {
		sess.cancel()
		if sess.session != nil {
			sess.session.Cancel()
		}
	}
	if beating {
		cancel()
	}
	b.rootStop()
}

// emitResult emits the bridge's answer event for one request: ok with an
// empty reason, or the fixed refusal code.
func (b *Bridge) emitResult(requestID string, ok bool, reason string) {
	b.emitter.Emit(services.EventClientBridgeResult, services.ClientBridgeResultEvent{
		RequestID:  requestID,
		OK:         ok,
		ReasonCode: reason,
	})
}
