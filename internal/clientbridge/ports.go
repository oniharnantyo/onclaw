package clientbridge

import "context"

// GatewayRegistry answers the bridge's paired-gateway lookups. The registry
// — not the message — is the source of truth for who is calling and where
// delivery may go; main.go adapts the servers service onto it.
type GatewayRegistry interface {
	// ClientActionsEnabled reports whether the per-gateway master switch is
	// on. Local and unknown ids report false: they are never bridge callers.
	ClientActionsEnabled(id string) bool
	// EntryByOrigin resolves a normalized origin to the stored entry's id,
	// display name, and URL (the only legitimate delivery base). ok is false
	// for the Local workspace and for any origin that is not a stored
	// remote gateway.
	EntryByOrigin(origin string) (id, name, url string, ok bool)
}

// Consenter obtains the person's approval for one client action (design D2
// — the consent card is shell chrome, naming both parties: which gateway,
// what action). It blocks until the person answers; true means approved.
type Consenter interface {
	RequestConsent(gatewayName, action string) bool
}

// ClientSession is one live client-takeover browser window. Exactly one
// terminal path ends it, and the launcher's onDone callback carries the
// outcome exactly once (see the browser package's ClientTakeover).
type ClientSession interface {
	// Done exports the full cookie jar from the live browser — HttpOnly
	// included, straight from the browser endpoint into memory — tears the
	// session down, and removes the scratch profile. A session that already
	// ended another way returns that outcome's error and exports nothing.
	Done(ctx context.Context) (Jar, error)
	// Cancel tears the session down without exporting anything; safe to
	// call more than once and concurrently with every other terminal path.
	Cancel()
}

// Launcher opens client-takeover browser sessions (main.go adapts the
// browser package's LaunchClientTakeover onto it). onDone receives the
// session's terminal outcome exactly once, asynchronously.
type Launcher interface {
	// Launch opens a headed Chromium at url on a fresh scratch profile and
	// returns once the page has landed. The returned session stays open for
	// the person until Done or Cancel. Launching with a cancelled ctx fails.
	Launch(ctx context.Context, url string, onDone func(Jar, error)) (ClientSession, error)
}

// Deliverer posts one authenticated JSON payload to the paired gateway
// (main.go adapts a per-call, cookie-jar-free HTTP client onto it, the
// servers probe's discipline). It returns the HTTP status; a transport
// failure returns 0 and the error.
type Deliverer interface {
	PostJSON(ctx context.Context, url, token string, body []byte) (int, error)
}
