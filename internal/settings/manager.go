package settings

import (
	"context"
	"sync"
)

// Manager synchronizes reads and writes to settings.json against the running process snapshot.
type Manager struct {
	mu           sync.Mutex
	path         string
	running      Values
	sources      Sources
	startupSaved FileValues
}

// NewManager creates a concurrency-safe settings manager for the running viewer.
func NewManager(path string, running Values, sources Sources, startupSaved FileValues) *Manager {
	return &Manager{
		path:         path,
		running:      running,
		sources:      sources,
		startupSaved: NormalizeFileValues(startupSaved),
	}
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
	return m.snapshotFor(resolved.Saved), nil
}

func (m *Manager) snapshotFor(saved FileValues) Snapshot {
	fields := RestartRequiredFields(m.running, m.sources, m.startupSaved, saved)
	return Snapshot{
		Effective:             m.running,
		Saved:                 saved,
		Defaults:              Defaults(),
		Sources:               m.sources,
		RestartRequired:       len(fields) > 0,
		RestartRequiredFields: fields,
	}
}
