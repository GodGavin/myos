// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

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
	mu        sync.Mutex
	cond      *sync.Cond
	gens      map[uint64]*Generation
	current   uint64
	previous  uint64
	routes    map[string]uint64
	routePrev map[string]uint64
	nextID    uint64
}

func NewGenerationManager() *GenerationManager {
	m := &GenerationManager{
		gens:      make(map[uint64]*Generation),
		routes:    make(map[string]uint64),
		routePrev: make(map[string]uint64),
	}
	m.cond = sync.NewCond(&m.mu)
	return m
}

func (m *GenerationManager) routeUsesLocked(id uint64) bool {
	for _, rid := range m.routes {
		if rid == id {
			return true
		}
	}
	return false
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
		if old := m.gens[m.current]; old != nil && old.State() == GenActive && !m.routeUsesLocked(old.ID) {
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
	if old := m.gens[oldID]; old != nil && old.State() == GenActive && !m.routeUsesLocked(old.ID) {
		old.state.Store(uint32(GenDraining))
	}
	m.current = target.ID
	m.previous = oldID
	target.state.Store(uint32(GenActive))
	m.cond.Broadcast()
	return nil
}

// SetRoute binds a named route to a generation. The route's previous target
// is remembered for RollbackRoute. An old target that is no longer referenced
// by any route or the default route is marked Draining.
func (m *GenerationManager) SetRoute(route string, id uint64) error {
	if route == "" {
		return m.Activate(id)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.gens[id]
	if g == nil {
		return ErrGenNotFound
	}
	if g.State() == GenRetired {
		return ErrGenState
	}
	old := m.routes[route]
	m.routePrev[route] = old
	m.routes[route] = id
	if old != 0 && old != id {
		if oldg := m.gens[old]; oldg != nil && oldg.State() == GenActive && old != m.current && !m.routeUsesLocked(old) {
			oldg.state.Store(uint32(GenDraining))
		}
	}
	g.state.Store(uint32(GenActive))
	m.cond.Broadcast()
	return nil
}

// SwitchRoute is SetRoute, named for hot-update callers.
func (m *GenerationManager) SwitchRoute(route string, id uint64) error {
	return m.SetRoute(route, id)
}

// RollbackRoute restores the previous target of a named route.
func (m *GenerationManager) RollbackRoute(route string) error {
	if route == "" {
		return m.Rollback()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.routePrev[route]
	if prev == 0 {
		return ErrGenNotFound
	}
	pg := m.gens[prev]
	if pg == nil || pg.State() == GenRetired {
		return ErrGenState
	}
	cur := m.routes[route]
	m.routePrev[route] = cur
	m.routes[route] = prev
	if cur != 0 {
		if cg := m.gens[cur]; cg != nil && cg.State() == GenActive && cur != m.current && !m.routeUsesLocked(cur) {
			cg.state.Store(uint32(GenDraining))
		}
	}
	pg.state.Store(uint32(GenActive))
	m.cond.Broadcast()
	return nil
}

// AcquireRoute resolves a named route and increments its generation's caller
// count.
func (m *GenerationManager) AcquireRoute(route string) (*Generation, error) {
	if route == "" {
		return m.Acquire()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	id := m.routes[route]
	if id == 0 {
		return nil, ErrGenNotFound
	}
	g := m.gens[id]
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

// AcquireID resolves a specific generation and increments its caller count.
// The generation must still be Active or Draining.
func (m *GenerationManager) AcquireID(id uint64) (*Generation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.gens[id]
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

// Gen returns the generation registered under id, or nil.
func (m *GenerationManager) Gen(id uint64) *Generation {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gens[id]
}

// Previous returns the generation that was active before the last switch.
func (m *GenerationManager) Previous() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.previous
}

// Routes returns a snapshot of the named route table.
func (m *GenerationManager) Routes() map[string]uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]uint64, len(m.routes))
	for k, v := range m.routes {
		out[k] = v
	}
	return out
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
	if m.current == id || m.routeUsesLocked(id) {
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
