// Package sandbox is the sandbox seam (add-sandbox-seam design D1/D2): it
// resolves an agent to the sandbox instance that owns its screen-bound
// execution targets — the display environment the agent's processes run
// with, the computer-use driver endpoint they drive, and the dispatch lease
// that arbitrates the instance — without abstracting the driver protocol or
// the tools (internal/computeruse keeps owning those; its Manager became a
// per-instance constructor instead of a process singleton).
//
// Three implementations: HostSandbox (today's shared display, one daemon,
// one lease — the desktop default, byte-identical semantics), DisplaySandbox
// (a per-agent Xvfb display plus a per-agent driver daemon on the agent's
// own socket, available only where the host can create virtual displays —
// see CanVirtualDisplay), and MachineSandbox (add-machine-sandbox: a
// per-agent smolvm microVM on the gateway host — its own filesystem,
// network namespace, browser over CDP, and VNC display — opt-in per agent
// and only where the engine's host checks pass, see ProbeMachineAvailability).
// The host's default implementation is chosen at boot; an agent setting may
// pin an implementation by name (Registry with a PinLookup), and unknown or
// unavailable pins fall back to the default.
//
// Runtime-directory convention: a display instance's per-agent runtime
// directory is <Layout.Root>/sandbox/<agentID>/ — it holds the agent's
// driver socket (cua-driver.sock), serves as the daemon's computer-use data
// directory (the fallback screenshots root), and contains nothing else. The
// directory is created lazily on first use and removed when the agent is
// released or the host shuts down. A machine instance's runtime directory
// follows the same convention but persists beyond Release (the machine's
// disk and record persist too — logins survive; only DeleteMachine removes
// both), and additionally holds the guest-side mount root (the
// cross-compiled CDP relay binary) beside the bridged driver socket.
package sandbox
