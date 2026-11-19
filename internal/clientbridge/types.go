package clientbridge

import (
	"context"
	"encoding/json"

	"github.com/oniharnantyo/buddies/internal/browseruse"
)

// Jar aliases the harvested cookie payload (the browser package's jar
// shape): one true wire shape for the gateway's jar route, zero conversion
// between the harvest and the delivery.
type Jar = browseruse.CookieJarFile

// Action names one enumerated client action a paired workspace may request
// (add-client-takeover design D1 — the enumeration is the security model:
// the set grows deliberately, never dynamically).
type Action string

// ActionTakeoverClient is v1's single action: launch a headed local browser
// at a requested URL and, after the person finishes, harvest its cookie jar
// for the requesting gateway.
const ActionTakeoverClient Action = "takeover-client"

// The wire envelope's identity: every message must carry exactly this
// bridge name and version, or it is dropped.
const (
	bridgeName    = "buddies-client"
	bridgeVersion = 1
)

// The envelope's type vocabulary — exactly the three messages of v1's
// single action.
const (
	typeTakeoverLaunch = "takeover-launch"
	typeTakeoverDone   = "takeover-done"
	typeTakeoverCancel = "takeover-cancel"
)

// wireMessage is the page→shell envelope carried over the raw postMessage
// channel as JSON. URL is used only as the launch target of a
// takeover-launch and only after consent; SessionToken is the paired page's
// device-session token, used only as the Bearer credential when posting to
// the gateway — it is never logged and never echoed.
type wireMessage struct {
	Bridge       string `json:"bridge"`
	V            int    `json:"v"`
	Type         string `json:"type"`
	RequestID    string `json:"requestId"`
	URL          string `json:"url"`
	SessionToken string `json:"sessionToken"`
}

// parseWireMessage decodes and validates the page→shell envelope. Anything
// that is not a buddies-client v1 message with a known type, a request id,
// and a session token is dropped (ok false): the raw channel is shared with
// the framework and with whatever else a page posts, so unknown traffic is
// routine and never a behavior.
func parseWireMessage(message string) (wireMessage, bool) {
	var msg wireMessage
	if err := json.Unmarshal([]byte(message), &msg); err != nil {
		return wireMessage{}, false
	}
	if msg.Bridge != bridgeName || msg.V != bridgeVersion {
		return wireMessage{}, false
	}
	switch msg.Type {
	case typeTakeoverLaunch, typeTakeoverDone, typeTakeoverCancel:
	default:
		return wireMessage{}, false
	}
	if msg.RequestID == "" || msg.SessionToken == "" {
		return wireMessage{}, false
	}
	return msg, true
}

// The answer event's reason-code vocabulary (add-client-takeover design
// D1/D2 — fixed strings, never free-form text, never secrets).
const (
	reasonUnpairedOrigin        = "unpaired-origin"
	reasonClientActionsDisabled = "client-actions-disabled"
	reasonBusy                  = "busy"
	reasonConsentDeclined       = "consent-declined"
	reasonLaunchFailed          = "launch-failed"
	reasonUnknownRequest        = "unknown-request"
	reasonDeliverFailed         = "deliver-failed"
	reasonHarvestFailed         = "harvest-failed"
	reasonAbandoned             = "abandoned"
)

// The paired gateway's authenticated routes the shell calls (the gateway
// side's contract, served behind its Bearer gate): the presence heartbeat
// and the cookie-jar delivery.
const (
	announceRoute  = "/v1/client/announce"
	jarRouteFormat = "/v1/client/takeover/%s/jar"
)

// announceCapability is the heartbeat's single capability string (design D5
// — the client advertises client-takeover; the gateway advertises nothing).
const announceCapability = "client-takeover"

// announceBody is the presence heartbeat's JSON body: available with the
// capability while the shell is beating, empty capabilities on withdrawal.
type announceBody struct {
	Available    bool     `json:"available"`
	Capabilities []string `json:"capabilities"`
}

// pairedGateway is the registry-resolved caller: the only fields every
// handler trusts. The message's own fields never supply these — the
// delivery URL is the registry's, never the message's (the exfil guard).
type pairedGateway struct {
	id   string
	name string
	url  string
}

// inflightTakeover is the bridge's single in-flight client takeover slot
// (one per bridge process — a second concurrent launch is refused busy). It
// covers the whole arc: the pending-consent dialog is a live offer too
// (design D2), so the slot is claimed before consent is shown.
type inflightTakeover struct {
	requestID   string
	entryID     string
	gatewayName string
	origin      string
	// ctx cancels the launch in flight (switch-off and cancellation must be
	// able to kill a launch mid-flight); once session exists, the launched
	// browser outlives this context and only session's Done/Cancel end it.
	ctx    context.Context
	cancel context.CancelFunc
	// session is the live takeover handle, nil until Launch returns.
	session ClientSession
}
