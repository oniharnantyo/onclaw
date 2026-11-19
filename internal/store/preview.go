package store

import "strings"

// The shared shaping behind Session.Preview (chat-session-previews design
// D2): both store implementations derive the preview from the session event
// log at query time — never persisted — and shape the message text through
// DerivePreview so every read carries the identical snippet.

// maxPreviewRunes bounds a session preview's length in runes.
const maxPreviewRunes = 200

// previewEllipsis marks a preview cut at the bound.
const previewEllipsis = "…"

// DerivePreview shapes one persisted message's raw text into a session-row
// preview: whitespace runs and line breaks collapse to single spaces,
// leading and trailing whitespace is trimmed, and text beyond
// maxPreviewRunes runes is cut with a trailing ellipsis — rune-safe, the cut
// never splits a multi-byte character. Whitespace-only text yields "".
func DerivePreview(text string) string {
	collapsed := strings.Join(strings.Fields(text), " ")
	runes := []rune(collapsed)
	if len(runes) <= maxPreviewRunes {
		return collapsed
	}
	return string(runes[:maxPreviewRunes]) + previewEllipsis
}
