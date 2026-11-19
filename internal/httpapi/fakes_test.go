package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/services"
	"github.com/oniharnantyo/buddies/internal/sessions"
)

// Hand-written fakes and the test harness (repo convention: hand-written
// fakes over generated mocks). The fakes RECORD every backend call — the
// parity assertions read the exact arguments the chunked pipe hands the
// same bound methods the binding path calls — and serve configurable
// download payloads. Backend errors are configurable per method.

// errFakeNotFound stands in for the stores' unknown-key refusals.
var errFakeNotFound = errors.New("not found")

// saveCall is one recorded SaveAttachment invocation: exactly the arguments
// the binding path passes (the parity assertion compares against it).
type saveCall struct {
	SessionID string
	Name      string
	Mime      string
	Data      string // base64, exactly as received
}

// uploadCall is one recorded Knowledge.Upload invocation.
type uploadCall struct {
	Filename    string
	Mime        string
	Data        string
	Scope       string
	AgentID     string
	Description string
}

// fakeChat records SaveAttachment calls and serves configurable downloads.
type fakeChat struct {
	mu sync.Mutex

	saveCalls []saveCall
	saveErr   error

	contents  map[string]services.AttachmentContent
	workspace map[string]services.WorkspaceFileBinaryContent
	documents map[string]services.AttachmentContent
}

func newFakeChat() *fakeChat {
	return &fakeChat{
		contents:  make(map[string]services.AttachmentContent),
		workspace: make(map[string]services.WorkspaceFileBinaryContent),
		documents: make(map[string]services.AttachmentContent),
	}
}

func (f *fakeChat) SaveAttachment(_ context.Context, sessionID, name, mime, data string) (sessions.Attachment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveCalls = append(f.saveCalls, saveCall{SessionID: sessionID, Name: name, Mime: mime, Data: data})
	if f.saveErr != nil {
		return sessions.Attachment{}, f.saveErr
	}
	// The real store records the DECODED byte count; the fake mirrors that
	// by decoding the base64 argument the bound method receives.
	size := int64(len(data))
	if raw, err := base64.StdEncoding.DecodeString(data); err == nil {
		size = int64(len(raw))
	}
	return sessions.Attachment{Key: "ffffffffffffffffffffffffffffffff", Name: name, Mime: mime, Size: size}, nil
}

func (f *fakeChat) AttachmentContent(_ context.Context, key string) (services.AttachmentContent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if content, ok := f.contents[key]; ok {
		return content, nil
	}
	return services.AttachmentContent{}, errFakeNotFound
}

func (f *fakeChat) WorkspaceFileBinary(_ context.Context, agentID, relPath string) (services.WorkspaceFileBinaryContent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if content, ok := f.workspace[agentID+"/"+relPath]; ok {
		return content, nil
	}
	return services.WorkspaceFileBinaryContent{}, errFakeNotFound
}

func (f *fakeChat) GeneratedDocumentContent(_ context.Context, agentID, sessionID, name string) (services.AttachmentContent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if content, ok := f.documents[agentID+"/"+sessionID+"/"+name]; ok {
		return content, nil
	}
	return services.AttachmentContent{}, errFakeNotFound
}

// fakeKnowledge records Upload calls and serves configurable content.
type fakeKnowledge struct {
	mu        sync.Mutex
	uploads   []uploadCall
	uploadErr error
	content   map[string]string // id → base64
}

func newFakeKnowledge() *fakeKnowledge {
	return &fakeKnowledge{content: make(map[string]string)}
}

func (f *fakeKnowledge) Upload(_ context.Context, filename, mime, data, scope, agentID, description string) (services.KnowledgeDocument, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.uploads = append(f.uploads, uploadCall{
		Filename: filename, Mime: mime, Data: data, Scope: scope, AgentID: agentID, Description: description,
	})
	if f.uploadErr != nil {
		return services.KnowledgeDocument{}, f.uploadErr
	}
	return services.KnowledgeDocument{ID: "doc-1", Filename: filename, MIME: mime, Scope: scope}, nil
}

func (f *fakeKnowledge) Content(_ context.Context, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if data, ok := f.content[id]; ok {
		return data, nil
	}
	return "", errFakeNotFound
}

// fakeClock is the injected retention clock (design D3 tests advance it).
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{now: time.Now()} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// newTestHandler mounts a handler over fresh fakes with the movable clock.
// The partials root and the janitor are torn down with the test.
func newTestHandler(t *testing.T) (*Handler, *fakeChat, *fakeKnowledge, *fakeClock) {
	t.Helper()
	chat, know, clock := newFakeChat(), newFakeKnowledge(), newFakeClock()
	h := New(Deps{Chat: chat, Knowledge: know, Now: clock.Now})
	t.Cleanup(h.Stop)
	return h, chat, know, clock
}

// do performs one request against the server and returns the status and
// body (the exact bytes — the fixed-refusal assertions compare them).
func do(t *testing.T, srv *httptest.Server, method, target string, body []byte) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+target, bytes.NewReader(body))
	require.NoError(t, err)
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(raw)
}

// doJSON performs one request and decodes a JSON response body.
func doJSON(t *testing.T, srv *httptest.Server, method, target string, body []byte, out any) int {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+target, bytes.NewReader(body))
	require.NoError(t, err)
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	if out != nil {
		require.NoError(t, json.NewDecoder(resp.Body).Decode(out))
	}
	return resp.StatusCode
}

// mustInitUpload runs one init request and returns the minted upload id.
// The caller pins the status separately when it cares.
func mustInitUpload(t *testing.T, srv *httptest.Server, init uploadInit) string {
	t.Helper()
	raw, err := json.Marshal(init)
	require.NoError(t, err)
	var receipt initReceipt
	status := doJSON(t, srv, http.MethodPost, routePrefix+"uploads", raw, &receipt)
	require.Equal(t, http.StatusOK, status, "init must succeed")
	require.Regexp(t, `^[0-9a-f]{32}$`, receipt.UploadID, "the upload id is 128 bits of hex")
	return receipt.UploadID
}

// mustPutChunk runs one ordered chunk PUT and returns the receipt's running
// byte count.
func mustPutChunk(t *testing.T, srv *httptest.Server, id string, index int64, chunk []byte) int64 {
	t.Helper()
	var receipt chunkReceipt
	status := doJSON(t, srv, http.MethodPut,
		routePrefix+"uploads/"+id+"/chunks/"+strconv.FormatInt(index, 10), chunk, &receipt)
	require.Equal(t, http.StatusOK, status, "chunk %d must be accepted", index)
	return receipt.Received
}

// mustCommitUpload runs one commit and returns the status.
func mustCommitUpload(t *testing.T, srv *httptest.Server, id string) int {
	t.Helper()
	return doJSON(t, srv, http.MethodPost, routePrefix+"uploads/"+id+"/commit", nil, nil)
}

// rootEntries lists the partials root's remaining entries.
func rootEntries(t *testing.T, h *Handler) []string {
	t.Helper()
	entries, err := os.ReadDir(h.root)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}
