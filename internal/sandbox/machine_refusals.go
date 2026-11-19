package sandbox

// The machine sandbox's fixed-refusal vocabulary (the computeruse
// refusals.go discipline — add-machine-sandbox spec "machine lifecycle
// bounds": refusals carry "a fixed user-facing reason", so callers and
// tests can match them exactly, and the model receives the same answer
// every time the same refusal applies).

// MachineCapacityRefusal is the answer when a new machine is requested
// beyond the running-machine bound (defaultMaxRunning): creation is
// refused, running machines are unaffected.
const MachineCapacityRefusal = "Machine capacity is full: every machine slot on this host is in use. Wait for one to go idle, then try again."

// MachineMemoryRefusal is the answer when the host's free memory cannot
// back another machine's cap (the host-memory check before create; host
// RSS tracks guest memory ~1:1 — spike.md §1.4).
const MachineMemoryRefusal = "Machine capacity is full: the host does not have enough free memory for another machine. Wait for one to go idle, then try again."

// MachineRelayRefusal is the answer when the guest relay cannot be built
// because the host has no Go toolchain (the relay is cross-compiled at
// machine setup — machine_relay.go).
const MachineRelayRefusal = "The machine sandbox is not fully installed: its guest relay cannot be built because this host has no Go toolchain. Install Go and try again."
