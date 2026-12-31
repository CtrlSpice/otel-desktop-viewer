package hostguard

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

const (
	maxHostnameLen = 253
	maxDNSLabelLen = 63

	allowedHostExpectation = "expected hostname, .domain suffix, or IP address without scheme or port"
)

type entryKind uint8

const (
	entryExact entryKind = iota + 1
	entrySuffix
)

// AllowedHosts holds a validated, immutable set of additional hostnames,
// leading-dot domain suffixes, and non-unspecified IP literals allowed in
// incoming Host and Origin headers. The zero value allows no additional hosts.
type AllowedHosts struct {
	exact    map[string]struct{}
	suffixes map[string]struct{}
	patterns []string
}

// ParseAllowedHosts splits, validates, and normalizes repeatable and
// comma-separated --allowed-host patterns.
func ParseAllowedHosts(raw []string) (AllowedHosts, error) {
	if len(raw) == 0 {
		return AllowedHosts{}, nil
	}

	exact := make(map[string]struct{})
	suffixes := make(map[string]struct{})
	var patterns []string

	for _, item := range raw {
		if hasForbiddenControlOrNonASCII(item) {
			return AllowedHosts{}, fmt.Errorf("invalid allowed host %q: contains invalid control or non-ASCII characters (%s)", item, allowedHostExpectation)
		}
		parts := strings.Split(item, ",")
		for _, part := range parts {
			entry := strings.Trim(part, " \t")
			if entry == "" {
				return AllowedHosts{}, fmt.Errorf("invalid allowed host %q: entry cannot be empty (%s)", item, allowedHostExpectation)
			}
			kind, canonical, err := parseAllowedHostEntry(entry)
			if err != nil {
				return AllowedHosts{}, err
			}
			switch kind {
			case entryExact:
				if _, exists := exact[canonical]; !exists {
					exact[canonical] = struct{}{}
					patterns = append(patterns, canonical)
				}
			case entrySuffix:
				if _, exists := suffixes[canonical]; !exists {
					suffixes[canonical] = struct{}{}
					patterns = append(patterns, "."+canonical)
				}
			}
		}
	}

	return AllowedHosts{
		exact:    exact,
		suffixes: suffixes,
		patterns: patterns,
	}, nil
}

// IsEmpty reports whether any custom allowed-host entries are configured.
func (a AllowedHosts) IsEmpty() bool {
	return len(a.exact) == 0 && len(a.suffixes) == 0
}

// Patterns returns a defensive copy of the canonical configured patterns.
func (a AllowedHosts) Patterns() []string {
	if len(a.patterns) == 0 {
		return nil
	}
	out := make([]string, len(a.patterns))
	copy(out, a.patterns)
	return out
}

// MatchesHost reports whether a bare host (without brackets or port) matches
// any configured exact entry or leading-dot domain suffix.
func (a AllowedHosts) MatchesHost(host string) bool {
	if host == "" || a.IsEmpty() {
		return false
	}
	for i := 0; i < len(host); i++ {
		c := host[i]
		if c <= 0x20 || c >= 0x7f {
			return false
		}
	}
	if strings.Contains(host, ":") {
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.Is6() || addr.Is4In6() || addr.Zone() != "" || addr.IsUnspecified() {
			return false
		}
		_, ok := a.exact[addr.String()]
		return ok
	}
	normalized := strings.ToLower(host)
	if _, ok := a.exact[normalized]; ok {
		return true
	}
	if len(a.suffixes) == 0 || !isValidHostname(normalized) {
		return false
	}
	if _, ok := a.suffixes[normalized]; ok {
		return true
	}
	for rest := normalized; ; {
		dot := strings.IndexByte(rest, '.')
		if dot < 0 {
			return false
		}
		rest = rest[dot+1:]
		if _, ok := a.suffixes[rest]; ok {
			return true
		}
	}
}

type bindTarget struct {
	host     string
	wildcard bool
}

// HostMatcher evaluates immutable Host, Origin, and CORS rules pre-parsed from
// the server bind address and configured AllowedHosts. The zero value is
// uninitialized and fails closed on every check.
type HostMatcher struct {
	bind        bindTarget
	allowed     AllowedHosts
	initialized bool
}

// NewHostMatcher pre-parses the immutable bind target and allowed-host policy
// once for the lifetime of an HTTP server.
func NewHostMatcher(bindAddr string, allowed AllowedHosts) HostMatcher {
	return HostMatcher{
		bind:        parseBindTarget(bindAddr),
		allowed:     allowed,
		initialized: true,
	}
}

// AllowHost reports whether rawHost is permitted for this server's bind policy
// and configured --allowed-host rules.
func (m HostMatcher) AllowHost(rawHost string) bool {
	if !m.initialized {
		return false
	}
	host, _, ok := ParseHostPort(rawHost)
	if !ok {
		return false
	}
	if IsLoopbackHost(host) {
		return true
	}
	if m.bind.host != "" && host == m.bind.host {
		return true
	}
	if m.bind.wildcard && isDirectNonUnspecifiedIP(host) {
		return true
	}
	return m.allowed.MatchesHost(host)
}

// AllowCORSOrigin reports whether origin is allowed to receive CORS response
// headers (HTTP loopback origins including RFC 6761 *.localhost, plus HTTP or
// HTTPS origins whose host matches an explicitly configured --allowed-host).
func (m HostMatcher) AllowCORSOrigin(origin string) bool {
	if !m.initialized {
		return false
	}
	scheme, host, _, ok := ParseOrigin(origin)
	if !ok {
		return false
	}
	if scheme == "http" && IsLoopbackHost(host) {
		return true
	}
	return m.allowed.MatchesHost(host)
}

// AllowOrigin blocks cross-origin browser requests from disallowed origins
// while permitting non-browser clients (no Origin and no cross-site
// Sec-Fetch-Site), loopback HTTP origins, explicitly configured --allowed-host
// origins (e.g. TLS-terminating reverse proxies), and same-origin requests.
func (m HostMatcher) AllowOrigin(r *http.Request) bool {
	if !m.initialized || r == nil {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		if m.AllowCORSOrigin(origin) {
			return true
		}
		return IsSameOrigin(origin, r.Host)
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return false
	}
	return true
}

// IsLoopbackHost reports whether a bare host (without brackets or port) is a
// loopback address or RFC 6761 loopback domain (localhost, valid *.localhost,
// 127.0.0.1, or ::1).
func IsLoopbackHost(host string) bool {
	host = strings.ToLower(host)
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return strings.HasSuffix(host, ".localhost") && isValidHostname(host)
}

// IsLoopbackOrigin reports whether origin is a clean HTTP loopback origin
// (http://localhost, http://*.localhost, http://127.0.0.1, or http://[::1],
// with an optional valid port).
func IsLoopbackOrigin(origin string) bool {
	scheme, host, _, ok := ParseOrigin(origin)
	return ok && scheme == "http" && IsLoopbackHost(host)
}

// IsSameOrigin reports whether origin matches requestHost by canonical host
// and port (comparing exact port strings after canonicalizing IPv6 literals).
func IsSameOrigin(origin, requestHost string) bool {
	_, originHost, originPort, ok := ParseOrigin(origin)
	if !ok {
		return false
	}
	reqHost, reqPort, ok := ParseHostPort(requestHost)
	if !ok {
		return false
	}
	return originHost == reqHost && originPort == reqPort
}

// ParseOrigin strictly validates an HTTP or HTTPS Origin header with no user
// info, path, query, fragment (including trailing '#' or '?'), or whitespace,
// returning its lowercase scheme, canonical host, and explicit port.
func ParseOrigin(origin string) (scheme, host, port string, ok bool) {
	if origin == "" || strings.ContainsAny(origin, "#?") {
		return "", "", "", false
	}
	for i := 0; i < len(origin); i++ {
		c := origin[i]
		if c <= 0x20 || c >= 0x7f {
			return "", "", "", false
		}
	}
	u, err := url.Parse(origin)
	if err != nil {
		return "", "", "", false
	}
	scheme = strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", "", false
	}
	if u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return "", "", "", false
	}
	if !strings.EqualFold(origin, scheme+"://"+u.Host) {
		return "", "", "", false
	}
	host, port, ok = ParseHostPort(u.Host)
	if !ok {
		return "", "", "", false
	}
	return scheme, host, port, true
}

// ParseHostPort strictly validates an HTTP Host header or URL host:port value
// and returns its canonical lowercase host (unbracketed for IPv6) and optional
// explicit port. Unspecified addresses (0.0.0.0, ::) and shorthand/non-canonical
// numeric or hex IPv4 literals (0, 0.0, 0x0, 0000.0.0.0, 127.1, 0x7f000001)
// are rejected.
func ParseHostPort(rawHost string) (host, port string, ok bool) {
	if rawHost == "" {
		return "", "", false
	}
	for i := 0; i < len(rawHost); i++ {
		c := rawHost[i]
		if c <= 0x20 || c >= 0x7f {
			return "", "", false
		}
	}
	if strings.ContainsAny(rawHost, `/\@?#%,;`) {
		return "", "", false
	}

	bracketed := strings.HasPrefix(rawHost, "[")
	switch {
	case bracketed && strings.HasSuffix(rawHost, "]"):
		host = rawHost[1 : len(rawHost)-1]
	case bracketed || strings.Contains(rawHost, ":"):
		var err error
		host, port, err = net.SplitHostPort(rawHost)
		if err != nil || !IsValidPort(port) {
			return "", "", false
		}
	default:
		host = rawHost
	}

	canonical, ok := normalizeHost(host, bracketed)
	if !ok {
		return "", "", false
	}
	return canonical, port, true
}

// ParseExplicitBindHost extracts a canonical non-wildcard bind host from
// bindAddr (host:port), returning ("", false) for wildcard binds (0.0.0.0, ::,
// :port) or malformed/non-canonical bind addresses.
func ParseExplicitBindHost(bindAddr string) (string, bool) {
	t := parseBindTarget(bindAddr)
	if t.host == "" {
		return "", false
	}
	return t.host, true
}

// IsValidPort reports whether port is a canonical decimal TCP port in 1..65535
// with no leading zero, sign, or whitespace.
func IsValidPort(port string) bool {
	if len(port) == 0 || len(port) > 5 || port[0] < '1' || port[0] > '9' {
		return false
	}
	var n int
	for i := 0; i < len(port); i++ {
		c := port[i]
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int(c-'0')
	}
	return n <= 65535
}

// normalizeHost validates and canonicalizes a bare host (without brackets or
// port). Bracketed hosts must be canonical non-unspecified IPv6 literals;
// unbracketed hosts must be canonical non-unspecified IPv4 literals or ASCII
// DNS hostnames that do not end in a numeric/hex IPv4 shorthand label.
func normalizeHost(host string, bracketed bool) (string, bool) {
	if host == "" {
		return "", false
	}
	if bracketed {
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.Is6() || addr.Is4In6() || addr.Zone() != "" || addr.IsUnspecified() {
			return "", false
		}
		return addr.String(), true
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if !addr.Is4() || addr.IsUnspecified() {
			return "", false
		}
		return addr.String(), true
	}
	if strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return "", false
	}
	for i := 0; i < len(host); i++ {
		c := host[i]
		isLower := c >= 'a' && c <= 'z'
		isUpper := c >= 'A' && c <= 'Z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isUpper && !isDigit && c != '-' && c != '.' && c != '_' {
			return "", false
		}
	}
	lower := strings.ToLower(host)
	if endsInNumericOrHexLabel(lower) {
		return "", false
	}
	return lower, true
}

func parseBindTarget(bindAddr string) bindTarget {
	if bindAddr == "" {
		return bindTarget{}
	}
	bindHost, bindPort, err := net.SplitHostPort(bindAddr)
	if err != nil || (bindPort != "0" && !IsValidPort(bindPort)) {
		return bindTarget{}
	}
	bracketed := strings.HasPrefix(bindAddr, "[")
	if !bracketed && bindHost == "" {
		return bindTarget{wildcard: true}
	}
	if bracketed {
		addr, err := netip.ParseAddr(bindHost)
		if err != nil || !addr.Is6() || addr.Is4In6() || addr.Zone() != "" {
			return bindTarget{}
		}
		if addr.IsUnspecified() {
			return bindTarget{wildcard: true}
		}
		return bindTarget{host: addr.String()}
	}
	if addr, err := netip.ParseAddr(bindHost); err == nil {
		if !addr.Is4() {
			return bindTarget{}
		}
		if addr.IsUnspecified() {
			return bindTarget{wildcard: true}
		}
		return bindTarget{host: addr.String()}
	}
	canonical, ok := normalizeHost(bindHost, false)
	if !ok {
		return bindTarget{}
	}
	return bindTarget{host: canonical}
}

func parseAllowedHostEntry(entry string) (entryKind, string, error) {
	for i := 0; i < len(entry); i++ {
		c := entry[i]
		if c <= 0x20 || c >= 0x7f {
			return 0, "", fmt.Errorf("invalid allowed host %q: whitespace and control characters are not allowed (%s)", entry, allowedHostExpectation)
		}
	}
	if strings.Contains(entry, "://") {
		return 0, "", fmt.Errorf("invalid allowed host %q: schemes are not allowed (%s)", entry, allowedHostExpectation)
	}
	if strings.Contains(entry, "*") {
		return 0, "", fmt.Errorf("invalid allowed host %q: wildcards are not allowed, use a leading-dot suffix like .example.com (%s)", entry, allowedHostExpectation)
	}
	if strings.ContainsAny(entry, `/\@?#%;`) {
		return 0, "", fmt.Errorf("invalid allowed host %q: paths, queries, fragments, and user info are not allowed (%s)", entry, allowedHostExpectation)
	}

	if strings.ContainsAny(entry, "[]") {
		if strings.Contains(entry, "]:") {
			return 0, "", fmt.Errorf("invalid allowed host %q: ports are not allowed (%s)", entry, allowedHostExpectation)
		}
		if !strings.HasPrefix(entry, "[") || !strings.HasSuffix(entry, "]") {
			return 0, "", fmt.Errorf("invalid allowed host %q: malformed bracketed IPv6 address (%s)", entry, allowedHostExpectation)
		}
		rawIP := entry[1 : len(entry)-1]
		if strings.ContainsAny(rawIP, "[]") {
			return 0, "", fmt.Errorf("invalid allowed host %q: malformed bracketed IPv6 address (%s)", entry, allowedHostExpectation)
		}
		addr, err := netip.ParseAddr(rawIP)
		if err != nil || !addr.Is6() || addr.Is4In6() || addr.Zone() != "" {
			return 0, "", fmt.Errorf("invalid allowed host %q: invalid IPv6 address (%s)", entry, allowedHostExpectation)
		}
		if addr.IsUnspecified() {
			return 0, "", fmt.Errorf("invalid allowed host %q: unspecified wildcard address is not allowed (%s)", entry, allowedHostExpectation)
		}
		return entryExact, addr.String(), nil
	}

	if strings.Contains(entry, ":") {
		addr, err := netip.ParseAddr(entry)
		if err == nil {
			if !addr.Is6() || addr.Is4In6() || addr.Zone() != "" {
				return 0, "", fmt.Errorf("invalid allowed host %q: invalid IPv6 address (%s)", entry, allowedHostExpectation)
			}
			if addr.IsUnspecified() {
				return 0, "", fmt.Errorf("invalid allowed host %q: unspecified wildcard address is not allowed (%s)", entry, allowedHostExpectation)
			}
			return entryExact, addr.String(), nil
		}
		return 0, "", fmt.Errorf("invalid allowed host %q: ports are not allowed (%s)", entry, allowedHostExpectation)
	}

	if strings.HasPrefix(entry, ".") {
		domain := strings.ToLower(entry[1:])
		if domain == "" {
			return 0, "", fmt.Errorf("invalid allowed host %q: domain suffix cannot be empty (%s)", entry, allowedHostExpectation)
		}
		if strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
			return 0, "", fmt.Errorf("invalid allowed host %q: malformed domain suffix (%s)", entry, allowedHostExpectation)
		}
		if !isValidHostname(domain) {
			return 0, "", fmt.Errorf("invalid allowed host %q: invalid domain suffix (%s)", entry, allowedHostExpectation)
		}
		return entrySuffix, domain, nil
	}

	if strings.HasSuffix(entry, ".") || strings.Contains(entry, "..") {
		return 0, "", fmt.Errorf("invalid allowed host %q: trailing or consecutive dots are not allowed (%s)", entry, allowedHostExpectation)
	}

	if addr, err := netip.ParseAddr(entry); err == nil && addr.Is4() {
		if addr.IsUnspecified() {
			return 0, "", fmt.Errorf("invalid allowed host %q: unspecified wildcard address is not allowed (%s)", entry, allowedHostExpectation)
		}
		return entryExact, addr.String(), nil
	}

	lower := strings.ToLower(entry)
	if !isValidHostname(lower) {
		return 0, "", fmt.Errorf("invalid allowed host %q: invalid hostname or IP address (%s)", entry, allowedHostExpectation)
	}
	return entryExact, lower, nil
}

func hasForbiddenControlOrNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 0x20 && c != '\t') || c >= 0x7f {
			return true
		}
	}
	return false
}

func isDirectNonUnspecifiedIP(host string) bool {
	addr, err := netip.ParseAddr(host)
	return err == nil && !addr.IsUnspecified() && !addr.Is4In6() && addr.Zone() == ""
}

func isValidHostname(host string) bool {
	if len(host) == 0 || len(host) > maxHostnameLen {
		return false
	}
	if strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return false
	}
	if endsInNumericOrHexLabel(host) {
		return false
	}
	for rest := host; ; {
		dot := strings.IndexByte(rest, '.')
		var label string
		if dot < 0 {
			label = rest
		} else {
			label = rest[:dot]
		}
		if !isValidDNSLabel(label) {
			return false
		}
		if dot < 0 {
			return true
		}
		rest = rest[dot+1:]
	}
}

func isValidDNSLabel(label string) bool {
	if len(label) == 0 || len(label) > maxDNSLabelLen {
		return false
	}
	if !isASCIIAlphaNum(label[0]) || !isASCIIAlphaNum(label[len(label)-1]) {
		return false
	}
	for i := 1; i < len(label)-1; i++ {
		c := label[i]
		if !isASCIIAlphaNum(c) && c != '-' {
			return false
		}
	}
	return true
}

func isASCIIAlphaNum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

// endsInNumericOrHexLabel mirrors the WHATWG IPv4 "ends in a number" check so
// shorthand or non-canonical numeric/hex IPv4 literals (0, 0.0, 0x0,
// 0000.0.0.0, 127.1, 0177.0.0.1, 0x7f000001) are never accepted as hostnames.
func endsInNumericOrHexLabel(host string) bool {
	last := host[strings.LastIndexByte(host, '.')+1:]
	return isNumericOrHexLabel(last)
}

func isNumericOrHexLabel(label string) bool {
	if label == "" {
		return false
	}
	allDigits := true
	for i := 0; i < len(label); i++ {
		if label[i] < '0' || label[i] > '9' {
			allDigits = false
			break
		}
	}
	if allDigits {
		return true
	}
	if len(label) >= 2 && label[0] == '0' && (label[1] == 'x' || label[1] == 'X') {
		for i := 2; i < len(label); i++ {
			c := label[i]
			isDigit := c >= '0' && c <= '9'
			isHexLower := c >= 'a' && c <= 'f'
			isHexUpper := c >= 'A' && c <= 'F'
			if !isDigit && !isHexLower && !isHexUpper {
				return false
			}
		}
		return true
	}
	return false
}
