package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// LocalID is the synthesized Local entry's id: the embedded in-process view
// of this machine's own gateway (add-server-switcher design D2). It is
// never written to the registry file and never removable (spec: "Local
// entry cannot be removed").
const LocalID = "local"

// GatewayEntry is one picker row: a stored remote gateway, or the
// synthesized Local entry (add-server-switcher design D7.1 — the registry
// lives in Go because the webview can show a remote origin, whose bundle
// then reaches only that origin's bindings, so a localStorage registry
// would be unreadable exactly when the picker is needed).
type GatewayEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// URL is the normalized origin (scheme://host[:port]) the webview
	// navigates to; empty for the Local entry, which is the embedded view
	// and never navigates.
	URL string `json:"url"`
	// ClientActions is the per-gateway master switch of the client action
	// bridge (add-client-takeover design D2): when true the shell will
	// accept this gateway's enumerated client actions (takeover launch +
	// cookie harvest) after per-action consent. Default off — the field is
	// absent in existing registry files and absent reads as off, so old
	// gateways.json files load unchanged.
	ClientActions bool `json:"clientActions,omitempty"`
	// AddedAt is when the entry was registered; zero for Local, which is
	// synthesized at read time and never stored.
	AddedAt time.Time `json:"addedAt"`
}

// ProbeResult is one reachability answer: Alive with the HTTP status when
// any response came back, dead otherwise (add-server-switcher design D7.3 —
// unreachable is a result, not an error, so the connect form can render the
// failure inline without an error channel).
type ProbeResult struct {
	Alive bool `json:"alive"`
	// Status is the HTTP status when alive; 0 otherwise. Any status — 401
	// included — proves a live buddies pairing surface.
	Status int `json:"status"`
}

// ConnectLink is the {url, name} pair parsed from a buddies://connect deep
// link (add-server-switcher design D4): the connect form's prefill. Links
// carry no secrets — there is no credential field to fill, so none exists
// here.
type ConnectLink struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

// probeTimeout bounds one probe's HTTP round-trip: a remote gateway that
// cannot answer within five seconds is unreachable for picker purposes.
const probeTimeout = 5 * time.Second

// ServersService is the bound gateway-registry service (add-server-switcher
// tasks 1.1, design D7): the picker's list/add/remove over a small JSON
// file in the app layout root, the pre-save reachability probe, the
// navigator seam for workspace switching, the deep link's pending-connect
// slot, and change subscription. The registry is desktop-relevant only — it
// is constructed in Assemble on both hosts, but only the desktop build
// binds and navigates it (D7.4).
//
// Concurrency: one mutex guards the registry state, the pending slot, the
// navigator, the subscriber list, and the client-actions hook. Subscribe
// callbacks are invoked outside the lock, so a subscriber may call back into
// the service (TakePendingConnect included) without deadlocking.
type ServersService struct {
	mu      sync.Mutex
	path    string
	entries []GatewayEntry
	// navigator is the host's window-navigation seam (main.go injects
	// window.SetURL). The server build injects nothing and Open fails —
	// the web picker is desktop-gated anyway (design D7.4).
	navigator func(target string)
	// clientActionsChanged is the bridge hook (add-client-takeover task 1.3):
	// main.go registers it so a switch change reaches the client bridge the
	// moment it happens — withdrawal must be immediate (spec: switch-off
	// refuses even in-flight requests). Nil until registered.
	clientActionsChanged func(id string, on bool)
	// pending is the deep-link intake's single overwrite slot; nil when
	// empty. TakePendingConnect fetch-and-clears it.
	pending *ConnectLink
	// subscribers fire after Add and Remove only; reads and probes are not
	// changes.
	subscribers []func()
	// newID is the id-generator seam: crypto/rand by default, swappable in
	// tests for deterministic ids. Construction-time configuration — not
	// guarded by the mutex.
	newID func() string
}

// NewServersService returns the servers service over the JSON registry at
// path (the layout root's gateways.json, written 0600). A missing or
// corrupt file loads as an empty registry — the window frame store's
// tolerance precedent (internal/desktop): a broken file must never keep the
// app from starting.
func NewServersService(path string) *ServersService {
	s := &ServersService{path: path, newID: cryptoRandID}
	s.entries = loadGateways(path)
	return s
}

// loadGateways reads the registry file, reporting empty on any failure:
// missing, unreadable, and corrupt JSON all read as "no gateways added
// yet", never an error at boot.
func loadGateways(path string) []GatewayEntry {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var entries []GatewayEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil
	}
	return entries
}

// List returns every picker entry: the synthesized Local first — the
// embedded in-process view, present even in a fresh registry — followed by
// the stored remote gateways in insertion order. Local is synthesized at
// read time and never written to the file (design D7.1: never stored,
// never removable).
func (s *ServersService) List(_ context.Context) ([]GatewayEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]GatewayEntry, 0, len(s.entries)+1)
	out = append(out, GatewayEntry{ID: LocalID, Name: "Local"})
	out = append(out, s.entries...)
	return out, nil
}

// Add registers one remote gateway: the name is trimmed and required, the
// URL normalized to an origin, duplicates by origin refused (a second name
// for the same gateway would only fork the picker), then persisted and
// announced to subscribers. Returns the stored entry.
func (s *ServersService) Add(_ context.Context, name, rawURL string) (GatewayEntry, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return GatewayEntry{}, errors.New("gateway name is required")
	}
	origin, err := NormalizeGatewayOrigin(rawURL)
	if err != nil {
		return GatewayEntry{}, fmt.Errorf("invalid gateway URL %q: %w", rawURL, err)
	}

	s.mu.Lock()
	if dup := s.byOriginLocked(origin); dup != nil {
		s.mu.Unlock()
		return GatewayEntry{}, fmt.Errorf("gateway %s is already added as %q", origin, dup.Name)
	}
	entry := GatewayEntry{ID: s.newID(), Name: name, URL: origin, AddedAt: time.Now().UTC()}
	s.entries = append(s.entries, entry)
	if err := s.saveLocked(); err != nil {
		// Roll the append back so memory matches the (unchanged) disk.
		s.entries = s.entries[:len(s.entries)-1]
		s.mu.Unlock()
		return GatewayEntry{}, fmt.Errorf("save gateway registry: %w", err)
	}
	subs := slices.Clone(s.subscribers)
	s.mu.Unlock()

	fireAll(subs)
	return entry, nil
}

// Remove deletes one stored gateway entry. The Local entry is refused (it
// is not a stored row — there is nothing to delete; spec: "Local entry
// cannot be removed"), an unknown id errors, and a successful removal
// persists and announces to subscribers. Removal is local-only (design
// D5): the remote gateway keeps running and serving its other devices.
func (s *ServersService) Remove(_ context.Context, id string) error {
	if id == LocalID {
		return errors.New("the Local workspace cannot be removed")
	}

	s.mu.Lock()
	idx := slices.IndexFunc(s.entries, func(e GatewayEntry) bool { return e.ID == id })
	if idx < 0 {
		s.mu.Unlock()
		return fmt.Errorf("gateway %s not found", id)
	}
	removed := s.entries[idx]
	s.entries = slices.Delete(s.entries, idx, idx+1)
	if err := s.saveLocked(); err != nil {
		// Restore so memory matches the (unchanged) disk.
		s.entries = slices.Insert(s.entries, idx, removed)
		s.mu.Unlock()
		return fmt.Errorf("save gateway registry: %w", err)
	}
	subs := slices.Clone(s.subscribers)
	s.mu.Unlock()

	fireAll(subs)
	return nil
}

// Probe answers whether a buddies gateway is reachable at rawURL (design
// D7.3): it POSTs to the pairing contract's one unauthenticated surface,
// /v1/challenge, with a well-formed random key. Any HTTP response — 401 is
// the pairing contract's normal answer for an unknown key — proves a live
// pairing surface; a transport failure or timeout reads as not alive with
// no error, because unreachable is a result the connect form renders, not
// a failure to escalate.
//
// The probe never sends credentials: the body's key is freshly random
// garbage the remote cannot match to any device, so it proves nothing and
// unlocks nothing — it only gives the request the shape the pairing
// contract expects. The client is built per call with no cookie jar, so no
// state can leak between probes.
func (s *ServersService) Probe(ctx context.Context, rawURL string) (ProbeResult, error) {
	origin, err := NormalizeGatewayOrigin(rawURL)
	if err != nil {
		return ProbeResult{}, fmt.Errorf("invalid gateway URL %q: %w", rawURL, err)
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key) // crypto/rand does not fail on the supported platforms
	body, err := json.Marshal(map[string]string{
		"publicKey": base64.StdEncoding.EncodeToString(key),
		"curve":     "ed25519",
	})
	if err != nil {
		return ProbeResult{}, fmt.Errorf("encode probe body: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/v1/challenge", bytes.NewReader(body))
	if err != nil {
		return ProbeResult{}, fmt.Errorf("build probe request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: probeTimeout}
	resp, err := client.Do(req)
	if err != nil {
		// Transport failure, timeout, or canceled context: unreachable.
		return ProbeResult{Alive: false, Status: 0}, nil
	}
	defer resp.Body.Close()
	return ProbeResult{Alive: true, Status: resp.StatusCode}, nil
}

// Open switches the visible workspace: Local navigates home ("/"), a
// stored entry navigates to its origin, and an unknown id errors. Without
// an injected navigator — the server build, which has no window — it
// errors; the web picker is desktop-gated, so this never fires in practice
// (design D7.4).
//
// Open never touches the gateway lifecycle: the local gateway keeps
// running under the tray no matter which workspace is on screen —
// switching view never switches execution (spec: "Tray lifetime is
// independent of the visible workspace").
func (s *ServersService) Open(_ context.Context, id string) error {
	var target string
	if id == LocalID {
		target = "/"
	} else {
		s.mu.Lock()
		idx := slices.IndexFunc(s.entries, func(e GatewayEntry) bool { return e.ID == id })
		if idx < 0 {
			s.mu.Unlock()
			return fmt.Errorf("gateway %s not found", id)
		}
		target = s.entries[idx].URL
		s.mu.Unlock()
	}
	if s.navigator == nil {
		return errors.New("navigation is unavailable on this host")
	}
	s.navigator(target)
	return nil
}

// SetNavigator injects the window-navigation seam (main.go passes
// window.SetURL). The server build never calls it, leaving Open to fail
// with the unavailable-on-this-host error.
func (s *ServersService) SetNavigator(fn func(target string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.navigator = fn
}

// SetClientActions flips the client-actions master switch of one stored
// gateway (add-client-takeover design D2). The Local entry is refused — the
// Local workspace is not a bridge caller (takeover there uses the host path)
// — and an unknown id errors. A successful flip persists and notifies the
// bridge hook registered with SetOnClientActionsChanged, so withdrawal is
// immediate.
func (s *ServersService) SetClientActions(_ context.Context, id string, on bool) error {
	if id == LocalID {
		return errors.New("the Local workspace has no client-actions switch")
	}

	s.mu.Lock()
	idx := slices.IndexFunc(s.entries, func(e GatewayEntry) bool { return e.ID == id })
	if idx < 0 {
		s.mu.Unlock()
		return fmt.Errorf("gateway %s not found", id)
	}
	s.entries[idx].ClientActions = on
	hook := s.clientActionsChanged
	if err := s.saveLocked(); err != nil {
		// Roll the flip back so memory matches the (unchanged) disk.
		s.entries[idx].ClientActions = !on
		s.mu.Unlock()
		return fmt.Errorf("save gateway registry: %w", err)
	}
	s.mu.Unlock()

	// Fired outside the lock, like the subscribers, so the bridge may call
	// back into the service (ClientActionsEnabled) without deadlocking.
	if hook != nil {
		hook(id, on)
	}
	return nil
}

// ClientActionsEnabled reports whether the client-actions switch is on for
// the entry with the given id. The Local entry and unknown ids report false:
// they are never bridge callers (add-client-takeover design D1/D2).
func (s *ServersService) ClientActionsEnabled(id string) bool {
	if id == LocalID {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := slices.IndexFunc(s.entries, func(e GatewayEntry) bool { return e.ID == id })
	return idx >= 0 && s.entries[idx].ClientActions
}

// SetOnClientActionsChanged registers the single bridge hook fired after a
// successful SetClientActions flip, on the flip caller's goroutine and
// outside the lock. The pickers read the entry through the normal List path;
// only the immediate-withdrawal consumer needs the push.
func (s *ServersService) SetOnClientActionsChanged(fn func(id string, on bool)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clientActionsChanged = fn
}

// SetPendingConnect stores the deep link's prefill, overwriting whatever
// was pending: the latest link wins, and intake never queues.
func (s *ServersService) SetPendingConnect(link ConnectLink) {
	s.mu.Lock()
	defer s.mu.Unlock()
	linkCopy := link
	s.pending = &linkCopy
}

// TakePendingConnect fetch-and-clears the pending connect link: the picker
// consumes it once at init (or on the announce event) and any later read
// finds the slot empty.
func (s *ServersService) TakePendingConnect() (ConnectLink, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return ConnectLink{}, false
	}
	link := *s.pending
	s.pending = nil
	return link, true
}

// Subscribe registers a callback fired after Add and Remove — the only
// operations that change the registry — so the picker can refetch.
// Callbacks run on the caller's goroutine, synchronously inside Add/Remove,
// and must not block; they may call back into the service (the lock is
// released before they fire).
func (s *ServersService) Subscribe(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subscribers = append(s.subscribers, fn)
}

// byOriginLocked returns the stored entry with the given origin, or nil.
func (s *ServersService) byOriginLocked(origin string) *GatewayEntry {
	idx := slices.IndexFunc(s.entries, func(e GatewayEntry) bool { return e.URL == origin })
	if idx < 0 {
		return nil
	}
	return &s.entries[idx]
}

// saveLocked writes the registry file, creating its directory when needed.
// The file is tiny, so a plain create-or-truncate write at 0600 is the
// whole persistence story — no journal, no fsync dance.
func (s *ServersService) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("create gateways directory: %w", err)
	}
	data, err := json.MarshalIndent(s.entries, "", "  ")
	if err != nil {
		return fmt.Errorf("encode gateway registry: %w", err)
	}
	if err := os.WriteFile(s.path, data, 0o600); err != nil {
		return fmt.Errorf("write gateway registry: %w", err)
	}
	return nil
}

// fireAll invokes every subscriber in registration order.
func fireAll(fns []func()) {
	for _, fn := range fns {
		fn()
	}
}

// cryptoRandID returns a fresh 16-hex-char entry id from crypto/rand: ids
// are opaque, collision-unlikely, and carry no ordering meaning — insertion
// order lives in the array itself.
func cryptoRandID() string {
	var b [8]byte
	_, _ = rand.Read(b[:]) // crypto/rand does not fail on the supported platforms
	return hex.EncodeToString(b[:])
}

// NormalizeGatewayOrigin reduces a user-supplied gateway URL to its origin:
// scheme plus lowercased host and a non-default port, with path, query, and
// fragment stripped (design D7.1 — entries are origins, because the webview
// navigates to the origin and the remote's per-origin state hangs off
// exactly that). Only http and https are accepted; default ports (80/443)
// are omitted so they never fork entries. A URL carrying userinfo is
// refused, never stripped: a gateway origin with embedded credentials is
// never valid (design D4 — the deeplink parser's rule; the two origin
// normalizers mirror each other and must stay in sync).
func NormalizeGatewayOrigin(rawURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", fmt.Errorf("parse URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("scheme %q is not http or https", u.Scheme)
	}
	if u.User != nil {
		// Embedded credentials are refused outright, not laundered into a
		// clean origin — the deeplink parser's rule (design D4), mirrored
		// here so both intake paths share one semantics.
		return "", errors.New("gateway origin must not carry credentials")
	}
	if u.Hostname() == "" {
		return "", errors.New("URL has no host")
	}
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		// IPv6 literal: Hostname strips the brackets, the origin needs
		// them back.
		host = "[" + host + "]"
	}
	port := u.Port()
	defaultPort := (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443")
	if port != "" && !defaultPort {
		host += ":" + port
	}
	return u.Scheme + "://" + host, nil
}
