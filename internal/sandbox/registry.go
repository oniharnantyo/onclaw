package sandbox

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// The registry (design D2's selection): the seam's front door. The host's
// default implementation is chosen at boot; an agent's pin is honored when
// the implementation it names is available; unknown names, no pin, or a pin
// on an unavailable implementation fall back to the default. Once an agent
// has resolved, its implementation choice is remembered so resolution stays
// stable for the agent's process lifetime even if the pin or availability
// changes mid-life; Release forgets it.

// Registry is the selecting Sandbox: per-agent resolution across the three
// implementations (host, display, machine), with the stability rule (spec
// sandbox "Requirement: Sandbox resolution").
type Registry struct {
	mu sync.Mutex
	// def is the host's default implementation, chosen at boot. Never nil.
	def Sandbox
	// display is the display-backed implementation, or nil when the host
	// cannot create virtual displays (CanVirtualDisplay false).
	display Sandbox
	// machine is the machine-backed implementation (add-machine-sandbox
	// design D2/D6), or nil when the host cannot run machines
	// (ProbeMachineAvailability false). Machines are opt-in per agent —
	// the default stays host/display.
	machine Sandbox
	// pin reports the agent's pinned implementation name; nil means no
	// agent pins anything.
	pin PinLookup
	// pinned remembers which implementation serves each agent — the
	// stability rule.
	pinned map[string]Sandbox
}

// RegistryOption is one optional registry input (the machine slot): the
// positional parameters carry the two pre-machine implementations, so the
// existing two-implementation call sites keep compiling unchanged.
type RegistryOption func(*Registry)

// WithMachine installs the machine-backed implementation (design D6):
// agents pinned to ImplMachine resolve through it; every other agent is
// unaffected. nil installs nothing (a host without hypervisor support).
func WithMachine(m Sandbox) RegistryOption {
	return func(r *Registry) { r.machine = m }
}

// NewRegistry builds the selecting registry. def is the host's default
// implementation and must be non-nil; display may be nil (a host without
// virtual-display support); pin may be nil (no agent pins anything); opts
// carry the optional machine implementation (WithMachine).
func NewRegistry(def Sandbox, display Sandbox, pin PinLookup, opts ...RegistryOption) *Registry {
	r := &Registry{
		def:     def,
		display: display,
		pin:     pin,
		pinned:  map[string]Sandbox{},
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// Resolve returns the agent's resolution from its implementation: the one
// it resolved to before (stability), else the pin's choice, else the
// default.
func (r *Registry) Resolve(ctx context.Context, agentID string) (Resolution, error) {
	impl := r.implementationFor(agentID)
	res, err := impl.Resolve(ctx, agentID)
	if err != nil {
		return Resolution{}, fmt.Errorf("sandbox: resolve agent %q: %w", agentID, err)
	}
	return res, nil
}

// Release tears the agent's instance down on the implementation that served
// it and forgets the agent, so a later Resolve starts fresh.
func (r *Registry) Release(ctx context.Context, agentID string) error {
	r.mu.Lock()
	impl, ok := r.pinned[agentID]
	delete(r.pinned, agentID)
	r.mu.Unlock()
	if !ok {
		return nil
	}
	if err := impl.Release(ctx, agentID); err != nil {
		return fmt.Errorf("sandbox: release agent %q: %w", agentID, err)
	}
	return nil
}

// Close tears every implementation down (host shutdown) and forgets all
// agents. Every implementation is closed even when one fails.
func (r *Registry) Close(ctx context.Context) error {
	r.mu.Lock()
	impls := map[Sandbox]struct{}{r.def: {}}
	if r.display != nil {
		impls[r.display] = struct{}{}
	}
	if r.machine != nil {
		impls[r.machine] = struct{}{}
	}
	r.pinned = map[string]Sandbox{}
	r.mu.Unlock()

	var errs []error
	for impl := range impls {
		if err := impl.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// implementationFor returns the agent's implementation and remembers the
// choice (the stability rule). Callers must not hold r.mu.
func (r *Registry) implementationFor(agentID string) Sandbox {
	r.mu.Lock()
	defer r.mu.Unlock()
	if impl, ok := r.pinned[agentID]; ok {
		return impl
	}
	impl := r.selectImplementation(agentID)
	r.pinned[agentID] = impl
	return impl
}

// selectImplementation answers the pin (design D2): the display
// implementation when pinned and available, the machine implementation when
// pinned and installed (ImplMachine — opt-in, the default stays host/display
// per design D6), the default for the host name, no pin, an unknown name, or
// a pin on an unavailable implementation.
func (r *Registry) selectImplementation(agentID string) Sandbox {
	if r.pin != nil {
		if name, ok := r.pin(agentID); ok {
			switch name {
			case ImplDisplay:
				if r.display != nil {
					return r.display
				}
			case ImplMachine:
				if r.machine != nil {
					return r.machine
				}
			case ImplHost:
				return r.def
			}
			// Unknown names and unavailable implementations fall through
			// to the default.
		}
	}
	return r.def
}
