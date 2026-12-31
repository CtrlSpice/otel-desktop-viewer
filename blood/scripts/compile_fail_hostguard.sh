# Hostguard compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)

HOSTGUARD_DEPS='        Dep { name: "hostguard" }'

# Positive control: proves valid hostguard API usage compiles cleanly.
run_positive "hostguard_control" "$HOSTGUARD_DEPS" 'namespace probe

pub fn valid_hostguard(raw_host: str, origin: str, sfs: str) -> bool fails { hostguard.AllowedHostError } {
    let entries: [str] = ["otel.example.com", ".ts.net", "[2001:db8::1]"]
    let allowed = hostguard.parse_allowed_hosts(entries)?
    let matcher = hostguard.HostMatcher.new("127.0.0.1:8000", move allowed)
    matcher.matches_host(raw_host)
        && matcher.allow_origin(origin, sfs, raw_host)
        && hostguard.is_same_origin(origin, raw_host)
}
'

# H1. External callers cannot forge AllowedHosts directly bypassing parse_allowed_hosts.
run_negative "forge_allowed_hosts" "privacy_violation" "$HOSTGUARD_DEPS" 'namespace probe

pub fn forge_allowed() -> hostguard.AllowedHosts {
    hostguard.AllowedHosts {
        exact_hosts: Set.new<str>()
        exact_ipv4: Set.new<hostguard.Ipv4>()
        exact_ipv6: Set.new<hostguard.Ipv6>()
        suffixes: Set.new<str>()
        patterns: []
    }
}
'

# H2. External callers cannot read or mutate private AllowedHosts sets.
run_negative "mutate_allowed_hosts_priv_field" "sealed_field_read" "$HOSTGUARD_DEPS" 'namespace probe

pub fn tamper_allowed(mut ah: hostguard.AllowedHosts) {
    let _ = ah.exact_hosts.insert("evil.example")
}
'

# H3. External callers cannot construct or update HostMatcher directly bypassing HostMatcher.new.
run_negative "forge_host_matcher_update" "privacy_violation" "$HOSTGUARD_DEPS" 'namespace probe

pub fn forge_matcher(move m: hostguard.HostMatcher) -> hostguard.HostMatcher {
    hostguard.HostMatcher {
        allowed: hostguard.AllowedHosts.empty()
        ..m
    }
}
'

# H4. External callers cannot reference private MatcherState to forge HostMatcher.
run_negative "forge_host_matcher_state" "unbound_name" "$HOSTGUARD_DEPS" 'namespace probe

pub fn forge_matcher() -> hostguard.HostMatcher {
    hostguard.HostMatcher {
        state: hostguard.MatcherState.Uninitialized
        allowed: hostguard.AllowedHosts.empty()
    }
}
'

# H5. External callers cannot read private HostMatcher fields.
run_negative "read_host_matcher_priv_field" "sealed_field_read" "$HOSTGUARD_DEPS" 'namespace probe

pub fn inspect_matcher(m: hostguard.HostMatcher) -> bool {
    m.allowed.is_empty()
}
'

# H6. External callers cannot forge Ipv4 from raw bits.
run_negative "forge_hostguard_ipv4" "privacy_violation" "$HOSTGUARD_DEPS" 'namespace probe

pub fn forge_v4() -> hostguard.Ipv4 {
    hostguard.Ipv4 { bits: 0u32 }
}
'

# H7. External callers cannot forge Ipv6 from raw halves.
run_negative "forge_hostguard_ipv6" "privacy_violation" "$HOSTGUARD_DEPS" 'namespace probe

pub fn forge_v6() -> hostguard.Ipv6 {
    hostguard.Ipv6 { hi: 0u64, lo: 0u64 }
}
'

# H8. External callers cannot invoke private parse_allowed_host_entry helper.
run_negative "call_priv_parse_allowed_host_entry" "unbound_name" "$HOSTGUARD_DEPS" 'namespace probe

pub fn bypass_entry_parser() {
    let b: [u8] = "example.com"
    let _ = try hostguard.parse_allowed_host_entry(b)
}
'
