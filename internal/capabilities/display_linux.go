package capabilities

import (
	"os"
	"os/exec"
)

// HasDisplay reports whether a usable display exists, by display-environment
// presence: X11 via DISPLAY, Wayland via WAYLAND_DISPLAY. The machine/display
// sandbox backend (add-machine-sandbox) owns the richer backend probe when it
// lands.
func HasDisplay() bool {
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

// CanVirtualDisplay reports whether the host can create per-agent virtual
// displays (add-sandbox-seam): the display implementation starts one Xvfb per
// agent, so Xvfb present on PATH is the probe.
func CanVirtualDisplay() bool {
	_, err := exec.LookPath("Xvfb")
	return err == nil
}
