// Package attachments implements the local attachment store (design D5,
// spec chat-attachments "Capability-gated storage"): uploaded files land
// under the attachments directory named by an unguessable capability key,
// their transcript metadata is registered in the store's attachments table,
// and content is served only by key. Raw filesystem paths never cross the
// boundary — the capability key is the only address any caller sees.
package attachments

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store"
)

// Attachment lanes (spec chat-attachments "Attachment selection and limits";
// widened by add-all-file-attachments design D1 with the catch-all file lane):
// the per-message file count cap and each lane's size cap. A mime in no lane
// takes the catch-all file lane.
const (
	// MaxPerMessage caps the attachments one message may carry; enforced on
	// the send path (the runtime), not per upload.
	MaxPerMessage = 4
	// MaxImageBytes caps image/* uploads at 5 MB.
	MaxImageBytes = 5 << 20
	// MaxPDFBytes caps application/pdf uploads at 20 MB.
	MaxPDFBytes = 20 << 20
	// MaxVideoBytes caps video/* uploads at 20 MB.
	MaxVideoBytes = 20 << 20
	// MaxTextBytes caps inline text/* uploads at 1 MB.
	MaxTextBytes = 1 << 20
	// MaxOfficeBytes caps OOXML office-document uploads (.docx, .xlsx,
	// .pptx) at 20 MB — the same cap the knowledge gate and the document
	// engines apply (add-document-editing task 5.5).
	MaxOfficeBytes = 20 << 20
	// MaxFileBytes caps the catch-all file lane (add-all-file-attachments
	// design D1) at 20 MB — the same cap as PDF/video/office, so one "big
	// files" mental model covers them.
	MaxFileBytes = 20 << 20
)

// Lane names the attachment kinds the store accepts.
const (
	LaneImage  = "image"
	LanePDF    = "pdf"
	LaneVideo  = "video"
	LaneText   = "text"
	LaneOffice = "office"
	LaneFile   = "file"
)

// The OOXML office-document MIME types (add-document-editing task 5.5): the
// office lane's members — the modern Word, Excel, and PowerPoint formats.
const (
	MimeDOCX = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	MimeXLSX = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	MimePPTX = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
)

// IsOfficeMime reports whether mime is one of the OOXML office-document
// kinds. The turn path uses it to give office attachments their
// non-multimodal reference note (see turninput.go in internal/agents).
func IsOfficeMime(mime string) bool {
	return mime == MimeDOCX || mime == MimeXLSX || mime == MimePPTX
}

// filePerm is the stored file mode, matching the app layout's private-to-user
// files (internal/config).
const filePerm os.FileMode = 0600

// ErrRejected wraps every upload rejection: oversize or a send over the
// per-message cap. Callers surface the wrapped reason.
var ErrRejected = errors.New("attachment rejected")

// keyShape matches exactly the keys this store issues: 32 lowercase hex
// characters. Anything else is refused before the filesystem is touched, so
// a key can never smuggle a path.
var keyShape = regexp.MustCompile(`^[0-9a-f]{32}$`)

// sessionIDShape matches exactly the session ids the store assigns: the same
// 128-bit hex convention as the capability keys. A session id names the
// upload's folder under the attachments directory (schema v19), so it is
// validated with the same jail discipline as the key itself — anything else
// (traversal, separators, a short or foreign id) is refused before any
// filesystem call.
var sessionIDShape = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Store manages the attachments directory and its registry rows. It is safe
// for concurrent use: every method touches distinct key-derived paths.
type Store struct {
	dir  string
	rows store.AttachmentStore
}

// NewStore returns an attachment store rooting files at dir and registering
// metadata rows through rows (the store's attachments table). The directory
// must exist (the home-layout bootstrap creates it).
func NewStore(dir string, rows store.AttachmentStore) *Store {
	return &Store{dir: dir, rows: rows}
}

// Save stores one upload: the bytes land at <dir>/<key>, or — when the
// upload carries the id of the session it was made from (schema v19) — at
// <dir>/<sessionID>/<key>, and the metadata row is registered under the same
// capability key with that foldering recorded, so Read resolves the path
// from the row. Lane classification and size caps run first — an over-cap
// file is rejected with the reason (spec: rejected WITH a reason), leaving
// nothing behind. An empty sessionID is the flat legacy layout: uploads made
// before any session exists (the fresh-chat composer's send path creates the
// session) and every pre-convention row read back.
func (s *Store) Save(ctx context.Context, sessionID, name, mime string, data []byte) (sessions.Attachment, error) {
	lane, limit, err := laneOf(mime)
	if err != nil {
		return sessions.Attachment{}, err
	}
	if int64(len(data)) > limit {
		return sessions.Attachment{}, fmt.Errorf("%w: %s attachments are limited to %s (got %s)",
			ErrRejected, lane, humanBytes(limit), humanBytes(int64(len(data))))
	}
	if sessionID != "" && !sessionIDShape.MatchString(sessionID) {
		return sessions.Attachment{}, fmt.Errorf("save attachment: refused session id %q", sessionID)
	}

	key, err := newCapabilityKey()
	if err != nil {
		return sessions.Attachment{}, fmt.Errorf("save attachment: %w", err)
	}

	// The file lands first; a registry failure removes it so a saved key
	// always resolves. (The inverse order would orphan a registered key with
	// no content.)
	path := filepath.Join(s.dir, key)
	if sessionID != "" {
		path = filepath.Join(s.dir, sessionID, key)
		// The base directory exists (the home-layout bootstrap creates it);
		// the per-session folder may not yet.
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return sessions.Attachment{}, fmt.Errorf("save attachment: %w", err)
		}
	}
	if err := os.WriteFile(path, data, filePerm); err != nil {
		return sessions.Attachment{}, fmt.Errorf("save attachment: %w", err)
	}
	att := store.Attachment{Key: key, Name: name, Mime: mime, Size: int64(len(data)), SessionID: sessionID}
	if err := s.rows.Put(ctx, att); err != nil {
		_ = os.Remove(path)
		return sessions.Attachment{}, fmt.Errorf("save attachment: %w", err)
	}
	return sessions.Attachment{Key: key, Name: name, Mime: mime, Size: int64(len(data))}, nil
}

// Content is one attachment's stored content: the registry metadata plus the
// raw bytes read from disk.
type Content struct {
	Meta sessions.Attachment
	Data []byte
}

// Read resolves one capability key to its metadata and bytes. An unknown key
// (or anything that is not a key this store issues) is refused; the on-disk
// address is never exposed. The file's folder comes from the row's recorded
// session id (schema v19): a session-scoped upload reads from
// <dir>/<sessionID>/<key>, a flat one (empty session id — the legacy layout
// and session-less uploads) from <dir>/<key>.
func (s *Store) Read(ctx context.Context, key string) (Content, error) {
	if !keyShape.MatchString(key) {
		return Content{}, fmt.Errorf("read attachment: %w", store.ErrNotFound)
	}
	row, err := s.rows.ByKey(ctx, key)
	if err != nil {
		return Content{}, fmt.Errorf("read attachment: %w", err)
	}
	path := filepath.Join(s.dir, key)
	if row.SessionID != "" {
		path = filepath.Join(s.dir, row.SessionID, key)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Content{}, fmt.Errorf("read attachment %s: %w", key, err)
	}
	return Content{
		Meta: sessions.Attachment{Key: row.Key, Name: row.Name, Mime: row.Mime, Size: row.Size},
		Data: data,
	}, nil
}

// Resolve returns the registered metadata for one capability key without
// reading the bytes; the send path validates keys against it. Unknown keys
// are refused.
func (s *Store) Resolve(ctx context.Context, key string) (sessions.Attachment, error) {
	if !keyShape.MatchString(key) {
		return sessions.Attachment{}, fmt.Errorf("resolve attachment: %w", store.ErrNotFound)
	}
	row, err := s.rows.ByKey(ctx, key)
	if err != nil {
		return sessions.Attachment{}, fmt.Errorf("resolve attachment: %w", err)
	}
	return sessions.Attachment{Key: row.Key, Name: row.Name, Mime: row.Mime, Size: row.Size}, nil
}

// laneOf classifies an upload's mime into its lane and size cap (spec
// chat-attachments "Attachment selection and limits"; widened by
// add-document-editing task 5.5 with the OOXML office lane and
// add-all-file-attachments design D1 with the catch-all file lane). Unknown
// mimes — the empty mime included — take the file lane.
func laneOf(mime string) (lane string, limit int64, err error) {
	switch mime {
	case "application/pdf":
		return LanePDF, MaxPDFBytes, nil
	case MimeDOCX, MimeXLSX, MimePPTX:
		return LaneOffice, MaxOfficeBytes, nil
	}
	if prefix, ok := mimePrefix(mime); ok {
		switch prefix {
		case "image/":
			return LaneImage, MaxImageBytes, nil
		case "video/":
			return LaneVideo, MaxVideoBytes, nil
		case "text/":
			return LaneText, MaxTextBytes, nil
		}
	}
	return LaneFile, MaxFileBytes, nil
}

// LimitForMime reports the lane size cap for mime, in bytes (add-remote-file-
// transfer design D3): the same classification laneOf applies on the save
// path, exported so the chunked upload route can reserve a declared size
// against the lane cap before any byte arrives. Unknown mimes — the empty
// mime included — take the catch-all file lane.
func LimitForMime(mime string) int64 {
	if _, limit, err := laneOf(mime); err == nil {
		return limit
	}
	return MaxFileBytes
}

// mimePrefix splits "type/subtype" at the slash.
func mimePrefix(mime string) (string, bool) {
	for i := 0; i < len(mime); i++ {
		if mime[i] == '/' {
			return mime[:i+1], true
		}
	}
	return "", false
}

// humanBytes renders a byte count for rejection reasons.
func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// newCapabilityKey issues one unguessable capability key: 128 bits of random
// hex, the store-assigned id convention.
func newCapabilityKey() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate capability key: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}
