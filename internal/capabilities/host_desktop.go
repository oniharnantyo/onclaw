//go:build !server

package capabilities

// buildTag reports this build's shape token. The desktop build (no server
// build tag) is BuildDesktop. Mirrors the services package's
// nativeDialogsAvailable seam: build-tagged files answer a question the
// runtime cannot.
func buildTag() string { return BuildDesktop }
