# Hostguard compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)
# Uses structured `blood check --json` + `jq` verification asserting `.ok == false`,
# zero `syntax_error` / parse errors, and exact diagnostic codes.

HOSTGUARD_DEPS='        Dep { name: "hostguard" }'

run_negative_hostguard_json() {
  local label="$1"
  local expected_codes_csv="$2"
  local deps="$3"
  local body="$4"
  local manifest_extra="${5:-}"

  write_probe "$deps" "$body" "$manifest_extra"
  set +e
  local json_out
  json_out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check --json probe 2>/dev/null)
  local rc=$?
  set -e
  if [ "$rc" -eq 0 ]; then
    echo "FAIL [compile-fail] $label: compiled successfully (should have been rejected!)"
    FAIL=$((FAIL + 1))
    return
  fi
  if ! command -v jq >/dev/null 2>&1; then
    echo "FAIL [compile-fail] $label: jq is required for structured JSON diagnostic verification"
    FAIL=$((FAIL + 1))
    return
  fi
  if ! printf '%s\n' "$json_out" | jq -e '.ok == false and (.diagnostics | type == "array") and (.diagnostics | length > 0)' >/dev/null 2>&1; then
    echo "FAIL [compile-fail] $label: blood check --json did not return {.ok:false, .diagnostics:[...]}:"
    echo "$json_out"
    FAIL=$((FAIL + 1))
    return
  fi
  if ! printf '%s\n' "$json_out" | jq -e '[.diagnostics[] | select(test("rejected (syntax_error|parse_error|lexer_error):"))] | length == 0' >/dev/null 2>&1; then
    echo "FAIL [compile-fail] $label: rejected due to syntax/parse error instead of targeted invariant:"
    printf '%s\n' "$json_out" | jq -r '.diagnostics[]'
    FAIL=$((FAIL + 1))
    return
  fi
  if printf '%s\n' "$json_out" | jq -e --arg codes "$expected_codes_csv" '
    ($codes | split(",")) as $want
    | any(.diagnostics[]; (capture("rejected (?<code>[a-z0-9_]+):")? // {code: ""}).code as $c | ($want | index($c) != null))
  ' >/dev/null 2>&1; then
    local matched_code
    matched_code=$(printf '%s\n' "$json_out" | jq -r '.diagnostics[] | (capture("rejected (?<code>[a-z0-9_]+):")? // empty).code' | head -n 1)
    echo "PASS [compile-fail:json] $label -> code=$matched_code"
    PASS=$((PASS + 1))
  else
    echo "FAIL [compile-fail] $label: rejected, but diagnostic code(s) did not match expected [$expected_codes_csv]:"
    printf '%s\n' "$json_out" | jq -r '.diagnostics[]'
    FAIL=$((FAIL + 1))
  fi
}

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
run_negative_hostguard_json "forge_allowed_hosts" "privacy_violation" "$HOSTGUARD_DEPS" 'namespace probe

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
run_negative_hostguard_json "mutate_allowed_hosts_priv_field" "sealed_field_read" "$HOSTGUARD_DEPS" 'namespace probe

pub fn tamper_allowed(mut ah: hostguard.AllowedHosts) {
    let _ = ah.exact_hosts.insert("evil.example")
}
'

# H3. External callers cannot construct or update HostMatcher directly bypassing HostMatcher.new.
run_negative_hostguard_json "forge_host_matcher_update" "privacy_violation" "$HOSTGUARD_DEPS" 'namespace probe

pub fn forge_matcher(move m: hostguard.HostMatcher) -> hostguard.HostMatcher {
    hostguard.HostMatcher {
        allowed: hostguard.AllowedHosts.empty()
        ..m
    }
}
'

# H4. External callers cannot reference private MatcherState to forge HostMatcher.
run_negative_hostguard_json "forge_host_matcher_state" "unbound_name" "$HOSTGUARD_DEPS" 'namespace probe

pub fn forge_matcher() -> hostguard.HostMatcher {
    hostguard.HostMatcher {
        state: hostguard.MatcherState.Uninitialized
        allowed: hostguard.AllowedHosts.empty()
    }
}
'

# H5. External callers cannot read private HostMatcher fields.
run_negative_hostguard_json "read_host_matcher_priv_field" "sealed_field_read" "$HOSTGUARD_DEPS" 'namespace probe

pub fn inspect_matcher(m: hostguard.HostMatcher) -> bool {
    m.allowed.is_empty()
}
'

# H6. External callers cannot forge Ipv4 from raw bits.
run_negative_hostguard_json "forge_hostguard_ipv4" "privacy_violation" "$HOSTGUARD_DEPS" 'namespace probe

pub fn forge_v4() -> hostguard.Ipv4 {
    hostguard.Ipv4 { bits: 0u32 }
}
'

# H7. External callers cannot forge Ipv6 from raw halves.
run_negative_hostguard_json "forge_hostguard_ipv6" "privacy_violation" "$HOSTGUARD_DEPS" 'namespace probe

pub fn forge_v6() -> hostguard.Ipv6 {
    hostguard.Ipv6 { hi: 0u64, lo: 0u64 }
}
'

# H8. External callers cannot invoke private parse_allowed_host_entry helper.
run_negative_hostguard_json "call_priv_parse_allowed_host_entry" "unbound_name" "$HOSTGUARD_DEPS" 'namespace probe

pub fn bypass_entry_parser() {
    let b: [u8] = "example.com"
    let _ = try hostguard.parse_allowed_host_entry(b)
}
'
