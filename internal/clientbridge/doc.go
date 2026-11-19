// Package clientbridge is the desktop shell's client action bridge
// (add-client-takeover): the single place where a paired remote gateway's
// workspace — rendered in this shell's webview on the remote origin — may
// request one enumerated client action (takeover launch + cookie harvest),
// the shell shows a native consent dialog naming both parties, launches a
// headed local Chromium on a scratch profile for the person to sign in on,
// exports the full cookie jar in memory over the browser-level CDP endpoint,
// and delivers it to the gateway over its authenticated channel.
//
// Security posture (design D1/D2): the enumeration is the security model —
// v1 knows exactly one action; the caller is resolved from the message
// origin against the gateway registry only, never from message fields; the
// per-gateway master switch (default off) is checked at every state
// transition; consent precedes every launch; delivery goes only to the
// registry's URL; session tokens stay in memory, are never logged, and
// cookies never touch buddies' own disk (the jar moves from the browser
// endpoint straight into the deliverer's memory).
package clientbridge
