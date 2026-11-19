package agents

import (
	"context"

	"github.com/cloudwego/eino/components/tool"

	"github.com/oniharnantyo/buddies/internal/agents/backend"

	"github.com/oniharnantyo/buddies/internal/agents/mcp"
)

// The computer-use sandbox seam (add-sandbox-seam design D5/D6): the
// composition root wires the agent runtime to the sandbox registry so the
// computer-use toolset registration consults the agent's sandbox RESOLUTION
// instead of the build tag. The two-gate rule (add-host-capabilities design
// D1) then holds end to end: the host advertises capability strings (the
// client gate), and the toolset registers exactly for the agents whose
// resolution a supported implementation can back (the agent gate) — with no
// prompt trace where none can.
//
// Import-decoupled by contract: the seam interface lives here, the sandbox
// registry lives in internal/sandbox, and the composition root (internal/cli)
// implements the interface over its lane — the engine never imports the
// sandbox package (the MetaScreenshotDir mirror precedent).

// ComputerUseBinding is one agent's resolved computer-use registration (the
// toolset shape the agent's sandbox resolution backs).
type ComputerUseBinding struct {
	// Ref is the adapter definition the tools resolve through: the
	// supervisor-managed shared child's ref on a host-sandbox resolution
	// (Shared, Conn unset — the supervisor's cache entry serves the tools),
	// or the per-agent child's exact spawn argv on a display-sandbox
	// resolution (per-agent sockets — add-sandbox-seam task 3.1: the shared
	// socket on host sandboxes, the resolved per-agent socket on display
	// sandboxes).
	Ref mcp.Ref
	// Shared marks the supervised shared child: the tools come from the
	// supervisor's cache entry (today's desktop path, byte-identical).
	// False means the per-agent child in Ref.Conn spawns per agent.
	Shared bool
	// ScreenOnly marks a display-sandbox resolution (add-sandbox-seam design
	// D6): the registered surface is the screen-level one — window-level
	// targeting tools are withheld rather than registered-and-failing.
	ScreenOnly bool
}

// ComputerUseSandbox is the per-agent sandbox-resolution seam the manager
// consults at toolset assembly. Nil (the default) keeps the pre-seam
// behavior: every registered system server rides the allowlist rule alone.
type ComputerUseSandbox interface {
	// Binding resolves the agent's computer-use registration. ok=false
	// unregisters the toolset with NO prompt trace (design D5: no supported
	// implementation can back the agent's resolution). The method must be
	// turn-cheap: registration runs at every turn assembly, so it never
	// starts displays or daemons and never blocks on driver acquisition —
	// the sandbox's lazy start rides Ensure.
	Binding(ctx context.Context, agentID string) (ComputerUseBinding, bool)
	// Ensure brings the agent's sandbox instance's screen-bound machinery up
	// — the display implementation's lazy per-agent display and daemon start
	// (spec sandbox "Displays SHALL be created lazily on first use": the
	// first use is the first computer-use action, so Ensure runs inside the
	// tool call, never at registration). Idempotent and cheap when up; a
	// failure is a readable tool error for the calling turn. Shared
	// resolutions need no ensure — the shared daemon's lifecycle is the
	// composition's warm-up.
	Ensure(ctx context.Context, agentID string) error
	// DisplayEnv returns the display environment entries the agent's
	// processes run with (add-sandbox-seam task 2.3) — the per-agent
	// DISPLAY=... on a display-sandbox resolution. Host-sandbox resolutions
	// answer nil: the agent processes' environment is unchanged. A resolution
	// whose implementation cannot start yet (the pinned driver still being
	// acquired) answers nil rather than blocking the turn — the env arrives
	// once the acquisition lands.
	DisplayEnv(ctx context.Context, agentID string) []string
}

// displayEnv resolves the calling agent's sandbox display environment for
// its processes (add-sandbox-seam task 2.3): the seam's answer when wired —
// the per-agent DISPLAY entries on a display-sandbox resolution — nil
// otherwise, so host-sandbox agents' environments stay byte-identical.
func (m *manager) displayEnv(ctx context.Context, agentID string) []string {
	if m.computer == nil {
		return nil
	}
	return m.computer.DisplayEnv(ctx, agentID)
}

// displayShellOptions renders a resolved display environment into the shell
// options the jailed shells take: empty envs (host-sandbox resolutions) add
// nothing, so the shell contract is unchanged.
func displayShellOptions(env []string) []backend.ShellOption {
	if len(env) == 0 {
		return nil
	}
	return []backend.ShellOption{backend.WithDisplayEnv(env)}
}

// windowLevelTools are the computer-use surface's window-level targeting
// tools by their raw MCP names (the coordination contract's curated table,
// internal/computeruse/server.go): the macOS targeting set — the window
// lists and the bundle/app targeting — that a display sandbox does not
// offer. design D6: withheld at registration rather than registered-and-
// failing; screen-level observe/act with coordinate addressing stays.
var windowLevelTools = map[string]bool{
	"list_apps":      true,
	"list_windows":   true,
	"observe_window": true,
	"kill_app":       true,
}

// filterScreenLevelTools drops the window-level targeting tools from a
// resolved computer-use surface (add-sandbox-seam design D6): a display-
// sandbox agent's toolset is the screen-level surface only, so the model
// never sees a tool its sandbox cannot back. Tools whose name cannot be
// read pass through — the filter withholds, it never widens.
func filterScreenLevelTools(ctx context.Context, tools []tool.BaseTool) []tool.BaseTool {
	kept := make([]tool.BaseTool, 0, len(tools))
	for _, t := range tools {
		info, err := t.Info(ctx)
		if err != nil || info == nil {
			kept = append(kept, t)
			continue
		}
		if windowLevelTools[info.Name] {
			continue
		}
		kept = append(kept, t)
	}
	return kept
}
