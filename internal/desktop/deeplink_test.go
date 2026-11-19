package desktop

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseConnectLink(t *testing.T) {
	tests := []struct {
		name   string
		raw    string
		want   ConnectLink
		wantOK bool
	}{
		{
			name:   "happy path with encoded url and name",
			raw:    "buddies://connect?url=https%3A%2F%2Fgw.example.com%3A8443%2F&name=Home%20Gateway",
			want:   ConnectLink{URL: "https://gw.example.com:8443", Name: "Home Gateway"},
			wantOK: true,
		},
		{
			name:   "scheme and host are case-insensitive",
			raw:    "BUDDIES://CONNECT?url=HTTPS%3A%2F%2Fgw.example.com",
			want:   ConnectLink{URL: "https://gw.example.com"},
			wantOK: true,
		},
		{
			name:   "host other than connect is refused",
			raw:    "buddies://evil.example.com?url=https%3A%2F%2Fgw.example.com",
			wantOK: false,
		},
		{
			name:   "wrong scheme is refused",
			raw:    "https://connect?url=https%3A%2F%2Fgw.example.com",
			wantOK: false,
		},
		{
			name:   "authority-less form (no //) is refused",
			raw:    "buddies:connect?url=https%3A%2F%2Fgw.example.com",
			wantOK: false,
		},
		{
			name:   "missing url parameter is refused",
			raw:    "buddies://connect?name=Gw",
			wantOK: false,
		},
		{
			name:   "empty url parameter is refused",
			raw:    "buddies://connect?url=&name=Gw",
			wantOK: false,
		},
		{
			name:   "nested buddies url parameter is refused",
			raw:    "buddies://connect?url=buddies%3A%2F%2Fconnect%3Furl%3Dhttps%3A%2F%2Fgw.example.com",
			wantOK: false,
		},
		{
			name:   "javascript url parameter is refused",
			raw:    "buddies://connect?url=javascript%3Aalert%281%29",
			wantOK: false,
		},
		{
			name:   "ftp url parameter is refused",
			raw:    "buddies://connect?url=ftp%3A%2F%2Fgw.example.com",
			wantOK: false,
		},
		{
			name:   "userinfo in url parameter is refused, not laundered",
			raw:    "buddies://connect?url=https%3A%2F%2Fuser%3Apass%40gw.example.com",
			wantOK: false,
		},
		{
			name:   "bare userinfo token in url parameter is refused",
			raw:    "buddies://connect?url=https%3A%2F%2Ftoken%40gw.example.com",
			wantOK: false,
		},
		{
			name:   "default https port is stripped along with the path",
			raw:    "buddies://connect?url=https%3A%2F%2Fgw.example.com%3A443%2Fx&name=Gw",
			want:   ConnectLink{URL: "https://gw.example.com", Name: "Gw"},
			wantOK: true,
		},
		{
			name:   "default http port is stripped",
			raw:    "buddies://connect?url=http%3A%2F%2Fgw.example.com%3A80%2Fpair",
			want:   ConnectLink{URL: "http://gw.example.com"},
			wantOK: true,
		},
		{
			name:   "non-default port is kept",
			raw:    "buddies://connect?url=http%3A%2F%2Fgw.example.com%3A8080",
			want:   ConnectLink{URL: "http://gw.example.com:8080"},
			wantOK: true,
		},
		{
			name:   "loopback IP with port is kept",
			raw:    "buddies://connect?url=http%3A%2F%2F127.0.0.1%3A53211%2F",
			want:   ConnectLink{URL: "http://127.0.0.1:53211"},
			wantOK: true,
		},
		{
			name:   "missing name parses with an empty name",
			raw:    "buddies://connect?url=https%3A%2F%2Fgw.example.com",
			want:   ConnectLink{URL: "https://gw.example.com"},
			wantOK: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseConnectLink(tt.raw)
			require.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				require.Equal(t, tt.want, got)
			} else {
				require.Equal(t, ConnectLink{}, got)
			}
		})
	}
}

func TestParseConnectLink_DropsEveryParamButURLAndName(t *testing.T) {
	// Design D4: a link carrying code=… or token=… must yield a prefilled
	// form with NO secret. Whole-struct equality proves nothing else rode
	// along — ConnectLink has no field for a secret to land in.
	link, ok := ParseConnectLink("buddies://connect?url=https%3A%2F%2Fgw.example.com" +
		"&name=Gw&token=sekrit&code=12345&api_key=abc&pairing_secret=zzz")
	require.True(t, ok)
	require.Equal(t, ConnectLink{URL: "https://gw.example.com", Name: "Gw"}, link)
}

func TestParseConnectLink_NameCleaning(t *testing.T) {
	tests := []struct {
		name     string
		rawName  string
		wantName string
	}{
		{
			name:     "surrounding space is trimmed",
			rawName:  "%20%20Rosie%20%20",
			wantName: "Rosie",
		},
		{
			name:     "control characters are dropped",
			rawName:  "Ros%00ie%1b",
			wantName: "Rosie",
		},
		{
			name:     "whitespace-only name becomes empty",
			rawName:  "%20%09%0A",
			wantName: "",
		},
		{
			name:     "ascii names truncate to 80 runes",
			rawName:  strings.Repeat("a", 85),
			wantName: strings.Repeat("a", 80),
		},
		{
			// Truncation counts runes, not bytes: 85 é are 170 bytes, and
			// a byte-counted cut would split the last rune mid-sequence.
			name:     "multibyte names truncate to 80 runes",
			rawName:  strings.Repeat("é", 85),
			wantName: strings.Repeat("é", 80),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			link, ok := ParseConnectLink("buddies://connect?url=https%3A%2F%2Fgw.example.com&name=" + tt.rawName)
			require.True(t, ok)
			require.Equal(t, tt.wantName, link.Name)
			require.Equal(t, "https://gw.example.com", link.URL)
		})
	}
}

func TestParseConnectLink_MalformedNeverPanics(t *testing.T) {
	for _, raw := range []string{
		"",
		"   ",
		"%",
		"%%%",
		"://",
		"\x00",
		"buddies://",
		"buddies://connect",
		"buddies://connect?url=%zz",
		"buddies://connect?url=https%3A%2F%2F",
		"buddies://connect?url=http%3A%2F%2F%5B%3A%3A1", // http://[::1 — unterminated IPv6
		"buddies://connect?url=http%3A%2F%2Fexa%20mple.com",
	} {
		t.Run(raw, func(t *testing.T) {
			link, ok := ParseConnectLink(raw)
			require.False(t, ok)
			require.Equal(t, ConnectLink{}, link)
		})
	}
}
