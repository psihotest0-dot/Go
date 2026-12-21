package webfetch

import (
	"fmt"
	"net/netip"
	"net/url"
	"strings"
)

// MaxURLChars bounds a URL to fetch. The model chooses it, and a long URL
// is also a way to smuggle data out of the conversation.
const MaxURLChars = 2048

// ValidateURL checks a URL the model wants to fetch and returns it
// cleaned. Only http and https are allowed, and addresses that name this
// machine or a private network are refused: the fetch is made by the API, not by
// this process, but a page address on the local network is never something the
// user asked for.
func ValidateURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > MaxURLChars {
		return "", fmt.Errorf("the URL is longer than %d characters", MaxURLChars)
	}

	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("the URL is not valid")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("only http and https URLs can be fetched")
	}
	if u.User != nil {
		return "", fmt.Errorf("a URL with a user name or password cannot be fetched")
	}

	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return "", fmt.Errorf("the URL has no host")
	}
	if reason := forbiddenHost(host); reason != "" {
		return "", fmt.Errorf("the host %q is not allowed: %s", host, reason)
	}
	return raw, nil
}

// forbiddenHost says why a host cannot be fetched, or returns "".
func forbiddenHost(host string) string {
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
			addr.IsMulticast() || addr.IsUnspecified() {
			return "it is a local or private address"
		}
		return ""
	}

	switch {
	case host == "localhost", strings.HasSuffix(host, ".localhost"):
		return "it names this machine"
	case strings.HasSuffix(host, ".local"), strings.HasSuffix(host, ".internal"),
		strings.HasSuffix(host, ".lan"), strings.HasSuffix(host, ".home.arpa"):
		return "it is a local network name"
	case !strings.Contains(host, "."):
		return "it is not a public internet name"
	}

	// "0x7f.1" or "127.1" are not addresses to the parser above but are to many
	// resolvers; no real top level domain is numeric.
	tld := host[strings.LastIndexByte(host, '.')+1:]
	if tld == "" || strings.Trim(tld, "0123456789") == "" || strings.HasPrefix(tld, "0x") {
		return "it looks like a numeric address"
	}
	return ""
}
