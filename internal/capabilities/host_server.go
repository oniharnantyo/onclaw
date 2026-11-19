//go:build server

package capabilities

// buildTag reports this build's shape token: the server build is
// BuildServer.
func buildTag() string { return BuildServer }
