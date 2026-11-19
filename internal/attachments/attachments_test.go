package attachments

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/fake"
)

// newTestStore roots an attachment store in a temp directory over the fake
// store's registry.
func newTestStore(t *testing.T) *Store {
	t.Helper()
	st := fake.New()
	return NewStore(t.TempDir(), st.Attachments())
}

// TestSave_AcceptsPerLane caps the accept path per lane (spec chat-attachments
// "Attachment selection and limits"; office lane per add-document-editing
// task 5.5): images, PDFs, videos, text files, and OOXML office documents
// store and round-trip through their capability key — and a mime in no lane
// rides the catch-all file lane (add-all-file-attachments design D1).
func TestSave_AcceptsPerLane(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	cases := []struct {
		name string
		mime string
		data []byte
	}{
		{"shot.png", "image/png", []byte("png-bytes")},
		{"doc.pdf", "application/pdf", []byte("%PDF-1.4")},
		{"clip.mp4", "video/mp4", []byte("mp4-bytes")},
		{"notes.txt", "text/plain", []byte("hello")},
		{"report.docx", MimeDOCX, []byte("docx-bytes")},
		{"sheet.xlsx", MimeXLSX, []byte("xlsx-bytes")},
		{"deck.pptx", MimePPTX, []byte("pptx-bytes")},
		{"x.bin", "application/octet-stream", []byte("bin-bytes")},
	}
	for _, tc := range cases {
		att, err := s.Save(ctx, "", tc.name, tc.mime, tc.data)
		require.NoError(t, err, "%s must be accepted", tc.mime)
		require.NotEmpty(t, att.Key)
		require.Len(t, att.Key, 32, "the capability key is 128 bits of hex")
		require.Equal(t, tc.name, att.Name)
		require.Equal(t, tc.mime, att.Mime)
		require.Equal(t, int64(len(tc.data)), att.Size)

		content, err := s.Read(ctx, att.Key)
		require.NoError(t, err)
		require.Equal(t, tc.data, content.Data, "content round-trips")
		require.Equal(t, att, content.Meta)
	}
}

// TestSave_OfficeLaneCaps pins the office lane's 20 MB cap (add-document-editing
// task 5.5): a .docx is accepted at the limit and rejected beyond it, with the
// rejection carrying the limit.
func TestSave_OfficeLaneCaps(t *testing.T) {
	s := newTestStore(t)

	att, err := s.Save(context.Background(), "", "report.docx", MimeDOCX, make([]byte, MaxOfficeBytes))
	require.NoError(t, err, "a .docx at the cap is accepted")
	require.NotEmpty(t, att.Key)

	_, err = s.Save(context.Background(), "", "big.docx", MimeDOCX, make([]byte, MaxOfficeBytes+1))
	require.ErrorIs(t, err, ErrRejected, "a .docx beyond the cap is rejected")
	require.ErrorContains(t, err, "20 MB", "the rejection carries the limit")
	require.ErrorContains(t, err, "office", "the rejection names the lane")
}

// TestSave_RejectsOverCap pins each lane's size cap with its reason (spec:
// rejected WITH a reason).
func TestSave_RejectsOverCap(t *testing.T) {
	s := newTestStore(t)

	cases := []struct {
		name string
		mime string
		size int
		want string
	}{
		{"big.png", "image/png", MaxImageBytes + 1, "5 MB"},
		{"big.pdf", "application/pdf", MaxPDFBytes + 1, "20 MB"},
		{"big.mp4", "video/mp4", MaxVideoBytes + 1, "20 MB"},
		{"big.txt", "text/plain", MaxTextBytes + 1, "1 MB"},
		{"x.bin", "application/octet-stream", MaxFileBytes + 1, "20 MB"},
	}
	for _, tc := range cases {
		_, err := s.Save(context.Background(), "", tc.name, tc.mime, make([]byte, tc.size))
		require.ErrorIs(t, err, ErrRejected, "%s over the cap must be rejected", tc.mime)
		require.ErrorContains(t, err, tc.want, "the rejection carries the limit")
	}
}

// TestSave_UnknownMimesTakeFileLane pins the catch-all file lane
// (add-all-file-attachments design D1): a mime in no lane saves within the
// 20 MB cap — the empty mime included — and an over-cap unknown mime is
// rejected with the reason, leaving nothing behind.
func TestSave_UnknownMimesTakeFileLane(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	empty, err := s.Save(ctx, "", "mimeless", "", []byte("mimeless-bytes"))
	require.NoError(t, err, "an empty mime takes the file lane too")
	require.NotEmpty(t, empty.Key)

	_, err = s.Save(ctx, "", "big.bin", "application/octet-stream", make([]byte, MaxFileBytes+1))
	require.ErrorIs(t, err, ErrRejected, "an unknown mime over the cap is rejected")
	require.ErrorContains(t, err, "file attachments are limited to 20 MB", "the rejection names the file lane and the limit")

	// Nothing was registered and no file landed.
	_, err = s.Read(ctx, "")
	require.Error(t, err)
}

// TestRead_RefusesUnknownKey pins capability-gated serving (design D5):
// malformed keys and unregistered keys are refused alike, without touching
// the filesystem shape of the request.
func TestRead_RefusesUnknownKey(t *testing.T) {
	s := newTestStore(t)

	for _, key := range []string{
		"",
		"../../etc/passwd",
		"0123456789ABCDEF0123456789ABCDEF", // wrong shape (uppercase)
		"short",
		"ffffffffffffffffffffffffffffffff", // right shape, never uploaded
	} {
		_, err := s.Read(context.Background(), key)
		require.ErrorIs(t, err, store.ErrNotFound, "key %q must be refused as unknown", key)
	}
}

// TestResolve_RefusesUnknownKey covers the send-path metadata check.
func TestResolve_RefusesUnknownKey(t *testing.T) {
	s := newTestStore(t)

	_, err := s.Resolve(context.Background(), "ffffffffffffffffffffffffffffffff")
	require.ErrorIs(t, err, store.ErrNotFound)

	att, err := s.Save(context.Background(), "", "a.txt", "text/plain", []byte("x"))
	require.NoError(t, err)
	got, err := s.Resolve(context.Background(), att.Key)
	require.NoError(t, err)
	require.Equal(t, att, got)
}

// TestSave_RegistryFailureLeavesNothing pins the save order: a failing
// registry write removes the file, so a key that resolves always has bytes.
func TestSave_RegistryFailureLeavesNothing(t *testing.T) {
	s := NewStore(t.TempDir(), failingAttachmentRegistry{})

	att, err := s.Save(context.Background(), "", "a.txt", "text/plain", []byte("x"))
	require.Error(t, err)
	require.Empty(t, att.Key)

	_, err = s.Read(context.Background(), att.Key)
	require.Error(t, err)
}

// failingAttachmentRegistry is a one-method registry that always fails.
type failingAttachmentRegistry struct{}

func (failingAttachmentRegistry) Put(_ context.Context, _ store.Attachment) error {
	return errRegistryDown
}

func (failingAttachmentRegistry) ByKey(_ context.Context, _ string) (*store.Attachment, error) {
	return nil, errRegistryDown
}

var errRegistryDown = errString("registry down")

type errString string

func (e errString) Error() string { return string(e) }

// TestKeysAreUnguessable pins the capability key property: two saves of the
// same content get different keys (spec: named by an opaque random key).
func TestKeysAreUnguessable(t *testing.T) {
	s := newTestStore(t)

	first, err := s.Save(context.Background(), "", "a.txt", "text/plain", []byte("same"))
	require.NoError(t, err)
	second, err := s.Save(context.Background(), "", "a.txt", "text/plain", []byte("same"))
	require.NoError(t, err)
	require.NotEqual(t, first.Key, second.Key)
	require.True(t, strings.Contains(first.Name, "a.txt"))
}

// TestSave_SessionFoldering pins the per-session layout (schema v19): an
// upload carrying its session's id lands under
// <dir>/<sessionID>/<key> on disk, the row records that foldering, and Read
// resolves the bytes from the row — the capability key stays the only
// address. The empty session id keeps the flat layout.
func TestSave_SessionFoldering(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	const sessionID = "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6"

	sessioned, err := s.Save(ctx, sessionID, "shot.png", "image/png", []byte("png-bytes"))
	require.NoError(t, err)
	require.NotEmpty(t, sessioned.Key)

	// The bytes live under the session's folder, keyed as usual.
	data, err := os.ReadFile(filepath.Join(s.dir, sessionID, sessioned.Key))
	require.NoError(t, err, "the file lands in the session's folder")
	require.Equal(t, []byte("png-bytes"), data)

	// Read resolves from the row, not from any caller-supplied path.
	content, err := s.Read(ctx, sessioned.Key)
	require.NoError(t, err)
	require.Equal(t, []byte("png-bytes"), content.Data)
	require.Equal(t, sessioned, content.Meta)

	// A session-less upload in the same store keeps the flat layout.
	flat, err := s.Save(ctx, "", "note.txt", "text/plain", []byte("txt"))
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(s.dir, flat.Key))
	require.NoError(t, err, "the flat upload lands at the root")
	flatContent, err := s.Read(ctx, flat.Key)
	require.NoError(t, err)
	require.Equal(t, []byte("txt"), flatContent.Data)
}

// TestSave_RefusesBadSessionIDs pins the foldering jail: the session id
// names a directory component, so anything beyond the store's own 32-hex id
// shape is refused before any filesystem call — no folder, no file, no row.
func TestSave_RefusesBadSessionIDs(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	for _, sessionID := range []string{
		"../../evil",
		"a/b",
		"short",
		"A1B2C3D4E5F6A7B8C9D0E1F2A3B4C5D6",  // uppercase: wrong shape
		"a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6x", // 33 chars
		".",
	} {
		_, err := s.Save(ctx, sessionID, "x.txt", "text/plain", []byte("x"))
		require.ErrorContains(t, err, "refused session id", "session id %q must be refused", sessionID)
	}

	// Nothing landed anywhere in the store root.
	entries, err := os.ReadDir(s.dir)
	require.NoError(t, err)
	require.Empty(t, entries, "refused session ids create nothing")
}

// TestLimitForMime pins the exported lane-cap lookup (add-remote-file-
// transfer design D3): the chunked upload route reserves a declared size
// against exactly the cap the save path enforces, per lane — and every mime
// in no lane (the empty mime included) takes the catch-all file lane.
func TestLimitForMime(t *testing.T) {
	cases := []struct {
		name string
		mime string
		want int64
	}{
		{"image lane", "image/png", MaxImageBytes},
		{"pdf lane", "application/pdf", MaxPDFBytes},
		{"video lane", "video/mp4", MaxVideoBytes},
		{"text lane", "text/plain", MaxTextBytes},
		{"office lane", MimeDOCX, MaxOfficeBytes},
		{"office lane xlsx", MimeXLSX, MaxOfficeBytes},
		{"office lane pptx", MimePPTX, MaxOfficeBytes},
		{"file lane", "application/octet-stream", MaxFileBytes},
		{"file lane for unknown mime", "application/x-weird", MaxFileBytes},
		{"file lane for empty mime", "", MaxFileBytes},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, LimitForMime(tc.mime), "%s must cap at its lane limit", tc.name)
	}
}
