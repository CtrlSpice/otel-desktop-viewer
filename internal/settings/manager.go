package settings

import (
	"context"
	"sync"
)

// RedactionApplier hot-swaps custom redaction patterns in the running process.
type RedactionApplier func(blockedKeyPatterns, blockedValues []string) error

// ManagerOption configures optional Manager behaviour.
type ManagerOption func(*Manager)

// WithRedactionApplier wires live in-process redaction updates so saving custom
// patterns applies immediately without requiring a viewer restart.
func WithRedactionApplier(fn RedactionApplier) ManagerOption {
	return func(m *Manager) {
		m.applyRedaction = fn
	}
}

// WithFlagRedactionPatterns records startup CLI redaction patterns so live updates
// keep CLI flag rules active alongside newly saved rules for the current run.
func WithFlagRedactionPatterns(blockedKeyPatterns, blockedValues []string) ManagerOption {
	return func(m *Manager) {
		m.hasExplicitFlagPatterns = true
		m.flagKeyPatterns = normalizePatternSlice(blockedKeyPatterns)
		m.flagValues = normalizePatternSlice(blockedValues)
	}
}

// Manager synchronizes reads and writes to settings.json against the running process snapshot.
type Manager struct {
	mu                      sync.Mutex
	path                    string
	running                 Values
	sources                 Sources
	startupSaved            FileValues
	flagKeyPatterns         []string
	flagValues              []string
	hasExplicitFlagPatterns bool
	applyRedaction          RedactionApplier
}

// NewManager creates a concurrency-safe settings manager for the running viewer.
func NewManager(path string, running Values, sources Sources, startupSaved FileValues, opts ...ManagerOption) *Manager {
	running.BlockedKeyPatterns = normalizePatternSlice(running.BlockedKeyPatterns)
	running.BlockedValues = normalizePatternSlice(running.BlockedValues)
	normStartup := NormalizeFileValues(startupSaved)
	m := &Manager{
		path:         path,
		running:      running,
		sources:      sources,
		startupSaved: normStartup,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	if !m.hasExplicitFlagPatterns {
		if sources.BlockedKeyPatterns == SourceFlag {
			m.flagKeyPatterns = subtractPatterns(running.BlockedKeyPatterns, derefPatterns(normStartup.BlockedKeyPatterns))
		}
		if sources.BlockedValues == SourceFlag {
			m.flagValues = subtractPatterns(running.BlockedValues, derefPatterns(normStartup.BlockedValues))
		}
	}
	return m
}

func derefPatterns(p *[]string) []string {
	if p == nil {
		return nil
	}
	return *p
}

func subtractPatterns(all, saved []string) []string {
	if len(saved) == 0 {
		return normalizePatternSlice(all)
	}
	savedSet := make(map[string]struct{}, len(saved))
	for _, item := range saved {
		savedSet[item] = struct{}{}
	}
	out := make([]string, 0, len(all))
	for _, item := range all {
		if _, ok := savedSet[item]; !ok {
			out = append(out, item)
		}
	}
	return normalizePatternSlice(out)
}

func (m *Manager) redactionFlagOverrides() Overrides {
	var overrides Overrides
	if len(m.flagKeyPatterns) > 0 {
		keys := append([]string(nil), m.flagKeyPatterns...)
		overrides.BlockedKeyPatterns = &keys
	}
	if len(m.flagValues) > 0 {
		values := append([]string(nil), m.flagValues...)
		overrides.BlockedValues = &values
	}
	return overrides
}

// Get reads current saved settings from disk and computes restart state against the running viewer.
func (m *Manager) Get(ctx context.Context) (Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	saved, err := LoadFile(m.path)
	if err != nil {
		return Snapshot{}, err
	}
	return m.snapshotFor(saved), nil
}

// Update validates and atomically persists saved settings, then returns the updated snapshot.
func (m *Manager) Update(ctx context.Context, next FileValues) (Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if _, err := Resolve(next, Overrides{}); err != nil {
		return Snapshot{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	resolved, err := Resolve(next, m.redactionFlagOverrides())
	if err != nil {
		return Snapshot{}, err
	}
	if err := SaveFile(m.path, resolved.Saved); err != nil {
		return Snapshot{}, err
	}
	if m.applyRedaction != nil {
		if err := m.applyRedaction(resolved.Effective.BlockedKeyPatterns, resolved.Effective.BlockedValues); err != nil {
			return Snapshot{}, err
		}
		m.running.BlockedKeyPatterns = normalizePatternSlice(resolved.Effective.BlockedKeyPatterns)
		m.sources.BlockedKeyPatterns = resolved.Sources.BlockedKeyPatterns
		m.running.BlockedValues = normalizePatternSlice(resolved.Effective.BlockedValues)
		m.sources.BlockedValues = resolved.Sources.BlockedValues
	}
	return m.snapshotFor(resolved.Saved), nil
}

func (m *Manager) snapshotFor(saved FileValues) Snapshot {
	fields := restartRequiredFieldsWithFlags(m.running, m.sources, m.startupSaved, saved, m.flagKeyPatterns, m.flagValues)
	runningCopy := m.running
	runningCopy.BlockedKeyPatterns = normalizePatternSlice(runningCopy.BlockedKeyPatterns)
	runningCopy.BlockedValues = normalizePatternSlice(runningCopy.BlockedValues)
	return Snapshot{
		Effective:             runningCopy,
		Saved:                 saved,
		Defaults:              Defaults(),
		Sources:               m.sources,
		RestartRequired:       len(fields) > 0,
		RestartRequiredFields: fields,
	}
}
