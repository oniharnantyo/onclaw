package backend

import (
	"context"
	"strings"
	"testing"

	einofs "github.com/cloudwego/eino/adk/filesystem"
)

// The sandbox display env rides the jailed shell's scrubbed environment
// (add-sandbox-seam task 2.3): only agents whose sandbox resolution carries
// a display get DISPLAY entries, and they ride the built-from-scratch env —
// nothing is inherited from the parent.

func TestJailedShell_DisplayEnvReachesAgentProcesses(t *testing.T) {
	s := NewJailedShell(t.TempDir(), WithDisplayEnv([]string{"DISPLAY=:99"}))
	resp, err := s.Execute(context.Background(), &einofs.ExecuteRequest{Command: "echo $DISPLAY"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := strings.TrimSpace(resp.Output); got != ":99" {
		t.Fatalf("DISPLAY = %q, want :99", got)
	}
}

func TestJailedShell_DisplayEnvAbsentKeepsScrubbedEnv(t *testing.T) {
	// The no-display posture (host-sandbox resolutions): the shell opts in
	// only when the resolution carries entries, so the env is the scrub
	// alone — a parent DISPLAY must not leak.
	t.Setenv("DISPLAY", ":0")
	s := NewJailedShell(t.TempDir())
	resp, err := s.Execute(context.Background(), &einofs.ExecuteRequest{Command: "echo \"${DISPLAY-unset}\""})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := strings.TrimSpace(resp.Output); got != "unset" {
		t.Fatalf("DISPLAY = %q, want unset (the scrub builds the env from scratch)", got)
	}
}
