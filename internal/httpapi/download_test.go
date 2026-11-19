package httpapi

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/services"
)

// The download-route tests (add-remote-file-transfer tasks 1.4/1.6): each
// route's happy path (bytes, content type, disposition) and its fixed
// refusal — the exact "not found\n" body with no path, id shape, or
// filesystem detail, for unknown keys, jail escapes, unknown agents, and
// malformed payloads alike.

const fixedNotFoundBody = errNotFound + "\n"

// TestDownload_AttachmentByKey covers the capability-key download (spec
// "Download an attachment by capability key"): the bytes are served with
// the stored MIME type and the stored name as the download filename — and
// an unknown or malformed key is the fixed 404.
func TestDownload_AttachmentByKey(t *testing.T) {
	h, chat, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	const key = "0123456789abcdef0123456789abcdef"
	payload := []byte("%PDF-1.7 attachment-bytes")
	chat.contents[key] = services.AttachmentContent{
		Key: key, Name: "report.pdf", Mime: "application/pdf",
		Size: int64(len(payload)), Data: base64.StdEncoding.EncodeToString(payload),
	}

	req, err := http.NewRequest(http.MethodGet, srv.URL+routePrefix+"attachments/"+key, nil)
	require.NoError(t, err)
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "application/pdf", resp.Header.Get("Content-Type"))
	require.Equal(t, `attachment; filename="report.pdf"`, resp.Header.Get("Content-Disposition"))

	// Unknown and malformed keys: the same fixed refusal, no detail.
	for _, bad := range []string{
		"ffffffffffffffffffffffffffffffff", // right shape, never stored
		"short",
		"../../etc/passwd",
	} {
		status, body := do(t, srv, http.MethodGet, routePrefix+"attachments/"+bad, nil)
		require.Equal(t, http.StatusNotFound, status, "key %q must refuse", bad)
		require.Equal(t, fixedNotFoundBody, body, "the refusal leaks nothing about %q", bad)
	}
}

// TestDownload_Workspace covers the jailed workspace read: a workspace-
// relative path serves with the backend's mime; a traversal escape and an
// unknown agent are the same fixed 404 — no filesystem detail (spec "Jail
// escape refused").
func TestDownload_Workspace(t *testing.T) {
	h, chat, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	payload := []byte("%PDF-1.4 workspace-bytes")
	chat.workspace["scout/reports/out.pdf"] = services.WorkspaceFileBinaryContent{
		Mime:      "application/pdf",
		SizeBytes: int64(len(payload)),
		Data:      base64.StdEncoding.EncodeToString(payload),
	}

	status, body := do(t, srv, http.MethodGet,
		routePrefix+"workspace?agentID=scout&path=reports%2Fout.pdf", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, string(payload), body)

	// Traversal, absolute paths, symlink escapes: the backend refuses; the
	// route's refusal is byte-identical for every one of them.
	for _, bad := range []string{
		"agentID=scout&path=../../etc/passwd",
		"agentID=scout&path=/etc/passwd",
		"agentID=scout&path=..%2F..%2Fsecret",
		"agentID=ghost&path=reports%2Fout.pdf", // unknown agent
		"agentID=scout&path=missing.pdf",       // unknown path
	} {
		status, body := do(t, srv, http.MethodGet, routePrefix+"workspace?"+bad, nil)
		require.Equal(t, http.StatusNotFound, status, "%q must refuse", bad)
		require.Equal(t, fixedNotFoundBody, body, "the refusal leaks nothing about %q", bad)
	}
}

// TestDownload_Artifact covers the Save-As degradation path (design D5):
// the generated document serves through the route with its name as the
// filename; a missing artifact is the fixed 404.
func TestDownload_Artifact(t *testing.T) {
	h, chat, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	payload := []byte("generated-bytes")
	chat.documents["scout//summary.txt"] = services.AttachmentContent{
		Name: "summary.txt", Mime: "application/octet-stream",
		Size: int64(len(payload)), Data: base64.StdEncoding.EncodeToString(payload),
	}

	status, body := do(t, srv, http.MethodGet,
		routePrefix+"artifact?agentID=scout&sessionID=&name=summary.txt", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, string(payload), body)
	require.Contains(t, body, "generated-bytes")

	status, _ = do(t, srv, http.MethodGet,
		routePrefix+"artifact?agentID=scout&sessionID=s1&name=../escape.txt", nil)
	require.Equal(t, http.StatusNotFound, status, "a traversal name must refuse")

	status, body = do(t, srv, http.MethodGet,
		routePrefix+"artifact?agentID=ghost&sessionID=&name=missing.txt", nil)
	require.Equal(t, http.StatusNotFound, status)
	require.Equal(t, fixedNotFoundBody, body)
}

// TestDownload_Knowledge covers the catalog download: bytes serve as
// application/octet-stream (the frontend types blobs from its own catalog
// metadata), and an unknown id is the fixed 404.
func TestDownload_Knowledge(t *testing.T) {
	h, _, know, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	know.content["doc-1"] = base64.StdEncoding.EncodeToString([]byte("corpus-bytes"))

	req, err := http.NewRequest(http.MethodGet, srv.URL+routePrefix+"knowledge/doc-1", nil)
	require.NoError(t, err)
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "application/octet-stream", resp.Header.Get("Content-Type"))

	status, body := do(t, srv, http.MethodGet, routePrefix+"knowledge/missing", nil)
	require.Equal(t, http.StatusNotFound, status)
	require.Equal(t, fixedNotFoundBody, body)
}

// TestDownload_MalformedPayloadIsFixed404 pins the decode guard: a backend
// payload that is not valid base64 never serves and never leaks — the same
// fixed 404 as any refusal.
func TestDownload_MalformedPayloadIsFixed404(t *testing.T) {
	h, chat, know, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	chat.contents["0123456789abcdef0123456789abcdef"] = services.AttachmentContent{
		Name: "x.bin", Mime: "application/octet-stream", Data: "!!not-base64!!",
	}
	know.content["doc-1"] = "!!not-base64!!"

	status, body := do(t, srv, http.MethodGet,
		routePrefix+"attachments/0123456789abcdef0123456789abcdef", nil)
	require.Equal(t, http.StatusNotFound, status)
	require.Equal(t, fixedNotFoundBody, body)

	status, body = do(t, srv, http.MethodGet, routePrefix+"knowledge/doc-1", nil)
	require.Equal(t, http.StatusNotFound, status)
	require.Equal(t, fixedNotFoundBody, body)
}

// TestRoutes_MethodAndPath pins the dispatch edges: wrong methods are 405
// with an Allow header, and unknown subpaths under the prefix are the fixed
// 404 — the route surface stays tight.
func TestRoutes_MethodAndPath(t *testing.T) {
	h, _, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	for _, tc := range []struct{ method, target string }{
		{http.MethodGet, routePrefix + "uploads"}, // init is POST-only
		{http.MethodGet, routePrefix + "uploads/0123456789abcdef0123456789abcdef"},
		{http.MethodPut, routePrefix + "uploads"}, // init is POST-only
		{http.MethodPost, routePrefix + "attachments/0123456789abcdef0123456789abcdef"},
		{http.MethodPost, routePrefix + "workspace"},         // GET-only
		{http.MethodDelete, routePrefix + "knowledge/doc-1"}, // GET-only
	} {
		req, err := http.NewRequest(tc.method, srv.URL+tc.target, nil)
		require.NoError(t, err)
		resp, err := srv.Client().Do(req)
		require.NoError(t, err)
		resp.Body.Close()
		require.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode, "%s %s must be a 405", tc.method, tc.target)
		require.NotEmpty(t, resp.Header.Get("Allow"), "the 405 names the allowed method")
	}

	for _, target := range []string{
		routePrefix,
		routePrefix + "whatever",
		routePrefix + "uploads/0123456789abcdef0123456789abcdef/other",
		routePrefix + "attachments/a/b",
	} {
		status, body := do(t, srv, http.MethodGet, target, nil)
		require.Equal(t, http.StatusNotFound, status, "%q must be a fixed 404", target)
		require.Equal(t, fixedNotFoundBody, body)
	}
}
