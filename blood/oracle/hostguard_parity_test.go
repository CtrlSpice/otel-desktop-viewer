//go:build blood_oracle

package oracle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/hostguard"
)

type hostguardOracleCase struct {
	Name         string   `json:"-"`
	BindAddr     string   `json:"bindAddr"`
	AllowedRaw   []string `json:"allowedRaw"`
	RawHost      string   `json:"rawHost"`
	BareHost     string   `json:"bareHost"`
	Origin       string   `json:"origin"`
	SecFetchSite string   `json:"secFetchSite"`
	Port         string   `json:"port"`
}

type hostguardOracleResult struct {
	ParseAllowedOK      bool     `json:"parseAllowedOk"`
	AllowedIsEmpty      bool     `json:"allowedIsEmpty"`
	AllowedPatterns     []string `json:"allowedPatterns"`
	AllowedMatchesHost  bool     `json:"allowedMatchesHost"`
	ParseHostPortOK     bool     `json:"parseHostPortOk"`
	ParsedHost          string   `json:"parsedHost"`
	ParsedPort          string   `json:"parsedPort"`
	ParseOriginOK       bool     `json:"parseOriginOk"`
	OriginScheme        string   `json:"originScheme"`
	OriginHost          string   `json:"originHost"`
	OriginPort          string   `json:"originPort"`
	ExplicitBindOK      bool     `json:"explicitBindOk"`
	ExplicitBindHost    string   `json:"explicitBindHost"`
	IsValidPort         bool     `json:"isValidPort"`
	IsLoopbackHost      bool     `json:"isLoopbackHost"`
	IsLoopbackOrigin    bool     `json:"isLoopbackOrigin"`
	IsSameOrigin        bool     `json:"isSameOrigin"`
	AllowHost           bool     `json:"allowHost"`
	AllowCORSOrigin     bool     `json:"allowCorsOrigin"`
	AllowOrigin         bool     `json:"allowOrigin"`
	ZeroAllowHost       bool     `json:"zeroAllowHost"`
	ZeroAllowCORSOrigin bool     `json:"zeroAllowCorsOrigin"`
	ZeroAllowOrigin     bool     `json:"zeroAllowOrigin"`
}

func evalHostguardGo(tc hostguardOracleCase) hostguardOracleResult {
	ah, err := hostguard.ParseAllowedHosts(tc.AllowedRaw)
	parseAllowedOK := err == nil
	if !parseAllowedOK {
		ah = hostguard.AllowedHosts{}
	}
	patterns := ah.Patterns()
	if patterns == nil {
		patterns = []string{}
	}

	parsedHost, parsedPort, parseHostPortOK := hostguard.ParseHostPort(tc.RawHost)
	originScheme, originHost, originPort, parseOriginOK := hostguard.ParseOrigin(tc.Origin)
	explicitBindHost, explicitBindOK := hostguard.ParseExplicitBindHost(tc.BindAddr)

	matcher := hostguard.NewHostMatcher(tc.BindAddr, ah)
	var zero hostguard.HostMatcher

	hdr := make(http.Header)
	if tc.Origin != "" {
		hdr.Set("Origin", tc.Origin)
	}
	if tc.SecFetchSite != "" {
		hdr.Set("Sec-Fetch-Site", tc.SecFetchSite)
	}
	req := &http.Request{
		Host:   tc.RawHost,
		Header: hdr,
	}

	return hostguardOracleResult{
		ParseAllowedOK:      parseAllowedOK,
		AllowedIsEmpty:      ah.IsEmpty(),
		AllowedPatterns:     patterns,
		AllowedMatchesHost:  ah.MatchesHost(tc.BareHost),
		ParseHostPortOK:     parseHostPortOK,
		ParsedHost:          parsedHost,
		ParsedPort:          parsedPort,
		ParseOriginOK:       parseOriginOK,
		OriginScheme:        originScheme,
		OriginHost:          originHost,
		OriginPort:          originPort,
		ExplicitBindOK:      explicitBindOK,
		ExplicitBindHost:    explicitBindHost,
		IsValidPort:         hostguard.IsValidPort(tc.Port),
		IsLoopbackHost:      hostguard.IsLoopbackHost(tc.BareHost),
		IsLoopbackOrigin:    hostguard.IsLoopbackOrigin(tc.Origin),
		IsSameOrigin:        hostguard.IsSameOrigin(tc.Origin, tc.RawHost),
		AllowHost:           matcher.AllowHost(tc.RawHost),
		AllowCORSOrigin:     matcher.AllowCORSOrigin(tc.Origin),
		AllowOrigin:         matcher.AllowOrigin(req),
		ZeroAllowHost:       zero.AllowHost(tc.RawHost),
		ZeroAllowCORSOrigin: zero.AllowCORSOrigin(tc.Origin),
		ZeroAllowOrigin:     zero.AllowOrigin(req),
	}
}

func buildHostguardParityCases() []hostguardOracleCase {
	label63 := strings.Repeat("a", 63)
	label64 := strings.Repeat("a", 64)
	host253 := label63 + "." + label63 + "." + label63 + "." + strings.Repeat("b", 61)
	host254 := label63 + "." + label63 + "." + label63 + "." + strings.Repeat("b", 62)
	localhost253 := label63 + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 51) + ".localhost"
	localhost254 := label63 + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 52) + ".localhost"

	stdAllowed := []string{
		" OTEL.INTERNAL , .Example.COM ",
		"otel-viewer",
		"192.168.1.50",
		"2001:DB8:0:0::1",
		"[FD00:0:0:0:0:0:0:1]",
		".ts.net, .svc.cluster.local",
		".local",
		"otel.internal",
		".example.com",
		"[2001:db8::1]",
	}

	var cases []hostguardOracleCase
	add := func(tc hostguardOracleCase) {
		if tc.AllowedRaw == nil {
			tc.AllowedRaw = []string{}
		}
		cases = append(cases, tc)
	}

	// 1. ParseAllowedHosts invalid / adversarial entries (65+ cases).
	invalidAllowed := []struct {
		name string
		raw  []string
	}{
		{"empty_entry", []string{""}},
		{"spaces_only", []string{"   "}},
		{"tabs_only", []string{"\t\t"}},
		{"empty_mid_comma", []string{"a.com,,b.com"}},
		{"empty_trailing_comma", []string{"a.com,"}},
		{"empty_leading_comma", []string{",a.com"}},
		{"bare_wildcard", []string{"*"}},
		{"wildcard_sub", []string{"*.example.com"}},
		{"mid_wildcard", []string{"a.*.example.com"}},
		{"bare_dot", []string{"."}},
		{"double_dot", []string{".."}},
		{"double_leading_dot", []string{"..example.com"}},
		{"http_scheme", []string{"http://example.com"}},
		{"https_scheme", []string{"https://example.com"}},
		{"upper_http_scheme", []string{"HTTP://example.com"}},
		{"ws_scheme", []string{"ws://example.com"}},
		{"host_with_port", []string{"example.com:8000"}},
		{"ipv4_with_port", []string{"192.168.1.50:8000"}},
		{"ipv6_with_port", []string{"[2001:db8::1]:8000"}},
		{"empty_brackets_port", []string{"[]:8000"}},
		{"bare_port", []string{":8000"}},
		{"path", []string{"example.com/path"}},
		{"backslash", []string{`example.com\path`}},
		{"query", []string{"example.com?a=1"}},
		{"fragment", []string{"example.com#frag"}},
		{"userinfo", []string{"user@example.com"}},
		{"semicolon", []string{"example.com;evil"}},
		{"percent", []string{"otel%2eexample.com"}},
		{"internal_space", []string{"a b.example.com"}},
		{"internal_tab", []string{"a\tb.example.com"}},
		{"newline", []string{"example.com\n"}},
		{"crlf", []string{"example.com\r\n"}},
		{"nul", []string{"example.com\x00"}},
		{"vtab", []string{"example.com\x0b"}},
		{"del_0x7f", []string{"example.com\x7f"}},
		{"non_ascii_utf8", []string{"l\xc3\xb6calhost"}},
		{"ipv4_unspec", []string{"0.0.0.0"}},
		{"ipv6_unspec_short", []string{"::"}},
		{"ipv6_unspec_bracket", []string{"[::]"}},
		{"ipv6_unspec_full", []string{"[0:0:0:0:0:0:0:0]"}},
		{"ipv6_unspec_embedded", []string{"::0.0.0.0"}},
		{"ipv6_unspec_embedded_bracket", []string{"[::0.0.0.0]"}},
		{"ipv4_mapped_v6", []string{"::ffff:127.0.0.1"}},
		{"ipv4_mapped_v6_bracket", []string{"[::ffff:0.0.0.0]"}},
		{"ipv4_mapped_v6_hex", []string{"::ffff:7f00:1"}},
		{"ipv4_mapped_v6_hex_bracket", []string{"[0:0:0:0:0:FFFF:0:0]"}},
		{"ipv6_zone", []string{"fe80::1%en0"}},
		{"ipv6_zone_bracket", []string{"[fe80::1%en0]"}},
		{"bracketed_ipv4", []string{"[192.168.1.50]"}},
		{"bracketed_host", []string{"[example.com]"}},
		{"unmatched_open_bracket", []string{"[2001:db8::1"}},
		{"unmatched_close_bracket", []string{"2001:db8::1]"}},
		{"nested_brackets", []string{"[[2001:db8::1]]"}},
		{"empty_brackets", []string{"[]"}},
		{"shorthand_0", []string{"0"}},
		{"shorthand_0_0", []string{"0.0"}},
		{"shorthand_0x0", []string{"0x0"}},
		{"octal_unspec", []string{"0000.0.0.0"}},
		{"shorthand_127_1", []string{"127.1"}},
		{"hex_loopback_lower", []string{"0x7f000001"}},
		{"hex_loopback_upper", []string{"0X7f000001"}},
		{"bare_hex_prefix", []string{"0x"}},
		{"bare_hex_prefix_upper", []string{"0X"}},
		{"octal_loopback", []string{"0177.0.0.1"}},
		{"decimal_u32_ip", []string{"2130706433"}},
		{"trailing_hex_label", []string{"foo.0x1a"}},
		{"trailing_num_label", []string{"foo.0177"}},
		{"out_of_range_ipv4", []string{"999.999.999.999"}},
		{"suffix_ipv4", []string{".192.168.1.50"}},
		{"suffix_numeric", []string{".123"}},
		{"suffix_hex", []string{".0x0"}},
		{"trailing_dot", []string{"example.com."}},
		{"suffix_trailing_dot", []string{".example.com."}},
		{"consecutive_dots", []string{"a..example.com"}},
		{"leading_hyphen", []string{"-a.example.com"}},
		{"trailing_hyphen", []string{"a-.example.com"}},
		{"underscore_host", []string{"a_b.example.com"}},
		{"underscore_suffix", []string{".a_b.example.com"}},
		{"label_64", []string{label64 + ".com"}},
		{"host_254", []string{host254}},
		{"ipv6_zero_compress_0", []string{"1:2:3:4:5:6:7::8"}},
		{"ipv6_multiple_ellipsis", []string{"1::2::3"}},
		{"ipv6_7_groups_no_ellipsis", []string{"1:2:3:4:5:6:7"}},
		{"ipv6_9_groups", []string{"1:2:3:4:5:6:7:8:9"}},
		{"ipv6_8_groups_trailing_ellipsis", []string{"1:2:3:4:5:6:7:8::"}},
		{"ipv6_leading_ellipsis_8_groups", []string{"::1:2:3:4:5:6:7:8"}},
		{"ipv6_6_groups_ellipsis_v4", []string{"1:2:3:4:5:6::192.0.2.1"}},
		{"ipv6_5_groups_v4", []string{"1:2:3:4:5:192.0.2.1"}},
		{"ipv6_7_groups_v4", []string{"1:2:3:4:5:6:7:192.0.2.1"}},
		{"ipv6_empty_zone", []string{"fe80::1%"}},
		{"ipv6_empty_zone_bracket", []string{"[fe80::1%]"}},
		{"ipv6_5_hex_digits", []string{"00001::1"}},
		{"ipv6_triple_colon", []string{"2001:db8:::1"}},
		{"ipv6_embedded_leading_zero", []string{"::192.0.02.1"}},
	}
	for _, tc := range invalidAllowed {
		add(hostguardOracleCase{
			Name:       "invalid_allowed/" + tc.name,
			BindAddr:   "127.0.0.1:8000",
			AllowedRaw: tc.raw,
			RawHost:    "localhost:8000",
			BareHost:   "localhost",
			Origin:     "http://localhost:8000",
			Port:       "8000",
		})
	}

	// 2. Valid ParseAllowedHosts normalization, hex-letter hostnames, IPv6 RFC 5952, boundaries.
	validAllowedSets := []struct {
		name     string
		raw      []string
		bareHost string
		rawHost  string
		origin   string
	}{
		{"empty_list", []string{}, "example.com", "example.com:8000", "http://example.com:8000"},
		{"standard_dedup", stdAllowed, "OTEL.INTERNAL", "otel.internal:8000", "https://otel.internal"},
		{"suffix_match_bare", stdAllowed, "ts.net", "ts.net:443", "https://ts.net"},
		{"suffix_match_deep", stdAllowed, "viewer.observability.svc.cluster.local", "viewer.observability.svc.cluster.local:8000", "https://viewer.observability.svc.cluster.local"},
		{"suffix_single_label", stdAllowed, "dev-box.local", "dev-box.local:8000", "http://dev-box.local:8000"},
		{"suffix_single_label_bare", stdAllowed, "local", "local:8000", "http://local:8000"},
		{"suffix_reject_concat", stdAllowed, "evilexample.com", "evilexample.com:8000", "https://evilexample.com"},
		{"suffix_reject_underscore", stdAllowed, "bad_sub.example.com", "bad_sub.example.com:8000", "https://bad_sub.example.com"},
		{"suffix_reject_hyphen_lead", stdAllowed, "-bad.example.com", "-bad.example.com:8000", "https://-bad.example.com"},
		{"suffix_reject_hyphen_trail", stdAllowed, "bad-.example.com", "bad-.example.com:8000", "https://bad-.example.com"},
		{"ipv6_canonical_tiebreak", []string{"2001:db8:0:0:1:0:0:1", "2001:db8:0:1:0:0:1:1", "2001:db8:0:1:1:1:1:1", "2001:db8::1:1:1:1:1", "fe80:0:0:0:0:0:0:0"}, "2001:DB8::1:0:0:1", "[2001:db8:0:0:1:0:0:1]:8000", "https://[2001:db8::1:0:0:1]:8000"},
		{"ipv6_embedded_v4_allowed", []string{"2001:db8::192.0.2.1", "::192.0.2.1", "64:ff9b::192.0.2.1", "1:2:3:4:5:6:192.0.2.1", "::ffff:0:192.0.2.1", "::0.0.0.1"}, "2001:db8::c000:201", "[2001:db8::192.0.2.1]:8000", "https://[2001:db8::c000:201]:8000"},
		{"ipv6_embedded_loopback_match", []string{"[::1]"}, "::0.0.0.1", "[::0.0.0.1]:8000", "http://[::0.0.0.1]:8000"},
		{"hex_letter_hostnames", []string{"dead.beef.local", "cafe", "deadbeef", "a1b2c3d4e5f6", "0xweb", "foo.0xzz", "127.0.0.1.example.com"}, "a1b2c3d4e5f6", "A1B2C3D4E5F6:8000", "https://0xweb:8443"},
		{"rfc1123_exact_63_253", []string{label63 + ".com", host253, "." + label63 + ".com"}, "sub." + label63 + ".com", host253 + ":8000", "https://" + label63 + ".com"},
		{"tabs_around_commas", []string{"\t otel.internal \t , \t .example.com \t"}, "sub.example.com", "sub.example.com:443", "https://sub.example.com"},
		{"dedup_bare_and_bracket_v6", []string{"2001:DB8:0:0::1", "[2001:db8::1]", "[2001:0db8::0001]"}, "2001:db8::1", "[2001:db8::1]:8000", "https://[2001:db8::1]:8000"},
		{"multi_slice_second_invalid", []string{"otel.example.com", "bad host"}, "otel.example.com", "otel.example.com:8000", "https://otel.example.com"},
		{"cross_slice_dedup", []string{"otel.example.com", "OTEL.EXAMPLE.COM", ".ts.net", ".TS.NET"}, "otel.example.com", "otel.example.com:8000", "https://otel.example.com"},
		{"exact_plus_suffix_overlap", []string{"a.example.com", ".example.com"}, "a.example.com", "b.example.com:8000", "https://example.com"},
		{"ipv6_bare_upper_embed_match", []string{"2001:db8::192.0.2.1"}, "2001:DB8::192.0.2.1", "[2001:DB8::192.0.2.1]:8000", "https://[2001:DB8::192.0.2.1]:8000"},
		{"ipv6_max_45_byte_literal", []string{"0000:0000:0000:0000:0000:0000:255.255.255.255"}, "::ffff:ffff", "[0000:0000:0000:0000:0000:0000:255.255.255.255]:8000", "https://[::ffff:ffff]:8000"},
	}
	for _, tc := range validAllowedSets {
		add(hostguardOracleCase{
			Name:       "valid_allowed/" + tc.name,
			BindAddr:   "127.0.0.1:8000",
			AllowedRaw: tc.raw,
			RawHost:    tc.rawHost,
			BareHost:   tc.bareHost,
			Origin:     tc.origin,
			Port:       "443",
		})
	}

	// 3. Port edge cases (18 cases).
	ports := []string{"", "0", "00", "01", "080", "1", "80", "443", "8000", "65535", "65536", "70000", "99999", "100000", "+80", "-80", "80 ", " 80", "80a"}
	for _, p := range ports {
		add(hostguardOracleCase{
			Name:       "port/" + p,
			BindAddr:   "127.0.0.1:8000",
			AllowedRaw: []string{"otel.example.com"},
			RawHost:    "otel.example.com:" + p,
			BareHost:   "otel.example.com",
			Origin:     "http://otel.example.com:" + p,
			Port:       p,
		})
	}

	// 4. Bind target classifications + wildcard bind IP vs domain + explicit bind host (32 cases).
	bindCases := []struct {
		name    string
		bind    string
		rawHost string
		origin  string
	}{
		{"empty_bind", "", "192.168.1.50:8000", "http://192.168.1.50:8000"},
		{"loopback_v4", "127.0.0.1:8000", "127.0.0.1:8000", "http://127.0.0.1:8000"},
		{"loopback_v4_port0", "127.0.0.1:0", "127.0.0.1:9999", "http://127.0.0.1:9999"},
		{"loopback_v6", "[::1]:8000", "[0::1]:8000", "http://[0::1]:8000"},
		{"explicit_localhost", "localhost:8000", "localhost:8000", "http://localhost:8000"},
		{"wildcard_v4_allows_v4", "0.0.0.0:8000", "10.244.0.15:8000", "http://10.244.0.15:8000"},
		{"wildcard_v4_allows_v6", "0.0.0.0:8000", "[fd00::1]:8000", "http://[fd00::1]:8000"},
		{"wildcard_v4_blocks_unspec_v4", "0.0.0.0:8000", "0.0.0.0:8000", "http://0.0.0.0:8000"},
		{"wildcard_v4_blocks_unspec_v6", "0.0.0.0:8000", "[::]:8000", "http://[::]:8000"},
		{"wildcard_v4_blocks_4in6", "0.0.0.0:8000", "[::ffff:192.168.1.50]:8000", "http://[::ffff:192.168.1.50]:8000"},
		{"wildcard_v4_blocks_domain", "0.0.0.0:8000", "evil.example:8000", "http://evil.example:8000"},
		{"wildcard_v4_port0", "0.0.0.0:0", "192.168.1.50:8000", "https://192.168.1.50:8000"},
		{"wildcard_v6", "[::]:8000", "100.64.1.2:8000", "http://100.64.1.2:8000"},
		{"wildcard_v6_port0", "[::]:0", "[2001:db8::1]:8000", "http://[2001:db8::1]:8000"},
		{"wildcard_v6_expanded", "[0:0:0:0:0:0:0:0]:8000", "[fd00::1]:8000", "http://[fd00::1]:8000"},
		{"wildcard_empty_host", ":8000", "192.168.1.50:8000", "http://192.168.1.50:8000"},
		{"wildcard_empty_host_port0", ":0", "192.168.1.50:8000", "http://192.168.1.50:8000"},
		{"explicit_v4", "192.168.1.50:8000", "192.168.1.50:9000", "http://192.168.1.50:9000"},
		{"explicit_v4_miss", "192.168.1.50:8000", "192.168.1.51:8000", "http://192.168.1.51:8000"},
		{"explicit_v6_canonical", "[FD00:0:0:0:0:0:0:1]:8000", "[fd00::1]:8000", "http://[fd00:0::1]:8000"},
		{"explicit_hostname_ci", "OTEL.INTERNAL:8000", "otel.internal:9000", "http://otel.internal:9000"},
		{"explicit_hostname_underscore", "my_service:8000", "MY_SERVICE:8000", "http://my_service:8000"},
		{"malformed_bind_bracket_port", "[dev-box.local:9999]:8000", "dev-box.local:8000", "http://dev-box.local:8000"},
		{"malformed_bind_bracket_v4", "[192.168.1.50]:8000", "192.168.1.50:8000", "http://192.168.1.50:8000"},
		{"malformed_bind_empty_brackets", "[]:8000", "192.168.1.50:8000", "http://192.168.1.50:8000"},
		{"malformed_bind_shorthand_hex", "0x7f000001:8000", "0x7f000001:8000", "http://0x7f000001:8000"},
		{"malformed_bind_shorthand_127_1", "127.1:8000", "192.168.1.50:8000", "http://127.1:8000"},
		{"malformed_bind_no_port", "0.0.0.0", "192.168.1.50:8000", "http://192.168.1.50:8000"},
		{"malformed_bind_port_00", "127.0.0.1:00", "192.168.1.50:8000", "http://127.0.0.1:8000"},
		{"malformed_bind_port_65536", "127.0.0.1:65536", "192.168.1.50:8000", "http://127.0.0.1:8000"},
		{"malformed_bind_4in6_unspec", "[::ffff:0.0.0.0]:8000", "192.168.1.50:8000", "http://192.168.1.50:8000"},
		{"malformed_bind_4in6_lo", "[::ffff:127.0.0.1]:8000", "192.168.1.50:8000", "http://192.168.1.50:8000"},
		{"malformed_bind_unbracketed_v6", "2001:db8::1:8000", "[2001:db8::1]:8000", "http://[2001:db8::1]:8000"},
		{"malformed_bind_space_host", " 192.168.1.50:8000", "192.168.1.50:8000", "http://192.168.1.50:8000"},
		{"malformed_bind_path_host", "host/path:8000", "host:8000", "http://host:8000"},
		{"explicit_bind_long_host254", host254 + ":8000", host254 + ":8000", "http://" + host254 + ":8000"},
	}
	for _, tc := range bindCases {
		add(hostguardOracleCase{
			Name:     "bind/" + tc.name,
			BindAddr: tc.bind,
			RawHost:  tc.rawHost,
			BareHost: tc.rawHost,
			Origin:   tc.origin,
			Port:     "8000",
		})
	}

	// 5. Loopback, RFC 6761 *.localhost, and tricky Host headers (45+ cases).
	hostHeaders := []string{
		"localhost",
		"localhost:8000",
		"LOCALHOST:8000",
		"otel.localhost",
		"otel.localhost:8000",
		"dev.otel.localhost:8000",
		"0.localhost:8000",
		"0x7f.localhost:8000",
		"127.0.0.1.localhost:8000",
		"localhost.0:8000",
		"123.app-1.localhost:8000",
		"OTEL.LOCALHOST:8000",
		localhost253 + ":8000",
		localhost254 + ":8000",
		label63 + ".localhost:8000",
		label64 + ".localhost:8000",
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
		"127.0.0.1",
		"127.0.0.1:8000",
		"127.0.0.2:8000",
		"[::1]",
		"[::1]:8000",
		"[0:0:0:0:0:0:0:1]:8000",
		"[::0.0.0.1]:8000",
		"[::127.0.0.1]:8000",
		"[::192.0.2.1]:8000",
		"[0000:0000:0000:0000:0000:0000:255.255.255.255]:8000",
		"[1::2::3]:8000",
		"[1:2:3:4:5:6:7]:8000",
		"[1:2:3:4:5:6:7:8:9]:8000",
		"[1:2:3:4:5:6:7:8::]:8000",
		"[::1:2:3:4:5:6:7:8]:8000",
		"[1:2:3:4:5:6::192.0.2.1]:8000",
		"[1:2:3:4:5:192.0.2.1]:8000",
		"[1:2:3:4:5:6:7:192.0.2.1]:8000",
		"[fe80::1%]:8000",
		"[2001:db8::1]:8000]",
		"[::1]extra:8000",
		"[::1]:80:90",
		"example.com:80:90",
		"example.com:",
		":8000",
		"[]",
		"[]:8000",
		"[",
		"]",
		"foo]:8000",
		"[foo:8000",
		"[127.0.0.1]",
		"[localhost]:8000",
		"2001:db8::1",
		"my_service:8000",
		"-bad.example.com:8000",
		"bad-.example.com:8000",
		host254 + ":8000",
		"0x7f000001:8000",
		"127.1:8000",
		"0177.0.0.1:8000",
		"0.0.0.0:8000",
		"[::]:8000",
		"[fe80::1%25en0]:8000",
		"[fe80::1%en0]:8000",
		"example.com/path",
		`example.com\path`,
		"user@example.com",
		"example.com?a=1",
		"example.com#frag",
		"example.com,evil.com",
		"example.com;evil",
		" example.com",
		"example.com ",
		"example.com\n",
		"l\xc3\xb6calhost",
	}
	for i, h := range hostHeaders {
		add(hostguardOracleCase{
			Name:       fmt.Sprintf("host_%02d", i),
			BindAddr:   "127.0.0.1:8000",
			AllowedRaw: stdAllowed,
			RawHost:    h,
			BareHost:   h,
			Origin:     "http://" + h,
			Port:       "8000",
		})
	}

	// 6. Origin, Same-Origin, CORS, and Sec-Fetch-Site matrix (40+ cases).
	originCases := []struct {
		name    string
		origin  string
		sfs     string
		rawHost string
	}{
		{"same_origin_v6_expand_left", "http://[fd00:0:0:0:0:0:0:1]:8000", "", "[fd00::1]:8000"},
		{"same_origin_v6_expand_right", "http://[fd00::1]:8000", "", "[FD00:0:0:0:0:0:0:1]:8000"},
		{"same_origin_v6_noport", "http://[fd00::1]", "", "[fd00:0:0:0:0:0:0:1]"},
		{"same_origin_v6_port_mismatch", "http://[fd00::1]:8000", "", "[fd00::1]:9000"},
		{"same_origin_v6_implicit_vs_explicit_80", "http://[fd00::1]", "", "[fd00::1]:80"},
		{"same_origin_https_implicit_vs_443", "https://otel.example.com", "", "otel.example.com:443"},
		{"same_origin_https_ci", "https://otel.example.com", "", "OTEL.EXAMPLE.COM"},
		{"same_origin_upper_scheme", "HTTP://LOCALHOST:5173", "", "localhost:5173"},
		{"same_origin_upper_scheme_v6", "HTTP://[FD00::1]:8000", "", "[fd00:0:0:0:0:0:0:1]:8000"},
		{"same_origin_mixed_https", "HtTpS://OTEL.INTERNAL:8443", "", "otel.internal:8443"},
		{"same_origin_underscore_host", "http://my_service:8000", "", "MY_SERVICE:8000"},
		{"same_origin_leading_hyphen", "http://-bad.example.com:8000", "", "-bad.example.com:8000"},
		{"same_origin_v6_embedded_v4", "http://[::192.0.2.1]:8000", "", "[::c000:201]:8000"},
		{"same_origin_v6_embedded_127", "http://[::127.0.0.1]:8000", "", "[::7f00:1]:8000"},
		{"reject_origin_null", "null", "", "127.0.0.1:8000"},
		{"reject_origin_trailing_hash", "http://localhost:5173#", "", "localhost:5173"},
		{"reject_origin_fragment", "http://localhost:5173#frag", "", "localhost:5173"},
		{"reject_origin_https_hash", "https://otel.example.com#", "", "otel.example.com"},
		{"reject_origin_trailing_query", "http://localhost:5173?", "", "localhost:5173"},
		{"reject_origin_query", "http://localhost:5173?a=1", "", "localhost:5173"},
		{"reject_origin_path", "http://localhost:5173/", "", "localhost:5173"},
		{"reject_origin_userinfo", "http://user@localhost:5173", "", "localhost:5173"},
		{"reject_origin_trailing_space", "http://localhost:5173 ", "", "localhost:5173"},
		{"reject_origin_leading_space", " http://localhost:5173", "", "localhost:5173"},
		{"reject_origin_percent", "http://otel%2eexample.com", "", "otel.example.com"},
		{"reject_origin_shorthand_hex", "http://0x7f000001:5173", "", "0x7f000001:5173"},
		{"reject_origin_unspec_v4", "http://0.0.0.0:8000", "", "0.0.0.0:8000"},
		{"reject_origin_unspec_v6", "http://[::]:8000", "", "[::]:8000"},
		{"reject_origin_ws", "ws://localhost:5173", "", "localhost:5173"},
		{"reject_origin_ftp", "ftp://localhost:5173", "", "localhost:5173"},
		{"reject_origin_empty_http_host", "http://", "", "127.0.0.1:8000"},
		{"reject_origin_empty_https_host", "https://", "", "127.0.0.1:8000"},
		{"reject_origin_bare_port", "http://:8000", "", "127.0.0.1:8000"},
		{"reject_origin_unbracketed_v6", "https://2001:db8::1", "", "[2001:db8::1]"},
		{"reject_origin_whitespace_only", " ", "", "127.0.0.1:8000"},
		{"reject_origin_4in6_v6", "http://[::ffff:127.0.0.1]:8000", "", "[::ffff:127.0.0.1]:8000"},
		{"reject_origin_4in6_hex", "http://[::ffff:7f00:1]:8000", "", "[::ffff:7f00:1]:8000"},
		{"reject_origin_special_bang", "http://foo!bar:8000", "", "127.0.0.1:8000"},
		{"reject_origin_special_plus", "http://foo+bar:8000", "", "127.0.0.1:8000"},
		{"reject_origin_special_tilde", "http://foo~bar:8000", "", "127.0.0.1:8000"},
		{"reject_origin_port_zero", "http://[::1]:0", "", "[::1]:0"},
		{"reject_origin_port_leading_zero", "http://[::1]:080", "", "[::1]:80"},
		{"reject_origin_port_overflow", "http://[::1]:65536", "", "[::1]:8000"},
		{"reject_origin_v6_zone_pct25", "http://[fe80::1%25en0]:8000", "", "127.0.0.1:8000"},
		{"reject_https_loopback_cors", "https://localhost:5173", "", "127.0.0.1:8000"},
		{"reject_https_sub_localhost_cors", "https://otel.localhost:5173", "", "127.0.0.1:8000"},
		{"allow_reverse_proxy_origin", "https://otel.internal", "", "127.0.0.1:8000"},
		{"allow_reverse_proxy_suffix", "https://viewer.tail123.ts.net", "", "127.0.0.1:8000"},
		{"block_evil_origin_with_same_site_sfs", "https://evil.example", "same-origin", "127.0.0.1:8000"},
		{"sfs_empty_origin_empty_sfs", "", "", "127.0.0.1:8000"},
		{"sfs_same_origin", "", "same-origin", "127.0.0.1:8000"},
		{"sfs_same_site", "", "same-site", "127.0.0.1:8000"},
		{"sfs_none", "", "none", "127.0.0.1:8000"},
		{"sfs_cross_site_lower", "", "cross-site", "127.0.0.1:8000"},
		{"sfs_cross_site_upper", "", "CROSS-SITE", "127.0.0.1:8000"},
		{"sfs_cross_site_ascii_space", "", " \t\r\nCross-Site\v\f ", "127.0.0.1:8000"},
		{"sfs_cross_site_nbsp_ideographic", "", "\u00a0cross-site\u3000", "127.0.0.1:8000"},
		{"sfs_cross_site_unicode_spaces", "", "\u0085\u1680\u2000\u200a\u2028\u2029\u202f\u205fcross-site\u3000", "127.0.0.1:8000"},
		{"sfs_cross_site_long_s_single", "", "cro\u017fs-site", "127.0.0.1:8000"},
		{"sfs_cross_site_long_s_double", "", "cro\u017f\u017f-site", "127.0.0.1:8000"},
		{"sfs_cross_site_long_s_upper", "", "CRO\u017fS-SITE", "127.0.0.1:8000"},
		{"sfs_cross_site_long_s_unicode_space", "", "\u2003cro\u017fs-site\u3000", "127.0.0.1:8000"},
		{"sfs_cross_site_long_s_all_three", "", "cro\u017f\u017f-\u017fite", "127.0.0.1:8000"},
		{"sfs_cross_site_long_s_short_miss", "", "cro\u017f-site", "127.0.0.1:8000"},
		{"sfs_cross_site_prefix", "", "cross-site-extra", "127.0.0.1:8000"},
	}
	for _, tc := range originCases {
		add(hostguardOracleCase{
			Name:         "origin/" + tc.name,
			BindAddr:     "127.0.0.1:8000",
			AllowedRaw:   stdAllowed,
			RawHost:      tc.rawHost,
			BareHost:     "otel.internal",
			Origin:       tc.origin,
			SecFetchSite: tc.sfs,
			Port:         "8000",
		})
	}

	return cases
}

func runBloodHostguardEval(ctx context.Context, harnessBin string, cases []hostguardOracleCase) ([]hostguardOracleResult, error) {
	payload, err := json.Marshal(cases)
	if err != nil {
		return nil, fmt.Errorf("marshal cases: %w", err)
	}
	cmd := exec.CommandContext(ctx, harnessBin, "hostguard-eval")
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("otel-blood-oracle-harness hostguard-eval failed: %w\nstderr: %s", err, stderr.String())
	}
	var results []hostguardOracleResult
	if err := json.Unmarshal(stdout.Bytes(), &results); err != nil {
		return nil, fmt.Errorf("unmarshal blood results: %w\nstdout: %s", err, stdout.String())
	}
	return results, nil
}

func TestHostguardDifferentialParity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	repoRoot, err := findRepoRoot()
	if err != nil {
		t.Fatalf("find repo root: %v", err)
	}

	harnessBin := strings.TrimSpace(os.Getenv("ORACLE_HARNESS_BIN"))
	if harnessBin == "" {
		harnessBin = filepath.Join(repoRoot, "blood", "bin", "otel-blood-oracle-harness")
	}
	if _, err := os.Stat(harnessBin); err != nil {
		t.Fatalf("oracle harness binary not found at %s (run `make -C blood build-oracle-harness` first): %v", harnessBin, err)
	}

	// Verify production binary does NOT expose the test-only `hostguard-eval` hook.
	prodBin := strings.TrimSpace(os.Getenv("ORACLE_BLOOD_BIN"))
	if prodBin == "" {
		prodBin = filepath.Join(repoRoot, "blood", "bin", "otel-blood-ingest")
	}
	if _, err := os.Stat(prodBin); err == nil {
		checkCmd := exec.CommandContext(ctx, prodBin, "hostguard-eval")
		checkCmd.Stdin = strings.NewReader("[]")
		if err := checkCmd.Run(); err == nil {
			t.Fatalf("production binary %s must not accept test-only hostguard-eval subcommand", prodBin)
		}
	}

	cases := buildHostguardParityCases()
	if len(cases) < 200 {
		t.Fatalf("expected at least 200 differential parity cases, got %d", len(cases))
	}

	bloodResults, err := runBloodHostguardEval(ctx, harnessBin, cases)
	if err != nil {
		t.Fatalf("runBloodHostguardEval: %v", err)
	}
	if len(bloodResults) != len(cases) {
		t.Fatalf("result count mismatch: got %d blood results for %d cases", len(bloodResults), len(cases))
	}

	mismatches := 0
	for i, tc := range cases {
		goRes := evalHostguardGo(tc)
		bloodRes := bloodResults[i]
		if bloodRes.AllowedPatterns == nil {
			bloodRes.AllowedPatterns = []string{}
		}
		if !reflect.DeepEqual(goRes, bloodRes) {
			mismatches++
			t.Errorf("case[%d] %q mismatch:\n  input:  bind=%q allowed=%q rawHost=%q bareHost=%q origin=%q sfs=%q port=%q\n  go:     %+v\n  blood:  %+v",
				i, tc.Name, tc.BindAddr, tc.AllowedRaw, tc.RawHost, tc.BareHost, tc.Origin, tc.SecFetchSite, tc.Port, goRes, bloodRes)
		}
	}

	t.Logf("[PASS] Go internal/hostguard vs Blood pkg/hostguard differential oracle: %d/%d cases matched 100%%",
		len(cases)-mismatches, len(cases))
}
