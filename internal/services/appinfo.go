package services

import (
	"context"

	"github.com/oniharnantyo/buddies/internal/capabilities"
)

// Application identity reported by AppInfo. The version tracks the build
// assets' version in build/config.yml.
const (
	// AppName is the application name.
	AppName = "buddies"
	// AppVersion is the application version.
	AppVersion = "0.1.0"
)

// AppInfo is the bound service exposing static application metadata.
type AppInfo struct {
	// caps is the host's capability set, computed once at construction and
	// never re-derived: Capabilities is stable for the life of the process.
	caps capabilities.Set
}

// NewAppInfo returns the application metadata service. machineAvailable is
// the boot-time machine verdict (add-machine-sandbox task 4.1): the engine's
// own local checks (sandbox.ProbeMachineAvailability().Available), probed
// once by the composition root and injected here. takeoverRemote is the
// streaming-support verdict (add-remote-takeover-viewer task 4.2): the
// composition root's display decision — a display-less host that streams
// held browser sessions passes true. Neither verdict is probed here — this
// package never probes the engine or the composition's streaming backend, so
// the capability set stays derived from what the host passed (the same
// positional-injection posture capabilities.Host uses).
func NewAppInfo(machineAvailable, takeoverRemote bool) *AppInfo {
	return &AppInfo{caps: capabilities.Host(machineAvailable, takeoverRemote)}
}

// Capabilities returns the host's capability set as a sorted list of
// versioned capability strings (add-host-capabilities), so clients can gate
// host-absent actions and unknown strings are ignored. The set is derived
// once at construction — from the build tag, operating system, usable-display
// presence, and the injected machine and streaming-support verdicts — and
// never re-derived: every call returns the identical list in the same order
// for the life of the process.
func (a *AppInfo) Capabilities() ([]string, error) {
	return a.caps.Strings(), nil
}

// Metadata describes the running application.
type Metadata struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// NativeDialogs reports whether this host can open native dialogs (the
	// desktop build can; the server build cannot), so the frontend can hide
	// host-dependent affordances such as Save As.
	NativeDialogs bool `json:"nativeDialogs"`
}

// Get returns the application's name, version, and host capabilities.
func (a *AppInfo) Get(_ context.Context) (Metadata, error) {
	return Metadata{Name: AppName, Version: AppVersion, NativeDialogs: nativeDialogsAvailable()}, nil
}
