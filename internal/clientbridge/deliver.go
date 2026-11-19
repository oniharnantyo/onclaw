package clientbridge

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
)

// deliverTimeout bounds one jar delivery round-trip: a jar can carry
// hundreds of cookies, so it gets more slack than the probe's five seconds
// but must never hang the terminal answer.
const deliverTimeout = 15 * time.Second

// deliver posts the harvested jar to the paired gateway's jar route — the
// REGISTRY-resolved URL, never anything from the message (the exfil guard)
// — with the message's session token as the Bearer credential, and emits
// the delivery result. The jar exists only in memory: nothing is written to
// buddies' own disk at any point of this path.
func (b *Bridge) deliver(requestID string, gw pairedGateway, token string, jar Jar) {
	body, err := json.Marshal(jar)
	if err != nil {
		slog.Debug("clientbridge: jar encode failed", "requestId", requestID)
		b.emitResult(requestID, false, reasonHarvestFailed)
		return
	}
	deliverCtx, cancel := context.WithTimeout(b.rootCtx, deliverTimeout)
	defer cancel()
	status, err := b.deliverer.PostJSON(deliverCtx, gw.url+fmt.Sprintf(jarRouteFormat, requestID), token, body)
	if err != nil || status < 200 || status > 299 {
		// Log the status only: message bodies, headers, and tokens never
		// reach a log line.
		slog.Debug("clientbridge: jar delivery failed", "requestId", requestID, "status", status, "transportError", err != nil)
		b.emitResult(requestID, false, reasonDeliverFailed)
		return
	}
	// A single count is the only jar-derived fact ever logged — no names,
	// values, or domains.
	slog.Debug("clientbridge: jar delivered", "requestId", requestID, "count", len(jar.Cookies))
	b.emitResult(requestID, true, "")
}
