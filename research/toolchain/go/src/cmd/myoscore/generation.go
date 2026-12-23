package myoscore

import (
	"errors"
	"sync"
	"sync/atomic"
)

// GenerationState is the lifecycle state of one loaded module generation.
// State transitions are host policy: Ready -> Active -> Draining -> Retired.
type GenerationState uint32

const (
	GenReady GenerationState = iota
	GenActive
	GenDraining
	GenRetired
)

var (
	ErrGenNotFound = errors.New("generation not found")
	ErrGenBusy     = errors.New("generation busy")
	ErrGenState    = errors.New("invalid generation state")
)

// Generation tracks one loaded module generation. refs counts active callers
// that acquired the generation; a generation can only be retired after all
// refs have drained.
type Generation struct {
	ID    uint64
	Name  string
	state atomic.Uint32
	refs  atomic.Int64
}

func (g *Generation) State() GenerationState {
	return GenerationState(g.state.Load())
}

func (g *Generation) Refs() int64 {
	return g.refs.Load()
}

// GenerationManager is a host-side generation registry and route table. It is
// deliberately independent of any OS loader and of module code; the loader
// supplies the code entry for each generation.
type GenerationManager struct {
	mu       sync.Mutex
	cond     *sync.Cond
	gens     map[uint64]*Generation
	current  uint64
	previous uint64
	nextID   uint64
}

func NewGenerationManager() *GenerationManager {
	m := &GenerationManager{gens: make(map[uint64]*Generation)}
	m.cond = sync.NewCond(&m.mu)
	return m
}

// Add registers a new generation in Ready state.
func (m *GenerationManager) Add(name string) *Generation {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	g := &Generation{ID: m.nextID, Name: name}
	m.gens[g.ID] = g
	return g
}

// Activate makes id the current generation. The previously active generation
// becomes Draining so existing callers can finish before retirement.
func (m *GenerationManager) Activate(id uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.gens[id]
	if g == nil {
		return ErrGenNotFound
	}
	if g.State() == GenRetired {
		return ErrGenState
	}
	if m.current != 0 && m.current != id {
		if old := m.gens[m.current]; old != nil && old.State() == GenActive {
			old.state.Store(uint32(GenDraining))
		}
		m.previous = m.current
	}
	if m.current != id {
		m.current = id
	}
	g.state.Store(uint32(GenActive))
	m.cond.Broadcast()
	return nil
}

// Switch is Activate, named for hot-update callers.
func (m *GenerationManager) Switch(id uint64) error { return m.Activate(id) }

// Rollback reactivates the generation that was active before the last switch.
func (m *GenerationManager) Rollback() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.previous == 0 {
		return ErrGenNotFound
	}
	target := m.gens[m.previous]
	if target == nil || target.State() == GenRetired {
		return ErrGenState
	}
	oldID := m.current
	if old := m.gens[oldID]; old != nil && old.State() == GenActive {
		old.state.Store(uint32(GenDraining))
	}
	m.current = target.ID
	m.previous = oldID
	target.state.Store(uint32(GenActive))
	m.cond.Broadcast()
	return nil
}

// Acquire resolves the current generation and increments its caller count.
func (m *GenerationManager) Acquire() (*Generation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.gens[m.current]
	if g == nil {
		return nil, ErrGenNotFound
	}
	st := g.State()
	if st != GenActive && st != GenDraining {
		return nil, ErrGenBusy
	}
	g.refs.Add(1)
	return g, nil
}

// Release decrements a generation's caller count.
func (m *GenerationManager) Release(g *Generation) {
	if g == nil {
		return
	}
	m.mu.Lock()
	g.refs.Add(-1)
	m.cond.Broadcast()
	m.mu.Unlock()
}

// Drain waits until no caller holds the generation. It requires the
// generation to be Draining or Retired (i.e. no longer the active one).
func (m *GenerationManager) Drain(id uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.gens[id]
	if g == nil {
		return ErrGenNotFound
	}
	if g.State() == GenActive || g.State() == GenReady {
		return ErrGenState
	}
	for g.refs.Load() != 0 {
		m.cond.Wait()
	}
	if st := g.State(); st == GenActive || st == GenReady {
		return ErrGenState
	}
	return nil
}

// Retire moves a fully drained generation to Retired. Any remaining caller
// makes the operation fail with ErrGenBusy rather than blocking or unmapping.
func (m *GenerationManager) Retire(id uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.gens[id]
	if g == nil {
		return ErrGenNotFound
	}
	if g.refs.Load() != 0 {
		return ErrGenBusy
	}
	if g.State() != GenDraining {
		return ErrGenState
	}
	if m.current == id {
		return ErrGenState
	}
	g.state.Store(uint32(GenRetired))
	m.cond.Broadcast()
	return nil
}

func (m *GenerationManager) Current() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current
}

func (m *GenerationManager) State(id uint64) (GenerationState, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.gens[id]
	if g == nil {
		return GenReady, false
	}
	return g.State(), true
}
