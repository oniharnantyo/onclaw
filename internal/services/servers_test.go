package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// newTestServersService returns a servers service over a fresh temporary
// registry file with deterministic ids (gw-01, gw-02, ...) via the
// id-generator seam, so tests can assert exact entries.
func newTestServersService(t *testing.T) *ServersService {
	t.Helper()
	svc := NewServersService(filepath.Join(t.TempDir(), "gateways.json"))
	seq := 0
	svc.newID = func() string {
		seq++
		return fmt.Sprintf("gw-%02d", seq)
	}
	return svc
}

// TestServers_ListSynthesizesLocalFirst proves the Local entry is read-time
// synthesis, not stored state (add-server-switcher design D7.1): a fresh
// registry already lists it first with the canonical shape, and listing
// never touches the disk — the registry file stays absent until the first
// mutation.
func TestServers_ListSynthesizesLocalFirst(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateways.json")
	svc := NewServersService(path)

	entries, err := svc.List(context.Background())
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, LocalID, entries[0].ID)
	require.Equal(t, "Local", entries[0].Name)
	require.Empty(t, entries[0].URL, "Local is the embedded view; it never navigates")
	require.True(t, entries[0].AddedAt.IsZero(), "Local is synthesized, never stored")

	_, err = os.Stat(path)
	require.ErrorIs(t, err, os.ErrNotExist, "List must not create the registry file")
}

// TestServers_AddListRemoveRoundtrip proves the registry CRUD end to end
// (add-server-switcher tasks 1.1/1.4): adds persist in insertion order,
// Local always leads, a fresh service instance re-reads the same file, and
// removal persists too — with the file at 0600 and never containing a
// stored Local row.
func TestServers_AddListRemoveRoundtrip(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gateways.json")
	svc := NewServersService(path)
	seq := 0
	svc.newID = func() string {
		seq++
		return fmt.Sprintf("gw-%02d", seq)
	}

	home, err := svc.Add(ctx, "Home VPS", "https://home.example.com:8443/")
	require.NoError(t, err)
	require.Equal(t, "gw-01", home.ID)
	require.Equal(t, "https://home.example.com:8443", home.URL, "stored as the normalized origin")
	require.False(t, home.AddedAt.IsZero())
	require.Equal(t, time.UTC, home.AddedAt.Location(), "AddedAt is UTC")

	_, err = svc.Add(ctx, "Office box", "http://office.example.com")
	require.NoError(t, err)

	entries, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, entries, 3)
	require.Equal(t, LocalID, entries[0].ID, "Local always leads")
	require.Equal(t, "gw-01", entries[1].ID)
	require.Equal(t, "gw-02", entries[2].ID, "insertion order")

	// The file holds only the stored rows — Local is never written
	// (design D7.1) — and sits at 0600 like the rest of the layout's
	// private files.
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var stored []GatewayEntry
	require.NoError(t, json.Unmarshal(raw, &stored))
	require.Len(t, stored, 2)
	for _, e := range stored {
		require.NotEqual(t, LocalID, e.ID)
	}
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "registry file is private")

	// A fresh instance over the same path reads the same registry.
	reopened := NewServersService(path)
	entries, err = reopened.List(ctx)
	require.NoError(t, err)
	require.Len(t, entries, 3)
	require.Equal(t, "gw-01", entries[1].ID)

	// Removal persists: the remaining row survives a reload, the removed
	// one is gone.
	require.NoError(t, reopened.Remove(ctx, "gw-01"))
	entries, err = reopened.List(ctx)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Equal(t, "gw-02", entries[1].ID)

	again := NewServersService(path)
	entries, err = again.List(ctx)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Equal(t, "gw-02", entries[1].ID, "removal persisted to the file")
}

// TestServers_AddValidation proves the add gates (spec server-switcher
// "adding requires a name and a reachable origin"): a blank name and a
// malformed or non-http URL are refused, and a refused add changes nothing
// — no entry, no file write.
func TestServers_AddValidation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gateways.json")
	svc := NewServersService(path)

	cases := []struct {
		name  string
		title string
		raw   string
	}{
		{"empty name", "", "https://gw.example.com"},
		{"blank name", "   ", "https://gw.example.com"},
		{"invalid URL", "Gateway", "://nope"},
		{"non-http scheme", "Gateway", "ftp://gw.example.com"},
		{"no host", "Gateway", "http:///path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Add(ctx, tc.title, tc.raw)
			require.Error(t, err)

			entries, err := svc.List(ctx)
			require.NoError(t, err)
			require.Len(t, entries, 1, "refused add leaves only Local")

			_, statErr := os.Stat(path)
			require.ErrorIs(t, statErr, os.ErrNotExist, "refused add never writes the file")
		})
	}
}

// TestServers_AddDuplicateOriginRefused proves duplicates key on the
// normalized origin, not the spelling: case, path, query, fragment, and
// default-port variations of an added gateway all refuse with a clear
// error, and the registry keeps exactly one row.
func TestServers_AddDuplicateOriginRefused(t *testing.T) {
	ctx := context.Background()
	svc := newTestServersService(t)

	_, err := svc.Add(ctx, "Home VPS", "https://Home.example.com:8443/panel")
	require.NoError(t, err)

	cases := []struct {
		name  string
		title string
		raw   string
	}{
		{"same origin", "Second name", "https://home.example.com:8443"},
		{"case-insensitive host", "Third name", "https://HOME.EXAMPLE.COM:8443"},
		{"path, query, fragment stripped", "Fourth name", "https://home.example.com:8443/x?y=1#z"},
		{"another name, same origin", "Fifth name", "https://home.example.com:8443"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Add(ctx, tc.title, tc.raw)
			require.Error(t, err)
			require.Contains(t, err.Error(), "already added", "the duplicate error names the conflict")
		})
	}

	entries, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, entries, 2, "Local plus exactly one stored row")
}

// TestServers_RemoveRefusesLocal proves the Local invariant (spec
// server-switcher "Local entry cannot be removed"): removing the synthesized
// entry errors and the Local row survives.
func TestServers_RemoveRefusesLocal(t *testing.T) {
	ctx := context.Background()
	svc := newTestServersService(t)

	_, err := svc.Add(ctx, "Home VPS", "https://home.example.com")
	require.NoError(t, err)

	err = svc.Remove(ctx, LocalID)
	require.Error(t, err)
	require.Contains(t, err.Error(), "Local workspace cannot be removed")

	entries, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, entries, 2, "Local survives the refused removal")
	require.Equal(t, LocalID, entries[0].ID)
}

// TestServers_RemoveUnknownID proves an absent id errors rather than
// silently succeeding.
func TestServers_RemoveUnknownID(t *testing.T) {
	ctx := context.Background()
	svc := newTestServersService(t)

	err := svc.Remove(ctx, "gw-does-not-exist")
	require.Error(t, err)
	require.Contains(t, err.Error(), "not found")
}

// TestServers_NormalizeGatewayOrigin is the normalizer's table
// (add-server-switcher tasks 1.1): origins keep scheme, lowercased host,
// and a non-default port; path, query, and fragment strip; default ports
// collapse; userinfo, non-http schemes, and unusable URLs refuse.
func TestServers_NormalizeGatewayOrigin(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
		err  bool
	}{
		{"https origin", "https://gw.example.com", "https://gw.example.com", false},
		{"http with port", "http://gw.example.com:8080", "http://gw.example.com:8080", false},
		{"https default port stripped", "https://gw.example.com:443", "https://gw.example.com", false},
		{"http default port stripped", "http://gw.example.com:80", "http://gw.example.com", false},
		{"userinfo refused", "http://user:secret@gw.example.com", "", true},
		{"path query fragment stripped", "http://gw.example.com/a/b?c=1#d", "http://gw.example.com", false},
		{"host lowercased", "https://GW.Example.COM:9443", "https://gw.example.com:9443", false},
		{"surrounding space trimmed", "  https://gw.example.com  ", "https://gw.example.com", false},
		{"ipv6 with port", "http://[::1]:9000/", "http://[::1]:9000", false},
		{"ipv6 default port stripped", "http://[::1]:80/", "http://[::1]", false},
		{"trailing slash stripped", "https://gw.example.com/", "https://gw.example.com", false},
		{"ftp refused", "ftp://gw.example.com", "", true},
		{"custom scheme refused", "buddies://connect?url=x", "", true},
		{"no scheme refused", "gw.example.com", "", true},
		{"no host refused", "http:///path", "", true},
		{"garbage refused", "://nope", "", true},
		{"empty refused", "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeGatewayOrigin(tc.raw)
			if tc.err {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

// probeChallengeHandler returns an httptest handler on /v1/challenge that
// asserts the probe's request shape — POST, the pairing contract's path, a
// well-formed random key — and answers with status. It records the decoded
// body for the test's own assertions.
func probeChallengeHandler(t *testing.T, status int, seen *struct {
	Method  string
	Path    string
	Body    string
	Curve   string
	Key     string
	Headers http.Header
}) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Method = r.Method
		seen.Path = r.URL.Path
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		seen.Body = string(body)
		seen.Headers = r.Header

		var payload struct {
			PublicKey string `json:"publicKey"`
			Curve     string `json:"curve"`
		}
		require.NoError(t, json.Unmarshal([]byte(seen.Body), &payload))
		seen.Curve = payload.Curve
		seen.Key = payload.PublicKey

		w.WriteHeader(status)
	})
}

// TestServers_ProbeAlive proves the probe reads any HTTP answer as alive
// (add-server-switcher design D7.3): the request hits /v1/challenge with a
// JSON body carrying an ed25519 curve and a fresh 32-byte base64 key —
// throwaway material, not a credential — and 401, the pairing contract's
// normal answer for an unknown key, is as alive as 200.
func TestServers_ProbeAlive(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
	}{
		{"200 ok", http.StatusOK},
		{"401 unknown key is the normal answer", http.StatusUnauthorized},
		{"500 still proves liveness", http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen := &struct {
				Method  string
				Path    string
				Body    string
				Curve   string
				Key     string
				Headers http.Header
			}{}
			srv := httptest.NewServer(probeChallengeHandler(t, tc.status, seen))
			defer srv.Close()

			svc := newTestServersService(t)
			res, err := svc.Probe(context.Background(), srv.URL+"/ignored/path")
			require.NoError(t, err)
			require.True(t, res.Alive)
			require.Equal(t, tc.status, res.Status)

			require.Equal(t, http.MethodPost, seen.Method)
			require.Equal(t, "/v1/challenge", seen.Path, "the probe targets the pairing contract's unauthenticated surface")
			require.Equal(t, "ed25519", seen.Curve)
			key, err := base64.StdEncoding.DecodeString(seen.Key)
			require.NoError(t, err, "the probe key is standard base64")
			require.Len(t, key, 32, "the probe key is a 32-byte throwaway")
			require.Contains(t, seen.Headers.Get("Content-Type"), "application/json")
		})
	}
}

// TestServers_ProbeUnreachable proves unreachable is a result, not an error
// (design D7.3): a dead address answers Alive=false, Status=0, nil error,
// so the connect form renders the failure inline.
func TestServers_ProbeUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close() // the port is now closed; nothing answers there

	svc := newTestServersService(t)
	res, err := svc.Probe(context.Background(), url)
	require.NoError(t, err)
	require.False(t, res.Alive)
	require.Zero(t, res.Status)
}

// TestServers_ProbeInvalidURL proves an unusable address errors instead of
// probing: the normalizer gates the probe the same way it gates Add.
func TestServers_ProbeInvalidURL(t *testing.T) {
	svc := newTestServersService(t)
	_, err := svc.Probe(context.Background(), "ftp://gw.example.com")
	require.Error(t, err)
}

// TestServers_OpenNavigates proves the navigation contract (add-server-
// switcher tasks 1.3, design D7.4): Local navigates home, a stored entry
// navigates to its origin, an unknown id errors without navigating, and a
// nil navigator — the server build — errors as unavailable on this host.
// Nothing here touches the gateway: the tray keeps running regardless of
// the visible workspace.
func TestServers_OpenNavigates(t *testing.T) {
	ctx := context.Background()
	svc := newTestServersService(t)

	home, err := svc.Add(ctx, "Home VPS", "https://home.example.com:8443")
	require.NoError(t, err)

	var targets []string
	svc.SetNavigator(func(target string) { targets = append(targets, target) })

	require.NoError(t, svc.Open(ctx, LocalID))
	require.NoError(t, svc.Open(ctx, home.ID))
	require.Equal(t, []string{"/", "https://home.example.com:8443"}, targets)

	err = svc.Open(ctx, "gw-does-not-exist")
	require.Error(t, err)
	require.Len(t, targets, 2, "an unknown id never navigates")

	// The server build injects no navigator: Open fails there.
	bare := newTestServersService(t)
	err = bare.Open(ctx, LocalID)
	require.Error(t, err)
	require.Contains(t, err.Error(), "navigation is unavailable")
}

// TestServers_PendingConnectSlot proves the deep-link prefill slot
// (add-server-switcher design D4, tasks 3.1): take on an empty slot finds
// nothing, take is fetch-and-clear, and a later link overwrites the
// earlier one — intake never queues.
func TestServers_PendingConnectSlot(t *testing.T) {
	svc := newTestServersService(t)

	_, ok := svc.TakePendingConnect()
	require.False(t, ok, "an empty slot yields nothing")

	svc.SetPendingConnect(ConnectLink{URL: "https://first.example.com", Name: "First"})
	svc.SetPendingConnect(ConnectLink{URL: "https://second.example.com", Name: "Second"})

	link, ok := svc.TakePendingConnect()
	require.True(t, ok)
	require.Equal(t, "https://second.example.com", link.URL, "the latest link wins")
	require.Equal(t, "Second", link.Name)

	_, ok = svc.TakePendingConnect()
	require.False(t, ok, "take clears the slot")
}

// TestServers_SubscribeFiresOnChangesOnly proves subscription semantics
// (tasks 1.1): Add and Remove — the only registry changes — fire every
// subscriber; reads, probes, slot operations, and refused mutations stay
// silent. Callbacks run on the caller's goroutine, so the counter is
// readable right after the mutation returns.
func TestServers_SubscribeFiresOnChangesOnly(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	svc := newTestServersService(t)
	var first, second int
	svc.Subscribe(func() { first++ })
	svc.Subscribe(func() { second++ })

	added, err := svc.Add(ctx, "Home VPS", srv.URL)
	require.NoError(t, err)
	require.Equal(t, 1, first, "Add fires")
	require.Equal(t, 1, second, "every subscriber fires")

	// Refused mutations change nothing, so they never fire either.
	_, err = svc.Add(ctx, "", srv.URL)
	require.Error(t, err)
	_, err = svc.Add(ctx, "Dup", added.URL)
	require.Error(t, err)
	require.Equal(t, 1, first, "refused adds never fire")

	require.NoError(t, svc.Remove(ctx, added.ID))
	require.Equal(t, 2, first, "Remove fires")

	err = svc.Remove(ctx, LocalID)
	require.Error(t, err)
	err = svc.Remove(ctx, "gw-does-not-exist")
	require.Error(t, err)
	require.Equal(t, 2, first, "refused removals never fire")
	require.Equal(t, 2, second)

	// Everything else stays silent.
	_, err = svc.List(ctx)
	require.NoError(t, err)
	_, err = svc.Probe(ctx, srv.URL)
	require.NoError(t, err)
	svc.SetPendingConnect(ConnectLink{URL: srv.URL})
	_, _ = svc.TakePendingConnect()
	_ = svc.Open(ctx, LocalID)
	require.Equal(t, 2, first, "reads and slot operations never fire")
	require.Equal(t, 2, second)
}

// TestServers_SetClientActions proves the per-gateway client-actions master
// switch (add-client-takeover tasks 1.3/design D2): the Local id refuses,
// an unknown id errors, a successful flip persists through a reload and
// fires the bridge hook with (id, on), and a flip's List view carries the
// field so the picker reflects it.
func TestServers_SetClientActions(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gateways.json")
	svc := NewServersService(path)

	home, err := svc.Add(ctx, "Home VPS", "https://home.example.com")
	require.NoError(t, err)

	var hooks []string
	record := func(id string, on bool) {
		hooks = append(hooks, fmt.Sprintf("%s=%v", id, on))
	}
	svc.SetOnClientActionsChanged(record)

	// The Local entry is never a bridge caller: the flip refuses and the
	// hook stays silent.
	err = svc.SetClientActions(ctx, LocalID, true)
	require.Error(t, err)
	require.Contains(t, err.Error(), "Local workspace has no client-actions switch")

	// An unknown id errors too.
	err = svc.SetClientActions(ctx, "gw-does-not-exist", true)
	require.Error(t, err)
	require.Contains(t, err.Error(), "not found")
	require.Empty(t, hooks, "refused flips never fire the hook")

	// The stored entry flips on: persisted, hooked with (id, true), and
	// visible through List (the picker's read path).
	require.NoError(t, svc.SetClientActions(ctx, home.ID, true))
	require.Equal(t, []string{home.ID + "=true"}, hooks)

	entries, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.True(t, entries[1].ClientActions, "List reflects the enabled switch")

	// The flip survives a reload from the file: the default-off invariant
	// only holds until someone turns it on.
	reopened := NewServersService(path)
	require.True(t, reopened.ClientActionsEnabled(home.ID), "the switch persisted")

	// Flipping back off fires the hook with on=false.
	reopened.SetOnClientActionsChanged(record)
	require.NoError(t, reopened.SetClientActions(ctx, home.ID, false))
	require.Equal(t, []string{home.ID + "=true", home.ID + "=false"}, hooks)

	entries, err = reopened.List(ctx)
	require.NoError(t, err)
	require.False(t, entries[1].ClientActions, "List reflects the disabled switch")
}

// TestServers_SetClientActionsRollback proves a failed save rolls the flip
// back so memory matches the unchanged disk — a persisted-refused state
// would silently enable or disable a gateway's bridge.
func TestServers_SetClientActionsRollback(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "gateways.json")
	svc := NewServersService(path)

	home, err := svc.Add(ctx, "Home VPS", "https://home.example.com")
	require.NoError(t, err)
	require.NoError(t, svc.SetClientActions(ctx, home.ID, true))

	// Break the save: turn the gateways file into a directory so the write
	// fails and the flip cannot persist.
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Mkdir(path, 0o700))

	err = svc.SetClientActions(ctx, home.ID, false)
	require.Error(t, err)

	entries, err := svc.List(ctx)
	require.NoError(t, err)
	require.True(t, entries[1].ClientActions, "the refused flip left memory on the stored state")
}

// TestServers_ClientActionsEnabled proves the bridge's read (add-client-
// takeover task 1.3): Local and unknown ids are never bridge callers and
// read false; only a persisted on-switch reads true.
func TestServers_ClientActionsEnabled(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gateways.json")
	svc := NewServersService(path)

	// Local: false even before anything is stored.
	require.False(t, svc.ClientActionsEnabled(LocalID))

	// Unknown: false, never an error.
	require.False(t, svc.ClientActionsEnabled("gw-does-not-exist"))

	home, err := svc.Add(ctx, "Home VPS", "https://home.example.com")
	require.NoError(t, err)

	// Default off: the field is absent in fresh rows.
	require.False(t, svc.ClientActionsEnabled(home.ID))

	require.NoError(t, svc.SetClientActions(ctx, home.ID, true))
	require.True(t, svc.ClientActionsEnabled(home.ID))

	require.NoError(t, svc.SetClientActions(ctx, home.ID, false))
	require.False(t, svc.ClientActionsEnabled(home.ID))
}

// window-frame store's precedent): a missing and a corrupt registry both
// load as empty, and the next Add rewrites a valid file over the corrupt
// one.
func TestServers_ToleratesMissingAndCorruptFile(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gateways.json")

	// Missing: an empty registry, no crash.
	fresh := NewServersService(path)
	entries, err := fresh.List(ctx)
	require.NoError(t, err)
	require.Len(t, entries, 1)

	// Corrupt: still an empty registry.
	require.NoError(t, os.WriteFile(path, []byte("{not json"), 0o600))
	corrupt := NewServersService(path)
	entries, err = corrupt.List(ctx)
	require.NoError(t, err)
	require.Len(t, entries, 1, "corrupt file reads as empty, never crashes")

	// Recovery: the next mutation rewrites a valid registry.
	_, err = corrupt.Add(ctx, "Home VPS", "https://home.example.com")
	require.NoError(t, err)
	recovered := NewServersService(path)
	entries, err = recovered.List(ctx)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Equal(t, "Home VPS", entries[1].Name)
}
