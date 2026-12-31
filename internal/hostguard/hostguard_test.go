package hostguard

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseAllowedHostsValid(t *testing.T) {
	t.Run("empty input produces empty matcher", func(t *testing.T) {
		ah, err := ParseAllowedHosts(nil)
		require.NoError(t, err)
		assert.True(t, ah.IsEmpty())
		assert.Nil(t, ah.Patterns())
		assert.False(t, ah.MatchesHost("example.com"))

		ah, err = ParseAllowedHosts([]string{})
		require.NoError(t, err)
		assert.True(t, ah.IsEmpty())
	})

	t.Run("repeatable, comma-separated, normalized, and deduplicated", func(t *testing.T) {
		ah, err := ParseAllowedHosts([]string{
			" OTEL.INTERNAL , .Example.COM ",
			"otel-viewer",
			"192.168.1.50",
			"2001:DB8:0:0::1",
			"[FD00:0:0:0:0:0:0:1]",
			".ts.net, .svc.cluster.local",
			"otel.internal",
			".example.com",
		})
		require.NoError(t, err)
		assert.False(t, ah.IsEmpty())
		assert.Equal(t, []string{
			"otel.internal",
			".example.com",
			"otel-viewer",
			"192.168.1.50",
			"2001:db8::1",
			"fd00::1",
			".ts.net",
			".svc.cluster.local",
		}, ah.Patterns())

		// Defensive copy check on Patterns().
		p := ah.Patterns()
		p[0] = "mutated.example"
		assert.Equal(t, "otel.internal", ah.Patterns()[0])

		// Exact hostnames and IPs.
		assert.True(t, ah.MatchesHost("otel.internal"))
		assert.True(t, ah.MatchesHost("OTEL.INTERNAL"))
		assert.True(t, ah.MatchesHost("otel-viewer"))
		assert.True(t, ah.MatchesHost("192.168.1.50"))
		assert.True(t, ah.MatchesHost("2001:db8::1"))
		assert.True(t, ah.MatchesHost("2001:DB8:0::1"))
		assert.True(t, ah.MatchesHost("fd00::1"))
		assert.False(t, ah.MatchesHost("sub.otel.internal"))
		assert.False(t, ah.MatchesHost("192.168.1.51"))
		assert.False(t, ah.MatchesHost("fd00::2"))

		// Leading-dot domain suffixes match bare domain and valid subdomains only.
		assert.True(t, ah.MatchesHost("example.com"))
		assert.True(t, ah.MatchesHost("a.example.com"))
		assert.True(t, ah.MatchesHost("a.b.example.com"))
		assert.True(t, ah.MatchesHost("01.a-b.example.com"))
		assert.True(t, ah.MatchesHost("ts.net"))
		assert.True(t, ah.MatchesHost("my-host.tail123.ts.net"))
		assert.True(t, ah.MatchesHost("svc.cluster.local"))
		assert.True(t, ah.MatchesHost("viewer.observability.svc.cluster.local"))

		assert.False(t, ah.MatchesHost("evilexample.com"))
		assert.False(t, ah.MatchesHost("evilts.net"))
		assert.False(t, ah.MatchesHost("-bad.example.com"))
		assert.False(t, ah.MatchesHost("bad-.example.com"))
		assert.False(t, ah.MatchesHost("bad_sub.example.com"))
		assert.False(t, ah.MatchesHost("example.com."))
		assert.False(t, ah.MatchesHost(".example.com"))
		assert.False(t, ah.MatchesHost("a..example.com"))
		assert.False(t, ah.MatchesHost("example.com:8000"))
		assert.False(t, ah.MatchesHost("[fd00::1]"))
	})

	t.Run("single-label domain suffixes match bare label and subdomains only", func(t *testing.T) {
		ah, err := ParseAllowedHosts([]string{".local", ".internal"})
		require.NoError(t, err)
		assert.Equal(t, []string{".local", ".internal"}, ah.Patterns())

		for _, matched := range []string{"local", "dev-box.local", "a.b.local", "internal", "otel.internal", "a.b.internal"} {
			assert.True(t, ah.MatchesHost(matched), "host=%q", matched)
		}
		for _, rejected := range []string{".local", ".internal", "evillocal", "evilinternal", "local.", "-bad.local"} {
			assert.False(t, ah.MatchesHost(rejected), "host=%q", rejected)
		}
	})

	t.Run("RFC 1123 length boundaries accepted", func(t *testing.T) {
		label63 := strings.Repeat("a", 63)
		host253 := label63 + "." + label63 + "." + label63 + "." + strings.Repeat("b", 61)
		require.Len(t, host253, 253)

		ah, err := ParseAllowedHosts([]string{label63 + ".com", host253, "." + label63 + ".com"})
		require.NoError(t, err)
		assert.True(t, ah.MatchesHost(label63+".com"))
		assert.True(t, ah.MatchesHost(host253))
		assert.True(t, ah.MatchesHost("sub."+label63+".com"))
	})
}

func TestParseAllowedHostsRejectsInvalid(t *testing.T) {
	label64 := strings.Repeat("a", 64)
	host254 := strings.Repeat("a", 63) + "." + strings.Repeat("a", 63) + "." + strings.Repeat("a", 63) + "." + strings.Repeat("b", 62)
	require.Len(t, host254, 254)

	invalid := []struct {
		name string
		raw  []string
	}{
		{name: "empty entry", raw: []string{""}},
		{name: "whitespace only entry", raw: []string{"   "}},
		{name: "empty comma segment middle", raw: []string{"a.com,,b.com"}},
		{name: "empty comma segment trailing", raw: []string{"a.com,"}},
		{name: "empty comma segment leading", raw: []string{",a.com"}},
		{name: "bare wildcard", raw: []string{"*"}},
		{name: "wildcard subdomain", raw: []string{"*.example.com"}},
		{name: "bare dot", raw: []string{"."}},
		{name: "double dot", raw: []string{".."}},
		{name: "double leading dot", raw: []string{"..example.com"}},
		{name: "http scheme", raw: []string{"http://example.com"}},
		{name: "https scheme", raw: []string{"https://example.com"}},
		{name: "hostname with port", raw: []string{"example.com:8000"}},
		{name: "ipv4 with port", raw: []string{"192.168.1.50:8000"}},
		{name: "bracketed ipv6 with port", raw: []string{"[2001:db8::1]:8000"}},
		{name: "bare port", raw: []string{":8000"}},
		{name: "path", raw: []string{"example.com/path"}},
		{name: "backslash", raw: []string{`example.com\path`}},
		{name: "query", raw: []string{"example.com?a=1"}},
		{name: "fragment", raw: []string{"example.com#frag"}},
		{name: "userinfo", raw: []string{"user@example.com"}},
		{name: "internal space", raw: []string{"a b.example.com"}},
		{name: "newline control char", raw: []string{"example.com\n"}},
		{name: "crlf control char", raw: []string{"example.com\r\n"}},
		{name: "nul control char", raw: []string{"example.com\x00"}},
		{name: "ipv4 unspecified", raw: []string{"0.0.0.0"}},
		{name: "ipv6 unspecified", raw: []string{"::"}},
		{name: "bracketed ipv6 unspecified", raw: []string{"[::]"}},
		{name: "expanded ipv6 unspecified", raw: []string{"[0:0:0:0:0:0:0:0]"}},
		{name: "ipv4-mapped ipv6", raw: []string{"::ffff:127.0.0.1"}},
		{name: "bracketed ipv4-mapped ipv6", raw: []string{"[::ffff:0.0.0.0]"}},
		{name: "ipv6 zone", raw: []string{"fe80::1%en0"}},
		{name: "bracketed ipv6 zone", raw: []string{"[fe80::1%en0]"}},
		{name: "bracketed ipv4", raw: []string{"[192.168.1.50]"}},
		{name: "bracketed hostname", raw: []string{"[example.com]"}},
		{name: "unmatched open bracket", raw: []string{"[2001:db8::1"}},
		{name: "unmatched close bracket", raw: []string{"2001:db8::1]"}},
		{name: "shorthand 0", raw: []string{"0"}},
		{name: "shorthand 0.0", raw: []string{"0.0"}},
		{name: "shorthand 0x0", raw: []string{"0x0"}},
		{name: "octal unspecified", raw: []string{"0000.0.0.0"}},
		{name: "shorthand loopback", raw: []string{"127.1"}},
		{name: "hex loopback", raw: []string{"0x7f000001"}},
		{name: "uppercase hex loopback", raw: []string{"0X7f000001"}},
		{name: "bare hex prefix", raw: []string{"0x"}},
		{name: "octal loopback", raw: []string{"0177.0.0.1"}},
		{name: "out-of-range ipv4", raw: []string{"999.999.999.999"}},
		{name: "suffix ipv4", raw: []string{".192.168.1.50"}},
		{name: "suffix numeric", raw: []string{".123"}},
		{name: "suffix hex", raw: []string{".0x0"}},
		{name: "trailing dot", raw: []string{"example.com."}},
		{name: "suffix trailing dot", raw: []string{".example.com."}},
		{name: "consecutive dots", raw: []string{"a..example.com"}},
		{name: "leading hyphen label", raw: []string{"-a.example.com"}},
		{name: "trailing hyphen label", raw: []string{"a-.example.com"}},
		{name: "underscore in hostname", raw: []string{"a_b.example.com"}},
		{name: "underscore in suffix", raw: []string{".a_b.example.com"}},
		{name: "label over 63 chars", raw: []string{label64 + ".com"}},
		{name: "hostname over 253 chars", raw: []string{host254}},
		{name: "non-ascii utf8", raw: []string{"l\xc3\xb6calhost"}},
	}

	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseAllowedHosts(tc.raw)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "hostname, .domain suffix, or IP address without scheme or port")
			assert.NotContains(t, err.Error(), ";")
			assert.NotContains(t, err.Error(), "\u2014")
		})
	}
}

func TestZeroValueHostMatcherFailsClosed(t *testing.T) {
	var zero HostMatcher
	assert.False(t, zero.AllowHost("localhost:8000"))
	assert.False(t, zero.AllowHost("127.0.0.1:8000"))
	assert.False(t, zero.AllowCORSOrigin("http://localhost:5173"))

	req := httptest.NewRequest("POST", "http://127.0.0.1:8000/rpc", nil)
	req.Host = "127.0.0.1:8000"
	assert.False(t, zero.AllowOrigin(req))
}

func TestShorthandIPv4RejectedAcrossBindHostAndOrigin(t *testing.T) {
	shorthands := []string{
		"0",
		"0.0",
		"0x0",
		"0000.0.0.0",
		"127.1",
		"0177.0.0.1",
		"0x",
		"0x7f000001",
		"0X7f000001",
		"0X7F000001",
		"0x7f.0.0.1",
		"127.0.0.0x1",
	}

	for _, literal := range shorthands {
		t.Run(literal, func(t *testing.T) {
			_, _, ok := ParseHostPort(literal)
			assert.False(t, ok, "ParseHostPort(%q)", literal)
			_, _, ok = ParseHostPort(literal + ":8000")
			assert.False(t, ok, "ParseHostPort(%q)", literal+":8000")

			_, _, _, ok = ParseOrigin("http://" + literal + ":8000")
			assert.False(t, ok, "ParseOrigin(%q)", literal)

			// Even if passed as bindAddr, shorthand IPv4 must fail closed (not treated as wildcard or explicit host).
			m := NewHostMatcher(literal+":8000", AllowedHosts{})
			assert.False(t, m.AllowHost(literal+":8000"))
			assert.False(t, m.AllowHost("192.168.1.50:8000"))
			assert.True(t, m.AllowHost("localhost:8000"))
		})
	}

	t.Run("valid hex-letter hostnames are accepted", func(t *testing.T) {
		validHosts := []string{
			"dead.beef.local",
			"cafe",
			"deadbeef",
			"a1b2c3d4e5f6",
			"0xweb",
		}
		ah, err := ParseAllowedHosts(validHosts)
		require.NoError(t, err)
		m := NewHostMatcher("127.0.0.1:8000", ah)

		for _, h := range validHosts {
			gotHost, gotPort, ok := ParseHostPort(h + ":8000")
			assert.True(t, ok, "ParseHostPort(%q)", h)
			assert.Equal(t, h, gotHost, "ParseHostPort(%q)", h)
			assert.Equal(t, "8000", gotPort, "ParseHostPort(%q)", h)

			scheme, originHost, originPort, ok := ParseOrigin("https://" + h + ":8443")
			assert.True(t, ok, "ParseOrigin(%q)", h)
			assert.Equal(t, "https", scheme, "ParseOrigin(%q)", h)
			assert.Equal(t, h, originHost, "ParseOrigin(%q)", h)
			assert.Equal(t, "8443", originPort, "ParseOrigin(%q)", h)

			assert.True(t, ah.MatchesHost(h), "MatchesHost(%q)", h)
			assert.True(t, m.AllowHost(h+":8000"), "AllowHost(%q)", h)
		}
	})

	t.Run("malformed bracketed host:port in bindAddr fails closed", func(t *testing.T) {
		m := NewHostMatcher("[dev-box.local:9999]:8000", AllowedHosts{})
		assert.False(t, m.AllowHost("dev-box.local:8000"))
		assert.True(t, m.AllowHost("localhost:8000"))
	})
}

func TestParseOriginAndSameOriginCanonicalIPv6(t *testing.T) {
	t.Run("rejects trailing hash and query and malformed origins", func(t *testing.T) {
		for _, bad := range []string{
			"",
			"null",
			"http://localhost:5173#",
			"http://localhost:5173#frag",
			"https://otel.example.com#",
			"http://localhost:5173?",
			"http://localhost:5173?a=1",
			"http://localhost:5173/",
			"http://user@localhost:5173",
			"http://localhost:5173 ",
			" http://localhost:5173",
			"http://otel%2eexample.com",
			"http://0x7f000001:5173",
			"ws://localhost:5173",
		} {
			_, _, _, ok := ParseOrigin(bad)
			assert.False(t, ok, "origin=%q", bad)
		}
	})

	t.Run("isSameOrigin compares canonical IPv6 host and exact port", func(t *testing.T) {
		assert.True(t, IsSameOrigin("http://[fd00:0:0:0:0:0:0:1]:8000", "[fd00::1]:8000"))
		assert.True(t, IsSameOrigin("http://[fd00::1]:8000", "[FD00:0:0:0:0:0:0:1]:8000"))
		assert.True(t, IsSameOrigin("http://[fd00::1]", "[fd00:0:0:0:0:0:0:1]"))
		assert.True(t, IsSameOrigin("https://otel.example.com", "OTEL.EXAMPLE.COM"))

		assert.False(t, IsSameOrigin("http://[fd00::1]:8000", "[fd00::1]:9000"))
		assert.False(t, IsSameOrigin("http://[fd00::1]", "[fd00::1]:8000"))
		assert.False(t, IsSameOrigin("http://[fd00::1]", "[fd00::1]:80"))
		assert.False(t, IsSameOrigin("https://otel.example.com", "otel.example.com:443"))
		assert.False(t, IsSameOrigin("https://otel.example.com", "otel.example.com:80"))
		assert.False(t, IsSameOrigin("http://[fd00::1]:8000#", "[fd00::1]:8000"))
		assert.False(t, IsSameOrigin("http://0.0.0.0:8000", "0.0.0.0:8000"))
		assert.False(t, IsSameOrigin("http://[::]:8000", "[::]:8000"))
		assert.False(t, IsSameOrigin("http://0x7f000001:8000", "0x7f000001:8000"))
	})
}

func TestLoopbackSubdomainsRFC6761(t *testing.T) {
	m := NewHostMatcher("127.0.0.1:8000", AllowedHosts{})

	for _, allowed := range []string{
		"localhost",
		"localhost:8000",
		"otel.localhost",
		"otel.localhost:8000",
		"dev.otel.localhost:8000",
		"123.app-1.localhost:8000",
		"OTEL.LOCALHOST:8000",
	} {
		assert.True(t, m.AllowHost(allowed), "host=%q", allowed)
		assert.True(t, IsLoopbackOrigin("http://"+allowed), "origin=http://%s", allowed)
		assert.True(t, m.AllowCORSOrigin("http://"+allowed), "cors=http://%s", allowed)
		// HTTPS loopback origins remain rejected unless explicitly listed in --allowed-host.
		assert.False(t, IsLoopbackOrigin("https://"+allowed), "https origin=%s", allowed)
		assert.False(t, m.AllowCORSOrigin("https://"+allowed), "https cors=%s", allowed)
	}

	longLocalhost := strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 52) + ".localhost"
	require.Len(t, longLocalhost, 254)

	for _, denied := range []string{
		".localhost:8000",
		"..localhost:8000",
		"a..localhost:8000",
		"-a.localhost:8000",
		"a-.localhost:8000",
		"a_b.localhost:8000",
		"otel.localhost.:8000",
		"evillocalhost:8000",
		"evil-localhost:8000",
		"localhost.evil.example:8000",
		strings.Repeat("a", 64) + ".localhost:8000",
		longLocalhost + ":8000",
	} {
		assert.False(t, m.AllowHost(denied), "host=%q", denied)
		assert.False(t, IsLoopbackOrigin("http://"+denied), "origin=http://%s", denied)
	}
}

func TestWildcardBindAndAllowedHostsPolicy(t *testing.T) {
	t.Run("wildcard binds allow direct non-unspecified IP literals only, not unconfigured domains", func(t *testing.T) {
		for _, bind := range []string{"0.0.0.0:8000", "[::]:8000", "[0:0:0:0:0:0:0:0]:8000", ":8000", "0.0.0.0:0"} {
			m := NewHostMatcher(bind, AllowedHosts{})
			for _, allowed := range []string{
				"localhost:8000",
				"otel.localhost:8000",
				"127.0.0.1:8000",
				"[::1]:8000",
				"10.244.0.15:8000",
				"192.168.1.50:8000",
				"100.64.1.2:8000",
				"[fd00::1]:8000",
				"[2001:db8::1]:8000",
			} {
				assert.True(t, m.AllowHost(allowed), "bind=%q host=%q", bind, allowed)
			}
			for _, denied := range []string{
				"0.0.0.0",
				"0.0.0.0:8000",
				"[::]",
				"[::]:8000",
				"[0:0:0:0:0:0:0:0]:8000",
				"[::ffff:0.0.0.0]:8000",
				"[::ffff:192.168.1.50]:8000",
				"evil.example:8000",
				"otel.internal:8000",
				"0x7f000001:8000",
				"127.1:8000",
			} {
				assert.False(t, m.AllowHost(denied), "bind=%q host=%q", bind, denied)
			}

			// Wildcard bind IP literals are NOT automatically trusted for cross-origin CORS.
			assert.False(t, m.AllowCORSOrigin("http://192.168.1.50:8000"))
			assert.False(t, m.AllowCORSOrigin("https://192.168.1.50:8000"))
		}
	})

	t.Run("configured allowed hosts align Host, Origin, and CORS for reverse proxies", func(t *testing.T) {
		ah, err := ParseAllowedHosts([]string{"otel.example.com", ".ts.net", "192.168.1.50", "[2001:db8::1]"})
		require.NoError(t, err)
		m := NewHostMatcher("127.0.0.1:8000", ah)

		for _, host := range []string{
			"otel.example.com",
			"otel.example.com:8443",
			"ts.net",
			"viewer.tail123.ts.net:443",
			"192.168.1.50:8000",
			"[2001:db8::1]:8000",
		} {
			assert.True(t, m.AllowHost(host), "host=%q", host)
			assert.True(t, m.AllowCORSOrigin("https://"+host), "https cors=%q", host)
			assert.True(t, m.AllowCORSOrigin("http://"+host), "http cors=%q", host)
		}

		// Reverse proxy sends Host: 127.0.0.1:8000 with browser Origin: https://otel.example.com.
		req := httptest.NewRequest("POST", "http://127.0.0.1:8000/rpc", nil)
		req.Host = "127.0.0.1:8000"
		req.Header.Set("Origin", "https://otel.example.com")
		assert.True(t, m.AllowHost(req.Host))
		assert.True(t, m.AllowOrigin(req))

		// Unconfigured hosts and origins remain blocked.
		assert.False(t, m.AllowHost("evil.example:8000"))
		assert.False(t, m.AllowHost("evilts.net:8000"))
		assert.False(t, m.AllowHost("192.168.1.51:8000"))
		assert.False(t, m.AllowCORSOrigin("https://evil.example"))
		assert.False(t, m.AllowCORSOrigin("https://localhost:5173"))

		badReq := httptest.NewRequest("POST", "http://127.0.0.1:8000/rpc", nil)
		badReq.Host = "127.0.0.1:8000"
		badReq.Header.Set("Origin", "https://evil.example")
		assert.False(t, m.AllowOrigin(badReq))
	})
}
