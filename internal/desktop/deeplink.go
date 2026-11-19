package desktop

import (
	"net/url"
	"strings"
	"unicode"
)

// ConnectLink is the payload a buddies://connect link carries: the gateway
// origin and an optional display name. Nothing else ever crosses — any other
// query parameter is dropped by design (design D4: secrets never ride links;
// a token inside a clickable link is one accidental paste into a chat window
// away from leaking).
type ConnectLink struct {
	URL  string
	Name string
}

// maxNameRunes caps the display name a link may prefill: long enough for any
// sane gateway label, short enough that a hostile link cannot push a banner
// of text into the form.
const maxNameRunes = 80

// ParseConnectLink parses a raw deep-link URL of the form
// buddies://connect?url=<gateway-origin>&name=<display-name> — the intake the
// OS scheme handler delivers as a second-launch argument on every platform
// (design D7: macOS arrives via kAEGetURL, Windows/Linux via argv). It reads
// ONLY the url and name query parameters; every other parameter is read and
// discarded, so a link smuggling code=… or token=… yields a prefilled form
// with no secret in it. The name is optional (TrimSpace, control characters
// dropped, truncated to maxNameRunes). Link is the zero value and ok false
// for anything else — wrong scheme, wrong host, missing url parameter, a url
// parameter that is not an http/https origin, or one carrying userinfo
// (credentials in a link are what D4 forbids; they are refused, not
// laundered). Malformed input never panics; the caller shows the connect
// form only when ok is true.
func ParseConnectLink(raw string) (ConnectLink, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ConnectLink{}, false
	}
	// The scheme and the connect host are matched case-insensitively — the
	// OS delivers whatever the browser/OS preserved, and both are normal
	// user-typing variants ("BUDDIES://Connect?…").
	if !strings.EqualFold(u.Scheme, "buddies") || !strings.EqualFold(u.Hostname(), "connect") {
		return ConnectLink{}, false
	}

	// Only these two parameters are ever read; Query() gives fresh maps per
	// call, so nothing from the rest of the link survives the return value.
	query := u.Query()
	gateway, ok := normalizeGatewayOrigin(query.Get("url"))
	if !ok {
		return ConnectLink{}, false
	}
	return ConnectLink{
		URL:  gateway,
		Name: cleanDisplayName(query.Get("name")),
	}, true
}

// normalizeGatewayOrigin reduces a gateway URL carried by a deep link to its
// bare http/https origin: path, query, and fragment stripped, host
// lowercased, default ports (80/443) omitted — "https://Gw.example.com:443/x"
// becomes "https://gw.example.com". A url parameter carrying userinfo
// ("user:pass@host") is refused outright rather than stripped: a credential
// inside a link is exactly what D4 forbids, and silently laundering it into a
// clean origin would teach senders that links may carry secrets. It mirrors
// internal/services/servers.go's origin normalizer and the two must stay in
// sync — the duplication is deliberate: this package compiles without the
// services layer so the server build stays decoupled from desktop intake.
func normalizeGatewayOrigin(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if u.User != nil {
		return "", false
	}

	// Hostname()/Port() unwrap an IPv6 literal's brackets; a host with a
	// colon at this point can only be a literal, so re-bracket it.
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", false
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}

	origin := scheme + "://" + host
	if port != "" {
		origin += ":" + port
	}
	return origin, true
}

// cleanDisplayName prepares the optional name parameter for the connect form:
// control characters dropped (a link must not smuggle terminal or log
// escape sequences into UI output), surrounding space trimmed, then
// truncated to maxNameRunes runes (rune-, not byte-counted, so multibyte
// names truncate to valid text). A name that is empty after cleaning stays
// empty — the form simply renders with the name field blank.
func cleanDisplayName(raw string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, raw)
	cleaned = strings.TrimSpace(cleaned)
	runes := []rune(cleaned)
	if len(runes) > maxNameRunes {
		cleaned = strings.TrimSpace(string(runes[:maxNameRunes]))
	}
	return cleaned
}
