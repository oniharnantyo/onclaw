package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/smol-machines/smol/sdk/go"
)

// The engine seam (add-machine-sandbox task 2.6): the machine sandbox talks
// to the smolvm engine (github.com/smol-machines/smol/sdk/go, the SDK the
// spike validated) only through this small interface, so the lifecycle tests
// run against a hand-written fake — the xvfb startDaemon seam pattern. The
// seam types mirror the SDK's own shapes (create spec, published port, exec
// result, local-availability verdict) instead of leaking the SDK package
// into the sandbox contract: the tests stay decoupled from the engine's
// semantics, and swapping the engine does not ripple past this file.

// machineCreateSpec is one machine's creation request (the SDK's
// MachineConfig, reduced to the fields buddies sets).
type machineCreateSpec struct {
	// Name keys the machine (its persistent identity; Connect finds it by
	// name across host restarts).
	Name string
	// Image is the base OCI image (the release-pinned reference).
	Image string
	// Mounts are host directories bind-mounted into the guest.
	Mounts []machineMount
	// MemoryMB caps the guest's memory (design D5's per-machine cap).
	MemoryMB int
	// GPU enables GPU acceleration — required for the machine display
	// (spike.md §1.2: SMOLVM_DISPLAY needs --gpu at create).
	GPU bool
	// Network enables the guest's outbound access (the agent's egress
	// policy; off by default — design D5, never host-wide).
	Network bool
	// Detach lets the machine outlive the creating process: it survives a
	// host restart and a later process picks it up with Connect(name) —
	// the spec's "machine persists across host restarts" (logins live in
	// the machine disk).
	Detach bool
	// Labels are caller metadata returned by listing (buddies' ownership
	// markers, for ops tooling).
	Labels map[string]string
}

// machineMount is one host directory bind-mounted into the guest (the SDK's
// MountSpec, the spike's `-v host:dir:ro` pattern).
type machineMount struct {
	// Source is the absolute host path; Target the absolute guest path.
	Source string
	Target string
	// ReadOnly mounts it read-only (the workspace default).
	ReadOnly bool
}

// machinePort is one host↔guest port forward in a create spec.
type machinePort struct {
	Host  int
	Guest int
}

// machinePublishedPort is one live port mapping as the engine reports it —
// the host side can move (branch remaps published ports to free host ports,
// spike.md risk 3), so consumers re-read it live and never cache it.
type machinePublishedPort struct {
	Host  int
	Guest int
}

// machineExecResult is one finished guest command.
type machineExecResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

// machineAvailability is the local-hypervisor verdict (the SDK's
// LocalAvailability): Available reports whether the engine's host checks
// pass (/dev/kvm on Linux, Hypervisor.framework on Apple Silicon).
type machineAvailability struct {
	Available bool
	// Code is the error code a local Create would fail with, when
	// unavailable; Reason explains it.
	Code   string
	Reason string
}

// machineHandle is one machine's live handle: the lifecycle, exec, and port
// operations the sandbox drives. All calls block until the engine answers
// (the SDK's local-transport contract); ctx is honored per call.
type machineHandle interface {
	// Name is the machine's persistent name (the instance's key).
	Name() string
	// State reports the machine's lifecycle state ("running", "stopped", …).
	State(ctx context.Context) (string, error)
	// Start boots a stopped machine and blocks until the guest is ready
	// (spike.md §1.4: warm start 0.23 s and it blocks).
	Start(ctx context.Context) error
	// Stop halts the machine. The disk persists: logins and files survive
	// (spike.md §1.4 verified). Pause is deliberately absent — checkpoint
	// fails on GPU-backed (display) machines, so this lifecycle is
	// stop/start only (spike.md §1.4).
	Stop(ctx context.Context) error
	// SetEgress replaces a stopped machine's outbound policy (the SDK's
	// SetNetworkPolicy): applying the agent's current egress policy before
	// every boot keeps policy changes effective on the next start.
	SetEgress(ctx context.Context, allow bool) error
	// Exec runs one command in the guest. background starts it detached
	// and returns at once (the guest relay's launch path).
	Exec(ctx context.Context, command []string, background bool) (*machineExecResult, error)
	// WriteFile writes one file into the guest (a fresh boot's staging
	// path; the live smoke test also uses it for its restart marker).
	WriteFile(ctx context.Context, path string, data []byte, mode os.FileMode) error
	// Publish forwards one guest port to a free host port and reports the
	// live mapping. The forward reaches the guest network address only — a
	// guest service bound to 127.0.0.1 is unreachable through it (spike.md
	// §1.3; the guest relay is the workaround).
	Publish(ctx context.Context, guest int) (machinePublishedPort, error)
	// Unpublish removes one guest port's published forward (the SDK's
	// Unpublish; a no-op when the port is not published). The forwards are
	// machine CONFIG — they outlive a stop — and the engine gates a boot's
	// readiness on every published port's guest listener accepting (its
	// local ready probe dials each forward): listeners that are guest
	// processes started only post-boot. A stopped machine that keeps them
	// deadlocks its next boot (ready never flips — the live smoke's
	// reconnect timeout), so the lifecycle clears them at teardown and
	// before a re-boot, and publishPort re-establishes them post-boot.
	Unpublish(ctx context.Context, guest int) error
	// Ports lists the machine's live published mappings. The source of
	// truth for endpoint URLs: re-read on every resolution, never cached
	// across a branch or restore (spike.md risk 3).
	Ports(ctx context.Context) ([]machinePublishedPort, error)
	// Delete destroys the machine AND its disk (the explicit
	// confirmed-deletion path; Release stops instead — Release-vs-Delete
	// semantics, spec "Deleting an agent SHALL offer machine deletion").
	Delete(ctx context.Context) error
}

// machineEngine is the SDK surface the sandbox uses. Create boots the
// machine (the spike exec'd right after Create returned); Connect attaches
// to an existing machine by name, stopped or running.
type machineEngine interface {
	Create(ctx context.Context, spec machineCreateSpec) (machineHandle, error)
	Connect(ctx context.Context, name string) (machineHandle, error)
	CheckLocal() machineAvailability
}

// errMachineNotFound is the seam's sentinel for Connect on a name that has
// no machine: the sandbox branches create-on-first-use on it (the real
// engine adapter maps the SDK's NOT_FOUND code onto it with %w, so
// errors.Is matches both).
var errMachineNotFound = errors.New("sandbox: machine not found")

// realEngine is the production machineEngine: a thin adapter over the smol
// SDK package functions. TargetLocal is explicit — an embedding library
// must not leave the target to the SMOL_CLOUD_TOKEN fallback (SDK README):
// machines run on the gateway host only, the cloud target is out of scope
// by design (proposal).
type realEngine struct{}

// Create implements machineEngine: translate the spec into the SDK's
// MachineConfig and boot the machine. The display env wrapping (the booting
// process's environment is what the engine reads — spike.md §1.2) happens
// in the sandbox's boot path, around this call.
func (realEngine) Create(ctx context.Context, spec machineCreateSpec) (machineHandle, error) {
	cfg := smol.MachineConfig{
		Name:   spec.Name,
		Image:  spec.Image,
		Detach: spec.Detach,
		Labels: spec.Labels,
	}
	for _, m := range spec.Mounts {
		cfg.Mounts = append(cfg.Mounts, smol.MountSpec{
			Source:   m.Source,
			Target:   m.Target,
			ReadOnly: m.ReadOnly,
		})
	}
	cfg.Resources.MemoryMB = spec.MemoryMB
	cfg.Resources.GPU = spec.GPU
	if spec.Network {
		cfg.Resources.Network = smol.Bool(true)
	} else {
		// Explicitly false, not nil: nil means "off locally" today, but the
		// egress-off default is a hard spec property (design D5), so it is
		// set rather than inherited.
		cfg.Resources.Network = smol.Bool(false)
	}
	m, err := smol.Create(ctx, cfg, &smol.ConnectOptions{
		Target: smol.TargetLocal,
		// buddies owns machine shutdown (its Close hook stops machines);
		// the SDK's own SIGINT handling would double-stop.
		NoSignalHandling: true,
	})
	if err != nil {
		return nil, err
	}
	return machineSDKHandle{m}, nil
}

// Connect implements machineEngine: attach to an existing machine by name,
// mapping the SDK's NOT_FOUND onto errMachineNotFound (the
// create-on-first-use branch).
func (realEngine) Connect(ctx context.Context, name string) (machineHandle, error) {
	m, err := smol.Connect(ctx, name, &smol.ConnectOptions{Target: smol.TargetLocal})
	if err != nil {
		if errors.Is(err, smol.ErrNotFound) {
			return nil, fmt.Errorf("%w: %s", errMachineNotFound, name)
		}
		return nil, err
	}
	return machineSDKHandle{m}, nil
}

// CheckLocal implements machineEngine: the engine's own host checks (the
// spike.md §1.1 recommendation — never probe /dev/kvm by hand).
func (realEngine) CheckLocal() machineAvailability {
	av := smol.CheckLocal()
	return machineAvailability{Available: av.Available, Code: av.Code, Reason: av.Reason}
}

// machineSDKHandle adapts a *smol.Machine to the machineHandle seam.
type machineSDKHandle struct {
	m *smol.Machine
}

func (h machineSDKHandle) Name() string { return h.m.Name() }

func (h machineSDKHandle) State(ctx context.Context) (string, error) {
	return h.m.State(ctx)
}

func (h machineSDKHandle) Start(ctx context.Context) error {
	return h.m.Start(ctx, nil)
}

func (h machineSDKHandle) Stop(ctx context.Context) error {
	return h.m.Stop(ctx)
}

// SetEgress replaces the stopped machine's outbound policy: DenyAll or
// AllowAll (the egress policy is on/off per agent; scoped allow lists are
// the agents' egress-policy wiring's future concern).
func (h machineSDKHandle) SetEgress(ctx context.Context, allow bool) error {
	policy := smol.DenyAll()
	if allow {
		policy = smol.AllowAll()
	}
	return h.m.SetNetworkPolicy(ctx, policy)
}

func (h machineSDKHandle) Exec(ctx context.Context, command []string, background bool) (*machineExecResult, error) {
	res, err := h.m.Exec(ctx, command, &smol.ExecOptions{Background: background})
	if err != nil {
		return nil, err
	}
	return &machineExecResult{ExitCode: res.ExitCode, Stdout: res.Stdout, Stderr: res.Stderr}, nil
}

func (h machineSDKHandle) WriteFile(ctx context.Context, path string, data []byte, mode os.FileMode) error {
	return h.m.WriteFile(ctx, path, data, mode)
}

func (h machineSDKHandle) Publish(ctx context.Context, guest int) (machinePublishedPort, error) {
	p, err := h.m.Publish(ctx, smol.PublishOptions{Guest: guest})
	if err != nil {
		return machinePublishedPort{}, err
	}
	return machinePublishedPort{Host: p.Host, Guest: p.Guest}, nil
}

// Unpublish implements machineHandle: drop one guest port's published
// forward — machine config, settable stopped or running.
func (h machineSDKHandle) Unpublish(ctx context.Context, guest int) error {
	return h.m.Unpublish(ctx, smol.UnpublishOptions{Guest: guest})
}

func (h machineSDKHandle) Ports(ctx context.Context) ([]machinePublishedPort, error) {
	list, err := h.m.Ports(ctx)
	if err != nil {
		return nil, err
	}
	ports := make([]machinePublishedPort, 0, len(list))
	for _, p := range list {
		ports = append(ports, machinePublishedPort{Host: p.Host, Guest: p.Guest})
	}
	return ports, nil
}

func (h machineSDKHandle) Delete(ctx context.Context) error {
	return h.m.Delete(ctx)
}

// ProbeMachineAvailability reports whether this host can run machines — the
// engine's own local checks (spike.md §1.1), the structured verdict the
// capabilities worker (task 4.1) and the cli wiring advertise the
// machine-sandbox implementation from. It never downloads anything and
// never loads the engine: a pure check.
func ProbeMachineAvailability() machineAvailability {
	return realEngine{}.CheckLocal()
}
