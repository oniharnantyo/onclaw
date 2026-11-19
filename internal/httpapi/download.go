package httpapi

import (
	"encoding/base64"
	"mime"
	"net/http"
	"strconv"
)

// The download routes (add-remote-file-transfer spec "Jailed download
// route"): bytes are served only through the backends' own jailed reads —
// by capability key, by workspace-relative path, by plain artifact name, and
// by knowledge id. Every failure is the same fixed 404: an unknown key, a
// traversal attempt, a jail escape, or an unknown agent are
// indistinguishable on the wire, and no filesystem detail ever crosses the
// boundary (design D6). The raw bytes travel base64 from the services and
// are decoded here for serving.

// handleAttachment serves one stored attachment by capability key: the
// stored mime, the stored byte size, and the stored name as the download
// filename. The attachment store refuses malformed or unknown keys before
// anything is read; this route collapses every refusal into the fixed 404.
func (h *Handler) handleAttachment(w http.ResponseWriter, r *http.Request, key string) {
	content, err := h.chat.AttachmentContent(r.Context(), key)
	if err != nil {
		notFound(w)
		return
	}
	h.serveContent(w, content.Mime, content.Name, content.Data)
}

// handleWorkspace serves one jailed workspace file read (design D8 of the
// workspace preview, reused): the query's path is workspace-relative, and
// the backend refuses traversal, absolute paths, and symlink escapes before
// the open. A refusal and an unknown agent are the same fixed 404.
func (h *Handler) handleWorkspace(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	content, err := h.chat.WorkspaceFileBinary(r.Context(), q.Get("agentID"), q.Get("path"))
	if err != nil {
		notFound(w)
		return
	}
	h.serveContent(w, content.Mime, "", content.Data)
}

// handleArtifact serves one generated document by its plain name (design
// D5): the Save-As degradation path on hosts without a native save dialog.
// The backend applies the same plain-basename and session-id jails as every
// other generated-document read; refusals are the fixed 404.
func (h *Handler) handleArtifact(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	content, err := h.chat.GeneratedDocumentContent(r.Context(), q.Get("agentID"), q.Get("sessionID"), q.Get("name"))
	if err != nil {
		notFound(w)
		return
	}
	h.serveContent(w, content.Mime, content.Name, content.Data)
}

// handleKnowledge serves one cataloged knowledge document's bytes as
// application/octet-stream: the catalog metadata the frontend holds types
// the blob on its side, so the route never guesses a content type.
func (h *Handler) handleKnowledge(w http.ResponseWriter, r *http.Request, id string) {
	data, err := h.knowledge.Content(r.Context(), id)
	if err != nil {
		notFound(w)
		return
	}
	h.serveContent(w, "application/octet-stream", "", data)
}

// serveContent decodes one backend payload and writes the bytes with the
// given content type and, when a filename is set, an attachment
// Content-Disposition carrying it (FormatMediaType quotes the name, so no
// header injection through a stored name). A decode failure is the fixed
// 404: a malformed payload never leaks and never serves.
func (h *Handler) serveContent(w http.ResponseWriter, contentType, filename, b64 string) {
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		notFound(w)
		return
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	header := w.Header()
	header.Set("Content-Type", contentType)
	header.Set("Content-Length", strconv.Itoa(len(data)))
	if filename != "" {
		header.Set("Content-Disposition", contentDisposition(filename))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// contentDisposition renders the attachment filename (spec: `filename="<stored
// name>"`). A plain printable name goes out literally quoted; anything a
// quoted-string cannot carry (non-ASCII, quote, backslash) falls back to the
// RFC-correct renderer, so a stored name can never break the header.
func contentDisposition(filename string) string {
	if plainQuotedToken(filename) {
		return `attachment; filename="` + filename + `"`
	}
	return mime.FormatMediaType("attachment", map[string]string{"filename": filename})
}

// plainQuotedToken reports whether s fits a quoted-string verbatim.
func plainQuotedToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c > 0x7e || c == '"' || c == '\\' {
			return false
		}
	}
	return true
}
