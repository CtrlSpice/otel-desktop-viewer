package settings

import (
	"context"
	"sync"
)

// RedactionApplier hot-swaps custom redaction patterns in the running process.
type RedactionApplier func(blockedKeyPatterns, blockedValues []string) error

// ManagerOption configures optional Manager behavior.
type ManagerOption func(*Manager)

// WithRedactionApplier wires live in-process redaction updates so saving custom
// patterns applies immediately without requiring a viewer restart.
func WithRedactionApplier(fn RedactionApplier) ManagerOption {
	return func(m *Manager) {
		m.applyRedaction = fn
	}
}

// Manager synchronizes reads and writes to settings.json against the running process snapshot.
type Manager struct {
	mu             sync.Mutex
	path           string
	running        Values
	sources        Sources
	startupSaved   FileValues
	applyRedaction RedactionApplier
}

// NewManager creates a concurrency-safe settings manager for the running viewer.
func NewManager(path string, running Values, sources Sources, startupSaved FileValues, opts ...ManagerOption) *Manager {
	running.BlockedKeyPatterns = normalizePatternSlice(running.BlockedKeyPatterns)
	running.BlockedValues = normalizePatternSlice(running.BlockedValues)
	m := &Manager{
		path:         path,
		running:      running,
		sources:      sources,
		startupSaved: NormalizeFileValues(startupSaved),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m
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
	resolved, err := Resolve(next, Overrides{})
	if err != nil {
		return Snapshot{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if err := SaveFile(m.path, resolved.Saved); err != nil {
		return Snapshot{}, err
	}
	if m.applyRedaction != nil {
		liveKeys := resolved.Effective.BlockedKeyPatterns
		if m.sources.BlockedKeyPatterns == SourceFlag {
			liveKeys = m.running.BlockedKeyPatterns
		}
		liveValues := resolved.Effective.BlockedValues
		if m.sources.BlockedValues == SourceFlag {
			liveValues = m.running.BlockedValues
		}
		if err := m.applyRedaction(liveKeys, liveValues); err != nil {
			return Snapshot{}, err
		}
		if m.sources.BlockedKeyPatterns != SourceFlag {
			m.running.BlockedKeyPatterns = normalizePatternSlice(resolved.Effective.BlockedKeyPatterns)
			m.sources.BlockedKeyPatterns = resolved.Sources.BlockedKeyPatterns
		}
		if m.sources.BlockedValues != SourceFlag {
			m.running.BlockedValues = normalizePatternSlice(resolved.Effective.BlockedValues)
			m.sources.BlockedValues = resolved.Sources.BlockedValues
		}
	}
	return m.snapshotFor(resolved.Saved), nil
}

func (m *Manager) snapshotFor(saved FileValues) Snapshot {
	fields := RestartRequiredFields(m.running, m.sources, m.startupSaved, saved)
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
