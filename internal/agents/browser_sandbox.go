package agents

import "context"

// The browser sandbox seam (add-machine-sandbox task 2.4, design D2): the
// composition root wires the agent runtime to the sandbox registry so the
// browser-use tool surface learns the agent's execution site — machine-backed
// agents' browser sessions attach to the machine's own Chromium over the
// guest CDP endpoint, host/display agents keep the local Chromium launcher.
// Tool semantics are unchanged: only the execution site differs (design D2).
//
// Import-decoupled by contract, exactly like ComputerUseSandbox (the
// MetaScreenshotDir mirror precedent): the seam interface lives here, the
// sandbox registry lives in internal/sandbox, the composition root
// (internal/cli) implements the interface over its lane — the engine never
// imports the sandbox package. The child learns the endpoint per call
// through the request _meta (the MetaCDPURL mirror of the profile binding),
// because the browser-use system server is one shared child across agents:
// the per-agent context rides every call, never the spawn.

// BrowserSandbox is the per-agent browser-resolution seam the manager
// consults when stamping browser-use calls. Nil (the default) keeps the
// pre-machine behavior: every browser-use call runs on the local Chromium
// paths, byte-identical.
type BrowserSandbox interface {
	// BrowserCDP resolves the agent's guest Chromium CDP endpoint — the
	// sandbox Resolution.CDPURL (ws://127.0.0.1:<host port>) — for a
	// machine-backed agent. ok=false for every non-machine resolution (and
	// for a resolution that cannot be served right now): the call then rides
	// the local paths unchanged, never half-attached.
	//
	// The resolution may BOOT the machine on first use (the sandbox's lazy
	// start, spec machine "Idle machine stops": restart on demand) — the
	// method is invoked per browser tool call, never at turn assembly, so
	// the boot cost lands inside the call that needs it.
	BrowserCDP(ctx context.Context, agentID string) (cdpURL string, ok bool)
}

// browserCDPResolver renders the agent's lazy CDP binding for one stamped
// call: the closure captures the agent id so the wrap sites stay shape-free
// (the ensure-wrap pattern of wrapSessionDirTools). nil means the manager
// carries no browser sandbox seam — the call stamps nothing.
func (m *manager) browserCDPResolver(agentID string) func(context.Context) (string, bool) {
	if m.browser == nil {
		return nil
	}
	seam, id := m.browser, agentID
	return func(ctx context.Context) (string, bool) {
		return seam.BrowserCDP(ctx, id)
	}
}
