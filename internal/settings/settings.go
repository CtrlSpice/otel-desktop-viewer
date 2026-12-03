package settings

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
)

// ErrInvalidSettings indicates a caller or settings file supplied invalid startup settings.
var ErrInvalidSettings = errors.New("invalid settings")

// Source identifies where a running setting value came from.
type Source string

const (
	SourceDefault Source = "default"
	SourceFile    Source = "file"
	SourceFlag    Source = "flag"
)

// ValidSource reports whether s is a recognized setting source value.
func ValidSource(s Source) bool {
	switch s {
	case SourceDefault, SourceFile, SourceFlag:
		return true
	default:
		return false
	}
}

// Values holds the resolved startup and redaction settings used by the viewer.
type Values struct {
	Host                  string   `json:"host"`
	HTTPPort              int      `json:"httpPort"`
	GRPCPort              int      `json:"grpcPort"`
	BrowserPort           int      `json:"browserPort"`
	OpenBrowser           bool     `json:"openBrowser"`
	DBMaxSize             string   `json:"dbMaxSize"`
	DBMaxMemory           string   `json:"dbMaxMemory"`
	SelfTelemetryEndpoint string   `json:"selfTelemetryEndpoint"`
	BlockedKeyPatterns    []string `json:"blockedKeyPatterns"`
	BlockedValues         []string `json:"blockedValues"`
}

// FileValues holds optional saved overrides stored in settings.json.
// Nil fields inherit the built-in default or active CLI flag.
type FileValues struct {
	Host                  *string   `json:"host,omitempty"`
	HTTPPort              *int      `json:"httpPort,omitempty"`
	GRPCPort              *int      `json:"grpcPort,omitempty"`
	BrowserPort           *int      `json:"browserPort,omitempty"`
	OpenBrowser           *bool     `json:"openBrowser,omitempty"`
	DBMaxSize             *string   `json:"dbMaxSize,omitempty"`
	DBMaxMemory           *string   `json:"dbMaxMemory,omitempty"`
	SelfTelemetryEndpoint *string   `json:"selfTelemetryEndpoint,omitempty"`
	BlockedKeyPatterns    *[]string `json:"blockedKeyPatterns,omitempty"`
	BlockedValues         *[]string `json:"blockedValues,omitempty"`
}

// Overrides holds optional CLI flag overrides passed on process launch.
type Overrides struct {
	Host                  *string
	HTTPPort              *int
	GRPCPort              *int
	BrowserPort           *int
	OpenBrowser           *bool
	DBMaxSize             *string
	DBMaxMemory           *string
	SelfTelemetryEndpoint *string
	BlockedKeyPatterns    *[]string
	BlockedValues         *[]string
}

// Sources records the active source ("default", "file", or "flag") for each setting.
type Sources struct {
	Host                  Source `json:"host"`
	HTTPPort              Source `json:"httpPort"`
	GRPCPort              Source `json:"grpcPort"`
	BrowserPort           Source `json:"browserPort"`
	OpenBrowser           Source `json:"openBrowser"`
	DBMaxSize             Source `json:"dbMaxSize"`
	DBMaxMemory           Source `json:"dbMaxMemory"`
	SelfTelemetryEndpoint Source `json:"selfTelemetryEndpoint"`
	BlockedKeyPatterns    Source `json:"blockedKeyPatterns"`
	BlockedValues         Source `json:"blockedValues"`
}

// Resolved pairs effective startup values with saved overrides, defaults, and sources.
type Resolved struct {
	Effective Values
	Saved     FileValues
	Defaults  Values
	Sources   Sources
}

// Snapshot is the HTTP API representation returned by GET and PUT /api/settings.
type Snapshot struct {
	Effective             Values     `json:"effective"`
	Saved                 FileValues `json:"saved"`
	Defaults              Values     `json:"defaults"`
	Sources               Sources    `json:"sources"`
	RestartRequired       bool       `json:"restartRequired"`
	RestartRequiredFields []string   `json:"restartRequiredFields"`
}

// Defaults returns the built-in viewer startup defaults.
func Defaults() Values {
	return Values{
		Host:                  "localhost",
		HTTPPort:              4318,
		GRPCPort:              4317,
		BrowserPort:           8000,
		OpenBrowser:           true,
		DBMaxSize:             DefaultDBMaxSize,
		DBMaxMemory:           DefaultDBMaxMemory,
		SelfTelemetryEndpoint: "",
		BlockedKeyPatterns:    []string{},
		BlockedValues:         []string{},
	}
}

// DefaultSources returns Sources with every field set to SourceDefault.
func DefaultSources() Sources {
	return Sources{
		Host:                  SourceDefault,
		HTTPPort:              SourceDefault,
		GRPCPort:              SourceDefault,
		BrowserPort:           SourceDefault,
		OpenBrowser:           SourceDefault,
		DBMaxSize:             SourceDefault,
		DBMaxMemory:           SourceDefault,
		SelfTelemetryEndpoint: SourceDefault,
		BlockedKeyPatterns:    SourceDefault,
		BlockedValues:         SourceDefault,
	}
}

// ToMap returns Sources keyed by JSON field name for collector confmap serialization.
func (s Sources) ToMap() map[string]string {
	return map[string]string{
		"host":                  string(s.Host),
		"httpPort":              string(s.HTTPPort),
		"grpcPort":              string(s.GRPCPort),
		"browserPort":           string(s.BrowserPort),
		"openBrowser":           string(s.OpenBrowser),
		"dbMaxSize":             string(s.DBMaxSize),
		"dbMaxMemory":           string(s.DBMaxMemory),
		"selfTelemetryEndpoint": string(s.SelfTelemetryEndpoint),
		"blockedKeyPatterns":    string(s.BlockedKeyPatterns),
		"blockedValues":         string(s.BlockedValues),
	}
}

// SourcesFromMap reconstructs Sources from map entries, falling back to SourceDefault.
func SourcesFromMap(m map[string]string) Sources {
	pick := func(key string) Source {
		s := Source(m[key])
		if ValidSource(s) {
			return s
		}
		return SourceDefault
	}
	return Sources{
		Host:                  pick("host"),
		HTTPPort:              pick("httpPort"),
		GRPCPort:              pick("grpcPort"),
		BrowserPort:           pick("browserPort"),
		OpenBrowser:           pick("openBrowser"),
		DBMaxSize:             pick("dbMaxSize"),
		DBMaxMemory:           pick("dbMaxMemory"),
		SelfTelemetryEndpoint: pick("selfTelemetryEndpoint"),
		BlockedKeyPatterns:    pick("blockedKeyPatterns"),
		BlockedValues:         pick("blockedValues"),
	}
}

// NormalizeFileValues returns a deep copy of v with trimmed string pointers and normalized endpoints.
func NormalizeFileValues(v FileValues) FileValues {
	return FileValues{
		Host:                  cloneTrimmedStringPtr(v.Host),
		HTTPPort:              cloneIntPtr(v.HTTPPort),
		GRPCPort:              cloneIntPtr(v.GRPCPort),
		BrowserPort:           cloneIntPtr(v.BrowserPort),
		OpenBrowser:           cloneBoolPtr(v.OpenBrowser),
		DBMaxSize:             cloneTrimmedStringPtr(v.DBMaxSize),
		DBMaxMemory:           cloneTrimmedStringPtr(v.DBMaxMemory),
		SelfTelemetryEndpoint: normalizeEndpointPtr(v.SelfTelemetryEndpoint),
		BlockedKeyPatterns:    normalizePatternSlicePtr(v.BlockedKeyPatterns),
		BlockedValues:         normalizePatternSlicePtr(v.BlockedValues),
	}
}

// ValidateFileValues checks any non-nil fields in v.
func ValidateFileValues(v FileValues) error {
	if v.Host != nil {
		if err := validateHost(*v.Host); err != nil {
			return err
		}
	}
	if err := validateOptionalPort("httpPort", v.HTTPPort); err != nil {
		return err
	}
	if err := validateOptionalPort("grpcPort", v.GRPCPort); err != nil {
		return err
	}
	if err := validateOptionalPort("browserPort", v.BrowserPort); err != nil {
		return err
	}
	if v.DBMaxSize != nil {
		if err := validateDBMaxSize(*v.DBMaxSize); err != nil {
			return err
		}
	}
	if v.DBMaxMemory != nil {
		if err := validateDBMaxMemory(*v.DBMaxMemory); err != nil {
			return err
		}
	}
	if v.SelfTelemetryEndpoint != nil {
		if err := validateEndpoint(*v.SelfTelemetryEndpoint); err != nil {
			return err
		}
	}
	if v.BlockedKeyPatterns != nil {
		if err := validatePatterns("blockedKeyPatterns", *v.BlockedKeyPatterns); err != nil {
			return err
		}
	}
	if v.BlockedValues != nil {
		if err := validatePatterns("blockedValues", *v.BlockedValues); err != nil {
			return err
		}
	}
	return nil
}

// ValidateValues checks all resolved concrete startup settings.
func ValidateValues(v Values) error {
	if err := validateHost(v.Host); err != nil {
		return err
	}
	if err := validatePort("httpPort", v.HTTPPort); err != nil {
		return err
	}
	if err := validatePort("grpcPort", v.GRPCPort); err != nil {
		return err
	}
	if err := validatePort("browserPort", v.BrowserPort); err != nil {
		return err
	}
	if v.HTTPPort == v.GRPCPort || v.HTTPPort == v.BrowserPort || v.GRPCPort == v.BrowserPort {
		return fmt.Errorf("%w: httpPort, grpcPort, and browserPort must be distinct", ErrInvalidSettings)
	}
	if err := validateDBMaxSize(v.DBMaxSize); err != nil {
		return err
	}
	if err := validateDBMaxMemory(v.DBMaxMemory); err != nil {
		return err
	}
	if err := validateEndpoint(v.SelfTelemetryEndpoint); err != nil {
		return err
	}
	if err := validatePatterns("blockedKeyPatterns", v.BlockedKeyPatterns); err != nil {
		return err
	}
	return validatePatterns("blockedValues", v.BlockedValues)
}

// Resolve computes effective settings with default -> file -> flag precedence and
// merges CLI redaction patterns onto saved rules.
func Resolve(saved FileValues, flags Overrides) (Resolved, error) {
	if err := ValidateFileValues(saved); err != nil {
		return Resolved{}, err
	}
	normalized := NormalizeFileValues(saved)
	if err := ValidateFileValues(normalized); err != nil {
		return Resolved{}, err
	}
	if flags.BlockedKeyPatterns != nil {
		if err := validatePatterns("blockedKeyPatterns", *flags.BlockedKeyPatterns); err != nil {
			return Resolved{}, err
		}
	}
	if flags.BlockedValues != nil {
		if err := validatePatterns("blockedValues", *flags.BlockedValues); err != nil {
			return Resolved{}, err
		}
	}

	defaults := Defaults()
	effective := defaults
	sources := DefaultSources()

	applyFile(&effective, &sources, normalized)
	applyFlags(&effective, &sources, flags, defaults)

	effective.Host = strings.TrimSpace(effective.Host)
	effective.DBMaxSize = strings.TrimSpace(effective.DBMaxSize)
	effective.DBMaxMemory = strings.TrimSpace(effective.DBMaxMemory)
	effective.SelfTelemetryEndpoint = NormalizeEndpoint(effective.SelfTelemetryEndpoint)
	effective.BlockedKeyPatterns = normalizePatternSlice(effective.BlockedKeyPatterns)
	effective.BlockedValues = normalizePatternSlice(effective.BlockedValues)

	if err := ValidateValues(effective); err != nil {
		return Resolved{}, err
	}

	return Resolved{
		Effective: effective,
		Saved:     normalized,
		Defaults:  defaults,
		Sources:   sources,
	}, nil
}

// RestartRequiredFields reports which settings in currentSaved differ from the running process.
func RestartRequiredFields(running Values, sources Sources, startupSaved, currentSaved FileValues) []string {
	var flagKeys, flagValues []string
	normStartup := NormalizeFileValues(startupSaved)
	if sources.BlockedKeyPatterns == SourceFlag {
		flagKeys = subtractPatterns(normalizePatternSlice(running.BlockedKeyPatterns), derefPatterns(normStartup.BlockedKeyPatterns))
	}
	if sources.BlockedValues == SourceFlag {
		flagValues = subtractPatterns(normalizePatternSlice(running.BlockedValues), derefPatterns(normStartup.BlockedValues))
	}
	return restartRequiredFieldsWithFlags(running, sources, normStartup, currentSaved, flagKeys, flagValues)
}

func restartRequiredFieldsWithFlags(running Values, sources Sources, startupSaved, currentSaved FileValues, flagKeys, flagValues []string) []string {
	defaults := Defaults()
	next := defaults
	nextSources := DefaultSources()
	normCurrent := NormalizeFileValues(currentSaved)
	applyFile(&next, &nextSources, normCurrent)

	startupNext := defaults
	startupSources := DefaultSources()
	applyFile(&startupNext, &startupSources, NormalizeFileValues(startupSaved))

	runningHost := strings.TrimSpace(running.Host)
	runningSize := strings.TrimSpace(running.DBMaxSize)
	if runningSize == "" {
		runningSize = defaults.DBMaxSize
	}
	runningMemory := strings.TrimSpace(running.DBMaxMemory)
	if runningMemory == "" {
		runningMemory = defaults.DBMaxMemory
	}
	runningEndpoint := NormalizeEndpoint(running.SelfTelemetryEndpoint)
	runningKeys := normalizePatternSlice(running.BlockedKeyPatterns)
	runningValues := normalizePatternSlice(running.BlockedValues)

	expectedKeys := mergePatternSlices(next.BlockedKeyPatterns, flagKeys)
	expectedValues := mergePatternSlices(next.BlockedValues, flagValues)

	changed := make([]string, 0, 10)
	check := func(name string, src Source, sameAsRunning, sameSavedAsStartup bool) {
		if sameAsRunning {
			return
		}
		if src == SourceFlag && sameSavedAsStartup {
			return
		}
		changed = append(changed, name)
	}

	check("host", sources.Host, runningHost == next.Host, startupNext.Host == next.Host)
	check("httpPort", sources.HTTPPort, running.HTTPPort == next.HTTPPort, startupNext.HTTPPort == next.HTTPPort)
	check("grpcPort", sources.GRPCPort, running.GRPCPort == next.GRPCPort, startupNext.GRPCPort == next.GRPCPort)
	check("browserPort", sources.BrowserPort, running.BrowserPort == next.BrowserPort, startupNext.BrowserPort == next.BrowserPort)
	check("openBrowser", sources.OpenBrowser, running.OpenBrowser == next.OpenBrowser, startupNext.OpenBrowser == next.OpenBrowser)
	check("dbMaxSize", sources.DBMaxSize, equalByteSize(runningSize, next.DBMaxSize), equalByteSize(startupNext.DBMaxSize, next.DBMaxSize))
	check("dbMaxMemory", sources.DBMaxMemory, equalByteSize(runningMemory, next.DBMaxMemory), equalByteSize(startupNext.DBMaxMemory, next.DBMaxMemory))
	check("selfTelemetryEndpoint", sources.SelfTelemetryEndpoint, runningEndpoint == next.SelfTelemetryEndpoint, startupNext.SelfTelemetryEndpoint == next.SelfTelemetryEndpoint)
	if !slices.Equal(runningKeys, expectedKeys) {
		changed = append(changed, "blockedKeyPatterns")
	}
	if !slices.Equal(runningValues, expectedValues) {
		changed = append(changed, "blockedValues")
	}

	return changed
}

// SplitEndpoint parses net.JoinHostPort safely for running extension configs.
func SplitEndpoint(endpoint, defaultHost string, defaultPort int) (string, int) {
	host, portStr, err := net.SplitHostPort(endpoint)
	if err != nil {
		return defaultHost, defaultPort
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		port = defaultPort
	}
	host = strings.TrimSpace(host)
	if host == "" {
		host = defaultHost
	}
	return host, port
}

func applyFile(effective *Values, sources *Sources, saved FileValues) {
	if saved.Host != nil {
		effective.Host = *saved.Host
		sources.Host = SourceFile
	}
	if saved.HTTPPort != nil {
		effective.HTTPPort = *saved.HTTPPort
		sources.HTTPPort = SourceFile
	}
	if saved.GRPCPort != nil {
		effective.GRPCPort = *saved.GRPCPort
		sources.GRPCPort = SourceFile
	}
	if saved.BrowserPort != nil {
		effective.BrowserPort = *saved.BrowserPort
		sources.BrowserPort = SourceFile
	}
	if saved.OpenBrowser != nil {
		effective.OpenBrowser = *saved.OpenBrowser
		sources.OpenBrowser = SourceFile
	}
	if saved.DBMaxSize != nil {
		effective.DBMaxSize = *saved.DBMaxSize
		sources.DBMaxSize = SourceFile
	}
	if saved.DBMaxMemory != nil {
		effective.DBMaxMemory = *saved.DBMaxMemory
		sources.DBMaxMemory = SourceFile
	}
	if saved.SelfTelemetryEndpoint != nil {
		effective.SelfTelemetryEndpoint = *saved.SelfTelemetryEndpoint
		sources.SelfTelemetryEndpoint = SourceFile
	}
	if saved.BlockedKeyPatterns != nil {
		effective.BlockedKeyPatterns = normalizePatternSlice(*saved.BlockedKeyPatterns)
		sources.BlockedKeyPatterns = SourceFile
	}
	if saved.BlockedValues != nil {
		effective.BlockedValues = normalizePatternSlice(*saved.BlockedValues)
		sources.BlockedValues = SourceFile
	}
}

func applyFlags(effective *Values, sources *Sources, flags Overrides, defaults Values) {
	if flags.Host != nil {
		effective.Host = *flags.Host
		sources.Host = SourceFlag
	}
	if flags.HTTPPort != nil {
		effective.HTTPPort = *flags.HTTPPort
		sources.HTTPPort = SourceFlag
	}
	if flags.GRPCPort != nil {
		effective.GRPCPort = *flags.GRPCPort
		sources.GRPCPort = SourceFlag
	}
	if flags.BrowserPort != nil {
		effective.BrowserPort = *flags.BrowserPort
		sources.BrowserPort = SourceFlag
	}
	if flags.OpenBrowser != nil {
		effective.OpenBrowser = *flags.OpenBrowser
		sources.OpenBrowser = SourceFlag
	}
	if flags.DBMaxSize != nil {
		trimmed := strings.TrimSpace(*flags.DBMaxSize)
		if trimmed == "" {
			effective.DBMaxSize = defaults.DBMaxSize
		} else {
			effective.DBMaxSize = trimmed
		}
		sources.DBMaxSize = SourceFlag
	}
	if flags.DBMaxMemory != nil {
		trimmed := strings.TrimSpace(*flags.DBMaxMemory)
		if trimmed == "" {
			effective.DBMaxMemory = defaults.DBMaxMemory
		} else {
			effective.DBMaxMemory = trimmed
		}
		sources.DBMaxMemory = SourceFlag
	}
	if flags.SelfTelemetryEndpoint != nil {
		effective.SelfTelemetryEndpoint = *flags.SelfTelemetryEndpoint
		sources.SelfTelemetryEndpoint = SourceFlag
	}
	if flags.BlockedKeyPatterns != nil {
		effective.BlockedKeyPatterns = mergePatternSlices(effective.BlockedKeyPatterns, *flags.BlockedKeyPatterns)
		sources.BlockedKeyPatterns = SourceFlag
	}
	if flags.BlockedValues != nil {
		effective.BlockedValues = mergePatternSlices(effective.BlockedValues, *flags.BlockedValues)
		sources.BlockedValues = SourceFlag
	}
}

func validateHost(raw string) error {
	host := strings.TrimSpace(raw)
	if host == "" {
		return fmt.Errorf("%w: host cannot be empty", ErrInvalidSettings)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.Zone() != "" {
			return fmt.Errorf("%w: host %q cannot include an IPv6 zone", ErrInvalidSettings, raw)
		}
		return nil
	}
	for _, r := range host {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r <= 0x20 || r == 0x7f {
			return fmt.Errorf("%w: host %q cannot contain whitespace or control characters", ErrInvalidSettings, raw)
		}
		switch r {
		case '?', '%', '/', ':', '[', ']', '@', '#', '\\', '<', '>', '"', '{', '}', '|', '^', '`':
			return fmt.Errorf("%w: host %q contains invalid character %q", ErrInvalidSettings, raw, r)
		}
	}
	return nil
}

func validateOptionalPort(name string, port *int) error {
	if port == nil {
		return nil
	}
	return validatePort(name, *port)
}

func validatePort(name string, port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("%w: %s %d must be between 1 and 65535", ErrInvalidSettings, name, port)
	}
	return nil
}

func validateByteLimit(field, emptyHint, raw string, parse func(string) (int64, error)) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("%w: %s cannot be empty (%s)", ErrInvalidSettings, field, emptyHint)
	}
	n, err := parse(trimmed)
	if err != nil || n < 0 {
		return fmt.Errorf("%w: invalid %s %q: %v", ErrInvalidSettings, field, raw, err)
	}
	return nil
}

func validateDBMaxSize(raw string) error {
	return validateByteLimit("dbMaxSize", `use "0" to disable pruning`, raw, ParseByteSize)
}

func validateDBMaxMemory(raw string) error {
	return validateByteLimit("dbMaxMemory", `use "0" for DuckDB's default`, raw, ParseDBMaxMemory)
}

// NormalizeEndpoint trims whitespace, lowercases http and https schemes, and strips a bare root slash.
func NormalizeEndpoint(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if scheme, rest, ok := strings.Cut(trimmed, "://"); ok {
		lower := strings.ToLower(scheme)
		if lower == "http" || lower == "https" {
			if strings.HasSuffix(rest, "/") && strings.Count(rest, "/") == 1 && !strings.ContainsAny(rest, "?#") {
				rest = strings.TrimSuffix(rest, "/")
			}
			return lower + "://" + rest
		}
	}
	return trimmed
}

func parseStrictPort(portStr string) (int, error) {
	if portStr == "" {
		return 0, fmt.Errorf("%w: invalid selfTelemetryEndpoint port", ErrInvalidSettings)
	}
	for i := 0; i < len(portStr); i++ {
		if portStr[i] < '0' || portStr[i] > '9' {
			return 0, fmt.Errorf("%w: invalid selfTelemetryEndpoint port", ErrInvalidSettings)
		}
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("%w: invalid selfTelemetryEndpoint port", ErrInvalidSettings)
	}
	return port, nil
}

func validateBracketedIPv6(hostPort, hostname string) error {
	if !strings.HasPrefix(hostPort, "[") {
		return nil
	}
	addr, err := netip.ParseAddr(hostname)
	if err != nil || !addr.Is6() || addr.Zone() != "" {
		return fmt.Errorf("%w: invalid selfTelemetryEndpoint host", ErrInvalidSettings)
	}
	return nil
}

func validateEndpoint(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	for _, r := range trimmed {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r <= 0x20 || r == 0x7f {
			return fmt.Errorf("%w: selfTelemetryEndpoint %q cannot contain whitespace or control characters", ErrInvalidSettings, raw)
		}
	}
	if strings.ContainsAny(trimmed, "#%") {
		return fmt.Errorf("%w: selfTelemetryEndpoint %q cannot include fragments or percent-encoding", ErrInvalidSettings, raw)
	}
	if strings.Contains(trimmed, "://") {
		u, err := url.ParseRequestURI(trimmed)
		if err != nil {
			return fmt.Errorf("%w: invalid selfTelemetryEndpoint %q", ErrInvalidSettings, raw)
		}
		if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
			return fmt.Errorf("%w: selfTelemetryEndpoint scheme must be http or https", ErrInvalidSettings)
		}
		if u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
			return fmt.Errorf("%w: selfTelemetryEndpoint %q cannot include credentials, query parameters, or fragments", ErrInvalidSettings, raw)
		}
		if (u.Path != "" && u.Path != "/") || (u.RawPath != "" && u.RawPath != "/") {
			return fmt.Errorf("%w: selfTelemetryEndpoint %q cannot include a URL path", ErrInvalidSettings, raw)
		}
		if strings.HasSuffix(u.Host, ":") {
			return fmt.Errorf("%w: invalid selfTelemetryEndpoint port", ErrInvalidSettings)
		}
		if err := validateBracketedIPv6(u.Host, u.Hostname()); err != nil {
			return err
		}
		if err := validateHost(u.Hostname()); err != nil {
			return fmt.Errorf("%w: invalid selfTelemetryEndpoint host", ErrInvalidSettings)
		}
		if portStr := u.Port(); portStr != "" {
			if _, err := parseStrictPort(portStr); err != nil {
				return err
			}
		}
		return nil
	}
	u, err := url.ParseRequestURI("http://" + trimmed)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || u.Path != "" || u.RawPath != "" {
		return fmt.Errorf("%w: invalid selfTelemetryEndpoint %q (expected host:port or http(s) URL)", ErrInvalidSettings, raw)
	}
	host, portStr, err := net.SplitHostPort(trimmed)
	if err != nil {
		return fmt.Errorf("%w: invalid selfTelemetryEndpoint %q (expected host:port or http(s) URL)", ErrInvalidSettings, raw)
	}
	if err := validateBracketedIPv6(trimmed, host); err != nil {
		return err
	}
	if err := validateHost(host); err != nil {
		return fmt.Errorf("%w: invalid selfTelemetryEndpoint host", ErrInvalidSettings)
	}
	if _, err := parseStrictPort(portStr); err != nil {
		return err
	}
	return nil
}

func equalByteSize(a, b string) bool {
	bytesA, errA := ParseByteSize(a)
	bytesB, errB := ParseByteSize(b)
	if errA == nil && errB == nil && bytesA >= 0 && bytesB >= 0 {
		return bytesA == bytesB
	}
	return strings.TrimSpace(a) == strings.TrimSpace(b)
}

func normalizeEndpointPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := NormalizeEndpoint(*p)
	return &v
}

func cloneTrimmedStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	return &v
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func validatePatterns(field string, patterns []string) error {
	if err := redaction.ValidateCustomPatterns(field, patterns); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSettings, err)
	}
	return nil
}

func normalizePatternSlice(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			out = append(out, "")
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func mergePatternSlices(base, extra []string) []string {
	if len(base) == 0 && len(extra) == 0 {
		return []string{}
	}
	combined := make([]string, 0, len(base)+len(extra))
	combined = append(combined, base...)
	combined = append(combined, extra...)
	return normalizePatternSlice(combined)
}

func normalizePatternSlicePtr(p *[]string) *[]string {
	if p == nil {
		return nil
	}
	v := normalizePatternSlice(*p)
	if len(v) == 0 {
		return nil
	}
	return &v
}
