// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package myoscore

import (
	"errors"
	"testing"
)

func TestGenerationLifecycle(t *testing.T) {
	m := NewGenerationManager()
	g1 := m.Add("gen1")
	g2 := m.Add("gen2")
	if g1.State() != GenReady || g2.State() != GenReady {
		t.Fatalf("new generations must be Ready")
	}
	if err := m.Activate(g1.ID); err != nil {
		t.Fatalf("activate gen1: %v", err)
	}
	oldRef, err := m.Acquire()
	if err != nil || oldRef.ID != g1.ID {
		t.Fatalf("acquire gen1: ref=%v err=%v", oldRef, err)
	}
	if err := m.Switch(g2.ID); err != nil {
		t.Fatalf("switch gen2: %v", err)
	}
	if st, _ := m.State(g1.ID); st != GenDraining {
		t.Fatalf("old generation state=%v want Draining", st)
	}
	if err := m.Retire(g1.ID); !errors.Is(err, ErrGenBusy) {
		t.Fatalf("retire with live ref: err=%v want ErrGenBusy", err)
	}
	if err := m.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if m.Current() != g1.ID {
		t.Fatalf("current=%d want %d after rollback", m.Current(), g1.ID)
	}
	if err := m.Switch(g2.ID); err != nil {
		t.Fatalf("switch gen2 again: %v", err)
	}
	m.Release(oldRef)
	if err := m.Drain(g1.ID); err != nil {
		t.Fatalf("drain gen1: %v", err)
	}
	if err := m.Retire(g1.ID); err != nil {
		t.Fatalf("retire gen1: %v", err)
	}
	currentRef, err := m.Acquire()
	if err != nil || currentRef.ID != g2.ID {
		t.Fatalf("acquire gen2: ref=%v err=%v", currentRef, err)
	}
	if err := m.Drain(g2.ID); !errors.Is(err, ErrGenState) {
		t.Fatalf("drain active gen2: err=%v want ErrGenState", err)
	}
	m.Release(currentRef)
	if err := m.Retire(g2.ID); !errors.Is(err, ErrGenState) {
		t.Fatalf("retire active gen2: err=%v want ErrGenState", err)
	}
	g3 := m.Add("gen3")
	if err := m.Activate(g3.ID); err != nil {
		t.Fatalf("activate gen3: %v", err)
	}
	if err := m.Retire(g2.ID); err != nil {
		t.Fatalf("retire drained gen2: %v", err)
	}
	if err := m.Rollback(); !errors.Is(err, ErrGenState) {
		t.Fatalf("rollback to retired gen2: err=%v want ErrGenState", err)
	}
}
